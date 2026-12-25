package model

import (
	"regexp"
	"strings"
)

// Step is one move in a solution written for the player.
type Step struct {
	Keys string `json:"keys"`
	Does string `json:"does"`
}

// ReferenceSolution is the script an audit runs in a prepared container, so it
// writes files through heredocs and drives a headless editor. Solution is the
// answer a player could have typed in this exercise.
func (c Challenge) Solution() string {
	if len(c.Walkthrough) > 0 {
		return keystrokes(append(c.Walkthrough[:len(c.Walkthrough):len(c.Walkthrough)], Step{":w<Enter>", "save"}))
	}
	script := strings.TrimSpace(c.ReferenceSolution)
	if c.SubmissionFile != "" {
		if body, ok := heredoc(script, c.SubmissionFile); ok {
			return "In " + c.SubmissionFile + ":\n\n" + body
		}
	}
	return "In the exercise folder:\n\n" + script
}

// Alternative is another answer that is as good as the first one. An editor
// exercise has Steps and a shell exercise has a Script.
type Alternative struct {
	Steps  []Step `json:"steps,omitempty"`
	Script string `json:"script,omitempty"`
	Why    string `json:"why"`
}

// Way is one answer with the reason it works, ready to show.
type Way struct{ Heading, Answer, Why string }

// SolutionHeading introduces the first way.
const SolutionHeading = "ONE WAY TO DO IT"

// Ways lists every answer a player can compare with, the audited reference first.
func (c Challenge) Ways() []Way {
	ways := []Way{{SolutionHeading, c.Solution(), c.Explanation}}
	for _, alt := range c.Alternatives {
		// Solution frames the script the same way: which file, or which folder.
		c.Walkthrough, c.ReferenceSolution = alt.Steps, c.AuditScript(alt)
		ways = append(ways, Way{"ANOTHER WAY", c.Solution(), alt.Why})
	}
	return ways
}

// AuditScript is the script that performs an alternative in a prepared
// container, in the form a reference solution has. It is empty for a Vim
// exercise, whose keys are tested against Neovim instead.
func (c Challenge) AuditScript(alt Alternative) string {
	switch {
	case c.Editor == EditorVi:
		var keys strings.Builder
		for _, step := range alt.Steps {
			keys.WriteString(step.Keys)
		}
		return "golf-vi-keys " + c.Entrypoint + " '" + strings.ReplaceAll(keys.String(), "'", `'\''`) + "'\n"
	case c.SubmissionFile != "":
		return "cat > " + c.SubmissionFile + " <<'GOLF_SOLUTION'\n" + alt.Script + "\nGOLF_SOLUTION\n"
	}
	return alt.Script
}

// heredoc returns the lines that a script consisting of one heredoc writes.
func heredoc(script, file string) (string, bool) {
	rest, ok := strings.CutPrefix(script, "cat > "+file+" <<'")
	if !ok {
		return "", false
	}
	marker, rest, ok := strings.Cut(rest, "'\n")
	if !ok {
		return "", false
	}
	return strings.CutSuffix(rest, "\n"+marker)
}

func keystrokes(steps []Step) string {
	width := 0
	for _, step := range steps {
		width = max(width, len(step.Keys))
	}
	var lines []string
	for _, step := range steps {
		if width > 28 {
			lines = append(lines, step.Keys, "    "+step.Does)
		} else {
			lines = append(lines, step.Keys+strings.Repeat(" ", width-len(step.Keys)+3)+step.Does)
		}
	}
	return strings.Join(lines, "\n")
}

// checkerNotes are sentences many briefs share that describe the validator.
// Instruction and the notes below say the same once, in the player's terms.
var checkerNotes = regexp.MustCompile(strings.Join([]string{
	`This is deliberate (fundamental|CLI) practice(\.|; mandatory physical commands are not enforced\.)`,
	`Edit solution\.(sh|py)(\.|( for replay|; (the checker|checking) (replays|runs|uses)|; it is replayed) [^.]*\.)`,
	`Checking runs it against each fixture\.`,
	`Read the input files relative to the workspace; do not hardcode example output\.`,
	`Output must match exactly, including the final newline\.`,
	`Exact stdout is required\.`,
	`The checker validates (final )?files, not (mandatory physical keys|which keys you use)\.`,
	`Change the workspace files to satisfy the objective\.`,
	`Extra files fail the exact tree check\.`,
	`Work only in this synthetic repository\.`,
	`Checks inspect repository semantics, not commit hashes\.`,
	`The starter repository is initialized before the shell opens\.`,
	`Preserve its synthetic history and unrelated files\.`,
	`Exit the shell to check the saved files\.`,
	`:wq saves and (exits|returns to Driving Range)\.`,
}, "|"))

var (
	spaces     = regexp.MustCompile(`[ \t]{2,}`)
	paragraphs = regexp.MustCompile(`\s*\n\s*\n\s*`)
	reference  = regexp.MustCompile(`\s*Key reference: `)
	coverage   = regexp.MustCompile(`Edit solution\.(sh|py); checking (includes|covers) `)
)

// Notes is the brief without the goal and without text about the checker.
func (c Challenge) Notes() string {
	text := strings.Replace(c.Brief, c.Objective, "", 1)
	text = checkerNotes.ReplaceAllString(text, "")
	text = coverage.ReplaceAllString(text, "Checks also cover ")
	label := "Look it up: "
	if c.Editor == EditorVi {
		// BusyBox vi has no help to look anything up in, so its briefs list keys.
		label = "Keys: "
	}
	text = reference.ReplaceAllString(text, "\n\n"+label)
	if c.SubmissionFile != "" {
		text += "\n\nYour script also runs on different input, so do not hardcode the example. Output must match exactly."
	}
	text = spaces.ReplaceAllString(text, " ")
	return strings.TrimSpace(paragraphs.ReplaceAllString(text, "\n\n"))
}
