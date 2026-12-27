package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/stevencarpenter/driving-range/internal/catalog"
	"github.com/stevencarpenter/driving-range/internal/model"
	"github.com/stevencarpenter/driving-range/internal/runner"
)

// auditWorkers is how many containers share the audits.
const auditWorkers = 8

type auditResult struct {
	check model.CheckResult
	err   error
}

// auditSolutions audits several exercises at once and reports them in catalog order.
func auditSolutions(out io.Writer, r *runner.Runner, cat *catalog.Catalog, track string) (err error) {
	var challenges []model.Challenge
	for _, ch := range cat.All() {
		if track == "" || ch.Track == track {
			challenges = append(challenges, ch)
		}
	}
	if len(challenges) == 0 {
		return errors.New("no exercises match this track")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	batch, err := r.NewBatch(ctx, min(auditWorkers, len(challenges)))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, batch.Close()) }()

	results := make([]chan auditResult, len(challenges))
	for i, ch := range challenges {
		results[i] = make(chan auditResult, 1)
		// The batch bounds how many of these run at once.
		go func() {
			check, err := batch.Audit(ctx, ch)
			results[i] <- auditResult{check, err}
		}()
	}
	failures := 0
	for i, ch := range challenges {
		result := <-results[i]
		fmt.Fprintf(out, "%s %s revision %d: %s\n", safe(result.check.Outcome), ch.ID, ch.Revision, safe(result.check.Summary))
		if result.err != nil {
			fmt.Fprintln(out, safe(result.err.Error()))
		}
		if result.err != nil || result.check.Outcome != "pass" {
			failures++
			for _, detail := range result.check.Details {
				fmt.Fprintln(out, safe(detail))
			}
		}
	}
	if failures > 0 {
		return fmt.Errorf("%d of %d reference checks failed", failures, len(challenges))
	}
	fmt.Fprintf(out, "All %d reference solutions passed.\n", len(challenges))
	return nil
}
