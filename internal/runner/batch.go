package runner

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"

	"github.com/stevencarpenter/driving-range/internal/model"
)

//go:embed batch.py
var batchDriver string

// Batch verifies many exercises in a few reused containers. The containers have
// the restrictions of every other one, and batch.py empties them between jobs.
// Use it only for the catalog's own scripts. A player's work gets new containers.
type Batch struct {
	runner    *Runner
	sandboxes []*sandbox
	idle      chan *sandbox
}

type sandbox struct {
	attempt   model.Attempt
	container string
	driver    *exec.Cmd
	stdin     io.WriteCloser
	stdout    *bufio.Scanner
	stderr    *limitedBuffer
}

type batchJob struct {
	Files      []byte   `json:"files"`
	Setup      string   `json:"setup"`
	NewSession bool     `json:"new_session"`
	Submission []byte   `json:"submission"`
	Argv       []string `json:"argv"`
	Stdin      string   `json:"stdin"`
	Status     string   `json:"status"`
	Snapshot   bool     `json:"snapshot"`
}

type batchResult struct {
	Stdout    []byte `json:"stdout"`
	Stderr    []byte `json:"stderr"`
	Code      int    `json:"code"`
	Workspace []byte `json:"workspace"`
	Error     string `json:"error"`
}

// NewBatch starts the containers. Close removes them.
func (r *Runner) NewBatch(ctx context.Context, size int) (*Batch, error) {
	report, err := r.Doctor(ctx)
	if err != nil {
		return nil, err
	}
	if !report.Available {
		return nil, errors.New(report.Message)
	}
	b := &Batch{runner: r, idle: make(chan *sandbox, size)}
	var wait sync.WaitGroup
	problems := make([]error, size)
	for i := range size {
		id := rand.Text()
		s := &sandbox{attempt: model.Attempt{ID: id, Workspace: "golf-batch-" + id, EnvironmentID: report.ImageID}}
		b.sandboxes = append(b.sandboxes, s)
		b.idle <- s
		wait.Go(func() {
			if _, problems[i] = r.ensureVolume(ctx, s.attempt); problems[i] == nil {
				s.container, problems[i] = r.create(ctx, s.attempt, false)
			}
		})
	}
	wait.Wait()
	if err := errors.Join(problems...); err != nil {
		return nil, errors.Join(err, b.Close())
	}
	return b, nil
}

// Close removes every container and volume. Call it after the last job returns.
func (b *Batch) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var wait sync.WaitGroup
	problems := make([]error, len(b.sandboxes))
	for i, s := range b.sandboxes {
		wait.Go(func() {
			s.stop()
			problems[i] = b.runner.Cleanup(ctx, s.attempt)
		})
	}
	wait.Wait()
	return errors.Join(problems...)
}

// Audit requires a failing baseline and a passing executable reference solution.
// Every alternative the player can read must pass too.
func (b *Batch) Audit(ctx context.Context, c model.Challenge) (model.CheckResult, error) {
	result, err := b.Try(ctx, c, "")
	if err != nil {
		return result, err
	}
	if result.Outcome != "fail" {
		return result, errors.New("unchanged fixture incorrectly passes")
	}
	if result, err = b.solve(ctx, c, c.ReferenceSolution); err != nil {
		return result, err
	}
	for i, alt := range c.Alternatives {
		script := c.AuditScript(alt)
		if script == "" {
			continue
		}
		if result, err = b.solve(ctx, c, script); err != nil {
			return result, fmt.Errorf("alternative %d: %w", i+1, err)
		}
	}
	return result, nil
}

func (b *Batch) solve(ctx context.Context, c model.Challenge, script string) (model.CheckResult, error) {
	result, err := b.Try(ctx, c, script)
	if err == nil && result.Outcome != "pass" {
		err = errors.New("solution failed")
	}
	return result, err
}

// Try runs a script in the exercise's starting workspace and checks what it
// leaves. An empty script checks the starting workspace itself.
func (b *Batch) Try(ctx context.Context, c model.Challenge, script string) (model.CheckResult, error) {
	files, err := b.workspace(ctx, c, script)
	if err != nil {
		return model.CheckResult{}, err
	}
	return b.check(ctx, c, files)
}

func (b *Batch) check(ctx context.Context, c model.Challenge, files map[string]string) (model.CheckResult, error) {
	return validate(ctx, c, files, b.fixtureCommand)
}

func (b *Batch) workspace(ctx context.Context, c model.Challenge, script string) (map[string]string, error) {
	if len(c.Fixtures) == 0 {
		return nil, errors.New("exercise has no fixtures")
	}
	job := batchJob{Setup: c.Fixtures[0].Setup, NewSession: true, Snapshot: true}
	if script != "" {
		job.Argv, job.Stdin = []string{"/bin/bash", "--noprofile", "--norc", "-s"}, script
	}
	result, err := b.run(ctx, c.Fixtures[0].Files, nil, job)
	if err != nil {
		return nil, err
	}
	if result.Code != 0 {
		return nil, fmt.Errorf("submission exited with status %d: %s", result.Code, SafeText(string(result.Stderr)))
	}
	return readSnapshot(bytes.NewReader(result.Workspace))
}

func (b *Batch) fixtureCommand(ctx context.Context, fixture model.Fixture, submission map[string]string, argv []string) (string, string, int, error) {
	if len(argv) == 0 {
		return "", "", -1, errors.New("empty validation command")
	}
	result, err := b.run(ctx, fixture.Files, submission, batchJob{Setup: fixture.Setup, Argv: argv})
	if err != nil {
		return "", "", -1, err
	}
	return string(result.Stdout), string(result.Stderr), result.Code, nil
}

func (b *Batch) run(ctx context.Context, files, submission map[string]string, job batchJob) (result batchResult, err error) {
	if job.Files, err = fixtureArchive(files); err != nil {
		return result, err
	}
	if len(submission) > 0 {
		if job.Submission, err = fixtureArchive(submission); err != nil {
			return result, err
		}
	}
	if len(job.Argv) > 0 {
		job.Status = "/tmp/golf-status-" + rand.Text()
		job.Argv = completionCommand(job.Status, job.Argv)
	}
	line, err := json.Marshal(job)
	if err != nil {
		return result, err
	}
	var s *sandbox
	select {
	case s = <-b.idle:
	case <-ctx.Done():
		return result, ctx.Err()
	}
	defer func() { b.idle <- s }()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	answer, err := s.send(ctx, append(line, '\n'))
	if err != nil {
		return result, err
	}
	if err = json.Unmarshal(answer, &result); err != nil {
		return result, fmt.Errorf("read verification result: %w", err)
	}
	if result.Error != "" {
		return result, errors.New(SafeText(result.Error))
	}
	return result, nil
}

// send starts the driver when needed. A driver that fails or outlives ctx is
// replaced, and the next one kills whatever it left behind.
func (s *sandbox) send(ctx context.Context, line []byte) ([]byte, error) {
	if s.driver == nil {
		if err := s.start(); err != nil {
			return nil, err
		}
	}
	process := s.driver.Process
	stopKill := context.AfterFunc(ctx, func() { process.Kill() })
	defer stopKill()
	_, err := s.stdin.Write(line)
	if err == nil {
		if s.stdout.Scan() {
			return s.stdout.Bytes(), nil
		}
		err = s.stdout.Err()
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
	}
	s.stop()
	return nil, errors.Join(ctx.Err(), fmt.Errorf("verification container stopped: %w: %s", err, SafeText(s.stderr.String())))
}

func (s *sandbox) start() error {
	// Isolated mode keeps Python from importing a module out of the workspace.
	cmd := exec.Command("docker", "exec", "--interactive", s.container, "python3", "-I", "-c", batchDriver)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	s.stderr = &limitedBuffer{}
	cmd.Stderr = s.stderr
	if err = cmd.Start(); err != nil {
		return err
	}
	s.driver, s.stdin, s.stdout = cmd, stdin, bufio.NewScanner(stdout)
	// Base64 expands the archive and both output streams by 4/3. Allow
	// another KiB for JSON fields, padding and the newline.
	s.stdout.Buffer(nil, (maxArchive+2*maxOutput)*4/3+1024)
	return nil
}

func (s *sandbox) stop() {
	if s.driver == nil {
		return
	}
	s.driver.Process.Kill()
	s.driver.Wait()
	s.driver = nil
}
