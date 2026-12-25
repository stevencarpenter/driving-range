package runner

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stevencarpenter/driving-range/internal/model"
)

const (
	maxDiffInput = 100 // lines compared per side; fixtures are far smaller
	maxDiffRows  = 24
	maxLineRunes = 120
	maxErrorRows = 5
)

// lineDiff lists the lines missing from got and the extra lines it contains,
// with shared lines for context. Bars delimit each line so that leading and
// trailing spaces, a common cause of a failed check, are visible.
func lineDiff(want, got string) string {
	w, wantNewline := splitLines(want)
	g, gotNewline := splitLines(got)
	truncated := len(w) > maxDiffInput || len(g) > maxDiffInput
	w, g = w[:min(len(w), maxDiffInput)], g[:min(len(g), maxDiffInput)]
	// common[i][j] is the longest shared subsequence of w[i:] and g[j:].
	common := make([][]int, len(w)+1)
	for i := range common {
		common[i] = make([]int, len(g)+1)
	}
	for i := len(w) - 1; i >= 0; i-- {
		for j := len(g) - 1; j >= 0; j-- {
			if w[i] == g[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	var rows []string
	for i, j := 0, 0; i < len(w) || j < len(g); {
		switch {
		case i < len(w) && j < len(g) && w[i] == g[j]:
			rows = append(rows, "          "+showLine(w[i]))
			i, j = i+1, j+1
		case i < len(w) && (j == len(g) || common[i+1][j] >= common[i][j+1]):
			rows = append(rows, "  missing "+showLine(w[i]))
			i++
		default:
			rows = append(rows, "  extra   "+showLine(g[j]))
			j++
		}
	}
	if len(rows) > maxDiffRows {
		rows, truncated = rows[:maxDiffRows], true
	}
	if truncated {
		rows = append(rows, "  (more lines omitted)")
	}
	if len(w) > 0 && len(g) > 0 && wantNewline != gotNewline {
		if wantNewline {
			rows = append(rows, "  The final newline is missing.")
		} else {
			rows = append(rows, "  There should be no final newline.")
		}
	}
	return strings.Join(rows, "\n")
}

func splitLines(s string) (lines []string, finalNewline bool) {
	if s == "" {
		return nil, false
	}
	body, found := strings.CutSuffix(s, "\n")
	return strings.Split(body, "\n"), found
}

func showLine(s string) string {
	if r := []rune(s); len(r) > maxLineRunes {
		s = string(r[:maxLineRunes]) + "..."
	}
	return "|" + SafeText(strings.NewReplacer("\t", `\t`, "\r", `\r`).Replace(s)) + "|"
}

// outputFeedback explains one failed replay of a submission.
func outputFeedback(index int, fixture model.Fixture, out, stderr string, code int) string {
	text := "With the files in this folder"
	if index > 0 {
		// Other fixtures are not in the player's workspace, so say so rather
		// than printing an unexplained fixture name.
		text = "With different input files (" + SafeText(fixture.Name) + ")"
	}
	switch {
	case out == fixture.ExpectedStdout:
		text += ", the output is right"
	case out == "":
		text += ", it printed nothing"
	default:
		text += ", the output differs"
	}
	if code != 0 {
		text += fmt.Sprintf(" and it exited with status %d", code)
	}
	text += ":"
	if message := strings.TrimSpace(stderr); message != "" {
		lines := strings.Split(message, "\n")
		for _, line := range lines[max(0, len(lines)-maxErrorRows):] {
			text += "\n  error   " + showLine(line)
		}
	}
	if out != fixture.ExpectedStdout {
		text += "\n" + lineDiff(fixture.ExpectedStdout, out)
	}
	return strings.TrimSuffix(text, ":")
}

// onlyComments reports a submission that runs nothing, which covers every
// starter file. Bash, zsh, and Python all use # comments.
func onlyComments(script string) bool {
	for line := range strings.Lines(script) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			return false
		}
	}
	return true
}

// untouched replaces a diff against the starter with the step that was missed.
func untouched(c model.Challenge) (summary string, details []string) {
	target := SafeText(c.Target())
	switch {
	case c.SubmissionFile != "":
		name := SafeText(c.SubmissionFile)
		return name + " has only comments, so nothing ran.",
			[]string{"Commands typed at the prompt are not checked. Save the one that works in " + name + " with golf-edit, then check again.",
				"Already saved it? Make sure the line does not start with #. Editors often continue the comment above it.", target}
	case c.InEditor():
		return "The saved file has not changed yet.",
			[]string{"Save with :w, then check again. Edits you have not saved are not checked.", target}
	default:
		return "The files have not changed yet.", slices.DeleteFunc([]string{target}, func(s string) bool { return s == "" })
	}
}
