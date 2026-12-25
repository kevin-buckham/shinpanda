// Package startupcheck rehearses a scoring session in temporary local storage.
package startupcheck

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/storagecheck"
	"github.com/kevin-buckham/shinpanda/internal/store"
	shsync "github.com/kevin-buckham/shinpanda/internal/sync"
)

// Report contains the hardware readings and the outcome of the scoring rehearsal.
type Report struct {
	storagecheck.Report
	// ScoreWrites measures a live point followed by a correction from paper.
	ScoreWrites  []time.Duration
	Reopened     bool
	PackVerified bool
	LANIPs       []string
}

// Check runs the rehearsal in a temporary subdirectory of the tournament data folder.
func Check(dir string) Report {
	return check(dir, time.Now().Add(2*time.Second))
}

func check(dir string, deadline time.Time) (r Report) {
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	// Include verification, close and cleanup in the operator's elapsed budget.
	defer func() {
		if !time.Now().Before(deadline) {
			r.Warnings = append(r.Warnings, "The startup check took longer than two seconds. Try a practice score before the session.")
		}
	}()
	if err := os.MkdirAll(dir, 0700); err != nil {
		r.Warnings = append(r.Warnings, "Could not open the data folder. Choose a folder where you can save files.")
		return
	}
	scratch, err := os.MkdirTemp(dir, ".shinpanda-practice-*")
	if err != nil {
		r.Warnings = append(r.Warnings, "Could not create a practice file in the data folder. Check its free space and write permissions.")
		return
	}
	defer func() {
		if err := os.RemoveAll(scratch); err != nil {
			r.Warnings = append(r.Warnings, "Could not remove the temporary practice folder.")
		}
	}()
	if ctx.Err() == nil {
		r.Report = storagecheck.Check(ctx, scratch)
		r.LANIPs = shsync.LocalLANIPs()
	}
	path := filepath.Join(scratch, "practice.db")
	err = ctx.Err()
	if err == nil {
		err = r.record(ctx, path)
	}
	if err == nil {
		err = verify(ctx, path)
	}
	switch {
	case err != nil && !errors.Is(err, context.DeadlineExceeded):
		r.Warnings = append(r.Warnings, "Could not save and reopen a practice score. Check the data folder and try a practice session.")
	case err == nil:
		r.Reopened = true
	}
	for _, d := range r.ScoreWrites {
		if d >= 250*time.Millisecond {
			r.Warnings = append(r.Warnings, "A practice score took a quarter of a second or longer to save. Allow extra time when recording scores.")
			break
		}
	}
	return
}

const (
	tournament core.EntityID = "00000000-0000-4000-8000-000000000001"
	court      core.EntityID = "00000000-0000-4000-8000-000000000002"
	division   core.EntityID = "00000000-0000-4000-8000-000000000003"
	stage      core.EntityID = "00000000-0000-4000-8000-000000000004"
	red        core.EntityID = "00000000-0000-4000-8000-000000000005"
	white      core.EntityID = "00000000-0000-4000-8000-000000000006"
	bout       core.EntityID = "00000000-0000-4000-8000-000000000007"
	desk       core.DeviceID = "practice"
)

func (r *Report) record(ctx context.Context, path string) (err error) {
	db, err := store.Open(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if err := ctx.Err(); err != nil {
		return err
	}
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	if err := db.Bootstrap(desk, pub); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := db.ActivateWriter(desk, pub); err != nil {
		return err
	}
	write := func(ticket string, draft store.EventDraft) (core.Event, error) {
		if err := ctx.Err(); err != nil {
			return core.Event{}, err
		}
		draft.Operator = "PR"
		return db.Write(desk, key, ticket, draft, time.Now().UnixMilli())
	}
	setup := []store.EventDraft{
		{Type: core.TournamentCreated, Payload: core.Tournament{ID: tournament, Name: "Practice"}},
		{Type: core.CourtDefined, Payload: core.Court{ID: court, Name: "Practice court", DeviceID: desk}},
		{Type: core.CompetitorRegistered, Payload: core.Competitor{ID: red, Name: core.Name{Full: "Practice Red", Nafuda: "Red"}}},
		{Type: core.CompetitorRegistered, Payload: core.Competitor{ID: white, Name: core.Name{Full: "Practice White", Nafuda: "White"}}},
		{Type: core.DivisionDefined, Payload: core.Division{ID: division, Name: "Open", CourtID: court}},
		{Type: core.StageDefined, Payload: core.Stage{ID: stage, Name: "Practice", Kind: core.FreeMatches, DivisionID: division}},
		{Type: core.MatchDefined, Payload: core.MatchDefinition{ID: bout, StageID: stage, RedID: red, WhiteID: white, Round: 1}},
	}
	for i, draft := range setup {
		if _, err := write(fmt.Sprintf("setup-%d", i), draft); err != nil {
			return err
		}
	}
	start := time.Now()
	point, err := write("point", store.EventDraft{Type: core.PointAwarded, Payload: core.ScoreAction{MatchID: bout, CompetitorID: red, Target: "men"}})
	if err != nil {
		return err
	}
	r.ScoreWrites = append(r.ScoreWrites, time.Since(start))
	outcome := core.ResultPayload{MatchID: bout, Outcome: core.RecordedOutcome{Kind: core.OutcomePoints}}
	result, err := write("finish", store.EventDraft{Type: core.MatchEnded, Payload: outcome})
	if err != nil {
		return err
	}
	paper := []core.ScoreMark{{Origin: point.ID, Kind: core.PointAwarded, Target: "men", CompetitorID: red, Torikeshi: true}, {Kind: core.PointAwarded, Target: "do", CompetitorID: white}}
	outcome.Scorecard = &paper
	outcome.Source = "paper"
	outcome.Note = "Practice sheet correction"
	start = time.Now()
	_, err = write("correct", store.EventDraft{Type: core.ResultCorrected, Payload: outcome, Supersedes: &result.ID})
	if err == nil {
		r.ScoreWrites = append(r.ScoreWrites, time.Since(start))
		if packRaw, _, perr := shsync.ExportPack(db, desk, key, "Self-test"); perr == nil {
			verifyPath := filepath.Join(filepath.Dir(path), "pack-verify.db")
			if vdb, verr := store.Open(verifyPath); verr == nil {
				if vdb.Bootstrap(desk, pub) == nil {
					if _, ierr := shsync.VerifyAndImportPack(vdb, packRaw); ierr == nil {
						r.PackVerified = true
					}
				}
				_ = vdb.Close()
			}
		}
	}
	return err
}

func verify(ctx context.Context, path string) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	db, err := store.Open(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if err := ctx.Err(); err != nil {
		return err
	}
	m, found, err := db.CurrentBout(bout)
	if err != nil {
		return err
	}
	if !found || m.Result == nil || m.Result.Winner != white || m.ResultSource != "paper" || len(m.Corrections) != 1 || len(m.Scorecard) != 1 || m.Scorecard[0].CompetitorID != red {
		return errors.New("reopened practice bout differs from the saved score")
	}
	return nil
}
