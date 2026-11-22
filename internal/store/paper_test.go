package store

import (
	"path/filepath"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

func TestPaperCorrectionSurvivesDurableRetryAndReopen(t *testing.T) {
	const (
		tournament core.EntityID = "00000000-0000-4000-8000-000000000001"
		court      core.EntityID = "00000000-0000-4000-8000-000000000002"
		division   core.EntityID = "00000000-0000-4000-8000-000000000003"
		stage      core.EntityID = "00000000-0000-4000-8000-000000000004"
		red        core.EntityID = "00000000-0000-4000-8000-000000000005"
		white      core.EntityID = "00000000-0000-4000-8000-000000000006"
		bout       core.EntityID = "00000000-0000-4000-8000-000000000007"
	)
	path := filepath.Join(t.TempDir(), "paper.db")
	s := openStoreAt(t, path)
	pub, key := keyFor(33)
	if err := s.Bootstrap("desk", pub); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateWriter("desk", pub); err != nil {
		t.Fatal(err)
	}
	write := func(ticket string, typ core.EventType, p any) core.Event {
		t.Helper()
		e, err := s.Write("desk", key, ticket, EventDraft{Type: typ, Payload: p, Operator: "JB"}, 10)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	write("setup", core.TournamentCreated, core.Tournament{ID: tournament, Name: "Paper practice"})
	write("court", core.CourtDefined, core.Court{ID: court, Name: "One", DeviceID: "desk"})
	write("red", core.CompetitorRegistered, core.Competitor{ID: red, Name: core.Name{Full: "Luma", Nafuda: "Luma"}})
	write("white", core.CompetitorRegistered, core.Competitor{ID: white, Name: core.Name{Full: "Tavi", Nafuda: "Tavi"}})
	write("division", core.DivisionDefined, core.Division{ID: division, Name: "Open", CourtID: court})
	write("stage", core.StageDefined, core.Stage{ID: stage, Name: "Practice", Kind: core.FreeMatches, DivisionID: division})
	write("bout", core.MatchDefined, core.MatchDefinition{ID: bout, StageID: stage, RedID: red, WhiteID: white, Round: 1})
	point := write("point", core.PointAwarded, core.ScoreAction{MatchID: bout, Target: "kote", CompetitorID: red})
	result := write("result", core.MatchEnded, core.ResultPayload{MatchID: bout, Outcome: core.RecordedOutcome{Kind: core.OutcomePoints}})
	paper := []core.ScoreMark{
		{Origin: point.ID, Kind: core.PointAwarded, Target: "men", CompetitorID: red, Torikeshi: true},
		{Kind: core.PointAwarded, Target: "do", CompetitorID: white},
	}
	edit := EventDraft{Type: core.ResultCorrected, Payload: core.ResultPayload{MatchID: bout, Outcome: core.RecordedOutcome{Kind: core.OutcomePoints}, Scorecard: &paper, Source: "paper", Note: "Checked against the official sheet"}, Operator: "AR", Supersedes: &result.ID, Attribution: &core.Attribution{Actor: core.PersonReference{UserID: "registrar-7"}, Approvals: []core.ApprovalReference{{Person: core.PersonReference{UserID: "supervisor-3"}, Method: "example", EvidenceRef: "example-receipt"}}}}
	revised, err := s.Write("desk", key, "paper-edit", edit, 100)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openStoreAt(t, path)
	retry, err := s.Write("desk", key, "paper-edit", edit, 105)
	if err != nil || !retry.SameContent(revised) {
		t.Fatalf("retry returned %s, %v", retry.ID, err)
	}
	log, diagnostics, err := s.RestoreLog(nil)
	if err != nil || len(diagnostics) != 0 {
		t.Fatalf("reload = %v, %v", err, diagnostics)
	}
	state := core.FoldTournament(log, "desk")
	m := state.Matches[bout]
	if state.Tournament.OfficialRecord != core.PaperRecord || m.Result == nil || m.Result.Winner != white || m.ResultSource != "paper" || len(m.Corrections) != 1 {
		t.Fatalf("reloaded bout %+v, diagnostics %+v", m, state.Diagnostics)
	}
	audit := m.Corrections[0]
	if m.Scorecard[0].Target != "kote" || !m.OfficialScorecard[0].Torikeshi || audit.Initials != "AR" || audit.Attribution.Approvals[0].EvidenceRef != "example-receipt" {
		t.Fatalf("incorrect paper audit %+v", audit)
	}
}
