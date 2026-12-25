package model

import (
	"maps"
	"slices"
	"strings"
)

// Instruction says where the answer goes and what a check reads. Practice
// screens show it beside the goal, because a goal such as "print the names"
// otherwise reads as something to do at the prompt.
func (c Challenge) Instruction() string {
	switch {
	case c.SubmissionFile != "":
		return "Put your answer in " + c.SubmissionFile + ". Prompt commands are not checked."
	case c.Validator.Kind == "commands":
		return "Work in this repository from your shell. Checks read its current state."
	case c.Editor == EditorVi:
		return "Edit " + strings.Join(c.changedFiles(), " and ") + " in this BusyBox vi and save with :w. Checks read the saved file."
	case c.InEditor():
		return "Edit " + strings.Join(c.changedFiles(), " and ") + " here and save with :w. Checks read the saved file."
	default:
		return "Change the files in this folder from your shell. Extra files fail the check."
	}
}

// Target shows the result the first fixture must produce, or "" when the
// validator inspects repository state and has no single text to show.
func (c Challenge) Target() string {
	if len(c.Fixtures) == 0 {
		return ""
	}
	f := c.Fixtures[0]
	switch c.Validator.Kind {
	case "stdout":
		if f.ExpectedStdout == "" {
			return "Expected output for the files here: nothing"
		}
		return "Expected output for the files here:\n" + strings.TrimSuffix(f.ExpectedStdout, "\n")
	case "tree":
		var parts []string
		for _, name := range c.changedFiles() {
			if want, ok := f.ExpectedFiles[name]; ok {
				parts = append(parts, "Finished "+name+":\n"+strings.TrimSuffix(want, "\n"))
			}
		}
		return strings.Join(parts, "\n\n")
	}
	return ""
}

// FullBrief is everything a player needs without leaving the exercise.
func (c Challenge) FullBrief() string {
	text := c.Objective + "\n\n" + c.Instruction()
	if target := c.Target(); target != "" {
		text += "\n\n" + target
	}
	return text + "\n\n" + c.Notes() + "\n"
}

// changedFiles names the files the first fixture expects to differ from the
// starter, falling back to the file the editor opens.
func (c Challenge) changedFiles() []string {
	var names []string
	if len(c.Fixtures) > 0 {
		f := c.Fixtures[0]
		for _, name := range slices.Sorted(maps.Keys(f.ExpectedFiles)) {
			if start, ok := f.Files[name]; !ok || start != f.ExpectedFiles[name] {
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		names = []string{c.Entrypoint}
	}
	return names
}
