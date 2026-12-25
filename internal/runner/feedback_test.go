package runner

import (
	"strings"
	"testing"

	"github.com/stevencarpenter/driving-range/internal/model"
)

func TestLineDiffShowsWhatIsMissingAndExtra(t *testing.T) {
	for _, tc := range []struct {
		name, want, got, diff string
	}{
		{"leading space is visible", "prepare image\nrun checks\n", " prepare image\nrun checks\n",
			"  missing |prepare image|\n  extra   | prepare image|\n          |run checks|"},
		{"a deleted line does not shift the rest", "a\nb\nc\n", "b\nc\n",
			"  missing |a|\n          |b|\n          |c|"},
		{"final newline", "a\n", "a", "          |a|\n  The final newline is missing."},
		{"unwanted final newline", "a", "a\n", "          |a|\n  There should be no final newline."},
		{"tabs and controls", "a\tb\n", "a b\x1b[2J\n", "  missing |a\\tb|\n  extra   |a b\\u001b[2J|"},
		{"no output", "a\n", "", "  missing |a|"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := lineDiff(tc.want, tc.got); got != tc.diff {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tc.diff)
			}
		})
	}
	huge := lineDiff(strings.Repeat("a\n", 50000), strings.Repeat(strings.Repeat("é", 5000)+"\n", 50000))
	if len(huge) > 16<<10 || !strings.Contains(huge, "more lines omitted") {
		t.Fatalf("diff is not bounded: %d bytes", len(huge))
	}
}

func TestOutputFeedbackIncludesTheScriptError(t *testing.T) {
	fixture := model.Fixture{Name: "variant-1", ExpectedStdout: "Ada\n"}
	got := outputFeedback(1, fixture, "", "solution.sh: line 2: jqq: command not found\n", 127)
	for _, want := range []string{"different input files (variant-1)", "printed nothing", "status 127", "jqq: command not found", "missing |Ada|"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
	if got = outputFeedback(0, fixture, "Ada\n", "", 1); got != "With the files in this folder, the output is right and it exited with status 1" {
		t.Errorf("matching output: %q", got)
	}
}

func TestOnlyCommentsMatchesStartersAndCommentedAnswers(t *testing.T) {
	for script, want := range map[string]bool{
		"": true, "#!/usr/bin/env bash\n# Write your solution here.\n": true,
		"# Write your solution here.\n# sed -n 1p a.txt\n": true, "\t# indented\n\n": true,
		"# Write your solution here.\nsed -n 1p a.txt\n": false, "print('#')": false,
	} {
		if got := onlyComments(script); got != want {
			t.Errorf("onlyComments(%q) = %v", script, got)
		}
	}
}

func TestUntouchedStarterExplainsTheMissedStep(t *testing.T) {
	files := map[string]string{"config.txt": "old\n"}
	for _, tc := range []struct {
		challenge model.Challenge
		want      string
	}{
		{model.Challenge{SubmissionFile: "solution.py", Validator: model.Validator{Kind: "stdout"}, Fixtures: []model.Fixture{{ExpectedStdout: "Ada\n"}}}, "golf-edit"},
		{model.Challenge{Editor: "nvim", Validator: model.Validator{Kind: "tree"}, Fixtures: []model.Fixture{{Files: files, ExpectedFiles: map[string]string{"config.txt": "new\n"}}}}, "Save with :w"},
		{model.Challenge{Editor: model.EditorVi, Validator: model.Validator{Kind: "tree"}, Fixtures: []model.Fixture{{Files: files, ExpectedFiles: map[string]string{"config.txt": "new\n"}}}}, "Save with :w"},
	} {
		summary, details := untouched(tc.challenge)
		if text := strings.Join(details, "\n"); summary == "" || !strings.Contains(text, tc.want) || !strings.Contains(text, "\n") {
			t.Errorf("%q %q", summary, details)
		}
	}
}
