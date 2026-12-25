// Package tui implements the shell-native practice interface.
package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/stevencarpenter/driving-range/internal/app"
	"github.com/stevencarpenter/driving-range/internal/model"
	"github.com/stevencarpenter/driving-range/internal/pane"
)

type screen int

const (
	today screen = iota
	practice
	progress
	settings
	exercise
	detail
)

// Model keeps navigation separate from the persisted attempt lifecycle.
type Model struct {
	service          *app.Service
	spinner          spinner.Model
	lifecycle        *lifecycle
	screen           screen
	returnTo         screen
	detailFrom       screen
	width, height    int
	selected, offset int
	query            string
	filterTrack      string
	filterState      string
	todaySelected    int
	searching        bool
	chooseTrack      bool
	trackIndex       int
	help             bool
	confirm          string
	busy             bool
	historyLoaded    bool
	findSolution     bool
	status, notice   string
	errorText        string
	challenge        *model.Challenge
	assignment       *model.Assignment
	attemptID        string
	origin           string
	records          []model.Progress
	checks           []model.CheckEvent
	sessions         []model.Session
	best             *model.Progress
	now              func() time.Time
	// darkBackground drives the auto theme. Lip Gloss v2 has no renderer to
	// query, so the program reports it through tea.BackgroundColorMsg and
	// tests set it directly.
	darkBackground bool
	// workbench is non-nil while an exercise runs inside an embedded pane.
	workbench   *workbench
	pendingExit *exitedMsg
}

type loadedMsg struct {
	records []model.Progress
	err     error
}
type operationMsg struct {
	text, id  string
	err       error
	workbench *workbench
	finished  bool
	// outcome is set when the operation was a check.
	outcome string
	// revealed is set when the operation showed the solution.
	revealed bool
}

// setupMsg reports the runtime build started from the confirmation prompt.
type setupMsg struct{ err error }

type preparedMsg struct {
	play *app.Play
	id   string
	err  error
}

// paneTickMsg repaints the embedded pane on a fixed cadence, so a noisy child
// cannot saturate the event loop with one message per write.
type paneTickMsg struct{}

// paneTriggerMsg carries an action the exercise requested with golf-check or
// golf-hint, delivered from the emulator's handler goroutine.
type paneTriggerMsg struct {
	action    string
	workbench *workbench
}

type exitedMsg struct {
	play *app.Play
	err  error
}
type detailMsg struct {
	checks   []model.CheckEvent
	sessions []model.Session
	best     *model.Progress
	err      error
}

func New(s *app.Service) Model {
	m := Model{service: s, spinner: spinner.New(spinner.WithSpinner(spinner.MiniDot)), lifecycle: newLifecycle(), width: 80, height: 24, now: time.Now, darkBackground: true}
	for i, track := range s.Catalog.Tracks() {
		if track == s.Config.Track {
			m.selected, m.todaySelected = i, i
			break
		}
	}
	return m
}

// Start names the exercise golf play opens. The player reads it and presses
// Enter; an editor that covers the brief must never be the first thing shown.
type Start struct {
	Challenge  model.Challenge
	Assignment *model.Assignment
	// AttemptID resumes saved work. Empty means Enter creates an attempt.
	AttemptID string
	// Origin says why this exercise was chosen.
	Origin string
}

func Run(s *app.Service) error { return run(s, New(s)) }

// RunExercise opens the terminal UI on one exercise instead of Today.
func RunExercise(s *app.Service, start Start) error {
	records, err := s.Store.Progress()
	if err != nil {
		return err
	}
	m := New(s)
	m.open(start, records)
	return run(s, m)
}

func (m *Model) open(start Start, records []model.Progress) {
	m.records, m.historyLoaded = records, true
	m.openChallenge(start.Challenge, start.Assignment, today)
	m.attemptID, m.origin = start.AttemptID, start.Origin
}

func run(s *app.Service, m Model) (err error) {
	// The trigger shims only make sense when an emulator is listening.
	s.Runner.SetWorkbench(!s.Config.Classic)
	defer func() { err = errors.Join(err, m.lifecycle.shutdown()) }()
	p := tea.NewProgram(m)
	m.lifecycle.attach(p)
	// Bubble Tea handles SIGINT and SIGTERM. Closing the terminal window sends
	// SIGHUP, which would otherwise end golf before it stops a container.
	hangup, done := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(hangup, syscall.SIGHUP)
	defer func() { signal.Stop(hangup); close(done) }()
	go func() {
		select {
		case <-hangup:
			p.Quit()
		case <-done:
		}
	}()
	_, err = p.Run()
	return err
}

func (m Model) Init() tea.Cmd {
	// The auto theme needs the terminal background. v1 asked the Lip Gloss
	// renderer; v2 answers with a tea.BackgroundColorMsg.
	return tea.Batch(m.refresh(), tea.RequestBackgroundColor)
}

func (m Model) refresh() tea.Cmd {
	s := m.service
	return m.lifecycle.command(func() tea.Msg { records, err := s.Store.Progress(); return loadedMsg{records, err} })
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	updated := next.(Model)
	if !m.busy && updated.busy {
		cmd = tea.Batch(cmd, updated.spinner.Tick)
	}
	return updated, cmd
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = max(1, msg.Width), max(1, msg.Height)
		m.offset = 0
		if m.workbench != nil {
			m.workbench.syncPane(m.width, m.height)
		}
		return m, nil
	case tea.BackgroundColorMsg:
		m.darkBackground = msg.IsDark()
		return m, nil
	case paneTickMsg:
		if m.workbench == nil {
			return m, nil
		}
		m.workbench.syncPane(m.width, m.height)
		return m, paneTick()
	case paneTriggerMsg:
		if m.workbench == nil || msg.workbench != m.workbench {
			return m, nil
		}
		if msg.action != "check" && msg.action != "hint" {
			return m, nil
		}
		return m.workbenchAction(msg.action)
	case loadedMsg:
		if msg.err != nil {
			m.errorText = "Read history: " + msg.err.Error()
		} else {
			m.records = msg.records
			if !m.historyLoaded {
				m.errorText = ""
			}
			m.historyLoaded = true
			if m.findSolution {
				// The solution appears once the saved reveal is loaded.
				m.findSolution = false
				m.scrollToSolution()
			}
		}
		m.clampSelection()
		return m, nil
	case preparedMsg:
		if msg.id != "" {
			m.attemptID = msg.id
		}
		if errors.Is(msg.err, app.ErrRuntimeMissing) {
			m.busy = false
			m.status, m.notice = "", ""
			m.offset = 0
			m.confirm = "setup"
			return m, nil
		}
		if msg.err != nil {
			m.busy = false
			m.status = ""
			m.offset = 0
			m.notice = ""
			m.errorText = "Start exercise: " + msg.err.Error()
			if msg.id != "" {
				m.errorText += "\nYour attempt is retained."
			}
			return m, m.refresh()
		}
		play := msg.play
		classic := func() (tea.Model, tea.Cmd) {
			m.status = "Exercise running. Exit the child tool to return."
			return m, tea.ExecProcess(play.Command(), func(err error) tea.Msg { return exitedMsg{play, err} })
		}
		if !m.useWorkbench() {
			return classic()
		}
		life := m.lifecycle
		w := challengeWorkbench(*m.challenge)
		session, err := pane.Start(play.Command(), m.width, max(1, m.height-5), func(action string) { life.send(paneTriggerMsg{action: action, workbench: w}) })
		if err != nil {
			// No pseudo-terminal available. Say why, then fall back rather than
			// failing an attempt that is already prepared.
			m.notice = "Embedded pane unavailable (" + err.Error() + "). Using full-screen practice."
			return classic()
		}
		w.session = session
		m.workbench = w
		m.busy = false
		m.status = ""
		return m, tea.Batch(paneTick(), life.command(func() tea.Msg { return exitedMsg{play, session.Wait()} }))
	case exitedMsg:
		waiting := m.workbench != nil && m.busy
		if m.workbench != nil {
			if m.workbench.finishing {
				// Golf ended the child at the player's request, so its
				// hangup status is a normal exit rather than an interruption.
				msg.err = nil
				if msg.play != nil {
					msg.play.Session.Stopped()
				}
			}
			m.workbench.session.Close()
			m.workbench = nil
			m.confirm = ""
		}
		m.busy = true
		m.status = "Saving exercise session and checking result..."
		if waiting {
			// Finish only after the pending action has persisted its result.
			m.pendingExit = &msg
			return m, nil
		}
		s := m.service
		return m, m.lifecycle.command(func() tea.Msg {
			result, err := s.Finish(m.lifecycle.ctx, msg.play, msg.err)
			m.lifecycle.finished(err)
			return operationMsg{text: formatCheck(result), err: err, finished: true}
		})
	case setupMsg:
		m.busy = false
		m.status = ""
		if msg.err != nil {
			m.offset = 0
			m.errorText = "Build the checker runtime: " + msg.err.Error() + "\nRun golf setup in a shell to see the full output."
			return m, nil
		}
		return m.launch(false)
	case operationMsg:
		if msg.workbench != nil && msg.workbench != m.workbench {
			if m.pendingExit != nil {
				exit := *m.pendingExit
				m.pendingExit = nil
				return m.update(exit)
			}
			return m, nil
		}
		if msg.finished {
			m.lifecycle.acknowledge()
		}
		m.busy = false
		m.status = ""
		if msg.id != "" {
			m.attemptID = msg.id
		}
		if m.workbench != nil {
			// The workbench owns the screen, including its result panel.
			if msg.outcome != "" {
				m.workbench.checked(msg.outcome, msg.text, msg.err)
			} else {
				m.workbench.result(msg.text, msg.err)
			}
			return m, m.refresh()
		}
		if msg.err != nil {
			m.notice = ""
			m.offset = 0
			m.errorText = msg.err.Error()
		} else {
			m.errorText = ""
			m.notice = msg.text
			m.offset = 0
			m.findSolution = msg.revealed
		}
		return m, m.refresh()
	case detailMsg:
		m.busy = false
		m.status = ""
		m.checks, m.sessions, m.best = msg.checks, msg.sessions, msg.best
		if msg.err != nil {
			m.errorText = "Read attempt details: " + msg.err.Error()
		}
		return m, nil
	case spinner.TickMsg:
		if !m.busy {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case tea.KeyPressMsg:
		return m.key(msg)
	case tea.PasteMsg:
		if m.workbench != nil {
			if m.confirm == "" && !m.workbench.outputOpen && !m.workbench.palette && m.workbench.session != nil {
				m.workbench.session.Paste(msg.Content)
			}
		} else if m.searching && !m.busy && !m.help && m.confirm == "" && !m.chooseTrack {
			m.query += strings.ReplaceAll(uiText(msg.Content), "\n", " ")
			m.selected, m.offset = 0, 0
		}
		return m, nil
	}
	return m, nil
}

func (m Model) key(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := key.String()
	if m.confirm != "" && !m.busy {
		if k == "esc" || k == "n" {
			m.confirm = ""
			return m, nil
		}
		if k != "y" {
			return m, nil
		}
		action := m.confirm
		m.confirm = ""
		if action == "setup" {
			return m.buildRuntime()
		}
		return m.perform(action)
	}
	// While an exercise runs, the child owns every key except the one the
	// workbench intercepts and keys used to read its results.
	if m.workbench != nil {
		action := m.workbench.update(key)
		if action == "" {
			return m, nil
		}
		return m.workbenchAction(action)
	}
	if m.busy {
		return m, nil
	}
	if !m.historyLoaded && !m.help {
		switch k {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "r":
			m.errorText = ""
			return m, m.refresh()
		case "?":
		default:
			return m, nil
		}
	}
	if m.searching {
		switch k {
		case "enter", "esc":
			m.searching = false
		case "backspace", "ctrl+h":
			r := []rune(m.query)
			if len(r) > 0 {
				m.query = string(r[:len(r)-1])
			}
		case "ctrl+u":
			m.query = ""
		default:
			// v2 reports the printable text a key produced; it is empty
			// for keys that produce none.
			if key.Text != "" {
				m.query += key.Text
			}
		}
		m.selected, m.offset = 0, 0
		return m, nil
	}
	if m.help {
		switch k {
		case "?", "esc", "q":
			m.help = false
			m.offset = 0
		case "j", "down":
			m.scroll(1)
		case "k", "up":
			m.scroll(-1)
		case "pgdown", "ctrl+f":
			m.scroll(m.contentHeight())
		case "pgup", "ctrl+b":
			m.scroll(-m.contentHeight())
		case "home":
			m.offset = 0
		}
		return m, nil
	}
	if k == "?" {
		m.help = true
		m.offset = 0
		return m, nil
	}
	if m.chooseTrack {
		tracks := m.service.Catalog.Tracks()
		switch k {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "j", "down":
			m.trackIndex = min(len(tracks)-1, m.trackIndex+1)
		case "k", "up":
			m.trackIndex = max(0, m.trackIndex-1)
		case "esc":
			m.chooseTrack = false
		case "enter":
			if len(tracks) == 0 {
				return m, nil
			}
			config := m.service.Config
			config.Track = tracks[m.trackIndex]
			if err := m.service.SetConfig(config); err != nil {
				m.errorText = "Save track: " + err.Error()
				return m, nil
			}
			m.chooseTrack = false
			m.screen = today
			m.selected, m.todaySelected = m.trackIndex, m.trackIndex
			m.offset = 0
			cmd := m.doctor()
			return m, cmd
		}
		return m, nil
	}
	if k == "q" || k == "ctrl+c" {
		return m, tea.Quit
	}
	switch k {
	case "l":
		m.navigate(practice)
		return m, nil
	case "tab":
		m.navigate(screen((int(m.topLevel()) + 1) % 4))
		return m, nil
	case "shift+tab":
		m.navigate(screen((int(m.topLevel()) + 3) % 4))
		return m, nil
	case "1":
		m.navigate(today)
		return m, nil
	case "2":
		m.navigate(practice)
		return m, nil
	case "3":
		m.navigate(progress)
		return m, nil
	case "4":
		m.navigate(settings)
		return m, nil
	case "esc":
		if m.screen == detail {
			m.navigate(m.detailFrom)
		} else if m.screen == exercise {
			m.navigate(m.returnTo)
		} else {
			m.notice = ""
			m.errorText = ""
			m.query = ""
		}
		return m, nil
	case "pgdown", "ctrl+f":
		if m.listNavigating() {
			m.selected += m.contentHeight()
			m.clampSelection()
		} else {
			m.scroll(m.contentHeight())
		}
		return m, nil
	case "pgup", "ctrl+b":
		if m.listNavigating() {
			m.selected -= m.contentHeight()
			m.clampSelection()
		} else {
			m.scroll(-m.contentHeight())
		}
		return m, nil
	case "home":
		m.offset = 0
		m.selected = 0
		return m, nil
	case "j", "down", "k", "up":
		delta := 1
		if k == "k" || k == "up" {
			delta = -1
		}
		if m.listNavigating() {
			m.selected += delta
			m.clampSelection()
		} else {
			m.scroll(delta)
		}
		return m, nil
	}
	switch m.screen {
	case today:
		if k == "enter" || k == "s" {
			row := m.selectedDaily()
			if row.challenge != nil {
				m.openChallenge(*row.challenge, row.assignment, today)
				if row.attempt != nil {
					m.attemptID = row.attempt.Attempt.ID
				}
			}
		}
	case practice:
		if k == "t" {
			tracks := append([]string{""}, m.service.Catalog.Tracks()...)
			m.filterTrack = nextFilter(tracks, m.filterTrack)
			m.selected, m.offset = 0, 0
		}
		if k == "f" {
			m.filterState = nextFilter([]string{"", "untried", "active", "solved"}, m.filterState)
			m.selected, m.offset = 0, 0
		}
		if k == "/" {
			m.searching = true
		}
		if k == "enter" {
			items := m.filtered()
			if len(items) > 0 {
				m.openChallenge(items[m.selected], nil, practice)
			}
		}
	case progress:
		if k == "enter" && len(m.records) > 0 {
			m.screen = detail
			m.detailFrom = progress
			m.offset = 0
			m.attemptID = m.records[m.selected].Attempt.ID
			cmd := m.loadDetail(m.records[m.selected].Attempt)
			return m, cmd
		}
		if k == "e" {
			return m.perform("export-json")
		}
		if k == "c" {
			return m.perform("export-csv")
		}
	case settings:
		if k == "t" {
			m.selectTrack()
		}
		if k == "d" {
			cmd := m.doctor()
			return m, cmd
		}
		if k == "L" {
			config := m.service.Config
			switch config.Theme {
			case "light":
				config.Theme = "dark"
			case "dark":
				config.Theme = "plain"
			default:
				config.Theme = "light"
			}
			if err := m.service.SetConfig(config); err != nil {
				m.errorText = "Save theme: " + err.Error()
			} else {
				m.notice = "Theme saved: " + config.Theme
			}
		}
	case exercise:
		switch k {
		case "enter", "s":
			// Enter always takes the highlighted action for the attempt's state.
			if a := m.currentAttempt(); a != nil && a.Status == "solved" {
				return m.openNext(), nil
			} else if a != nil && a.Status == "abandoned" {
				return m.launch(true)
			}
			return m.launch(false)
		case "n":
			if a := m.currentAttempt(); a != nil && a.Status == "solved" {
				return m.openNext(), nil
			}
		case "c":
			return m.perform("check")
		case "h":
			return m.perform("hint")
		case "v":
			if a := m.currentAttempt(); a != nil && (a.Status == "solved" || a.SolutionRevealed) {
				m.notice, m.errorText = "", ""
				m.scrollToSolution()
				return m, nil
			}
			m.confirm = "reveal"
		case "r":
			return m.launch(true)
		case "a":
			if m.attemptID != "" {
				m.confirm = "abandon"
			}
		case "x":
			return m.perform("assistance")
		case "p":
			if a := m.currentAttempt(); a != nil {
				m.screen = detail
				m.detailFrom = exercise
				m.offset = 0
				cmd := m.loadDetail(*a)
				return m, cmd
			}
		}
	case detail:
		if k == "s" {
			return m.perform("share")
		}
		if k == "e" {
			return m.perform("export-json")
		}
		if k == "c" {
			return m.perform("export-csv")
		}
		if k == "enter" {
			if a := m.currentAttempt(); a != nil {
				if c, err := m.service.Catalog.Find(a.ExerciseID, a.Revision); err == nil {
					m.challenge = &c
					m.assignment = nil
					if a.AssignmentDate != "" {
						m.assignment = &model.Assignment{Date: a.AssignmentDate, Track: a.Track, ExerciseID: a.ExerciseID, Revision: a.Revision, Seed: a.Seed}
					}
					m.screen = exercise
					m.returnTo = progress
					m.offset = 0
					m.notice = ""
				} else {
					m.errorText = err.Error()
				}
			}
		}
	}
	return m, nil
}

func (m *Model) navigate(s screen) {
	if m.screen == today {
		m.todaySelected = m.selected
	}
	m.screen = s
	m.selected = 0
	if s == today {
		m.selected = m.todaySelected
	}
	m.clampSelection()
	m.offset = 0
	m.notice = ""
	m.errorText = ""
	m.confirm = ""
}

func (m *Model) selectTrack() {
	m.chooseTrack = true
	m.trackIndex = 0
	for i, track := range m.service.Catalog.Tracks() {
		if track == m.service.Config.Track {
			m.trackIndex = i
			break
		}
	}
}
func (m Model) topLevel() screen {
	if m.screen == detail {
		if m.detailFrom == exercise {
			return m.returnTo
		}
		return m.detailFrom
	}
	if m.screen == exercise {
		return m.returnTo
	}
	return m.screen
}

func (m *Model) openChallenge(c model.Challenge, a *model.Assignment, from screen) {
	if m.screen == today {
		m.todaySelected = m.selected
	}
	m.challenge = &c
	m.assignment = a
	m.screen = exercise
	m.returnTo = from
	m.offset = 0
	m.notice = ""
	m.errorText = ""
	m.attemptID, m.origin = "", ""
	for _, r := range m.records {
		if r.Attempt.ExerciseID == c.ID && r.Attempt.Revision == c.Revision && (a == nil && r.Attempt.AssignmentDate == "" || a != nil && r.Attempt.MatchesAssignment(*a)) {
			if m.attemptID == "" || a != nil && r.Attempt.Status == "solved" {
				m.attemptID = r.Attempt.ID
			}
			if a == nil || r.Attempt.Status == "solved" {
				break
			}
		}
	}
}

func (m Model) todayChallenge() (*model.Challenge, *model.Assignment) {
	row := m.selectedDaily()
	return row.challenge, row.assignment
}

func (m Model) currentAttempt() *model.Attempt {
	for _, r := range m.records {
		if r.Attempt.ID == m.attemptID {
			a := r.Attempt
			return &a
		}
	}
	return nil
}

// solved reports whether any saved attempt marks this challenge revision solved.
func (m Model) solved(c model.Challenge) bool {
	for _, r := range m.records {
		if r.Attempt.ExerciseID == c.ID && r.Attempt.Revision == c.Revision && r.Attempt.Status == "solved" {
			return true
		}
	}
	return false
}

// nextChallenge returns the next unsolved challenge in the current challenge's
// track, scanning catalog order after the current challenge and wrapping once.
func (m Model) nextChallenge() *model.Challenge {
	all := m.service.Catalog.Current()
	track, start := "", 0
	if m.challenge != nil {
		track = m.challenge.Track
		for i, c := range all {
			if c.ID == m.challenge.ID && c.Revision == m.challenge.Revision {
				start = i + 1
				break
			}
		}
	}
	for i := 0; i < len(all); i++ {
		c := all[(start+i)%len(all)]
		if c.Track != track || m.challenge != nil && c.ID == m.challenge.ID && c.Revision == m.challenge.Revision {
			continue
		}
		if !m.solved(c) {
			return &c
		}
	}
	return nil
}

func (m Model) filtered() []model.Challenge {
	var result []model.Challenge
	for _, c := range m.service.Catalog.Current() {
		if m.filterTrack != "" && c.Track != m.filterTrack {
			continue
		}
		status := "untried"
		if r := m.exerciseProgress(c); r != nil {
			status = r.Attempt.Status
			if r.LastCheckOutcome == "fail" && status != "solved" {
				status += " missed"
			}
		}
		if m.filterState == "untried" && status != "untried" || m.filterState == "solved" && status != "solved" || m.filterState == "active" && (status == "untried" || status == "solved") {
			continue
		}
		haystack := strings.ToLower(fmt.Sprintf("%s %s %s %s %s difficulty:%d %s", c.ID, c.Title, c.Track, strings.Join(c.Tools, " "), strings.Join(c.Concepts, " "), c.Difficulty, status))
		match := true
		for _, word := range strings.Fields(strings.ToLower(m.query)) {
			if !strings.Contains(haystack, word) {
				match = false
				break
			}
		}
		if match {
			result = append(result, c)
		}
	}
	return result
}

func (m *Model) clampSelection() {
	n := len(m.records)
	if m.screen == practice {
		n = len(m.filtered())
	} else if m.screen == today {
		n = len(m.service.Catalog.Tracks())
	}
	m.selected = max(0, min(m.selected, n-1))
}

func (m Model) listNavigating() bool {
	return m.historyLoaded && (m.screen == today || m.screen == practice || m.screen == progress) && m.notice == "" && m.errorText == ""
}

func (m Model) openNext() Model {
	if next := m.nextChallenge(); next != nil {
		m.openChallenge(*next, nil, m.returnTo)
	} else {
		m.notice = "Every exercise in this track is solved."
	}
	return m
}

// buildRuntime hands the terminal to golf setup, then starts the exercise that
// needed it. The build output matters when it fails, so it is not hidden.
func (m Model) buildRuntime() (tea.Model, tea.Cmd) {
	executable, err := os.Executable()
	if err != nil {
		m.errorText = "Locate golf: " + err.Error()
		return m, nil
	}
	m.busy = true
	m.status = "Building the checker runtime..."
	cmd := exec.CommandContext(m.lifecycle.ctx, executable, "--state-dir", m.service.StateDir, "setup")
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg { return setupMsg{err} })
}

func (m Model) launch(retry bool) (tea.Model, tea.Cmd) {
	if m.challenge == nil {
		return m, nil
	}
	a := m.currentAttempt()
	if !retry && a != nil && (a.Status == "solved" || a.Status == "abandoned") {
		m.notice = "This attempt is complete. Press r for a new attempt; the recorded result is preserved."
		return m, nil
	}
	m.busy = true
	m.errorText, m.origin = "", ""
	m.status = "Preparing isolated workspace..."
	s, id, c, assignment := m.service, m.attemptID, *m.challenge, m.assignment
	return m, m.lifecycle.command(func() tea.Msg {
		if id == "" || retry {
			retryOf := ""
			if retry {
				retryOf = id
			}
			a, err := s.NewAttempt(m.lifecycle.ctx, c.ID, assignment, retryOf)
			if err != nil {
				return preparedMsg{err: err}
			}
			id = a.ID
		}
		play, err := s.Prepare(m.lifecycle.ctx, id)
		if play != nil {
			m.lifecycle.prepared(func() error { _, err := s.Finish(m.lifecycle.ctx, play, context.Canceled); return err })
		}
		return preparedMsg{play: play, id: id, err: err}
	})
}

func (m Model) perform(action string) (tea.Model, tea.Cmd) {
	if m.busy {
		return m, nil
	}
	s, id := m.service, m.attemptID
	w := m.workbench
	if action == "check" || action == "abandon" {
		if id == "" {
			m.notice = "Start the exercise before checking or abandoning it."
			return m, nil
		}
	}
	if action == "share" && id == "" {
		return m, nil
	}
	var challengeID string
	if m.challenge != nil {
		challengeID = m.challenge.ID
	}
	assignment := m.assignment
	assisted := false
	if a := m.currentAttempt(); a != nil {
		assisted = a.ExternalAssistance
	}
	if action == "assistance" && assisted {
		m.notice = "Outside help is already recorded for this attempt."
		m.errorText = ""
		m.offset = 0
		return m, nil
	}
	m.busy = true
	m.status = "Saving..."
	m.errorText = ""
	return m, m.lifecycle.command(func() tea.Msg {
		var err error
		var text, outcome string
		if (action == "hint" || action == "reveal" || action == "assistance") && id == "" {
			a, e := s.NewAttempt(m.lifecycle.ctx, challengeID, assignment, "")
			if e != nil {
				return operationMsg{err: e}
			}
			id = a.ID
		}
		switch action {
		case "check":
			var result model.CheckResult
			result, err = s.Check(m.lifecycle.ctx, id)
			text = formatCheck(result)
		case "checknow":
			var result model.CheckResult
			result, err = s.CheckNow(m.lifecycle.ctx, id)
			text = formatCheck(result)
			outcome = "error"
			if err == nil {
				outcome = result.Outcome
			}
		case "hint":
			text, err = s.Hint(id)
		case "reveal":
			text, err = s.Reveal(id)
			if w == nil {
				// The exercise screen shows the solution itself.
				text = ""
			}
		case "abandon":
			err = s.Abandon(id)
			text = "Attempt abandoned. It stays in your history."
		case "assistance":
			err = s.SetExternalAssistance(id, true)
			text = "Recorded that you used outside help on this attempt."
		case "share":
			text, err = s.Share(id)
		case "export-json", "export-csv":
			format := strings.TrimPrefix(action, "export-")
			path := filepath.Join(s.StateDir, "exports", "progress-"+time.Now().UTC().Format("20060102T150405.000000000")+"."+format)
			err = os.MkdirAll(filepath.Dir(path), 0700)
			if err == nil {
				err = s.Export(format, path)
			}
			text = "Export saved: " + path
		}
		if err != nil {
			err = fmt.Errorf("%s: %w. Result was not confirmed saved; retry after resolving this error", action, err)
		}
		return operationMsg{text: text, id: id, err: err, workbench: w, outcome: outcome, revealed: action == "reveal"}
	})
}

func (m *Model) doctor() tea.Cmd {
	m.busy = true
	m.status = "Checking Docker access and the cached runtime image..."
	s := m.service
	return m.lifecycle.command(func() tea.Msg {
		report, err := s.Doctor(m.lifecycle.ctx)
		text := report.Message
		if report.Available {
			text = "Docker daemon reachable. Runtime image present.\nImage: " + report.ImageID
		} else {
			text = "Docker check failed. " + text
		}
		return operationMsg{text: text, err: err}
	})
}

func (m *Model) loadDetail(a model.Attempt) tea.Cmd {
	m.busy = true
	m.status = "Reading saved result..."
	m.checks = nil
	m.sessions = nil
	m.best = nil
	s := m.service
	return m.lifecycle.command(func() tea.Msg {
		checks, err := s.Store.Checks(a.ID)
		if err != nil {
			return detailMsg{err: err}
		}
		sessions, err := s.Store.Sessions(a.ID)
		if err != nil {
			return detailMsg{err: err}
		}
		best, err := s.Store.Best(a)
		return detailMsg{checks: checks, sessions: sessions, best: best, err: err}
	})
}

func formatCheck(r model.CheckResult) string {
	return strings.Join(append([]string{strings.ToUpper(r.Outcome) + ": " + r.Summary}, r.Details...), "\n\n")
}

// clean prevents challenge text or validator output from controlling the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

func (m Model) contentHeight() int {
	if m.framed() {
		return max(1, m.height-8)
	}
	return max(1, m.height-6)
}

func duration(p model.Progress) string {
	if p.UnknownDuration {
		return "unknown"
	}
	return (time.Duration(p.DurationMS) * time.Millisecond).Round(time.Second).String()
}
