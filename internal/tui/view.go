package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/stevencarpenter/driving-range/internal/model"
)

func (m Model) contentLines() []string {
	styles := m.styles()
	body := m.body()
	if m.screen == today || m.screen == settings {
		if warning := m.service.RecoveryWarning(); warning != "" {
			body = paint(styles.warning, "WORKSPACE RECOVERY PENDING") + "\n" + paint(styles.text, warning) + "\n\nBrowsing is available. Starting an exercise retries recovery.\n\n" + body
		}
	}
	if m.notice != "" {
		body = m.section("RESULT") + "\n" + paint(styles.text, m.notice) + "\n\n" + body
	}
	if m.errorText != "" {
		body = paint(styles.danger, "ERROR: "+m.errorText) + "\n\n" + body
	}
	if m.confirm != "" {
		prompt := "Reveal the reference solution? This records assistance."
		if m.confirm == "setup" {
			prompt = "The checker runtime is missing or out of date. Build it now?\nThis is needed once. It downloads Debian packages through Docker, then starts your exercise."
		}
		if m.confirm == "abandon" {
			prompt = "Abandon this attempt? It stays in your history, but you cannot resume it."
		}
		body = m.section("CONFIRM ACTION") + "\n\n" + paint(styles.warning, prompt) + "\n\n" + m.primary("[y] Confirm") + "   " + paint(styles.text, "[n / Esc] Cancel")
	}
	if m.chooseTrack {
		body = m.trackPicker()
	}
	if m.help {
		var lines []string
		for _, line := range strings.Split(helpText, "\n") {
			if line != "" && line == strings.ToUpper(line) {
				lines = append(lines, m.section(line))
			} else {
				lines = append(lines, paint(styles.text, line))
			}
		}
		body = strings.Join(lines, "\n")
	}
	return strings.Split(ansi.Wrap(body, m.contentWidth(), ""), "\n")
}

const solutionHeading = "ONE WAY TO DO IT"

// scrollToSolution puts the solution at the top of the page, because it is
// below the visible part on a small terminal.
func (m *Model) scrollToSolution() {
	if m.screen != exercise {
		return
	}
	for i, line := range m.contentLines() {
		if strings.HasPrefix(ansi.Strip(line), solutionHeading) {
			m.offset = 0
			m.scroll(i)
			return
		}
	}
}

func (m *Model) scroll(delta int) {
	m.offset = max(0, min(m.offset+delta, max(0, len(m.contentLines())-m.contentHeight())))
}

func (m Model) body() string {
	if !m.historyLoaded {
		if m.errorText != "" {
			return "Saved history is unavailable. Press r to retry or q to quit."
		}
		return "Loading saved history..."
	}
	switch m.screen {
	case today:
		return m.todayView()
	case practice:
		return m.practiceView()
	case progress:
		return m.progressView()
	case settings:
		return m.settingsView()
	case exercise:
		return m.exerciseView()
	case detail:
		return m.detailView()
	}
	return ""
}

func (m Model) trackPicker() string {
	styles := m.styles()
	title := "Choose your starting track"
	if m.service.Config.Track != "" {
		title = "Choose your track"
	}
	lines := []string{paint(styles.title, title), paint(styles.muted, "Choose the preferred track for CLI commands and launch selection."), "", m.section("TRACKS")}
	for i, track := range m.service.Catalog.Tracks() {
		count := 0
		for _, c := range m.service.Catalog.Current() {
			if c.Track == track {
				count++
			}
		}
		lines = append(lines, m.tableRow([]string{track, fmt.Sprintf("%d exercises", count)}, []int{max(1, m.contentWidth()-22), 18}, i == m.trackIndex, false))
	}
	if len(m.service.Catalog.Tracks()) == 0 {
		lines = append(lines, "No tracks are available in this catalog.")
	}
	lines = append(lines, "", m.primary("[Enter] Select track"))
	if m.errorText != "" {
		lines = append(lines, "", paint(styles.danger, "ERROR: "+m.errorText))
	}
	return strings.Join(lines, "\n")
}

func (m Model) todayView() string {
	styles := m.styles()
	rows := m.dailyTracks()
	if len(rows) == 0 {
		return "No tracks are available in this catalog. Press l to browse the Library."
	}
	done := 0
	for _, row := range rows {
		if row.status() == "Done today" {
			done++
		}
	}
	// The count shares the heading row, so every track fits at 80x24.
	lines := []string{m.dailyRow("TRACK", fmt.Sprintf("TODAY  %d/%d done", done, len(rows)), "STATE", "LVL", "HNT", "MIN", "SOLVED", false, true)}
	for i, row := range rows {
		title, difficulty, hints, minutes := "Track complete", "-", "-", "-"
		if row.challenge != nil {
			title = row.challenge.Title
			difficulty = fmt.Sprintf("%d/5", row.challenge.Difficulty)
			hints = "0"
			minutes = fmt.Sprintf("%d", row.challenge.Minutes)
		}
		if row.attempt != nil {
			hints = fmt.Sprintf("%d", row.attempt.Attempt.HintLevel)
		}
		lines = append(lines, m.dailyRow(row.track, title, row.status(), difficulty, hints, minutes, fmt.Sprintf("%d/%d", row.solved, row.total), i == m.selected, false))
	}
	if m.sidebarWidth() == 0 {
		if row := m.selectedDaily(); row.challenge != nil {
			lines = append(lines, paint(styles.title, row.challenge.Title))
		}
	}
	return strings.Join(lines, "\n")
}

func (m Model) practiceView() string {
	styles := m.styles()
	query := m.query
	if m.searching {
		query += "_"
	}
	items := m.filtered()
	track, state := m.filterTrack, m.filterState
	if track == "" {
		track = "all"
	}
	if state == "" {
		state = "all"
	} else if state == "active" {
		state = "unfinished"
	}
	lines := []string{paint(styles.title, "LIBRARY") + paint(styles.muted, fmt.Sprintf("   %d exercises", len(items))),
		paint(styles.key, "Search [/]: "+query), paint(styles.muted, "Track [t]: "+track+"   State [f]: "+state), "",
		m.listRow("EXERCISE", "TRACK", "LEVEL", "STATE", false, true)}
	if len(items) == 0 {
		return strings.Join(append(lines, "No exercises match. Clear the search or change the track and state filters."), "\n")
	}
	for i, c := range items {
		status := "untried"
		if r := m.exerciseProgress(c); r != nil {
			status = r.Attempt.Status
			if status != "solved" && status != "abandoned" && r.LastCheckOutcome == "fail" {
				status = "Check failed"
			} else if status == "infrastructure_error" {
				status = "Check error"
			}
		}
		lines = append(lines, m.listRow(c.Title, c.Track, fmt.Sprintf("%d/5", c.Difficulty), status, i == m.selected, false))
	}
	return strings.Join(lines, "\n")
}

func (m Model) exerciseView() string {
	if m.challenge == nil {
		return "Choose an exercise in Today or Library."
	}
	styles := m.styles()
	c := m.challenge
	label := "PRACTICE"
	if m.assignment != nil {
		label = "DAILY / " + m.assignment.Date + " UTC"
	}
	a := m.currentAttempt()
	if a != nil && a.AssignmentDate != "" {
		label = "DAILY / " + a.AssignmentDate + " UTC"
	}
	label += " / " + c.Track
	if m.origin != "" {
		label += " / " + m.origin
	}
	finished := a != nil && (a.Status == "solved" || a.Status == "abandoned")
	lines := []string{paint(styles.title, c.Title), m.goal(c.Objective)}
	if !finished {
		lines = append(lines, paint(styles.text, c.Instruction()))
	}
	lines = append(lines, paint(styles.muted, label), "")
	switch {
	case finished && a.Status == "solved":
		lines = append(lines, m.primary("[Enter] Next exercise")+"   "+paint(styles.text, "[r] Try again   [p] Attempt details"))
	case finished:
		lines = append(lines, m.primary("[Enter] New attempt")+"   "+paint(styles.text, "[v] Show solution   [p] Attempt details"))
	default:
		lines = append(lines, m.primary("[Enter] Start / resume")+"   "+paint(styles.text, "[c] Check   [h] Hint"))
	}
	// Once the solution is visible, comparing with it is the useful next step.
	if a != nil && (a.Status == "solved" || a.SolutionRevealed) {
		lines = append(lines, "", m.section(solutionHeading), paint(styles.text, c.Solution()), "", m.section("WHY IT WORKS"), paint(styles.text, c.Explanation))
	}
	if !finished {
		// The target must fit an 80x24 terminal, so rarer actions follow it.
		if target := c.Target(); target != "" {
			heading, body, _ := strings.Cut(target, "\n")
			lines = append(lines, "", m.section("TARGET"), paint(styles.muted, heading), paint(styles.text, body))
		}
		lines = append(lines, "", paint(styles.muted, "[v] Show solution   [x] I used outside help   [a] Abandon"),
			"", m.section("NOTES"), paint(styles.text, c.Notes()))
	}
	if a != nil {
		lines = append(lines, "", m.section("YOUR ATTEMPT"), paint(styles.text, m.attemptSummary(*a)))
	}
	lines = append(lines, "", paint(styles.muted, fmt.Sprintf("%s, level %d of 5, about %d minutes. Covers %s.", c.ID, c.Difficulty, c.Minutes, strings.Join(c.Concepts, ", "))))
	return strings.Join(lines, "\n")
}

func count(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", n, thing)
}

// attemptSummary says how an attempt went in one line.
func (m Model) attemptSummary(a model.Attempt) string {
	parts := []string{strings.ReplaceAll(a.Status, "_", " ")}
	for _, r := range m.records {
		if r.Attempt.ID == a.ID {
			if !r.UnknownDuration {
				parts[0] += " in " + duration(r)
				if a.Status != "solved" {
					parts[0] = strings.ReplaceAll(a.Status, "_", " ") + ", " + duration(r) + " so far"
				}
			}
			parts = append(parts, count(r.Checks, "check"))
			break
		}
	}
	if a.HintLevel > 0 {
		parts = append(parts, count(a.HintLevel, "hint"))
	}
	if a.SolutionRevealed {
		parts = append(parts, "solution shown")
	}
	if a.ExternalAssistance {
		parts = append(parts, "outside help")
	}
	if a.HintLevel == 0 && !a.SolutionRevealed && !a.ExternalAssistance {
		parts = append(parts, "no help used")
	}
	summary := strings.Join(parts, ", ")
	return strings.ToUpper(summary[:1]) + summary[1:] + "."
}

func (m Model) progressView() string {
	styles := m.styles()
	lines := []string{paint(styles.title, "PROGRESS"), paint(styles.muted, "[Enter] Attempt details   [e] Export JSON   [c] Export CSV"), ""}
	if len(m.records) == 0 {
		return strings.Join(append(lines, m.section("YOUR PRACTICE"), "No attempts yet. Open Today to begin an exercise.", "", paint(styles.key, "[1] Go to Today")), "\n")
	}
	solved, firstPass, hinted := 0, 0, 0
	for _, r := range m.records {
		if r.Attempt.Status == "solved" {
			solved++
			if r.Checks == 1 {
				firstPass++
			}
		}
		if r.Attempt.HintLevel > 0 {
			hinted++
		}
	}
	lines = append(lines, paint(styles.key, fmt.Sprintf("%s: %d solved, %d of them on the first check. Hints used in %d.", count(len(m.records), "attempt"), solved, firstPass, hinted)),
		paint(styles.muted, "Time is how long the exercise was open. It is unknown if golf was interrupted."), "")
	widths := []int{m.contentWidth() - 48, 12, 20, 8}
	if m.contentWidth() >= 68 {
		lines = append(lines, m.tableRow([]string{"EXERCISE", "STARTED", "STATUS", "ELAPSED"}, widths, false, true))
	} else {
		lines = append(lines, m.listRow("EXERCISE", "", "", "STATUS", false, true))
	}
	for i, r := range m.records {
		title := r.Attempt.ExerciseID
		if c, err := m.service.Catalog.Find(r.Attempt.ExerciseID, r.Attempt.Revision); err == nil {
			title = c.Title
		}
		if m.contentWidth() >= 68 {
			lines = append(lines, m.tableRow([]string{title, r.Attempt.CreatedAt.Local().Format("Jan 02 15:04"), r.Attempt.Status, duration(r)}, widths, i == m.selected, false))
		} else {
			lines = append(lines, m.listRow(title, "", "", r.Attempt.Status, i == m.selected, false))
		}
	}
	return strings.Join(lines, "\n")
}

func (m Model) detailView() string {
	a := m.currentAttempt()
	if a == nil {
		return "Attempt is no longer available. Press Esc to return to Progress."
	}
	styles := m.styles()
	title := a.ExerciseID
	if c, err := m.service.Catalog.Find(a.ExerciseID, a.Revision); err == nil {
		title = c.Title
	}
	stamp := func(t time.Time) string { return t.Local().Format("Jan 02 15:04") }
	lines := []string{paint(styles.title, "SAVED ATTEMPT"), paint(styles.text, title), paint(styles.key, m.attemptSummary(*a)), "",
		m.primary("[Enter] Open exercise") + "   " + paint(styles.text, "[s] Text to share, without spoilers"),
		paint(styles.muted, "[e] Export all history as JSON   [c] Export all history as CSV")}
	if m.best != nil {
		lines = append(lines, "", paint(styles.key, "Your best time with the same level of help: "+duration(*m.best)))
	}
	lines = append(lines, "", m.section("SESSIONS"))
	if len(m.sessions) == 0 {
		lines = append(lines, "You have not opened this exercise yet.")
	}
	for _, session := range m.sessions {
		elapsed := "time unknown"
		if session.DurationMS != nil {
			elapsed = (time.Duration(*session.DurationMS) * time.Millisecond).Round(time.Second).String()
		}
		lines = append(lines, paint(styles.text, stamp(session.StartedAt)+"   "+elapsed+"   "+session.Outcome))
	}
	lines = append(lines, "", m.section("CHECKS"))
	if len(m.checks) == 0 {
		lines = append(lines, "No checks yet.")
	}
	for _, check := range m.checks {
		lines = append(lines, paint(styles.muted, stamp(check.CreatedAt)), paint(styles.text, formatCheck(check.Result)), "")
	}
	lines = append(lines, "", m.section("FOR TROUBLESHOOTING"), paint(styles.muted, "Attempt: "+a.ID),
		paint(styles.muted, fmt.Sprintf("Exercise: %s revision %d, checker version %s", a.ExerciseID, a.Revision, a.ValidatorVersion)),
		paint(styles.muted, "Checker image: "+a.EnvironmentID))
	if a.AssignmentDate != "" {
		lines = append(lines, paint(styles.muted, "Daily: "+a.AssignmentDate+" UTC, seed "+a.Seed))
	}
	if a.RetryOf != "" {
		lines = append(lines, paint(styles.muted, "New attempt after: "+a.RetryOf))
	}
	return strings.Join(lines, "\n")
}

func (m Model) settingsView() string {
	styles := m.styles()
	track := m.service.Config.Track
	if track == "" {
		track = "not chosen, so golf play uses vim"
	}
	return strings.Join([]string{paint(styles.title, "SETTINGS"), "", m.section("PREFERENCES"),
		paint(styles.text, "Track: "+track) + paint(styles.key, "   [t] Choose"),
		paint(styles.text, "Theme: "+m.service.Config.Theme) + paint(styles.key, "   [L] Cycle light / dark / plain"),
		paint(styles.muted, "The plain theme and NO_COLOR turn off all color."), "",
		m.section("CHECKER"), paint(styles.text, "You practice in your own editor and shell. Docker only prepares files and checks answers."),
		paint(styles.key, "[d] Check that Docker is ready"),
		paint(styles.muted, "If the checker image is missing, starting an exercise offers to build it."),
		paint(styles.muted, "Image: "+m.service.Config.Image), "", m.section("YOUR DATA"),
		paint(styles.text, "Everything stays on this machine. No account, no telemetry."),
		paint(styles.muted, "Folder: "+m.service.StateDir), paint(styles.muted, "Exports go in its exports folder.")}, "\n")
}

// enterAction names what Enter does for the open exercise's attempt.
func (m Model) enterAction() string {
	a := m.currentAttempt()
	switch {
	case a == nil:
		return "start"
	case a.Status == "solved":
		return "next"
	case a.Status == "abandoned":
		return "retry"
	}
	return "resume"
}

func (m Model) keyHelp() string {
	if !m.historyLoaded && !m.help {
		return "r retry history  ? help  q quit"
	}
	if m.busy {
		return "Working. Keys return when this finishes."
	}
	if m.confirm != "" {
		return "y confirm   n / Esc cancel"
	}
	if m.chooseTrack {
		return "j/k or arrows choose   Enter select   q quit"
	}
	if m.help {
		return "j/k or PgUp/PgDn scroll   ? / Esc close help"
	}
	if m.searching {
		return "Type to filter   Ctrl-U clear   Enter / Esc finish"
	}
	if (m.screen == practice || m.screen == progress) && (m.notice != "" || m.errorText != "") {
		return "j/k scroll message   Esc dismiss   Tab navigate   q quit"
	}
	if m.contentWidth() < 36 {
		return "Tab menu  ? help  q quit"
	}
	if m.contentWidth() < 72 {
		switch m.screen {
		case today:
			return "j/k move  Enter open  l library  ? help"
		case practice:
			return "j/k move  / find  t track  f state  1 Today"
		case progress:
			return "j/k move  Enter detail  ? help  q quit"
		case exercise:
			return "Enter " + m.enterAction() + "  c check  Esc back  ? help"
		case detail:
			return "j/k scroll  Esc back  ? help  q quit"
		default:
			return "t track  L theme  ? help  q quit"
		}
	}
	switch m.screen {
	case today:
		return "j/k move   Enter open   l Library   ? help   q quit"
	case practice:
		return "j/k move   / search   t track   f state   Enter open   1 Today   q quit"
	case progress:
		return "j/k move   Enter detail   e JSON   c CSV   Tab navigate   q quit"
	case exercise:
		if a := m.currentAttempt(); a != nil && (a.Status == "solved" || a.Status == "abandoned") {
			return "Enter " + m.enterAction() + "   r retry   p details   j/k scroll   Esc back   ? help"
		}
		return "Enter " + m.enterAction() + "   c check   h hint   v solution   j/k scroll   Esc back   ? help"
	case detail:
		return "j/k scroll   s share   Enter exercise   Esc back   ? help   q quit"
	default:
		return "t track   L theme   d doctor   j/k scroll   Tab navigate   q quit"
	}
}

const helpText = `KEYBOARD / EXERCISE
Enter: start or resume. After a pass, open the next exercise.
c: check your answer. h: next hint.
v: show the solution. Golf asks first and records it.
r: try again as a new attempt. n: next exercise after a pass.
x: record that you used outside help. This cannot be undone.
a: abandon this attempt. p: attempt details.

INSIDE AN EXERCISE
F12 opens a menu: c check, h hint, g full brief, v solution,
r last result, b show or hide the goal, q quit. Esc closes it.
In a shell: golf-edit opens the answer file, golf-check tests it,
golf-hint gives a hint, and golf-brief prints the brief.
In Neovim or vi: save with :w before you check.
After a passing check, Enter saves the result and finishes.
Every other key, including Ctrl-C, goes to your editor or shell.
Leaving the editor or shell also checks your work.

MOVING AROUND
Tab / Shift-Tab, or 1 to 4: switch between the four screens.
j/k or arrows: move or scroll. Page Up / Page Down: one page. Home: top.
Esc: go back, close a prompt, or clear a search.
q / Ctrl-C: quit. Unfinished work is kept.

TODAY
One exercise per track, kept until you finish it.
A finished one stays listed until midnight UTC.

LIBRARY
l opens it from anywhere. / searches; every word must match.
You can search by tool, concept, or track, and by difficulty:1,
solved, missed, or untried. Ctrl-U clears the search.
t changes the track filter. f cycles all, untried, unfinished, solved.

PROGRESS
Enter shows sessions, checks, and your best comparable time.
e exports all history as JSON, c as CSV.
s, in attempt details, gives text to share without spoilers.

SETTINGS
t changes your track. L changes the theme. d checks Docker.
Run golf help in a shell for commands you can use in scripts.`
