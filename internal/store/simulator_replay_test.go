package store_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/sim"
)

type gateProjection struct {
	state  core.TournamentState
	tables map[core.EntityID][]core.Standing
	team   core.TeamEncounterResult
}

func projectGate(t *testing.T, log *core.Log, rec sim.Recording) gateProjection {
	t.Helper()
	state := core.FoldTournament(log, rec.Main)
	if len(state.Diagnostics) != 0 {
		t.Fatalf("projection diagnostics: %v", state.Diagnostics)
	}
	team, err := state.TeamEncounter(rec.Encounter)
	if err != nil {
		t.Fatal(err)
	}
	tables := make(map[core.EntityID][]core.Standing)
	for id := range state.Pools {
		rows, err := state.PoolStandings(id)
		if err != nil {
			t.Fatal(err)
		}
		tables[id] = rows
	}
	return gateProjection{state, tables, team}
}

func mergeGate(t *testing.T, log *core.Log, events []core.Event) int {
	t.Helper()
	n, errs := log.Merge(events)
	if len(errs) != 0 {
		t.Fatal(errors.Join(errs...))
	}
	return n
}

func TestSimulatorTournamentReplay(t *testing.T) {
	rec := loadRecordedTournament(t)
	if len(rec.Events) != 1652 || len(rec.Keys) != 5 {
		t.Fatalf("recording has %d events and %d enrolled devices", len(rec.Events), len(rec.Keys))
	}
	reference := core.NewLog(rec.Keys)
	if n := mergeGate(t, reference, rec.Events); n != len(rec.Events) {
		t.Fatalf("accepted %d of %d signed events", n, len(rec.Events))
	}
	ordered := reference.Ordered()
	want := projectGate(t, reference, rec)
	checkGateResults(t, rec, want)
	check := func(t *testing.T, log *core.Log) {
		t.Helper()
		if !slices.EqualFunc(log.Ordered(), ordered, core.Event.SameContent) || len(log.Quarantined()) != 0 {
			t.Fatal("signed history differs from the recording")
		}
		if !reflect.DeepEqual(projectGate(t, log, rec), want) {
			t.Fatal("replay changed tournament state, standings or team progression")
		}
	}
	for _, seed := range []uint64{3, 19, 73} {
		t.Run(fmt.Sprintf("partition-%d", seed), func(t *testing.T) {
			rng := rand.New(rand.NewPCG(seed, 1)) // #nosec G404 -- repeatable delivery permutations.
			peers := [2]*core.Log{core.NewLog(rec.Keys), core.NewLog(rec.Keys)}
			for i, idx := range rng.Perm(len(rec.Events)) {
				event := rec.Events[idx]
				if n := mergeGate(t, peers[i%2], []core.Event{event, event}); n != 1 {
					t.Fatalf("first delivery of %s added %d events", event.ID, n)
				}
			}
			toLeft, toRight := peers[1].Missing(peers[0].VersionVector()), peers[0].Missing(peers[1].VersionVector())
			mergeGate(t, peers[0], toLeft)
			mergeGate(t, peers[1], toRight)
			for _, peer := range peers {
				if !reflect.DeepEqual(peer.VersionVector(), reference.VersionVector()) || len(peer.Missing(reference.VersionVector())) != 0 {
					t.Fatal("version vectors did not converge")
				}
				check(t, peer)
			}
		})
	}
	t.Run("court-outage", func(t *testing.T) {
		for _, log := range recoverCourtOutage(t, rec, want.state) {
			check(t, log)
		}
	})
	t.Run("restart", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "taikai.sqlite")
		db := openRestartStore(t, path)
		if err := db.Bootstrap(rec.Main, rec.Keys[rec.Main]); err != nil {
			t.Fatal(err)
		}
		for device, key := range rec.Keys {
			if err := db.Enroll(device, key); err != nil {
				t.Fatal(err)
			}
		}
		delivery := slices.Clone(rec.Events)
		slices.Reverse(delivery)
		if n, err := db.AppendBatch(delivery); err != nil || n != len(delivery) {
			t.Fatalf("persisted %d events: %v", n, err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		db = openRestartStore(t, path)
		main, keys, err := db.PublicTrust()
		if err != nil || main != rec.Main || !reflect.DeepEqual(keys, rec.Keys) {
			t.Fatalf("restart trust mismatch, main %s: %v", main, err)
		}
		restored, diagnostics, err := db.RestoreLog(nil)
		if err != nil || len(diagnostics) != 0 {
			t.Fatalf("restore: %v, %v", err, diagnostics)
		}
		check(t, restored)
		for id, expected := range want.state.Matches {
			bout, found, err := db.CurrentBout(id)
			if err != nil || !found || !reflect.DeepEqual(bout, expected) {
				t.Fatalf("saved bout %s differs from replay after restart: found=%t, err=%v", id, found, err)
			}
		}
	})
}

func checkGateResults(t *testing.T, rec sim.Recording, got gateProjection) {
	t.Helper()
	state := got.state
	if len(state.Competitors) != 300 || len(state.Courts) != 4 || len(got.tables) != 32 {
		t.Fatalf("roster %d, courts %d, pools %d", len(state.Competitors), len(state.Courts), len(got.tables))
	}
	checkGatePools(t, got)
	checkGateBracket(t, rec, got)
	checkGateTeam(t, rec, got)
	checkGateCorrection(t, rec, state)
}

func checkGatePools(t *testing.T, got gateProjection) {
	t.Helper()
	state := got.state
	seen := make(map[core.EntityID]bool)
	poolBouts := 0
	for poolID, rows := range got.tables {
		size := len(state.Pools[poolID].CompetitorIDs)
		if len(rows) != size || size < 9 || size > 10 {
			t.Fatalf("pool %s has %d entrants and %d rows", poolID, size, len(rows))
		}
		poolBouts += size * (size - 1) / 2
		for i, row := range rows {
			if row.Rank != i+1 || row.Wins != size-i-1 || row.Losses != i || row.Points != row.Wins*2 || row.NeedsPlayoff {
				t.Fatalf("pool %s rank %d: %+v", poolID, i+1, row)
			}
			if seen[row.CompetitorID] || state.Competitors[row.CompetitorID].ID == "" || row.Wins+row.Losses+row.Draws != size-1 {
				t.Fatalf("pool %s has duplicate, unknown or unfinished entrant: %+v", poolID, row)
			}
			seen[row.CompetitorID] = true
		}
	}
	if len(seen) != 300 || poolBouts != 1260 || len(state.Matches) != poolBouts+31+3 {
		t.Fatalf("round robin covers %d competitors and %d bouts; %d total bouts", len(seen), poolBouts, len(state.Matches))
	}
}

func checkGateTeam(t *testing.T, rec sim.Recording, got gateProjection) {
	t.Helper()
	state := got.state
	team := got.team
	red := state.Lineups[state.Encounters[rec.Encounter].RedLineup].TeamID
	if team.RedWins != 1 || team.WhiteWins != 1 || team.RedIppon.String() != "2" || team.WhiteIppon.String() != "2" {
		t.Fatalf("regulation team totals: %+v", team)
	}
	if team.Winner != red || team.NeedsRepresentatives || team.Provisional || len(team.Orphaned) != 0 {
		t.Fatalf("team decision: %+v", team)
	}
	if len(team.Bouts) != 3 || !team.Bouts[2].Representative || team.Bouts[2].WinningTeam != red {
		t.Fatalf("team encounter: %+v", team)
	}
	const representative core.EntityID = "410ead72-397c-82a5-8049-9579b83ae471"
	decider := team.Bouts[2]
	if decider.RedID != representative || decider.RedIppon != 2 || decider.WhiteIppon != 0 {
		t.Fatalf("representative finish: %+v", decider)
	}
	for _, bout := range team.Bouts {
		if !bout.Complete || bout.ParticipantConflict || bout.Forfeit || bout.Expected != bout.BoutParticipants {
			t.Fatalf("unexpected team bout: %+v", bout)
		}
	}
}

func checkGateCorrection(t *testing.T, rec sim.Recording, state core.TournamentState) {
	t.Helper()
	for _, m := range state.Matches {
		if m.Result == nil {
			t.Fatalf("bout %s has no result", m.ID)
		}
		if m.ID != rec.Edited && m.ResultEvent.Device != state.Courts[m.CourtID].DeviceID {
			t.Fatalf("bout %s scored by %s on court %s", m.ID, m.ResultEvent.Device, m.CourtID)
		}
	}
	m := state.Matches[rec.Edited]
	if len(m.Corrections) != 1 {
		t.Fatalf("paper bout %s has %d corrections", m.ID, len(m.Corrections))
	}
	edit := m.Corrections[0]
	if edit.Event != m.ResultEvent || edit.Initials != "AB" || edit.Event.Device != rec.Main || edit.Source != "paper" || edit.Note != "Court sheet shows one point at time." {
		t.Fatalf("correction attribution: %+v", edit)
	}
	if m.ID != "0319a3b1-0a48-844d-9a65-5de0a08e7bbf" || edit.Before.Score != (core.BoutScore{WhiteIppon: 2}) || edit.After.Score != (core.BoutScore{WhiteIppon: 1}) || edit.After.Score != m.Score || edit.Source != m.ResultSource {
		t.Fatalf("unexpected correction audit: %+v", edit)
	}
}

func checkGateBracket(t *testing.T, rec sim.Recording, got gateProjection) {
	t.Helper()
	state := got.state
	const champion core.EntityID = "d51b89db-a13c-8500-9ebd-b2d521c05832"
	final := state.Matches[rec.Final]
	if final.Result == nil || final.Result.Winner != champion || final.WhiteID != champion || final.Score != (core.BoutScore{WhiteIppon: 2}) {
		t.Fatalf("championship finish: %+v", final)
	}
	rounds := make(map[int]int)
	pools := make(map[core.EntityID]bool)
	parents := make(map[core.EntityID]bool)
	for id, pairing := range state.Schedule {
		if pairing.StageID != rec.Elimination {
			continue
		}
		match := state.Matches[id]
		if pairing.ParticipantConflict || pairing.RedID != match.RedID || pairing.WhiteID != match.WhiteID || match.Result == nil || match.Result.Winner == "" {
			t.Fatalf("elimination bout %s disagrees with schedule or lacks a winner", id)
		}
		rounds[pairing.Round]++
		for _, side := range []struct {
			slot core.ScheduleSlot
			id   core.EntityID
		}{{pairing.Red, pairing.RedID}, {pairing.White, pairing.WhiteID}} {
			if pairing.Round == 1 {
				table := got.tables[side.slot.PoolID]
				if pools[side.slot.PoolID] || side.slot.Rank != 1 || len(table) == 0 || table[0].Rank != 1 || table[0].CompetitorID != side.id {
					t.Fatalf("bout %s did not draw a distinct pool winner: %+v", id, side)
				}
				pools[side.slot.PoolID] = true
				continue
			}
			parent := state.Matches[side.slot.WinnerOf]
			if parents[parent.ID] || parent.StageID != rec.Elimination || parent.Round != pairing.Round-1 || parent.Result == nil || parent.Result.Winner != side.id {
				t.Fatalf("bout %s has invalid winner feed: %+v", id, side)
			}
			parents[parent.ID] = true
		}
	}
	if !reflect.DeepEqual(rounds, map[int]int{1: 16, 2: 8, 3: 4, 4: 2, 5: 1}) || len(pools) != 32 || len(parents) != 30 || state.Schedule[rec.Final].Round != 5 {
		t.Fatalf("elimination rounds %v, pool winners %d, preceding winners %d", rounds, len(pools), len(parents))
	}
}

// Both venue segments have the draws when the network drops. Each court
// continues scoring its own pools until the main table can collect both logs.
func recoverCourtOutage(t *testing.T, rec sim.Recording, state core.TournamentState) []*core.Log {
	t.Helper()
	// All four signed draws precede the pool results. The main table
	// transcribes the correction when the isolated court reconnects.
	start := 0
	for i, event := range rec.Events {
		if event.Type == core.PoolsDrawn {
			start = i + 1
		}
	}
	end := slices.IndexFunc(rec.Events, func(e core.Event) bool { return e.ID == state.Matches[rec.Edited].ResultEvent })
	if start == 0 || end-start != 1260 {
		t.Fatalf("pool scoring interval [%d,%d), want 1260 results", start, end)
	}
	leftDevice := state.Courts[state.Pools[state.Matches[rec.Edited].PoolID].CourtID].DeviceID
	peers := []*core.Log{core.NewLog(rec.Keys), core.NewLog(rec.Keys)}
	for i, peer := range peers {
		mergeGate(t, peer, rec.Events[:start])
		for _, e := range rec.Events[start:end] {
			if e.Type != core.MatchEnded {
				t.Fatalf("unexpected non-pool event %s during outage", e.ID)
			}
			if (e.ID.Device == leftDevice) == (i == 0) {
				mergeGate(t, peer, []core.Event{e})
			}
		}
		local := projectGate(t, peer, rec)
		if len(local.tables) != len(state.Pools) {
			t.Fatalf("partition %d has %d pool draws, want %d", i, len(local.tables), len(state.Pools))
		}
		for id, rows := range local.tables {
			owned := (state.Courts[state.Pools[id].CourtID].DeviceID == leftDevice) == (i == 0)
			for _, row := range rows {
				wantBouts := 0
				if owned {
					wantBouts = len(rows) - 1
				}
				if row.Wins+row.Draws+row.Losses != wantBouts {
					t.Fatalf("partition %d pool %s: %+v, want %d bouts", i, id, row, wantBouts)
				}
			}
		}
	}
	toLeft, toRight := peers[1].Missing(peers[0].VersionVector()), peers[0].Missing(peers[1].VersionVector())
	mergeGate(t, peers[0], toLeft)
	mergeGate(t, peers[1], toRight)
	for _, peer := range peers {
		mergeGate(t, peer, rec.Events[end:])
	}
	return peers
}
