package runner

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/stevencarpenter/driving-range/internal/model"
)

// Check validates a finished attempt. It first removes the attempt's
// containers, which is safe only once the child has exited.
func (r *Runner) Check(ctx context.Context, c model.Challenge, a model.Attempt) (model.CheckResult, error) {
	return r.check(ctx, c, a, true)
}

// CheckNow validates an attempt whose child is still running. It differs from
// Check in exactly one respect: it does not call CleanupContainers, which
// removes every container carrying the attempt's owner label and would kill
// the exercise the operator is working in.
//
// Snapshotting is already safe alongside a live child. The Docker path builds
// a separate, uniquely named container that mounts the workspace volume
// read-only with no network, and the native path reads the live directory.
func (r *Runner) CheckNow(ctx context.Context, c model.Challenge, a model.Attempt) (model.CheckResult, error) {
	return r.check(ctx, c, a, false)
}

func (r *Runner) check(ctx context.Context, c model.Challenge, a model.Attempt, cleanup bool) (model.CheckResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := identity(a); err != nil {
		return model.CheckResult{}, err
	}
	if cleanup {
		if err := r.CleanupContainers(ctx, []model.Attempt{a}); err != nil {
			return model.CheckResult{}, err
		}
	}
	fresh, err := r.ensureVolume(ctx, a)
	if err != nil {
		return model.CheckResult{}, err
	}
	if fresh {
		r.Cleanup(ctx, a)
		return model.CheckResult{}, errors.New("attempt workspace is missing; start an exercise before checking")
	}
	files, err := r.snapshot(ctx, a)
	if err != nil {
		return model.CheckResult{}, err
	}
	return validate(ctx, c, files, func(ctx context.Context, fixture model.Fixture, submission map[string]string, argv []string) (string, string, int, error) {
		return r.fixtureCommand(ctx, a, fixture, submission, argv)
	})
}

// validate judges workspace files. It runs commands through run, which gives
// each one a workspace of its own.
func validate(ctx context.Context, c model.Challenge, files map[string]string, run func(context.Context, model.Fixture, map[string]string, []string) (stdout, stderr string, code int, err error)) (model.CheckResult, error) {
	if len(c.Fixtures) == 0 {
		return model.CheckResult{}, errors.New("exercise has no fixtures")
	}
	result := model.CheckResult{Outcome: "pass", Summary: "All checks passed."}
	// The checks below still run on an unchanged starter. Skipping them would
	// let Audit accept an exercise whose starter already passes.
	unchanged := false
	switch c.Validator.Kind {
	case "tree":
		expected := c.Fixtures[0].ExpectedFiles
		unchanged = maps.Equal(files, c.Fixtures[0].Files)
		for _, name := range slices.Sorted(maps.Keys(expected)) {
			actual, ok := files[name]
			if !ok {
				result.Details = append(result.Details, "Missing file: "+SafeText(name))
			} else if want := expected[name]; actual != want {
				result.Details = append(result.Details, SafeText(name)+" differs:\n"+lineDiff(want, actual))
			}
		}
		for _, name := range slices.Sorted(maps.Keys(files)) {
			if _, ok := expected[name]; !ok {
				result.Details = append(result.Details, "Unexpected file: "+SafeText(name)+" (delete it; this exercise allows no extra files)")
			}
		}
	case "stdout":
		name := c.SubmissionFile
		if !safePath(name) {
			return model.CheckResult{}, errors.New("invalid submission path")
		}
		script, ok := files[name]
		if !ok {
			result.Details = append(result.Details, "Write your submission to "+SafeText(name))
			break
		}
		unchanged = onlyComments(script)
		argv := c.SubmissionArgv
		for i, fixture := range c.Fixtures {
			out, stderr, code, err := run(ctx, fixture, map[string]string{name: script}, argv)
			if err != nil {
				return model.CheckResult{}, err
			}
			if code != 0 || out != fixture.ExpectedStdout {
				result.ExitCode = code
				result.Details = append(result.Details, outputFeedback(i, fixture, out, stderr, code))
			}
		}
	case "commands":
		if len(c.Validator.Checks) == 0 {
			return model.CheckResult{}, errors.New("repository validator has no checks")
		}
		// Each semantic check gets an independent snapshot. The candidate's repository
		// configuration and hooks never run on the host or affect another check.
		for _, check := range c.Validator.Checks {
			out, _, code, err := run(ctx, model.Fixture{Files: files}, nil, check.Argv)
			if err != nil {
				return model.CheckResult{}, err
			}
			if code != check.ExitCode || out != check.ExpectedStdout {
				result.ExitCode = code
				detail := "Not satisfied yet: " + SafeText(check.Name)
				// Exit 1 is how these checks say no; anything else is a clue.
				if code != check.ExitCode && code != 1 {
					detail += fmt.Sprintf(" (exit %d, expected %d)", code, check.ExitCode)
				}
				if out != check.ExpectedStdout && out != "" {
					detail += "\n" + lineDiff(check.ExpectedStdout, out)
				}
				result.Details = append(result.Details, detail)
			}
		}
	default:
		return model.CheckResult{}, fmt.Errorf("unsupported validator %q", c.Validator.Kind)
	}
	if len(result.Details) > 0 {
		if len(result.Details) > 20 {
			result.Details = append(result.Details[:20], "Additional differences omitted.")
		}
		result.Outcome = "fail"
		result.Summary = "Not there yet."
		if unchanged {
			result.Summary, result.Details = untouched(c)
		}
	}
	return result, nil
}

func (r *Runner) fixtureCommand(ctx context.Context, parent model.Attempt, fixture model.Fixture, submission map[string]string, argv []string) (stdout, stderr string, code int, resultErr error) {
	if len(argv) == 0 {
		return "", "", -1, errors.New("empty validation command")
	}
	id := rand.Text()
	a := model.Attempt{ID: id, Workspace: "golf-check-" + id, EnvironmentID: parent.EnvironmentID}
	// The random name is new, so no other attempt can own this volume, and this
	// function holds the only container that uses it.
	container := ""
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var err error
		if container != "" {
			err = r.removeContainer(container)
		}
		if _, _, volumeErr := docker(cleanup, nil, "volume", "rm", "--force", a.Workspace); volumeErr != nil {
			err = errors.Join(err, volumeErr)
		}
		if err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("validation cleanup failed: %w", err))
		}
	}()
	if _, _, err := docker(ctx, nil, "volume", "create", "--label", ownerLabel+"="+a.ID, a.Workspace); err != nil {
		return "", "", -1, err
	}
	container, err := r.create(ctx, a, false)
	if err != nil {
		return "", "", -1, err
	}
	if err = r.populate(ctx, container, fixture.Files); err != nil {
		return "", "", -1, err
	}
	if err = r.setup(ctx, container, fixture.Setup); err != nil {
		return "", "", -1, err
	}
	if len(submission) > 0 {
		if err = r.populate(ctx, container, submission); err != nil {
			return "", "", -1, err
		}
	}
	bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	status := "/tmp/golf-status-" + rand.Text()
	// Validation never runs inside the workbench, so the shims stay off.
	args := completionArgs(container, status, false, argv, false)
	out, stderr, err := docker(bounded, nil, args...)
	if bounded.Err() != nil {
		return "", "", -1, fmt.Errorf("validation command exceeded deadline: %w", bounded.Err())
	}
	if err != nil {
		return "", "", -1, err
	}
	code, err = containerStatus(container, status)
	return string(out), stderr, code, err
}
