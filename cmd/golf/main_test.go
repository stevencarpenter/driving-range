package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stevencarpenter/driving-range/internal/app"
	"github.com/stevencarpenter/driving-range/internal/model"
)

func TestPlainCatalogCommands(t *testing.T) {
	t.Setenv("GOLF_STATE_DIR", t.TempDir())
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--plain"}, "Driving Range"},
		{[]string{"list", "vim"}, "vim"},
		{[]string{"today", "vim", "2026-09-14"}, "Daily 2026-09-14 UTC"},
		{[]string{"today", "vim", "2030-01-01"}, "No published daily"},
		{[]string{"audit"}, "Catalog metadata valid"},
	} {
		t.Run(strings.Join(tc.args, "_"), func(t *testing.T) {
			var out bytes.Buffer
			if err := run(tc.args, &out); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Fatalf("want %q in %q", tc.want, out.String())
			}
		})
	}
}

func TestConfigurationCommandsDoNotOpenHistory(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"config", "track", "shell"}, {"config"}, {"today"}, {"history"}} {
		var out bytes.Buffer
		if err := run(append([]string{"--state-dir", dir}, args...), &out); err != nil {
			t.Fatal(args, err)
		}
		if args[0] == "today" && !strings.Contains(out.String(), "shell") {
			t.Fatal("today ignored saved track", out.String())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "driving-range.db")); !os.IsNotExist(err) {
		t.Fatal("configuration/read-only command created history", err)
	}
	var out bytes.Buffer
	if err := run([]string{"--state-dir", dir, "not-a-command"}, &out); err == nil {
		t.Fatal("unknown command accepted")
	}
}

func TestDailyNeverResumesPracticeOrAnotherRevision(t *testing.T) {
	daily := model.Assignment{Date: "2026-09-14", Track: "search", ExerciseID: "search.error-records", Revision: 1, Seed: "fixed"}
	attempt := model.Attempt{ExerciseID: daily.ExerciseID, Track: daily.Track, Revision: daily.Revision, Profile: "standard", Seed: "default"}
	if attempt.MatchesAssignment(daily) {
		t.Fatal("practice resumed as a daily")
	}
	attempt.AssignmentDate = daily.Date
	attempt.Seed = daily.Seed
	if !attempt.MatchesAssignment(daily) {
		t.Fatal("same frozen assignment not resumed")
	}
	attempt.Revision++
	if attempt.MatchesAssignment(daily) {
		t.Fatal("different revision resumed")
	}
}

func TestDailyResumesOlderMatchingAttempt(t *testing.T) {
	daily := model.Assignment{Date: "2026-09-14", Track: "search", ExerciseID: "search.error-records", Revision: 1, Seed: "fixed"}
	a := model.Attempt{ID: "daily", ExerciseID: daily.ExerciseID, AssignmentDate: daily.Date, Track: daily.Track, Revision: daily.Revision, Seed: daily.Seed, Profile: "standard", CreatedAt: time.Now()}
	practice := a
	practice.ID, practice.AssignmentDate = "practice", ""
	practice.CreatedAt = a.CreatedAt.Add(time.Minute)
	if got := latestAssignment([]model.Attempt{practice, a}, daily); got.ID != a.ID {
		t.Fatalf("newer practice hides daily: %+v", got)
	}
}

func TestPlainOutputSanitizesTerminalControls(t *testing.T) {
	got := safe("hello\x1b]52;c;secret\a\rworld\n\tend\u009b31m")
	if strings.ContainsAny(got, "\x1b\a\r\u009b") {
		t.Fatal("terminal controls survived")
	}
	if !strings.Contains(got, "\n\t") {
		t.Fatal("readable whitespace removed")
	}
}

func TestCommandsDefaultToTheLatestUnfinishedAttempt(t *testing.T) {
	dir := t.TempDir()
	s, err := app.Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := nextUp(s, ""); err != nil || !strings.HasPrefix(id, "vim.") {
		t.Fatalf("first exercise: %q %v", id, err)
	}
	if id, err := nextUp(s, "awk"); err != nil || !strings.HasPrefix(id, "awk.") {
		t.Fatalf("first awk exercise: %q %v", id, err)
	}
	c, err := s.Catalog.Find("python.json-lines", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Store.CreateAttempt(model.Attempt{ID: "mine", ExerciseID: c.ID, Revision: c.Revision, Track: c.Track, Profile: c.Profile, ValidatorVersion: c.Validator.Version, Status: "active", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if id, err := nextUp(s, ""); err != nil || id != "mine" {
		t.Fatalf("unfinished work is not resumed: %q %v", id, err)
	}
	if id, err := nextUp(s, "awk"); err != nil || !strings.HasPrefix(id, "awk.") {
		t.Fatalf("another track was resumed: %q %v", id, err)
	}
	// Choosing reports why and creates nothing; Enter in the terminal UI does.
	start, err := chooseExercise(context.Background(), s, "", false)
	if err != nil || start.AttemptID != "mine" || start.Challenge.ID != c.ID || !strings.Contains(start.Origin, "unfinished") {
		t.Fatalf("resume: %+v %v", start, err)
	}
	start, err = chooseExercise(context.Background(), s, "awk", false)
	if err != nil || start.AttemptID != "" || start.Challenge.Track != "awk" || !strings.Contains(start.Origin, "next unsolved") {
		t.Fatalf("next in track: %+v %v", start, err)
	}
	if _, err = chooseExercise(context.Background(), s, "no.such-exercise", false); err == nil {
		t.Fatal("accepted an unknown exercise")
	}
	if attempts, err := s.Store.Attempts(); err != nil || len(attempts) != 1 {
		t.Fatalf("choosing an exercise created attempts: %d %v", len(attempts), err)
	}
	var out bytes.Buffer
	if id, err := currentAttempt(s, &out, nil, "usage"); err != nil || id != "mine" || !strings.Contains(out.String(), "python.json-lines") {
		t.Fatalf("default attempt: %q %q %v", id, out.String(), err)
	}
	if id, err := currentAttempt(s, &out, []string{"other"}, "usage"); err != nil || id != "other" {
		t.Fatalf("explicit attempt: %q %v", id, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	// Destructive commands never guess their target.
	for _, args := range [][]string{{"abandon", "--yes"}, {"forget", "--yes"}, {"reveal"}} {
		if err := run(append([]string{"--state-dir", dir}, args...), &out); err == nil {
			t.Fatalf("%v accepted without a target or confirmation", args)
		}
	}
}
