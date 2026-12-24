package core

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

func matchCodeNum(code string) int {
	if i := strings.LastIndexByte(code, '-'); i >= 0 && i+1 < len(code) {
		if n, err := strconv.Atoi(code[i+1:]); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

// ReportingBout keeps the schedule and its current entrants visible even while waiting.
// For a fought pairing, Matches[ID] holds the participants and rules recorded by the court.
type ReportingBout struct {
	ScheduledMatch
	ReadyToCall bool
}

type reportingPhase struct {
	main        EntityID
	round       int
	consolation bool
}

func (a reportingPhase) compare(b reportingPhase) int {
	if c := cmp.Or(cmp.Compare(a.main, b.main), cmp.Compare(a.round, b.round)); c != 0 {
		return c
	}
	if a.consolation == b.consolation {
		return 0
	}
	if a.consolation {
		return 1
	}
	return -1
}

// DivisionReportingOrder lists individual bouts across courts, including completed bouts
// and byes. A stage with ConsolationOf set follows its main ladder's opening round.
// A branch fed by a later main bout follows that round, including its descendants.
func (s TournamentState) DivisionReportingOrder(division EntityID) []ReportingBout {
	stages := map[EntityID]bool{}
	interleaved := map[EntityID]bool{}
	ready := map[EntityID]bool{}
	for _, stage := range s.Stages {
		if stage.DivisionID != division || stage.Kind == TeamActivity {
			continue
		}
		stages[stage.ID] = true
		if stage.ConsolationOf != "" {
			interleaved[stage.ConsolationOf] = true
		}
		for _, id := range s.StageQueue(stage.ID) {
			ready[id] = true
		}
	}
	var rows []ReportingBout
	for _, p := range s.Schedule {
		if stages[p.StageID] {
			if m := s.Matches[p.ID]; m.ID != "" {
				p.CourtID = m.CourtID
				p.Called = m.Called || p.Called
			}
			rows = append(rows, ReportingBout{p, ready[p.ID]})
		}
	}
	for _, m := range s.Matches {
		if stages[m.StageID] && s.Schedule[m.ID].ID == "" {
			p := ScheduledMatch{
				ScheduledMatchDefinition: ScheduledMatchDefinition{
					ID: m.ID, StageID: m.StageID, CourtID: m.CourtID, Round: m.Round, MatchCode: m.MatchCode,
					Red: ScheduleSlot{CompetitorID: m.RedID}, White: ScheduleSlot{CompetitorID: m.WhiteID},
				},
				BoutParticipants: BoutParticipants{RedID: m.RedID, WhiteID: m.WhiteID}, Called: m.Called,
			}
			rows = append(rows, ReportingBout{p, ready[m.ID]})
		}
	}
	latePoolOrder := map[EntityID]int{}
	for _, lp := range s.LatePlacements {
		if lp.Kind == LatePool || lp.Kind == LateNewPool {
			for _, id := range lp.NewMatchIDs {
				latePoolOrder[id] = len(latePoolOrder) + 1
			}
		}
	}
	stageMaxRound := map[EntityID]int{}
	for _, row := range rows {
		if latePoolOrder[row.ID] == 0 {
			stageMaxRound[row.StageID] = max(stageMaxRound[row.StageID], row.Round)
		}
	}
	latest := map[ladderDependency]int{}
	phases := map[EntityID]reportingPhase{}
	firstOpen := map[EntityID]reportingPhase{}
	for _, row := range rows {
		round := row.Round
		if ord := latePoolOrder[row.ID]; ord > 0 {
			// Keep late-added pool bouts after the original draw in placement order
			// instead of sorting Round 0 ahead of Round 1.
			round = stageMaxRound[row.StageID] + ord
		}
		phase := reportingPhase{main: row.StageID, round: round}
		if main := s.Stages[row.StageID].ConsolationOf; main != "" {
			phase = reportingPhase{main: main, round: s.latestMainRound(main, row.ID, latest), consolation: true}
		}
		phases[row.ID] = phase
		actual := s.Matches[row.ID]
		if !interleaved[phase.main] || actual.Result != nil || (actual.ID == "" && (row.RedBye || row.WhiteBye)) {
			continue
		}
		if prior, ok := firstOpen[phase.main]; !ok || phase.compare(prior) < 0 {
			firstOpen[phase.main] = phase
		}
	}
	for i, row := range rows {
		phase := phases[row.ID]
		if prior, ok := firstOpen[phase.main]; ok && prior.compare(phase) < 0 {
			rows[i].ReadyToCall = false
		}
	}
	slices.SortFunc(rows, func(a, b ReportingBout) int {
		na, nb := matchCodeNum(a.MatchCode), matchCodeNum(b.MatchCode)
		codeCmp := 0
		if na > 0 && nb > 0 {
			codeCmp = cmp.Compare(na, nb)
		}
		return cmp.Or(
			phases[a.ID].compare(phases[b.ID]), cmp.Compare(a.StageID, b.StageID),
			cmp.Compare(a.Round, b.Round), cmp.Compare(a.Position, b.Position), codeCmp, cmp.Compare(a.ID, b.ID),
		)
	})
	return rows
}

type ladderDependency struct{ main, id EntityID }

// latestMainRound finds the last main round needed by any ancestor of this bout.
func (s TournamentState) latestMainRound(main, id EntityID, latest map[ladderDependency]int) int {
	key := ladderDependency{main, id}
	if r, ok := latest[key]; ok {
		return r
	}
	p := s.Schedule[id]
	r := 1
	if m := s.Matches[id]; m.StageID == main {
		r = max(r, m.Round)
	}
	if p.StageID == main {
		r = max(r, p.Round)
	}
	for _, slot := range []ScheduleSlot{p.Red, p.White} {
		if source := slotMatchSource(slot); source != "" {
			r = max(r, s.latestMainRound(main, source, latest))
		}
	}
	latest[key] = r
	return r
}
