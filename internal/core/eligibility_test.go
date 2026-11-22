package core

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestInjuryClearanceAndConsolation(t *testing.T) {
	const a, b, c, semi, final, court, stage, div EntityID = "a", "b", "c", "semi", "final", "court", "stage", "division"
	s := TournamentState{Courts: map[EntityID]Court{court: {ID: court, DeviceID: "owner"}},
		Stages: map[EntityID]Stage{stage: {ID: stage, DivisionID: div, Kind: Elimination}}, Divisions: map[EntityID]Division{div: {ID: div}},
		Matches:  map[EntityID]Match{semi: {ID: semi, StageID: stage, CourtID: court, RedID: a, WhiteID: b, Round: 1}, final: {ID: final, StageID: stage, CourtID: court, RedID: a, WhiteID: c, Round: 2}},
		Schedule: map[EntityID]ScheduledMatch{}, Clearances: map[EntityID]EventID{}}
	seq := uint64(0)
	act := func(device DeviceID, typ EventType, payload any, initials string, supersedes *EventID) error {
		t.Helper()
		seq++
		p, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		e := Event{ID: EventID{device, seq}, Type: typ, Payload: p, Operator: initials, Supersedes: supersedes}
		if typ == MedicalClearanceRecorded {
			return s.clearInjury(e, "main")
		}
		return s.matchEvent(e, "main")
	}
	kiken := ResultPayload{MatchID: semi, Outcome: RecordedOutcome{Kind: OutcomeKiken, Cause: KikenOpponentFoul, Affected: a}}
	if err := act("owner", Kiken, kiken, "", nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.InjuryHolds(a), []EntityID{semi}) || len(s.InjuryHolds(b)) != 0 || s.firstLossLoser(semi) != "" {
		t.Fatal("opponent foul: injury/winner/eligibility mixed up")
	}
	original := s.Matches[semi].ResultEvent
	release := MedicalClearance{MatchID: semi, CompetitorID: a, InjuryEvent: original}
	if act("other", MedicalClearanceRecorded, release, "AB", nil) == nil || act("owner", MedicalClearanceRecorded, release, " ", nil) == nil {
		t.Fatal("unauthorized or unattributed clearance accepted")
	}
	if err := act("owner", MedicalClearanceRecorded, release, "AB", nil); err != nil {
		t.Fatal(err)
	}
	kiken.Outcome.Cause = KikenSelf
	if err := act("main", ResultCorrected, kiken, "AB", &original); err != nil {
		t.Fatal(err)
	}
	if len(s.InjuryHolds(a)) != 0 || s.firstLossLoser(semi) != a {
		t.Fatal("cleared injured loser must be eligible")
	}
	last := s.Matches[semi].ResultEvent
	if err := act("owner", ResultVoided, MatchRef{semi}, "AB", &last); err != nil {
		t.Fatal(err)
	}
	if err := act("owner", Kiken, kiken, "AB", nil); err != nil {
		t.Fatal(err)
	}
	if act("main", MedicalClearanceRecorded, release, "AB", nil) == nil || len(s.InjuryHolds(a)) != 1 {
		t.Fatal("stale clearance released new injury")
	}
	if err := act("owner", MatchStarted, MatchRef{final}, "AB", nil); err != nil || len(s.Diagnostics) == 0 {
		t.Fatalf("bout during injury hold should be recorded and flagged: %v", err)
	}
}

func TestFirstLossAfterByeOrFusen(t *testing.T) {
	const a, b, c, semi, final, stage, div EntityID = "a", "b", "c", "semi", "final", "stage", "div"
	s := TournamentState{Stages: map[EntityID]Stage{stage: {ID: stage, DivisionID: div, Kind: Elimination}}, Divisions: map[EntityID]Division{div: {ID: div}},
		Schedule: map[EntityID]ScheduledMatch{semi: {ScheduledMatchDefinition: ScheduledMatchDefinition{ID: semi, StageID: stage, Red: ScheduleSlot{CompetitorID: a}, White: ScheduleSlot{Bye: true}}, BoutParticipants: BoutParticipants{RedID: a}}, final: {ScheduledMatchDefinition: ScheduledMatchDefinition{ID: final, Red: ScheduleSlot{WinnerOf: semi}, White: ScheduleSlot{CompetitorID: c}}}},
		Matches:  map[EntityID]Match{final: {ID: final, StageID: stage, RedID: a, WhiteID: c, Round: 2, Outcome: &RecordedOutcome{Kind: OutcomePoints}, Result: &MatchResult{Winner: c}}}}
	if got := s.firstLossLoser(final); got != a {
		t.Fatalf("bye then first loss = %v", got)
	}
	s.Divisions[div] = Division{ID: div, Consolation: ConsolationRules{CountByeAsMatch: true}}
	if s.firstLossLoser(final) != "" {
		t.Fatal("organizer's counted bye ignored")
	}
	s.Divisions[div] = Division{ID: div}
	s.Matches[semi] = Match{ID: semi, StageID: stage, Round: 1, RedID: a, WhiteID: b, Outcome: &RecordedOutcome{Kind: OutcomeFusen, Affected: b}, Result: &MatchResult{Winner: a}}
	if s.firstLossLoser(final) != a || s.firstLossLoser(semi) != "" {
		t.Fatal("fusen defaults")
	}
	s.Matches[semi] = Match{ID: semi, StageID: stage, Round: 1, RedID: a, WhiteID: b, Outcome: &RecordedOutcome{Kind: OutcomePoints}, Result: &MatchResult{Winner: a}}
	if s.firstLossLoser(final) != "" || s.firstLossLoser(semi) != b {
		t.Fatal("previously fought match must count")
	}
}

// Multiple late entries can introduce consecutive play-ins, both in round zero.
func TestFirstLossInConsecutivePlayIns(t *testing.T) {
	const opening, second, stage, a, b, c EntityID = "opening", "second", "stage", "a", "b", "c"
	s := TournamentState{Schedule: map[EntityID]ScheduledMatch{
		second: {ScheduledMatchDefinition: ScheduledMatchDefinition{ID: second, StageID: stage, Red: ScheduleSlot{WinnerOf: opening}, White: ScheduleSlot{CompetitorID: c}}}},
		Matches: map[EntityID]Match{
			opening: {ID: opening, StageID: stage, RedID: a, WhiteID: b, Outcome: &RecordedOutcome{Kind: OutcomePoints}, Result: &MatchResult{Winner: a}},
			second:  {ID: second, StageID: stage, RedID: a, WhiteID: c, Outcome: &RecordedOutcome{Kind: OutcomePoints}, Result: &MatchResult{Winner: c}}}}
	if s.firstLossLoser(second) != "" {
		t.Fatal("play-in winner was treated as a first-match loser in their next play-in")
	}
}
