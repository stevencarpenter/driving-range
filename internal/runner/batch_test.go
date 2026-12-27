package runner

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stevencarpenter/driving-range/internal/model"
)

func integrationBatch(t *testing.T, size int) *Batch {
	t.Helper()
	if os.Getenv("GOLF_INTEGRATION") != "1" {
		t.Skip("set GOLF_INTEGRATION=1 after golf setup")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	b, err := New(os.Getenv("GOLF_TEST_IMAGE")).NewBatch(ctx, size)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := b.Close(); err != nil {
			t.Error(err)
		}
	})
	return b
}

// The catalog is verified in a batch and a player's work in new containers, so
// both must give a command the same surroundings and report it the same way.
func TestIntegrationBatchMatchesANewContainer(t *testing.T) {
	t.Parallel()
	r, a := integrationRunner(t)
	b := integrationBatch(t, 1)
	fixture := model.Fixture{
		Files: map[string]string{"dir/input.txt": "input\n", "answer.sh": "starter\n"},
		Setup: "printf made > made.txt; mkdir locked; chmod 500 locked; echo kept > /tmp/from-setup",
	}
	submission := map[string]string{"answer.sh": "submitted\n"}
	for name, script := range map[string]string{
		"surroundings": `id; pwd; umask; ulimit -a; env | sort | grep -v ^HOSTNAME=
			grep -E 'Cap|NoNewPrivs|Seccomp|Sig(Blk|Ign)' /proc/self/status
			cat /sys/fs/cgroup/memory.max /sys/fs/cgroup/pids.max /sys/fs/cgroup/cpu.max
			ls /sys/class/net; awk '$2 == "/" || $2 == "/tmp" {sub("(lower|upper|work)dir=.*", "", $4); print $2, $3, $4}' /proc/mounts
			stat -c '%n %a %U %Y' dir dir/input.txt answer.sh | sed 's/dir \(.*\) .*/dir \1/'
			stat -c '%n %a %U' . made.txt locked /tmp; ls -A . /tmp | grep -v golf-status; cat answer.sh /tmp/from-setup`,
		"standard input is empty": `cat; test -p /dev/stdin && echo pipe; echo end`,
		"output and status":       `printf out; printf err >&2; exit 3`,
		"signal":                  `kill -TERM $$`,
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			argv := []string{"bash", "-c", script}
			wantOut, wantErr, wantCode, err := r.fixtureCommand(ctx, a, fixture, submission, argv)
			if err != nil {
				t.Fatal(err)
			}
			out, stderr, code, err := b.fixtureCommand(ctx, fixture, submission, argv)
			if err != nil {
				t.Fatal(err)
			}
			if out != wantOut || stderr != wantErr || code != wantCode {
				t.Fatalf("batch differs from a new container\nstatus %d, want %d\nstderr %q, want %q\nstdout:\n%s\nwant:\n%s", code, wantCode, stderr, wantErr, out, wantOut)
			}
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, _, _, err := b.fixtureCommand(ctx, fixture, nil, []string{"golf-missing-interpreter"}); err == nil {
		t.Fatal("missing interpreter classified as candidate failure")
	}
}

func TestIntegrationBatchJobsShareNothing(t *testing.T) {
	t.Parallel()
	b := integrationBatch(t, 1)
	run := func(limit time.Duration, script string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		out, _, _, err := b.fixtureCommand(ctx, model.Fixture{}, nil, []string{"bash", "-c", script})
		return out, err
	}
	const inspect = `find /workspace /tmp /dev/shm -mindepth 1 ! -name 'golf-status-*'; stat -c %a /workspace
		for p in /proc/[0-9]*; do tr '\0' ' ' < $p/cmdline | cut -c1-40; echo; done | grep -c 's[l]eep 77'; true`
	const clean = "755\n0\n"
	for name, leave := range map[string]string{
		"files and locked directories": `mkdir -p a/b; echo x > a/b/c; ln -s /etc d; chmod 0 a/b a; echo x > /tmp/x; mkdir /tmp/golf-home; echo x > /dev/shm/x; chmod 0 .`,
		"background processes":         `sleep 77 & (setsid nohup sleep 77 >/dev/null 2>&1 &) ; echo started`,
	} {
		if _, err := run(time.Minute, leave); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if out, err := run(time.Minute, inspect); err != nil || out != clean {
			t.Fatalf("%s survived: %q %v", name, out, err)
		}
	}
	// Each failure must be reported and must leave a container that still works.
	for name, tc := range map[string]struct {
		limit        time.Duration
		script, want string
	}{
		"deadline":        {time.Minute, `sleep 77`, "deadline"},
		"output limit":    {time.Minute, `yes`, "exceeds 2 MiB"},
		"canceled caller": {time.Second, `sleep 77`, "context deadline exceeded"},
		"killed driver":   {time.Minute, `kill -9 -1; sleep 77`, "verification container stopped"},
	} {
		if _, err := run(tc.limit, tc.script); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: %v", name, err)
		}
		if out, err := run(time.Minute, inspect); err != nil || out != clean {
			t.Fatalf("container unusable after %s: %q %v", name, out, err)
		}
	}
}

func TestIntegrationBatchSnapshotLimits(t *testing.T) {
	t.Parallel()
	b := integrationBatch(t, 1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// Check the driver response before readSnapshot applies the host limits.
	for _, tc := range []struct{ setup, want string }{
		{"truncate -s 2097153 big", "snapshot byte limits"},
		{"truncate -s 2M f{1..8}; echo x > extra", "snapshot byte limits"},
		{"touch f{1..4097}", "4096 entries"},
	} {
		result, err := b.run(ctx, nil, nil, batchJob{Setup: tc.setup, Snapshot: true})
		if err == nil || !strings.Contains(result.Error, tc.want) || len(result.Workspace) != 0 {
			t.Fatalf("%s: got %d archive bytes, error %v", tc.setup, len(result.Workspace), err)
		}
	}
	ch := model.Challenge{Fixtures: []model.Fixture{{Setup: "truncate -s 2M f{1..8}"}}}
	files, err := b.workspace(ctx, ch, "")
	if err != nil || len(files) != 8 || len(files["f1"]) != maxOutput {
		t.Fatalf("snapshot at byte limits: got %d files, error %v", len(files), err)
	}
}
