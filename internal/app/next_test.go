package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stevencarpenter/driving-range/internal/model"
)

func TestUnfinishedPrefersTheLastPracticedAttempt(t *testing.T) {
	s, err := Open(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if a, err := s.Unfinished(""); err != nil || a != nil {
		t.Fatalf("empty history: %+v %v", a, err)
	}
	add := func(id, exercise string, created time.Time) {
		t.Helper()
		c, err := s.Catalog.Find(exercise, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Store.CreateAttempt(model.Attempt{ID: id, ExerciseID: c.ID, Revision: c.Revision, Track: c.Track, Profile: c.Profile, ValidatorVersion: c.Validator.Version, Status: "active", CreatedAt: created}); err != nil {
			t.Fatal(err)
		}
	}
	day := time.Now().UTC().Add(-48 * time.Hour)
	add("older", "vim.change-value", day)
	add("newer", "python.json-lines", day.Add(time.Hour))
	if a, err := s.Unfinished(""); err != nil || a.ID != "newer" {
		t.Fatalf("never practiced: %+v %v", a, err)
	}
	session, err := s.Store.StartSession("older")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Store.EndSession(session, model.SessionResult{DurationKnown: true}); err != nil {
		t.Fatal(err)
	}
	if a, err := s.Unfinished(""); err != nil || a.ID != "older" {
		t.Fatalf("last practiced: %+v %v", a, err)
	}
	if a, err := s.Unfinished("python"); err != nil || a.ID != "newer" {
		t.Fatalf("track filter: %+v %v", a, err)
	}
	before, err := s.NextExercise("vim")
	if err != nil || before == nil {
		t.Fatal(before, err)
	}
	if err = s.Store.RecordCheck("older", model.CheckResult{Outcome: "pass"}); err != nil {
		t.Fatal(err)
	}
	if a, err := s.Unfinished("vim"); err != nil || a != nil {
		t.Fatalf("solved attempt is unfinished: %+v %v", a, err)
	}
	if next, err := s.NextExercise("vim"); err != nil || next == nil || next.ID == "vim.change-value" {
		t.Fatalf("solved exercise offered again: %+v %v", next, err)
	}
}

// Images built before the vi track have no BusyBox vi. Only that track needs a
// rebuild; every other exercise keeps working with the image a player has.
func TestOnlyViExercisesNeedARebuiltImage(t *testing.T) {
	s, err := Open(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	bin := t.TempDir()
	image := filepath.Join(bin, "config")
	script := "#!/bin/sh\n[ \"$1\" = image ] || exit 0\nread -r config < \"$GOLF_FAKE_IMAGE\"\nprintf 'sha256:abc %s\\n' \"$config\"\n"
	if err = os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("GOLF_FAKE_IMAGE", image)
	if err = os.WriteFile(image, []byte("{\"User\":\"1000:1000\"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.NewAttempt(t.Context(), "vi.change-word", nil, ""); !errors.Is(err, ErrRuntimeMissing) {
		t.Fatalf("outdated image: %v", err)
	}
	if a, err := s.NewAttempt(t.Context(), "vim.change-value", nil, ""); err != nil || a.EnvironmentID != "sha256:abc" {
		t.Fatalf("other tracks: %v %+v", err, a)
	}
	if err = os.WriteFile(image, []byte("{\"Labels\":{\"io.driving-range.vi\":\"busybox\"}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.NewAttempt(t.Context(), "vi.change-word", nil, ""); err != nil {
		t.Fatalf("current image: %v", err)
	}
}
