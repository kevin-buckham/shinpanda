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
// the entire tournament has been recorded. Run with -benchtime=40x for the gate.
func BenchmarkTournamentWrite(b *testing.B) {
	recording, err := sim.Generate(1)
	if err != nil {
		b.Fatal(err)
	}
	main := recording.Main
	db := openBenchmarkRecording(b, recording, main, recording.Events)
	count := len(recording.Events)
	state := replayBenchmarkRecording(b, db, main, count)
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
	state = replayBenchmarkRecording(b, db, main, count+b.N)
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
	reportWriteLatency(b, times, count)
}

func reportWriteLatency(b *testing.B, times []time.Duration, count int) {
	slices.Sort(times)
	for _, p := range []int{50, 95, 100} {
		elapsed := times[(p*len(times)+99)/100-1]
		b.ReportMetric(float64(elapsed)/float64(time.Millisecond), fmt.Sprintf("p%d-ms", p))
	}
	b.ReportMetric(float64(count), "initial-events")
}

// BenchmarkTournamentLivePoint records a first men for red in each open pool bout.
func BenchmarkTournamentLivePoint(b *testing.B) {
	recording, err := sim.Generate(1)
	if err != nil {
		b.Fatal(err)
	}
	// Use a chronological prefix ending just before one court's last forty
	// pool results. All four courts have already scored most of their bouts.
	end := slices.IndexFunc(recording.Events, func(e core.Event) bool { return e.Type == core.ResultCorrected })
	if end < 0 {
		b.Fatal("missing post-pool paper correction")
	}
	const batch = 40
	var owner core.DeviceID
	left := 0
	for end > 0 && left < batch {
		end--
		e := recording.Events[end]
		if e.Type != core.MatchEnded {
			continue
		}
		if owner == "" {
			owner = e.ID.Device
		}
		if e.ID.Device == owner {
			left++
		}
	}
	if left != batch {
		b.Fatalf("found only %d pool results on court %s", left, owner)
	}

	times := make([]time.Duration, b.N)
	b.ResetTimer()
	b.StopTimer()
	for offset := 0; offset < b.N; offset += batch {
		db := openBenchmarkRecording(b, recording, owner, recording.Events[:end])
		state := replayBenchmarkRecording(b, db, recording.Main, end)
		var bouts []core.Match
		for _, id := range slices.Sorted(maps.Keys(state.Matches)) {
			m := state.Matches[id]
			if m.PoolID != "" && state.Courts[m.CourtID].DeviceID == owner && m.Result == nil && len(m.Scorecard) == 0 {
				bouts = append(bouts, m)
			}
		}
		if len(bouts) < batch {
			b.Fatalf("only %d open pool bouts on court %s", len(bouts), owner)
		}
		n := min(batch, b.N-offset)
		ids := make([]core.EventID, n)
		for i, m := range bouts[:n] {
			request := fmt.Sprintf("latency-point-%d", offset+i)
			draft := EventDraft{Type: core.PointAwarded, Operator: "CD", Payload: core.ScoreAction{
				MatchID: m.ID, CompetitorID: m.RedID, Target: "men",
			}}
			key := recording.SigningKeys[owner]
			b.StartTimer()
			start := time.Now()
			event, err := db.Write(owner, key, request, draft, int64(end+i+1))
			times[offset+i] = time.Since(start)
			b.StopTimer()
			if err != nil {
				b.Fatal(err)
			}
			ids[i] = event.ID
		}
		state = replayBenchmarkRecording(b, db, recording.Main, end+n)
		for i, bout := range bouts[:n] {
			m := state.Matches[bout.ID]
			if m.LiveScore != (core.BoutScore{RedIppon: 1}) || len(m.Scorecard) != 1 || m.Scorecard[0].Origin != ids[i] || m.Scorecard[0].Target != "men" {
				b.Fatalf("live point %v missing from bout %s", ids[i], bout.ID)
			}
		}
		if err := db.Close(); err != nil {
			b.Fatal(err)
		}
	}
	reportWriteLatency(b, times, end)
}

func openBenchmarkRecording(b *testing.B, recording sim.Recording, writer core.DeviceID, events []core.Event) *Store {
	b.Helper()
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
	if err := db.ActivateWriter(writer, recording.Keys[writer]); err != nil {
		b.Fatal(err)
	}
	for device, pub := range recording.Keys {
		if err := db.Enroll(device, pub); err != nil {
			b.Fatal(err)
		}
	}
	count, err := db.AppendBatch(events)
	if err != nil || count != len(events) {
		b.Fatalf("loaded %d of %d events: %v", count, len(events), err)
	}
	return db
}

func replayBenchmarkRecording(b *testing.B, db *Store, main core.DeviceID, want int) core.TournamentState {
	b.Helper()
	log, diagnostics, err := db.RestoreLog(nil)
	if err != nil || len(diagnostics) != 0 || log.Len() != want {
		b.Fatalf("restore of %d expected events: %v, %v", want, diagnostics, err)
	}
	state := core.FoldTournament(log, main)
	if len(state.Competitors) != 300 {
		b.Fatalf("got %d competitors", len(state.Competitors))
	}
	return state
}
