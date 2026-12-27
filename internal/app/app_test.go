package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stevencarpenter/driving-range/internal/model"
)

func TestSettingsAndReadOnlyHistorySurviveRestart(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.Config
	cfg.Track = "vim"
	cfg.Theme = "plain"
	if err = s.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	ch, err := s.Catalog.Find("vim.change-value", 0)
	if err != nil {
		t.Fatal(err)
	}
	a := model.Attempt{ID: "test-local", ExerciseID: ch.ID, Revision: ch.Revision, Track: ch.Track, Profile: ch.Profile, ValidatorVersion: ch.Validator.Version, EnvironmentID: "test-image", Seed: "default", Workspace: "golf-test-local", Status: "active", CreatedAt: time.Now().UTC()}
	if err = s.Store.CreateAttempt(a); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Hint(a.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.SetExternalAssistance(a.ID, true); err != nil {
		t.Fatal(err)
	}
	if err = s.Store.RecordCheck(a.ID, model.CheckResult{Outcome: "pass", Summary: "correct"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Hint(a.ID); err == nil {
		t.Fatal("mutated a finished attempt")
	}
	revealed, err := s.Reveal(a.ID)
	if err != nil {
		t.Fatal("reviewing solved explanation failed", err)
	}
	for _, way := range ch.Ways() {
		if !strings.Contains(revealed, way.Heading+"\n\n"+way.Answer+"\n\n"+way.Why) {
			t.Fatalf("answer is not followed by its reason:\n%s", revealed)
		}
	}
	old := filepath.Join(dir, "keep.txt")
	if err = os.WriteFile(old, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.Export("json", old); err == nil {
		t.Fatal("export overwrote existing file")
	}
	content, _ := os.ReadFile(old)
	if string(content) != "keep" {
		t.Fatal("existing export target changed")
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Config.Track != "vim" || s.Config.Theme != "plain" {
		t.Fatal("settings lost")
	}
	saved, err := s.Store.Attempt(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status != "solved" || saved.HintLevel != 1 || !saved.ExternalAssistance || saved.SolutionRevealed {
		t.Fatalf("wrong durable assistance/result: %+v", saved)
	}
	target := filepath.Join(dir, "results.json")
	if err = s.Export("json", target); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(target)
	var exported model.Export
	if err = json.Unmarshal(data, &exported); err != nil {
		t.Fatal(err)
	}
	if len(exported.Attempts) != 1 || len(exported.Checks) != 1 {
		t.Fatal("history omitted")
	}
	share, err := s.Share(a.ID)
	if err != nil || !strings.Contains(share, "assisted") {
		t.Fatal(share, err)
	}
}

func TestDockerAttemptLifecycle(t *testing.T) {
	t.Parallel()
	if os.Getenv("GOLF_INTEGRATION") != "1" {
		t.Skip("set GOLF_INTEGRATION=1 for real isolated execution")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, err := Open(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := s.NewAttempt(ctx, "search.error-records", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Runner.Cleanup(context.Background(), a)
	ch, _ := s.Catalog.Find(a.ExerciseID, a.Revision)
	sessionID, err := s.Store.StartSession(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Runner.Execute(ctx, ch, a, ":\n")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Store.EndSession(sessionID, res); err != nil {
		t.Fatal(err)
	}
	failed, err := s.Check(ctx, a.ID)
	if err != nil || failed.Outcome != "fail" {
		t.Fatalf("unchanged submission: %+v %v", failed, err)
	}
	sessionID, err = s.Store.StartSession(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	res, err = s.Runner.Execute(ctx, ch, a, ch.ReferenceSolution)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Store.EndSession(sessionID, res); err != nil {
		t.Fatal(err)
	}
	passed, err := s.Check(ctx, a.ID)
	if err != nil || passed.Outcome != "pass" {
		t.Fatalf("reference: %+v %v", passed, err)
	}
	sessions, _ := s.Store.Sessions(a.ID)
	checks, _ := s.Store.Checks(a.ID)
	if len(sessions) != 2 || len(checks) != 2 {
		t.Fatal("resume lost prior records")
	}
	retry, err := s.NewAttempt(ctx, ch.ID, nil, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Runner.Cleanup(context.Background(), retry)
	if retry.ID == a.ID || retry.Workspace == a.Workspace || retry.RetryOf != a.ID {
		t.Fatal("retry reused attempt state")
	}
	old, _ := s.Store.Attempt(a.ID)
	if old.Status != "solved" {
		t.Fatal("retry altered solved record")
	}
	play, err := s.Prepare(ctx, retry.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Finish(ctx, play, context.Canceled)
	if err != nil {
		t.Fatal(err)
	}
	interrupted, _ := s.Store.Attempt(retry.ID)
	events, _ := s.Store.Checks(retry.ID)
	if interrupted.Status != "interrupted" || len(events) != 0 {
		t.Fatalf("interruption fabricated a validation result: %+v %d", interrupted, len(events))
	}
}

func TestDockerPrepareRecoversBeforeFirstSessionWithoutErasingResume(t *testing.T) {
	t.Parallel()
	if os.Getenv("GOLF_INTEGRATION") != "1" {
		t.Skip("set GOLF_INTEGRATION=1 for real isolated execution")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dir := t.TempDir()
	s, err := Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	a, err := s.NewAttempt(ctx, "vim.change-value", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Runner.Cleanup(context.Background(), a)
	ch, err := s.Catalog.Find(a.ExerciseID, a.Revision)
	if err != nil {
		t.Fatal(err)
	}
	// Reproduce an interrupted population before app.Prepare commits StartSession.
	partial := ch
	partial.Fixtures = append([]model.Fixture(nil), ch.Fixtures...)
	partial.Fixtures[0].Files = map[string]string{ch.Entrypoint: "truncated", "preparation-only": "incomplete"}
	prepared, err := s.Runner.Prepare(ctx, partial, a)
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Finish(context.Canceled)
	sessions, err := s.Store.Sessions(a.ID)
	if err != nil || len(sessions) != 0 {
		t.Fatalf("preparation already recorded play: %+v %v", sessions, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	play, err := s.Prepare(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer play.Session.Finish(context.Canceled)
	workspace := play.Command().Dir
	for name, want := range ch.Fixtures[0].Files {
		got, err := os.ReadFile(filepath.Join(workspace, name))
		if err != nil || string(got) != want {
			t.Fatalf("first-session recovery retained partial fixture %s: got %q want %q: %v", name, got, want, err)
		}
	}
	if _, err = os.Stat(filepath.Join(workspace, "preparation-only")); !os.IsNotExist(err) {
		t.Fatal("partial preparation survived", err)
	}
	if err = os.WriteFile(filepath.Join(workspace, ch.Entrypoint), []byte("player edit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(workspace, "player-note"), []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Finish(ctx, play, context.Canceled); err != nil {
		t.Fatal(err)
	}
	play, err = s.Prepare(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer play.Session.Finish(context.Canceled)
	workspace = play.Command().Dir
	if got, err := os.ReadFile(filepath.Join(workspace, ch.Entrypoint)); err != nil || string(got) != "player edit\n" {
		t.Fatalf("resume erased player edit: %q: %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(workspace, "player-note")); err != nil || string(got) != "saved" {
		t.Fatalf("resume erased player file: %q: %v", got, err)
	}
	if _, err = s.Finish(ctx, play, context.Canceled); err != nil {
		t.Fatal(err)
	}
	sessions, err = s.Store.Sessions(a.ID)
	if err != nil || len(sessions) != 2 {
		t.Fatalf("expected exactly two played sessions: %+v %v", sessions, err)
	}
	checks, err := s.Store.Checks(a.ID)
	if err != nil || len(checks) != 0 {
		t.Fatalf("preparation/recovery fabricated checks: %+v %v", checks, err)
	}
}

func TestDockerRetryKeepsOriginalAssignmentAndEnvironment(t *testing.T) {
	t.Parallel()
	if os.Getenv("GOLF_INTEGRATION") != "1" {
		t.Skip("set GOLF_INTEGRATION=1 for real isolated execution")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, err := Open(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ch, err := s.Catalog.Find("vim.change-value", 0)
	if err != nil {
		t.Fatal(err)
	}
	assignment := model.Assignment{Date: "2026-09-14", Track: ch.Track, ExerciseID: ch.ID, Revision: ch.Revision, Seed: "original-fixture"}
	a, err := s.NewAttempt(ctx, ch.ID, &assignment, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Abandon(a.ID); err != nil {
		t.Fatal(err)
	}
	before, err := s.Store.Attempt(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	newer := ch
	newer.Revision++
	newer.Validator.Version = "new-validator-version"
	s.Catalog.Challenges = append(s.Catalog.Challenges, newer)
	latest, err := s.Catalog.Find(ch.ID, 0)
	if err != nil || latest.Revision != newer.Revision {
		t.Fatalf("new revision was not installed: %+v %v", latest, err)
	}
	cfg := s.Config
	cfg.Image = "driving-range-missing-retry:" + a.ID
	if err = s.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	changedAssignment := assignment
	changedAssignment.Date = "2026-09-15"
	changedAssignment.Seed = "new-fixture"
	changedAssignment.Revision = newer.Revision
	retry, err := s.NewAttempt(ctx, ch.ID, &changedAssignment, a.ID)
	if err != nil {
		t.Fatalf("retry used changed runtime configuration: %v", err)
	}
	if retry.ID == a.ID || retry.Workspace == a.Workspace || retry.RetryOf != a.ID || retry.Status != "active" || retry.Revision != a.Revision || retry.EnvironmentID != a.EnvironmentID || retry.AssignmentDate != a.AssignmentDate || retry.Seed != a.Seed || retry.Profile != a.Profile || retry.ValidatorVersion != a.ValidatorVersion {
		t.Fatalf("retry changed frozen identity: previous=%+v retry=%+v", a, retry)
	}
	resolved, err := s.resolveAttempt(retry)
	if err != nil || resolved.Revision != ch.Revision {
		t.Fatalf("retry resolves to new revision: %+v %v", resolved, err)
	}
	after, err := s.Store.Attempt(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("retry rewrote original result: before=%+v after=%+v", before, after)
	}
}
