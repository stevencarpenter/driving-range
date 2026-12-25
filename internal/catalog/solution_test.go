package catalog

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stevencarpenter/driving-range/internal/model"
)

// Every keystroke answer is typed into Neovim against the exercise's own files,
// so the solution a player reads is one that works. Answers for BusyBox vi must
// work here too, because they teach the keys that every vi shares.
func TestVimWalkthroughsProduceTheTarget(t *testing.T) {
	nvim, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("nvim is not installed")
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range c.Current() {
		if !ch.InEditor() {
			continue
		}
		t.Run(ch.ID, func(t *testing.T) {
			t.Parallel()
			if len(ch.Walkthrough) == 0 {
				t.Fatal("missing walkthrough")
			}
			dir := t.TempDir()
			for name, body := range ch.Fixtures[0].Files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var keys strings.Builder
			for _, step := range ch.Walkthrough {
				if step.Does == "" {
					t.Fatalf("step %q does not say what it does", step.Keys)
				}
				keys.WriteString(step.Keys)
			}
			cmd := exec.Command(nvim, "--headless", "-u", "NONE", "-i", "NONE", "-n", ch.Entrypoint,
				"-c", `call feedkeys(nvim_replace_termcodes($GOLF_KEYS, v:true, v:false, v:true), 'ntx')`, "-c", "wqa!")
			cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOLF_KEYS="+keys.String()+":w<Enter>")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("nvim: %v: %s", err, out)
			}
			got := map[string]string{}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				body, err := os.ReadFile(filepath.Join(dir, entry.Name()))
				if err != nil {
					t.Fatal(err)
				}
				got[entry.Name()] = string(body)
			}
			if !maps.Equal(got, ch.Fixtures[0].ExpectedFiles) {
				t.Fatalf("keys %q\n got %q\nwant %q", keys.String(), got, ch.Fixtures[0].ExpectedFiles)
			}
		})
	}
}

// The Docker audit types a vi exercise's reference into BusyBox vi. It has to be
// the answer on screen, or the audit says nothing about what the player reads.
func TestViAuditsTypeTheDisplayedAnswer(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range c.Current() {
		if ch.Editor != model.EditorVi {
			continue
		}
		var keys strings.Builder
		for _, step := range ch.Walkthrough {
			keys.WriteString(step.Keys)
		}
		want := "golf-vi-keys " + ch.Entrypoint + " '" + strings.ReplaceAll(keys.String(), "'", `'\''`) + "'\n"
		if ch.ReferenceSolution != want {
			t.Errorf("%s: reference %q, want %q", ch.ID, ch.ReferenceSolution, want)
		}
	}
}

func TestSolutionsAndNotesAreWrittenForThePlayer(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range c.All() {
		solution := ch.Solution()
		for _, machinery := range []string{"--headless", "golf-vi-keys", "<<'GOLF_SOLUTION'", "<<'PRACTICE_SOLUTION'", "<<'REPORT_SOLUTION'"} {
			if strings.Contains(solution, machinery) {
				t.Errorf("%s: solution shows audit script: %s", ch.ID, solution)
			}
		}
		if ch.SubmissionFile != "" {
			// The displayed script must be exactly what the audited one writes.
			_, body, ok := strings.Cut(solution, ":\n\n")
			if !ok || !strings.HasPrefix(solution, "In "+ch.SubmissionFile) || !strings.Contains(ch.ReferenceSolution, "'\n"+body+"\n") {
				t.Errorf("%s: unexpected solution: %s", ch.ID, solution)
			}
		}
		if notes := ch.Notes(); notes == "" || strings.Contains(notes, ch.Objective) || strings.Contains(notes, "  ") {
			t.Errorf("%s: notes: %q", ch.ID, notes)
		}
	}
}
