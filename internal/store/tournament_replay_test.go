package store_test

import (
	"errors"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

// A correction recorded after a network split must affect both standings
// and replay from disk in exactly the same way as uninterrupted scoring.
func TestTournamentReplayAcrossPartitionsAndRestart(t *testing.T) {
	const (
		tournament core.EntityID = "00000000-0000-4000-8000-000000000001"
		court      core.EntityID = "00000000-0000-4000-8000-000000000002"
		division   core.EntityID = "00000000-0000-4000-8000-000000000003"
		stage      core.EntityID = "00000000-0000-4000-8000-000000000004"
		red        core.EntityID = "00000000-0000-4000-8000-000000000005"
		white      core.EntityID = "00000000-0000-4000-8000-000000000006"
		match      core.EntityID = "00000000-0000-4000-8000-000000000007"
		pool       core.EntityID = "00000000-0000-4000-8000-000000000008"
		otherCourt core.EntityID = "00000000-0000-4000-8000-000000000009"
	)
	mainKey, mainPub := restartKey(1)
	courtKey, courtPub := restartKey(2)
	otherKey, otherPub := restartKey(3)
	keys := core.KeyRing{"main": mainPub, "court": courtPub, "other": otherPub}
	main := core.NewAuthor("main", mainKey, 0, core.NewClock(core.HLC{}))
	owner := core.NewAuthor("court", courtKey, 0, core.NewClock(core.HLC{}))
	other := core.NewAuthor("other", otherKey, 0, core.NewClock(core.HLC{}))
	var history []core.Event
	record := func(a *core.Author, typ core.EventType, body any, previous *core.EventID) core.EventID {
		t.Helper()
		e, err := a.New(typ, body, "AB", previous, int64(len(history)+1))
		if err != nil {
			t.Fatal(err)
		}
		history = append(history, e)
		return e.ID
	}
	record(main, core.TournamentCreated, core.Tournament{ID: tournament, Name: "Winter practice"}, nil)
	record(main, core.CourtDefined, core.Court{ID: court, Name: "Practice court", DeviceID: "court"}, nil)
	record(main, core.CourtDefined, core.Court{ID: otherCourt, Name: "Second court", DeviceID: "other"}, nil)
	record(main, core.CompetitorRegistered, core.Competitor{ID: red, Name: core.Name{Full: "Luma", Nafuda: "Luma"}}, nil)
	record(main, core.CompetitorRegistered, core.Competitor{ID: white, Name: core.Name{Full: "Tavi", Nafuda: "Tavi"}}, nil)
	record(main, core.DivisionDefined, core.Division{ID: division, Name: "Open", CourtID: court}, nil)
	record(main, core.StageDefined, core.Stage{ID: stage, DivisionID: division, Name: "Morning pool", Kind: core.RoundRobin, CompetitorIDs: []core.EntityID{red, white}}, nil)
	record(main, core.PoolDefined, core.Pool{ID: pool, StageID: stage, CompetitorIDs: []core.EntityID{red, white}}, nil)
	record(main, core.MatchDefined, core.MatchDefinition{ID: match, PoolID: pool, StageID: stage, RedID: red, WhiteID: white, Round: 1}, nil)
	scored := func(r, w int) core.ResultPayload {
		return core.ResultPayload{MatchID: match, Outcome: core.RecordedOutcome{Kind: core.OutcomePoints}, Score: &core.BoutScore{RedIppon: r, WhiteIppon: w}}
	}
	foul := core.ScoreAction{MatchID: match, CompetitorID: red}
	first := record(owner, core.HansokuGiven, foul, nil)
	second := record(owner, core.HansokuGiven, foul, nil)
	record(owner, core.ScorecardCorrected, core.ScorecardEdit{MatchID: match, Amendment: &core.MarkAmendment{Target: second}}, &second)
	wrongCourt := record(other, core.MatchEnded, scored(1, 0), nil)
	original := record(owner, core.MatchEnded, scored(1, 0), nil)
	record(owner, core.ResultVoided, core.MatchRef{MatchID: match}, &original)
	record(owner, core.MatchEnded, scored(0, 2), nil)
	// A newer app can add an event this version cannot project.
	future := core.Sign(core.Event{
		ID: core.EventID{Device: "other", Seq: 2}, HLC: core.HLC{Wall: 99},
		Type: core.EventType("FutureDecision"), Payload: []byte(`{}`),
	}, otherKey)
	history = append(history, future)

	merge := func(log *core.Log, events []core.Event) {
		t.Helper()
		if _, errs := log.Merge(events); len(errs) > 0 {
			t.Fatal(errors.Join(errs...))
		}
	}
	expectedLog := core.NewLog(keys)
	merge(expectedLog, history)
	expected := core.FoldTournament(expectedLog, "main")
	if got := expected.Matches[match].Result; got == nil || got.Winner != white {
		t.Fatalf("corrected result = %+v, diagnostics = %+v", got, expected.Diagnostics)
	}
	if len(expected.Diagnostics) != 2 || expected.Diagnostics[0].EventID != wrongCourt || expected.Diagnostics[1].EventID != future.ID {
		t.Fatalf("wanted the non-owner and unknown-event diagnostics, got %+v", expected.Diagnostics)
	}
	table, err := expected.PoolStandings(pool)
	if err != nil || len(table) != 2 || table[0].CompetitorID != white {
		t.Fatalf("corrected standings = %+v, %v", table, err)
	}
	check := func(log *core.Log) {
		t.Helper()
		got := core.FoldTournament(log, "main")
		bout := got.Matches[match]
		if len(bout.Scorecard) != 1 || bout.Scorecard[0].Origin != first || len(bout.Corrections) != 2 {
			t.Fatalf("replayed live card: %+v", bout)
		}
		undo := bout.Corrections[0]
		if undo.Target != second || undo.Before.Score.RedHansoku/2 != 1 || undo.After.Score.RedHansoku/2 != 0 {
			t.Fatalf("penalty ippon before/after undo: %+v", undo)
		}
		standings, err := got.PoolStandings(pool)
		if err != nil || !reflect.DeepEqual(got, expected) || !reflect.DeepEqual(standings, table) {
			t.Fatalf("replay differed, standings = %+v, diagnostics = %+v, error = %v", standings, got.Diagnostics, err)
		}
	}
	for seed := uint64(1); seed <= 64; seed++ {
		random := rand.New(rand.NewPCG(seed, 0)) // #nosec G404 -- deterministic delivery permutations.
		left, right := core.NewLog(keys), core.NewLog(keys)
		for i, index := range random.Perm(len(history)) {
			event := history[index]
			destination := left
			if i%2 == 0 {
				destination = right
			}
			merge(destination, []core.Event{event, event})
		}
		toLeft, toRight := right.Missing(left.VersionVector()), left.Missing(right.VersionVector())
		merge(left, toLeft)
		merge(right, toRight)
		check(left)
		check(right)
	}
	path := filepath.Join(t.TempDir(), "practice.sqlite")
	db := openRestartStore(t, path)
	if n, err := db.AppendBatch(history); err != nil || n != len(history) {
		t.Fatalf("persisted %d of %d events, error = %v", n, len(history), err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openRestartStore(t, path)
	restored, diagnostics, err := db.RestoreLog(keys)
	if err != nil || len(diagnostics) != 0 {
		t.Fatalf("restore diagnostics = %+v, error = %v", diagnostics, err)
	}
	check(restored)
}
