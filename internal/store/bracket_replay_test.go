package store

import (
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

// Exercise the production write path all the way from a locked draw through a
// late entry, a paper correction and recovery of a final already fought.
func TestBracketPaperChangesAcrossRestart(t *testing.T) {
	id := func(n int) core.EntityID { return core.EntityID(fmt.Sprintf("00000000-0000-4000-8000-%012d", n)) }
	path := filepath.Join(t.TempDir(), "ladder.db")
	store := openStoreAt(t, path)
	pub, key := keyFor(39)
	if err := store.Bootstrap("desk", pub); err != nil {
		t.Fatal(err)
	}
	if err := store.ActivateWriter("desk", pub); err != nil {
		t.Fatal(err)
	}
	ticket := 0
	write := func(typ core.EventType, payload any, previous *core.EventID) core.Event {
		t.Helper()
		ticket++
		e, err := store.Write("desk", key, fmt.Sprint(ticket), EventDraft{Type: typ, Payload: payload, Operator: "JB", Supersedes: previous}, 10)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	fold := func() core.TournamentState {
		t.Helper()
		log, issues, err := store.RestoreLog(nil)
		if err != nil || len(issues) > 0 {
			t.Fatal(err, issues)
		}
		return core.FoldTournament(log, "desk")
	}
	write(core.TournamentCreated, core.Tournament{ID: id(1), Name: "Practice"}, nil)
	write(core.CourtDefined, core.Court{ID: id(2), Name: "A", DeviceID: "desk"}, nil)
	write(core.DivisionDefined, core.Division{ID: id(3), Name: "Open", CourtID: id(2)}, nil)
	for _, n := range []int{10, 11, 12, 13} {
		write(core.CompetitorRegistered, core.Competitor{ID: id(n), Name: core.Name{Full: "Player", Nafuda: "Player"}}, nil)
	}
	stage := id(4)
	write(core.StageDefined, core.Stage{ID: stage, DivisionID: id(3), Kind: core.Elimination, Name: "Open ladder", CompetitorIDs: []core.EntityID{id(10), id(11), id(12)}}, nil)
	write(core.BracketGenerated, core.DrawDefinition{StageID: stage, Seed: 51}, nil)
	s := fold()
	opts := s.LateOptions(stage, id(13))
	if len(opts) == 0 || opts[0].Kind != core.LateBye {
		t.Fatal(opts)
	}
	write(core.LateArrivalPlaced, core.LatePlacement{LateOption: opts[0]}, nil)
	s = fold()
	score := func(match core.EntityID, red bool, old *core.EventID) core.EventID {
		typ := core.MatchEnded
		points := core.BoutScore{RedIppon: 2}
		if !red {
			points = core.BoutScore{WhiteIppon: 2}
		}
		if old != nil {
			typ = core.ResultCorrected
		}
		return write(typ, core.ResultPayload{MatchID: match, Outcome: core.RecordedOutcome{Kind: core.OutcomePoints}, Score: &points, Source: "paper"}, old).ID
	}
	var final core.EntityID
	semis := map[core.EntityID]core.EventID{}
	for _, mid := range slices.Sorted(maps.Keys(s.Schedule)) {
		if s.Schedule[mid].Round == 1 {
			semis[mid] = score(mid, true, nil)
		} else {
			final = mid
		}
	}
	s = fold()
	before := s.Schedule[final]
	upstream := before.Red.WinnerOf
	first := semis[upstream]
	second := score(upstream, false, &first)
	s = fold()
	actualRed := s.Schedule[final].RedID
	if actualRed == "" || actualRed == before.RedID {
		t.Fatal("pending final did not follow paper")
	}
	score(final, true, nil)
	score(upstream, true, &second)
	want := fold()
	if len(want.Diagnostics) != 1 || !want.Schedule[final].ParticipantConflict || want.Matches[final].Result.Winner != actualRed || len(want.Matches[upstream].Corrections) != 2 {
		t.Fatalf("paper and court history: %+v", want.Diagnostics)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store = openStoreAt(t, path)
	if got := fold(); !reflect.DeepEqual(want, got) {
		t.Fatal("restart changed bracket or audit")
	}
}
