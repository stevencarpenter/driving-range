package catalog

import (
	"fmt"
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
		answers := [][]model.Step{ch.Walkthrough}
		for _, alt := range ch.Alternatives {
			answers = append(answers, alt.Steps)
		}
		for i, steps := range answers {
			t.Run(fmt.Sprintf("%s/%d", ch.ID, i), func(t *testing.T) {
				t.Parallel()
				typeInNeovim(t, nvim, ch, steps)
			})
		}
	}
}

func typeInNeovim(t *testing.T, nvim string, ch model.Challenge, steps []model.Step) {
	t.Helper()
	if len(steps) == 0 {
		t.Fatal("missing walkthrough")
	}
	dir := t.TempDir()
	for name, body := range ch.Fixtures[0].Files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var keys strings.Builder
	for _, step := range steps {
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
		scripts := []string{ch.ReferenceSolution}
		for _, alt := range ch.Alternatives {
			scripts = append(scripts, ch.AuditScript(alt))
		}
		seen := map[string]bool{}
		for i, way := range ch.Ways() {
			solution := way.Answer
			if seen[solution] {
				t.Errorf("%s: repeated solution: %s", ch.ID, solution)
			}
			seen[solution] = true
			for _, machinery := range []string{"--headless", "golf-vi-keys", "<<'GOLF_SOLUTION'", "<<'PRACTICE_SOLUTION'", "<<'REPORT_SOLUTION'"} {
				if strings.Contains(solution, machinery) {
					t.Errorf("%s: solution shows audit script: %s", ch.ID, solution)
				}
			}
			if ch.SubmissionFile != "" {
				// The displayed script must be exactly what the audited one writes.
				_, body, ok := strings.Cut(solution, ":\n\n")
				if !ok || !strings.HasPrefix(solution, "In "+ch.SubmissionFile) || !strings.Contains(scripts[i], "'\n"+body+"\n") {
					t.Errorf("%s: unexpected solution: %s", ch.ID, solution)
				}
			}
		}
		if notes := ch.Notes(); notes == "" || strings.Contains(notes, ch.Objective) || strings.Contains(notes, "  ") {
			t.Errorf("%s: notes: %q", ch.ID, notes)
		}
	}
}

func TestAlternativesBelongToTheNewestRevision(t *testing.T) {
	load := func(data string) (*Catalog, error) {
		c := &Catalog{Challenges: []model.Challenge{
			{ID: "git.one", Revision: 2, Editor: "bash"}, {ID: "git.one", Revision: 1, Editor: "bash"}, {ID: "vim.one", Revision: 1, Editor: "nvim"},
		}}
		return c, c.addAlternatives([]byte(data))
	}
	c, err := load(`{"git.one": [{"script": "git status", "why": "Shorter."}]}`)
	if err != nil || len(c.Challenges[0].Alternatives) != 1 || len(c.Challenges[1].Alternatives) != 0 {
		t.Fatalf("alternatives: %+v %v", c.Challenges, err)
	}
	for _, data := range []string{
		`{"git.none": [{"script": "x", "why": "y"}]}`,
		`{"git.one": []}`,
		`{"git.one": [{"script": "x"}]}`,
		`{"git.one": [{"why": "y"}]}`,
		`{"git.one": [{"steps": [{"keys": "x", "does": "y"}], "why": "y"}]}`,
		`{"vim.one": [{"script": "x", "why": "y"}]}`,
		`{"vim.one": [{"steps": [{"keys": "x", "does": "y"}], "script": "x", "why": "y"}]}`,
		`{"git.one": [{"script": "1", "why": "y"}, {"script": "2", "why": "y"}, {"script": "3", "why": "y"}]}`,
	} {
		if _, err := load(data); err == nil {
			t.Errorf("accepted %s", data)
		}
	}
}
