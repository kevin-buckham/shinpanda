package core

import (
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func encounterID(n int) EntityID { return EntityID(fmt.Sprintf("00000000-0000-4000-8000-%012d", n)) }

type encounterFixture struct {
	t           *testing.T
	log         *Log
	main, court *Author
	seq         int64
	keys        KeyRing
}

func (f *encounterFixture) state() TournamentState { return FoldTournament(f.log, "main") }
func (f *encounterFixture) add(who *Author, typ EventType, p any, target *EventID) EventID {
	f.t.Helper()
	f.seq++
	e, err := who.New(typ, p, "AB", target, f.seq)
	if err != nil {
		f.t.Fatal(err)
	}
	requireLogAdd(f.t, f.log, e, Added)
	return e.ID
}
func encounterSetup(t *testing.T, format TeamFormat, red, white []int) *encounterFixture {
	t.Helper()
	mk, mp := logTestKey(1)
	ck, cp := logTestKey(2)
	keys := KeyRing{"main": mp, "court": cp}
	f := &encounterFixture{t: t, keys: keys, log: NewLog(keys), main: NewAuthor("main", mk, 0, NewClock(HLC{})), court: NewAuthor("court", ck, 0, NewClock(HLC{}))}
	add := func(typ EventType, p any) { f.add(f.main, typ, p, nil) }
	id := encounterID
	add(TournamentCreated, Tournament{ID: id(90), Name: "Practice"})
	add(CourtDefined, Court{ID: id(91), Name: "A", DeviceID: "court"})
	add(DivisionDefined, Division{ID: id(92), Name: "Teams", CourtID: id(91), Team: true})
	add(StageDefined, Stage{ID: id(93), Name: "Red and white", Kind: TeamActivity, DivisionID: id(92)})
	for i, order := range [][]int{red, white} {
		var roster, positions []EntityID
		for _, n := range order {
			if n == 0 {
				positions = append(positions, "")
				continue
			}
			who := id(n)
			positions = append(positions, who)
			if slices.Contains(roster, who) {
				continue
			}
			roster = append(roster, who)
			add(CompetitorRegistered, Competitor{ID: who, Name: Name{Full: fmt.Sprint(n), Nafuda: fmt.Sprint(n)}})
		}
		add(TeamDefined, Team{ID: id(70 + i), Name: fmt.Sprint(i), CompetitorIDs: roster})
		add(TeamLineupDefined, TeamLineup{ID: id(80 + i), TeamID: id(70 + i), Positions: positions})
	}
	add(TeamEncounterDefined, TeamEncounterDefinition{ID: id(94), StageID: id(93), RedLineup: id(80), WhiteLineup: id(81), Format: format})
	if d := f.state().Diagnostics; len(d) > 0 {
		t.Fatal(d)
	}
	return f
}
func (f *encounterFixture) encounter() TeamEncounterResult {
	f.t.Helper()
	s := f.state()
	result, err := s.TeamEncounter(encounterID(94))
	if err != nil {
		f.t.Fatal(err)
	}
	return result
}
func (f *encounterFixture) result(b TeamBout, r, w int) EventID {
	f.t.Helper()
	kind := OutcomePoints
	if r == w {
		kind = OutcomeHikiwake
	}
	p := ResultPayload{MatchID: b.ID, Score: &BoutScore{RedIppon: r, WhiteIppon: w}, Outcome: RecordedOutcome{Kind: kind}}
	raw, err := f.state().PrepareMatchPayload(MatchEnded, p, "AB", nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.add(f.court, MatchEnded, raw, nil)
}
func TestTeamEncounterGolden(t *testing.T) {
	for _, tc := range []struct {
		name       string
		red, white []int
		scores     [][2]int
		rep        bool
	}{
		{"team_daihyosen", []int{1, 2}, []int{3, 4}, [][2]int{{2, 0}, {0, 2}}, true},
		{"club_uneven", []int{1, 2, 1}, []int{3, 4, 5}, [][2]int{{2, 0}, {0, 1}, {1, 0}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := encounterSetup(t, "", tc.red, tc.white)
			for _, score := range tc.scores {
				b := f.encounter().Bouts
				f.result(b[len(b)-1], score[0], score[1])
			}
			if tc.rep {
				if !f.encounter().NeedsRepresentatives {
					t.Fatal("expected representative selection")
				}
				f.add(f.main, TeamRepresentativesSelected, TeamRepresentativeSelection{EncounterID: encounterID(94), BoutParticipants: BoutParticipants{encounterID(2), encounterID(3)}}, nil)
				b := f.encounter().Bouts
				f.result(b[len(b)-1], 0, 1)
			}
			got := f.encounter()
			var buf strings.Builder
			for _, b := range got.Bouts {
				fmt.Fprintf(&buf, "%s %s %d-%d representative=%v\n", b.RedID[24:], b.WhiteID[24:], b.RedIppon, b.WhiteIppon, b.Representative)
			}
			fmt.Fprintf(&buf, "wins %d-%d ippon %d-%d winning team %s\n", got.RedWins, got.WhiteWins, got.RedIppon, got.WhiteIppon, got.Winner[24:])
			want, err := os.ReadFile("testdata/" + tc.name + ".txt")
			if err != nil || string(want) != buf.String() {
				t.Fatalf("golden (%v):\n%s", err, buf.String())
			}
			replica := NewLog(f.keys)
			events := f.log.Ordered()
			slices.Reverse(events)
			for _, e := range events {
				requireLogAdd(t, replica, e, Added)
			}
			if !reflect.DeepEqual(f.state(), FoldTournament(replica, "main")) {
				t.Fatal("replicas diverged")
			}
		})
	}
}

func TestKachinukiSubstitutionDrawAndCorrection(t *testing.T) {
	id := encounterID
	f := encounterSetup(t, Kachinuki, []int{1, 2, 6}, []int{3, 4})
	first := f.encounter().Bouts[0]
	raw, err := f.state().PrepareMatchPayload(MatchEnded, struct {
		ResultPayload
		BoutParticipants
	}{
		ResultPayload{MatchID: first.ID, Score: &BoutScore{RedIppon: 1}, Outcome: RecordedOutcome{Kind: OutcomePoints}}, BoutParticipants{id(6), id(3)}}, "AB", nil)
	if err != nil {
		t.Fatal(err)
	}
	original := f.add(f.court, MatchEnded, raw, nil)
	b := f.encounter().Bouts
	if !b[0].ParticipantConflict || b[1].Expected != (BoutParticipants{id(6), id(4)}) {
		t.Fatal("actual winning substitute must stay on", b)
	}
	f.result(b[1], 0, 0)
	before := f.encounter()
	if before.Winner != id(70) || before.NeedsRepresentatives {
		t.Fatal(before)
	}
	raw, err = f.state().PrepareMatchPayload(ResultCorrected, ResultPayload{MatchID: first.ID, Score: &BoutScore{WhiteIppon: 1}, Outcome: RecordedOutcome{Kind: OutcomePoints}}, "AB", &original)
	if err != nil {
		t.Fatal(err)
	}
	f.add(f.main, ResultCorrected, raw, &original)
	b = f.encounter().Bouts
	if len(b) != 3 || b[1].Expected != (BoutParticipants{id(2), id(3)}) || !b[1].ParticipantConflict || b[1].BoutParticipants != (BoutParticipants{id(6), id(4)}) || b[2].Expected != (BoutParticipants{id(6), id(4)}) {
		t.Fatal("correction lost actual draw or new queue", b)
	}
}

func TestTeamVacancyAndInjuryForfeits(t *testing.T) {
	id := encounterID
	f := encounterSetup(t, PointMatch, []int{1, 1, 0, 2}, []int{3, 4, 5, 6})
	first := f.encounter().Bouts[0]
	raw, err := f.state().PrepareMatchPayload(Kiken, ResultPayload{MatchID: first.ID, Outcome: RecordedOutcome{Kind: OutcomeKiken, Cause: KikenOpponentFoul, Affected: id(1)}}, "AB", nil)
	if err != nil {
		t.Fatal(err)
	}
	injury := f.add(f.court, Kiken, raw, nil)
	b := f.encounter().Bouts
	if len(b) != 4 || b[0].WinningTeam != id(70) || !b[1].Forfeit || !b[2].Forfeit || b[1].WhiteIppon != 2 || b[3].Complete {
		t.Fatal(b)
	}
	f.result(b[3], 2, 0)
	f.add(f.court, MedicalClearanceRecorded, MedicalClearance{MatchID: first.ID, CompetitorID: id(1), InjuryEvent: injury}, nil)
	after := f.encounter()
	if len(after.Bouts) != 4 || !after.Bouts[1].Forfeit || after.Winner != id(71) {
		t.Fatal("later clearance rewrote earlier forfeits", after)
	}
}

func TestKachinukiRemainingVacanciesCannotWin(t *testing.T) {
	f := encounterSetup(t, Kachinuki, []int{1, 0}, []int{3})
	f.result(f.encounter().Bouts[0], 0, 0)
	if got := f.encounter(); got.Winner != "" || !got.NeedsRepresentatives {
		t.Fatalf("final draw left only a vacancy: %+v", got)
	}
}

func TestTeamPointTotalsExceedIndividualCounter(t *testing.T) {
	f := encounterSetup(t, PointMatch, []int{1, 2}, []int{3, 4})
	f.result(f.encounter().Bouts[0], math.MaxInt, 0)
	f.result(f.encounter().Bouts[1], 1, 2)
	got := f.encounter()
	if got.Winner != encounterID(70) || got.RedIppon.BitLen() != strconv.IntSize {
		t.Fatal("wrapped team score", got)
	}
}

func TestRepresentativeResultSurvivesConcurrentRegulationCorrection(t *testing.T) {
	f := encounterSetup(t, PointMatch, []int{1}, []int{3})
	first := f.encounter().Bouts[0]
	original := f.result(first, 0, 0)
	selection := TeamRepresentativeSelection{EncounterID: encounterID(94), BoutParticipants: BoutParticipants{encounterID(1), encounterID(3)}}
	// The organizer observed a draw. The owning court's corrected score reaches
	// the combined history before the selection and representative result.
	correction, err := f.state().PrepareMatchPayload(ResultCorrected, ResultPayload{MatchID: first.ID, Score: &BoutScore{WhiteIppon: 1}, Outcome: RecordedOutcome{Kind: OutcomePoints}}, "AB", &original)
	if err != nil {
		t.Fatal(err)
	}
	f.add(f.court, ResultCorrected, correction, &original)
	f.add(f.main, TeamRepresentativesSelected, selection, nil)
	rep := teamBoutID(selection.EncounterID, true, 0)
	raw, err := f.state().PrepareMatchPayload(MatchEnded, struct {
		ResultPayload
		BoutParticipants
	}{ResultPayload{MatchID: rep, Score: &BoutScore{RedIppon: 2}, Outcome: RecordedOutcome{Kind: OutcomePoints}}, selection.BoutParticipants}, "AB", nil)
	if err != nil {
		t.Fatal(err)
	}
	f.add(f.court, MatchEnded, raw, nil)
	got := f.encounter()
	if got.Winner != encounterID(71) || !slices.Equal(got.Orphaned, []EntityID{rep}) || f.state().Matches[rep].Result == nil {
		t.Fatalf("lost actual representative bout: %+v", got)
	}
}

func TestOwnerConfirmsTerminalTeamForfeits(t *testing.T) {
	f := encounterSetup(t, PointMatch, []int{1, 1}, []int{3, 4})
	first := f.encounter().Bouts[0]
	raw, err := f.state().PrepareMatchPayload(Kiken, ResultPayload{MatchID: first.ID, Outcome: RecordedOutcome{Kind: OutcomeKiken, Affected: encounterID(1), Cause: KikenSelf}}, "AB", nil)
	if err != nil {
		t.Fatal(err)
	}
	injury := f.add(f.court, Kiken, raw, nil)
	s := f.state()
	confirmation, err := s.PrepareTeamForfeitConfirmation(encounterID(94))
	if err != nil {
		t.Fatal(err)
	}
	if !f.encounter().Provisional {
		t.Fatal("automatic final forfeit was presented as confirmed")
	}
	f.add(f.main, TeamForfeitsConfirmed, confirmation, nil)
	if !f.encounter().Provisional {
		t.Fatal("non-owner confirmed terminal forfeit")
	}
	award := 3
	f.add(f.main, DivisionRulesChanged, DivisionRuleChange{DivisionID: encounterID(92), Rules: &RuleOverride{FusenIppon: &award}}, nil)
	f.add(f.court, TeamForfeitsConfirmed, confirmation, nil)
	if !f.encounter().Provisional {
		t.Fatal("stale forfeit score accepted")
	}
	s = f.state()
	confirmation, err = s.PrepareTeamForfeitConfirmation(encounterID(94))
	if err != nil {
		t.Fatal(err)
	}
	confirmed := f.add(f.court, TeamForfeitsConfirmed, confirmation, nil)
	f.add(f.court, MedicalClearanceRecorded, MedicalClearance{MatchID: first.ID, CompetitorID: encounterID(1), InjuryEvent: injury}, nil)
	final := f.encounter()
	if final.Provisional || final.Winner != encounterID(71) || final.Bouts[1].WhiteIppon != 3 {
		t.Fatal("confirmed forfeit reopened", final)
	}
	raw, err = f.state().PrepareMatchPayload(ResultCorrected, ResultPayload{MatchID: final.Bouts[1].ID, Score: &BoutScore{RedIppon: 2}, Outcome: RecordedOutcome{Kind: OutcomePoints}, Source: "paper"}, "AB", &confirmed)
	if err != nil {
		t.Fatal(err)
	}
	f.add(f.court, ResultCorrected, raw, &confirmed)
	if got := f.encounter(); got.Bouts[1].Forfeit || got.WhiteWins != 1 {
		t.Fatal("owner's actual bout lost", got)
	}
}

func TestOutOfOrderTeamResultLocksEarlierVacancy(t *testing.T) {
	f := encounterSetup(t, PointMatch, []int{1, 0, 2}, []int{3, 4, 5})
	last := teamBoutID(encounterID(94), false, 2)
	raw, err := f.state().PrepareMatchPayload(MatchEnded, struct {
		ResultPayload
		BoutParticipants
	}{ResultPayload{MatchID: last, Score: &BoutScore{WhiteIppon: 1}, Outcome: RecordedOutcome{Kind: OutcomePoints}}, BoutParticipants{encounterID(2), encounterID(5)}}, "AB", nil)
	if err != nil {
		t.Fatal(err)
	}
	f.add(f.court, MatchEnded, raw, nil)
	f.result(f.encounter().Bouts[0], 2, 0)
	award := 7
	f.add(f.main, DivisionRulesChanged, DivisionRuleChange{DivisionID: encounterID(92), Rules: &RuleOverride{FusenIppon: &award}}, nil)
	got := f.encounter()
	if got.Provisional || got.Bouts[1].WhiteIppon != 2 {
		t.Fatalf("late earlier result failed to consume intervening vacancy: %+v", got)
	}
}

func TestFinalKachinukiDrawRetainsAvailableBench(t *testing.T) {
	f := encounterSetup(t, Kachinuki, []int{1, 2}, []int{3})
	f.result(f.encounter().Bouts[0], 0, 0)
	if f.encounter().Winner != encounterID(70) {
		t.Fatal("remaining red fighter should win")
	}
	f.add(f.main, CompetitorWithdrawn, CompetitorRef{CompetitorID: encounterID(2)}, nil)
	if got := f.encounter(); got.Winner != encounterID(70) {
		t.Fatalf("later withdrawal changed completed match: %+v", got)
	}
}

func TestTeamUnreportedScoresOnlyBlockIpponTiebreak(t *testing.T) {
	for _, tied := range []bool{true, false} {
		f := encounterSetup(t, PointMatch, []int{1, 2}, []int{3, 4})
		b := f.encounter().Bouts[0]
		p := ResultPayload{MatchID: b.ID, Source: "paper", ScoreUnreported: true, Outcome: RecordedOutcome{Kind: OutcomePoints, Winner: b.RedID}}
		raw, err := f.state().PrepareMatchPayload(MatchEnded, p, "AB", nil)
		if err != nil {
			t.Fatal(err)
		}
		f.add(f.court, MatchEnded, raw, nil)
		next := f.encounter().Bouts[1]
		if tied {
			f.result(next, 0, 1)
		} else {
			f.result(next, 1, 0)
		}
		got := f.encounter()
		if !got.ScoreUnreported || got.NeedsScore != tied || got.NeedsRepresentatives || (got.Winner == "") != tied {
			t.Fatalf("tied %v: %+v", tied, got)
		}
	}
}
