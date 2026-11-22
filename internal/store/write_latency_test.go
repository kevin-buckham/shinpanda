package store

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/sim"
)

// BenchmarkTournamentWrite measures fresh main-table paper corrections after
// the entire tournament has been recorded. Run with -benchtime=20x for the gate.
func BenchmarkTournamentWrite(b *testing.B) {
	recording, err := sim.Generate(1)
	if err != nil {
		b.Fatal(err)
	}
	db, err := Open(filepath.Join(b.TempDir(), "tournament.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := db.Close(); err != nil {
			b.Error(err)
		}
	})
	main := recording.Main
	if err := db.Bootstrap(main, recording.Keys[main]); err != nil {
		b.Fatal(err)
	}
	if err := db.ActivateWriter(main, recording.Keys[main]); err != nil {
		b.Fatal(err)
	}
	for device, pub := range recording.Keys {
		if err := db.Enroll(device, pub); err != nil {
			b.Fatal(err)
		}
	}
	count, err := db.AppendBatch(recording.Events)
	if err != nil || count != len(recording.Events) {
		b.Fatalf("loaded %d of %d events: %v", count, len(recording.Events), err)
	}
	replay := func(want int) core.TournamentState {
		b.Helper()
		log, diagnostics, err := db.RestoreLog(nil)
		if err != nil || len(diagnostics) != 0 || log.Len() != want {
			b.Fatalf("restore of %d expected events: %v, %v", want, diagnostics, err)
		}
		return core.FoldTournament(log, main)
	}
	state := replay(count)
	if len(state.Competitors) != 300 {
		b.Fatalf("got %d competitors", len(state.Competitors))
	}
	var bouts []core.Match
	for _, id := range slices.Sorted(maps.Keys(state.Matches)) {
		m := state.Matches[id]
		if m.PoolID != "" && m.Result != nil {
			bouts = append(bouts, m)
		}
	}
	if len(bouts) == 0 {
		b.Fatal("no completed pool bouts")
	}
	expected := make(map[core.EventID]core.EntityID, b.N)
	times := make([]time.Duration, b.N)
	key := recording.SigningKeys[main]
	b.ResetTimer()
	b.StopTimer()
	for i := range b.N {
		m := &bouts[i%len(bouts)]
		score := core.BoutScore{RedIppon: 1}
		winner := m.RedID
		if m.Result.Winner == winner {
			score = core.BoutScore{WhiteIppon: 1}
			winner = m.WhiteID
		}
		draft := EventDraft{Type: core.ResultCorrected, Operator: "AB", Supersedes: &m.ResultEvent,
			Payload: core.ResultPayload{MatchID: m.ID, Outcome: core.RecordedOutcome{Kind: core.OutcomePoints},
				Score: &score, Source: "paper", Note: "Verified winning side on paper sheet"}}
		request := fmt.Sprintf("latency-paper-%d", i)
		b.StartTimer()
		start := time.Now()
		event, err := db.Write(main, key, request, draft, int64(count+i+1))
		times[i] = time.Since(start)
		b.StopTimer()
		if err != nil {
			b.Fatal(err)
		}
		if _, duplicate := expected[event.ID]; duplicate {
			b.Fatalf("duplicate signed event %v", event.ID)
		}
		expected[event.ID] = m.ID
		m.ResultEvent = event.ID
		m.Result.Winner = winner
	}
	state = replay(count + b.N)
	for _, bout := range bouts {
		m := state.Matches[bout.ID]
		if m.Result == nil || m.ResultEvent != bout.ResultEvent || m.Result.Winner != bout.Result.Winner {
			b.Fatalf("incorrect result after replay for bout %s", bout.ID)
		}
		for _, edit := range m.Corrections {
			if expected[edit.Event] == bout.ID {
				delete(expected, edit.Event)
			}
		}
	}
	if len(expected) != 0 {
		b.Fatalf("replay missing %d paper corrections", len(expected))
	}
	slices.Sort(times)
	for _, p := range []int{50, 95, 100} {
		elapsed := times[(p*len(times)+99)/100-1]
		b.ReportMetric(float64(elapsed)/float64(time.Millisecond), fmt.Sprintf("p%d-ms", p))
	}
	b.ReportMetric(float64(count), "initial-events")
}
