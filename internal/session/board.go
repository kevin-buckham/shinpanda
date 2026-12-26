package session

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

// DisplayView exposes the tournament's display preferences in camelCase JSON for the UI.
type DisplayView struct {
	NameOrder    string `json:"nameOrder,omitempty"`
	MarkNotation string `json:"markNotation,omitempty"`
	CircleRule   string `json:"circleRule,omitempty"`
}

// DivisionView describes one individual division in the session desk.
type DivisionView struct {
	ID        core.EntityID `json:"id,omitempty"`
	Group     string        `json:"group"`
	Format    string        `json:"format,omitempty"`
	Minutes   int           `json:"minutes"`
	TiePreset string        `json:"tiePreset,omitempty"`
}

// RosterEntry is the view DTO for one registered competitor on the session desk.
type RosterEntry struct {
	DisplayName   string        `json:"displayName,omitempty"`
	Given         *string       `json:"given,omitempty"`
	Family        *string       `json:"family,omitempty"`
	ID            core.EntityID `json:"id"`
	Name          string        `json:"name"`
	Group         string        `json:"group"`
	Dojo          string        `json:"dojo"`
	DojoID        core.EntityID `json:"dojoID,omitempty"`
	Status        string        `json:"status"`
	InjuryHold    bool          `json:"injuryHold,omitempty"`
	InjuryMatchID core.EntityID `json:"injuryMatchID,omitempty"`
	InjuryEvent   string        `json:"injuryEvent,omitempty"`
}

// AbsenceView describes a withdrawn competitor's unfought assignments awaiting organizer review.
type AbsenceView struct {
	DivisionID core.EntityID   `json:"divisionID"`
	EntrantID  core.EntityID   `json:"entrantID"`
	IDs        []core.EntityID `json:"ids"`
	Group      string          `json:"group"`
	Name       string          `json:"name"`
}

// PoolStandingRow summarizes one competitor's standing in a round-robin pool.
type PoolStandingRow struct {
	Group        string `json:"group"`
	Pool         string `json:"pool"`
	Rank         int    `json:"rank"`
	Name         string `json:"name"`
	Played       int    `json:"played"`
	Wins         int    `json:"wins"`
	Draws        int    `json:"draws"`
	Losses       int    `json:"losses"`
	Points       int    `json:"points"`
	IpponFor     int    `json:"ipponFor"`
	IpponAgainst int    `json:"ipponAgainst"`
	Status       string `json:"status,omitempty"`
}

// Board is the session’s roster, draw, reporting order and placements.
type Board struct {
	DisplayView
	Divisions     []DivisionView               `json:"divisions"`
	EmptyPlaces   []emptyPlaceView             `json:"emptyPlaces,omitempty"`
	Playoffs      []playoffView                `json:"playoffs,omitempty"`
	Absences      []AbsenceView                `json:"absences"`
	Roster        []RosterEntry                `json:"roster"`
	Activities    []ActivityView               `json:"activities"`
	Queue         []QueueRow                   `json:"queue"`
	Timing        core.TimingBudget            `json:"timing"`
	Placements    []Placement                  `json:"placements"`
	PoolStandings []PoolStandingRow            `json:"poolStandings,omitempty"`
	Options       map[string][]PlacementOption `json:"options"`
}

// ActivityView summarizes one accepted draw and its actual bout count.
type ActivityView struct {
	ID         core.EntityID `json:"id"`
	Group      string        `json:"group"`
	Format     string        `json:"format"`
	Count      int           `json:"count"`
	CanDiscard bool          `json:"canDiscard,omitempty"`
}

// PlacementOption describes a late placement and retains the exact option for acceptance.
type PlacementOption struct {
	core.LateOption
	Group       string `json:"group"`
	Description string `json:"description"`
}

// Placement shows a division place or the evidence still needed to settle it.
type Placement struct {
	Group   string `json:"group"`
	Label   string `json:"label"`
	Name    string `json:"name,omitempty"`
	Pending string `json:"pending,omitempty"`
}

// QueueRow describes one bout in the reporting order, including its saved slot sources.
type QueueRow struct {
	ID              core.EntityID `json:"id"`
	StageID         core.EntityID `json:"stageID"`
	CourtID         core.EntityID `json:"courtID,omitempty"`
	MatchCode       string        `json:"matchCode,omitempty"`
	Group           string        `json:"group"`
	Label           string        `json:"label"`
	Stage           string        `json:"stage"`
	Round           int           `json:"round"`
	Position        int           `json:"position"`
	RedID           core.EntityID `json:"redID"`
	WhiteID         core.EntityID `json:"whiteID"`
	Red             string        `json:"red"`
	White           string        `json:"white"`
	RedFeed         string        `json:"redFeed,omitempty"`
	WhiteFeed       string        `json:"whiteFeed,omitempty"`
	Ready           bool          `json:"ready"`
	Done            bool          `json:"done"`
	Called          bool          `json:"called,omitempty"`
	Started         bool          `json:"started"`
	Conflict        bool          `json:"conflict"`
	PaperVerified   bool          `json:"paperVerified,omitempty"`
	PaperVerifiedBy string        `json:"paperVerifiedBy,omitempty"`
	PaperNote       string        `json:"paperNote,omitempty"`
}

type injuryHoldInfo struct {
	matchID core.EntityID
	event   core.EventID
}

func activeInjuryHolds(st core.TournamentState) map[core.EntityID]injuryHoldInfo {
	out := map[core.EntityID]injuryHoldInfo{}
	for _, mid := range slices.Sorted(maps.Keys(st.Matches)) {
		m := st.Matches[mid]
		if m.Outcome != nil && m.Outcome.Kind == core.OutcomeKiken && m.Outcome.Affected != "" && m.InjuryEvent != st.Clearances[m.ID] {
			if _, exists := out[m.Outcome.Affected]; !exists {
				out[m.Outcome.Affected] = injuryHoldInfo{matchID: m.ID, event: m.InjuryEvent}
			}
		}
	}
	return out
}

func tiePresetFor(rules core.RuleOverride, plannedFormat string) string {
	if rules.Tie != nil {
		if rules.Tie.AllowHikiwake && rules.Tie.EnchoLimit == 0 {
			return "draw"
		}
		if !rules.Tie.AllowHikiwake && rules.Tie.EnchoLimit >= 0 && rules.Tie.AfterEncho == core.OutcomeHantei {
			return "encho-hantei"
		}
		if !rules.Tie.AllowHikiwake && rules.Tie.EnchoLimit < 0 {
			return "encho-unlimited"
		}
		if rules.Tie.AllowHikiwake {
			return "draw"
		}
	}
	if plannedFormat == "round-robin" || plannedFormat == "team" {
		return "draw"
	}
	return "encho-unlimited"
}

func rosterFor(st core.TournamentState, holds map[core.EntityID]injuryHoldInfo) ([]RosterEntry, map[core.EntityID]string) {
	var roster []RosterEntry
	display := st.Display()
	counts := map[string]int{}
	for _, id := range slices.Sorted(maps.Keys(st.Competitors)) {
		c := st.Competitors[id]
		status := "ready"
		if c.Withdrawn {
			status = "withdrawn"
		} else if c.NotReady || (c.ExpectedLate && !c.CheckedIn) {
			status = "waiting"
		}
		group := c.DivisionGroup
		if group == "" {
			group = "Adults"
		}
		displayName := display.FormatName(c.Name)
		given, family := c.Name.Given, c.Name.Family
		entry := RosterEntry{
			DisplayName: displayName,
			ID:          id,
			Name:        c.Name.Full,
			Given:       &given,
			Family:      &family,
			Dojo:        st.Dojos[c.DojoID].Name,
			DojoID:      c.DojoID,
			Group:       group,
			Status:      status,
		}
		if h, ok := holds[id]; ok {
			entry.InjuryHold = true
			entry.InjuryMatchID = h.matchID
			if h.event.Valid() {
				entry.InjuryEvent = h.event.String()
			}
		}
		roster = append(roster, entry)
		counts[displayName]++
	}
	slices.SortStableFunc(roster, func(a, b RosterEntry) int {
		return cmp.Compare(st.Competitors[a.ID].RegistrationOrder, st.Competitors[b.ID].RegistrationOrder)
	})
	labels := map[core.EntityID]string{}
	duplicates := map[string]int{}
	for _, p := range roster {
		name := p.DisplayName
		if counts[name] > 1 {
			name += " · " + p.Group
			if p.Dojo != "" {
				name += " · " + p.Dojo
			}
		}
		labels[p.ID] = name
		duplicates[name]++
	}
	seen := map[string]int{}
	for _, p := range roster {
		base := labels[p.ID]
		if duplicates[base] > 1 {
			seen[base]++
			labels[p.ID] = fmt.Sprintf("%s · #%d", base, seen[base])
		}
	}
	return roster, labels
}

func isFreeMatchesDivision(st core.TournamentState, div core.Division) bool {
	if st.Tournament.ID != "" && div.ID == stable(string(st.Tournament.ID), "division") {
		return true
	}
	hasFree, hasOther := false, false
	for _, stage := range st.Stages {
		if stage.DivisionID != div.ID {
			continue
		}
		if stage.Kind == core.FreeMatches {
			hasFree = true
		} else {
			hasOther = true
		}
	}
	return hasFree && !hasOther
}

func divisionStages(st core.TournamentState, divID core.EntityID) []core.Stage {
	var out []core.Stage
	for _, id := range slices.Sorted(maps.Keys(st.Stages)) {
		if stage := st.Stages[id]; stage.DivisionID == divID && stage.Kind != core.FreeMatches {
			out = append(out, stage)
		}
	}
	return out
}

func divisionFormat(st core.TournamentState, div core.Division, stages []core.Stage) string {
	if div.Team {
		return "team"
	}
	if div.PlannedFormat != "" {
		return div.PlannedFormat
	}
	for _, stage := range stages {
		if stage.Kind == core.TeamActivity {
			return "team"
		}
		if stage.ConsolationOf != "" {
			return "opening-split"
		}
	}
	for _, stage := range stages {
		if stage.Kind == core.RoundRobin {
			return "round-robin"
		}
		if stage.Kind == core.Elimination {
			return "single"
		}
	}
	return ""
}

func divisionHasEntrant(st core.TournamentState, divID, entrantID core.EntityID) bool {
	for _, stage := range st.Stages {
		if stage.DivisionID == divID && stage.Kind != core.FreeMatches && slices.Contains(stage.CompetitorIDs, entrantID) {
			return true
		}
	}
	for _, pool := range st.Pools {
		if st.Stages[pool.StageID].DivisionID == divID && slices.Contains(pool.CompetitorIDs, entrantID) {
			return true
		}
	}
	return false
}

func boardFor(st core.TournamentState) Board {
	b, _ := boardAndLabelsFor(st)
	return b
}

func boardAndLabelsFor(st core.TournamentState) (Board, map[core.EntityID]string) {
	disp := st.Display()
	b := Board{
		DisplayView: DisplayView{NameOrder: disp.NameOrder, MarkNotation: disp.MarkNotation, CircleRule: disp.CircleRule},
		Timing:      st.Timing(),
		Options:     map[string][]PlacementOption{},
	}
	holds := activeInjuryHolds(st)
	roster, names := rosterFor(st, holds)
	b.Roster = roster
	b.Playoffs = playoffViews(st)

	var allDivs []core.Division
	for _, d := range st.Divisions {
		if isFreeMatchesDivision(st, d) {
			continue
		}
		allDivs = append(allDivs, d)
	}
	slices.SortFunc(allDivs, func(a, b core.Division) int {
		if a.Team != b.Team {
			if a.Team {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(a.Order, b.Order), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})

	for _, d := range allDivs {
		if !d.Team && d.PlannedFormat != "team" {
			minutes := 0
			if d.Rules.DurationSeconds != nil && *d.Rules.DurationSeconds > 0 {
				minutes = (*d.Rules.DurationSeconds + 59) / 60
			}
			b.Divisions = append(b.Divisions, DivisionView{
				ID:        d.ID,
				Group:     d.Name,
				Format:    d.PlannedFormat,
				Minutes:   minutes,
				TiePreset: tiePresetFor(d.Rules, d.PlannedFormat),
			})
		}
	}

	for _, d := range allDivs {
		stages := divisionStages(st, d.ID)
		if len(stages) == 0 {
			continue
		}
		format := divisionFormat(st, d, stages)
		for _, p := range roster {
			if ids := st.PendingWithdrawal(d.ID, p.ID); len(ids) > 0 {
				b.Absences = append(b.Absences, AbsenceView{DivisionID: d.ID, EntrantID: p.ID, IDs: ids, Group: d.Name, Name: names[p.ID]})
			}
		}
		rows := activityQueue(st, d, format, names, holds)
		canDiscard := true
		for _, r := range rows {
			if r.Started || r.Done {
				canDiscard = false
				break
			}
		}
		b.EmptyPlaces = append(b.EmptyPlaces, emptyPlaceViews(st, rows, names)...)
		b.Activities = append(b.Activities, ActivityView{ID: d.ID, Group: d.Name, Format: format, Count: len(rows), CanDiscard: canDiscard})
		pls, poolRows := placementsAndPools(st, d, format, rows, names)
		b.Placements = append(b.Placements, pls...)
		b.PoolStandings = append(b.PoolStandings, poolRows...)
		b.Queue = append(b.Queue, rows...)

		if d.Team {
			continue
		}
		for _, p := range roster {
			if p.Group != d.Name || p.Status == "withdrawn" || divisionHasEntrant(st, d.ID, p.ID) {
				continue
			}
			for _, stage := range stages {
				if stage.ConsolationOf != "" || (format == "opening-split" && stage.Kind == core.RoundRobin) {
					continue
				}
				for _, o := range st.LateOptions(stage.ID, p.ID) {
					desc := ""
					activePoolCount := 0
					if o.Kind == core.LatePool {
						activePoolCount = len(st.ActivePoolMembers(o.PoolID))
					}
					switch o.Kind {
					case core.LatePool:
						desc = fmt.Sprintf("Join pool · %d additional bouts", activePoolCount)
					case core.LateBye:
						desc = "Take open bye against " + names[o.OpponentID]
					case core.LatePlayIn:
						desc = "Play in against " + names[o.OpponentID]
					case core.LateFriendly:
						desc = "Add a friendly bout"
					case core.LateConsolation:
						desc = "Enter consolation"
					case core.LateNewPool:
						desc = "Start a new pool"
					}
					added := 1
					if o.Kind == core.LatePool {
						added = activePoolCount
					}
					desc += fmt.Sprintf(" · +%d min", added*(st.DivisionBoutMinutes(d.ID)+b.Timing.Change))
					b.Options[string(p.ID)] = append(b.Options[string(p.ID)], PlacementOption{o, d.Name, desc})
				}
			}
		}
	}
	return b, names
}

func eliminationRoundLabel(format string, stage core.Stage, round, pos, maxRound, roundSize int) string {
	if round == 0 {
		if roundSize > 1 {
			return fmt.Sprintf("Play-in %d", pos)
		}
		return "Play-in"
	}
	if format == "opening-split" && stage.ConsolationOf == "" && round == 1 && maxRound > 1 {
		return fmt.Sprintf("Opening pair %d", pos)
	}
	if maxRound > 0 {
		switch maxRound - round {
		case 0:
			if roundSize == 1 {
				return "Final"
			}
		case 1:
			return fmt.Sprintf("Semifinal %d", pos)
		case 2:
			return fmt.Sprintf("Quarterfinal %d", pos)
		}
	}
	return fmt.Sprintf("Round %d · Bout %d", round, pos)
}

func activityQueue(st core.TournamentState, div core.Division, format string, names map[core.EntityID]string, holds map[core.EntityID]injuryHoldInfo) []QueueRow {
	raw := st.DivisionReportingOrder(div.ID)
	if format == "team" {
		for _, p := range st.Schedule {
			if st.Stages[p.StageID].DivisionID == div.ID {
				raw = append(raw, core.ReportingBout{ScheduledMatch: p, ReadyToCall: true})
			}
		}
		slices.SortFunc(raw, func(x, y core.ReportingBout) int {
			return cmp.Or(cmp.Compare(x.Position, y.Position), cmp.Compare(x.ID, y.ID))
		})
	}
	// Opening-pool ranks feed both ladders in an odd-sized split.
	if format == "opening-split" {
		slices.SortStableFunc(raw, func(x, y core.ReportingBout) int {
			priority := func(r core.ReportingBout) int {
				stage := st.Stages[r.StageID]
				if stage.Kind == core.RoundRobin {
					return 1
				}
				if stage.Kind == core.Elimination && r.Round == 1 && stage.ConsolationOf == "" {
					return 0
				}
				return 2
			}
			return cmp.Compare(priority(x), priority(y))
		})
	}
	var rows []QueueRow
	firstOpen := map[core.EntityID]int{}
	hasFirstOpen := map[core.EntityID]bool{}
	stageSizes := map[core.EntityID]map[int]int{}
	stageMaxRound := map[core.EntityID]int{}
	for _, s := range st.Schedule {
		if st.Stages[s.StageID].DivisionID == div.ID {
			stageMaxRound[s.StageID] = max(stageMaxRound[s.StageID], s.Round)
		}
	}
	available := func(id core.EntityID) bool {
		p := st.Competitors[id]
		_, held := holds[id]
		return id != "" && !p.Withdrawn && !p.NotReady && (!p.ExpectedLate || p.CheckedIn) && !held
	}
	for _, p := range raw {
		m := st.Matches[p.ID]
		if st.OmittedMatches[p.ID] || ((p.RedBye || p.WhiteBye) && m.ID == "") {
			continue
		}
		if stageSizes[p.StageID] == nil {
			stageSizes[p.StageID] = map[int]int{}
		}
		stageSizes[p.StageID][p.Round]++
		stageMaxRound[p.StageID] = max(stageMaxRound[p.StageID], p.Round)
		if m.Result == nil && (!hasFirstOpen[p.StageID] || p.Round < firstOpen[p.StageID]) {
			firstOpen[p.StageID] = p.Round
			hasFirstOpen[p.StageID] = true
		}
	}
	labels := map[core.EntityID]string{}
	index := map[core.EntityID]int{}
	for _, p := range raw {
		m := st.Matches[p.ID]
		if st.OmittedMatches[p.ID] || ((p.RedBye || p.WhiteBye) && m.ID == "") {
			continue
		}
		index[p.StageID]++
		stage := st.Stages[p.StageID]
		pos := p.Position
		if pos == 0 {
			pos = index[p.StageID]
		}
		label := fmt.Sprintf("Bout %d", index[p.StageID])
		if stage.Kind == core.Elimination {
			label = eliminationRoundLabel(format, stage, p.Round, pos, stageMaxRound[p.StageID], stageSizes[p.StageID][p.Round])
		}
		if format == "team" && pos >= 1 && pos <= 5 {
			label = []string{"Senpo", "Jiho", "Chuken", "Fukusho", "Taisho"}[pos-1]
		}
		red, white := p.RedID, p.WhiteID
		if m.ID != "" {
			red, white = m.RedID, m.WhiteID
		}
		ready := p.ReadyToCall && m.Result == nil && !m.Started && available(red) && available(white) && !p.ParticipantConflict
		if stage.Kind == core.Elimination && (!hasFirstOpen[stage.ID] || firstOpen[stage.ID] != p.Round) {
			ready = false
		}
		rowCourt := p.CourtID
		if m.ID != "" && m.CourtID != "" {
			rowCourt = m.CourtID
		}
		if rowCourt == "" {
			rowCourt = div.CourtID
		}
		code := p.MatchCode
		if m.MatchCode != "" {
			code = m.MatchCode
		}
		verified := m.Result != nil && m.ResultEvent.Valid() && m.PaperVerifiedResult == m.ResultEvent
		rows = append(rows, QueueRow{
			ID: p.ID, StageID: p.StageID, CourtID: rowCourt, MatchCode: code,
			Group: div.Name, Stage: stage.Name, Label: label, Position: pos, Round: p.Round,
			RedID: red, WhiteID: white, Red: names[red], White: names[white],
			Ready: ready, Done: m.Result != nil, Called: m.Called, Started: m.Started, Conflict: p.ParticipantConflict,
			PaperVerified: verified, PaperVerifiedBy: m.PaperVerifiedBy, PaperNote: m.PaperVerifiedNote,
		})
		labels[p.ID] = stage.Name + " " + label
	}
	feed := func(s core.ScheduleSlot) string {
		switch {
		case s.WinnerOf != "":
			return "Winner of " + labels[s.WinnerOf]
		case s.LoserOf != "":
			return "Loser of " + labels[s.LoserOf]
		case s.FirstLossOf != "":
			return "First loss in " + labels[s.FirstLossOf]
		case s.PoolID != "":
			return fmt.Sprintf("Pool place %d", s.Rank)
		}
		return ""
	}
	// A corrected upstream pairing can put every descendant of that bout under review.
	review := map[core.EntityID]bool{}
	var underReview func(core.EntityID) bool
	underReview = func(id core.EntityID) bool {
		if id == "" {
			return false
		}
		if v, ok := review[id]; ok {
			return v
		}
		m := st.Schedule[id]
		review[id] = m.ParticipantConflict
		for _, slot := range []core.ScheduleSlot{m.Red, m.White} {
			if underReview(slot.WinnerOf) || underReview(slot.LoserOf) || underReview(slot.FirstLossOf) {
				review[id] = true
				break
			}
		}
		return review[id]
	}
	for i, r := range rows {
		p := st.Schedule[r.ID]
		if underReview(r.ID) {
			rows[i].Ready = false
			rows[i].Conflict = true
		}
		rows[i].RedFeed = feed(p.Red)
		rows[i].WhiteFeed = feed(p.White)
	}
	for start := 0; start < len(rows); {
		end := start + 1
		for end < len(rows) && rows[end].StageID == rows[start].StageID && rows[end].Round == rows[start].Round {
			end++
		}
		// Scope rotation per court so rotating Court B never reorders Court A's bouts.
		courtIndices := map[core.EntityID][]int{}
		var courtOrder []core.EntityID
		for i := start; i < end; i++ {
			cid := rows[i].CourtID
			if _, seen := courtIndices[cid]; !seen {
				courtOrder = append(courtOrder, cid)
			}
			courtIndices[cid] = append(courtIndices[cid], i)
		}
		for _, cid := range courtOrder {
			idxs := courtIndices[cid]
			if len(idxs) <= 1 {
				continue
			}
			var lastHLC core.HLC
			var lastID core.EventID
			hasStarted := false
			splitPos := 0
			for pos, idx := range idxs {
				m := st.Matches[rows[idx].ID]
				if !m.StartEvent.Valid() || m.KeepOrder {
					continue
				}
				if !hasStarted || core.CompareEventOrder(m.StartHLC, m.StartEvent, lastHLC, lastID) > 0 {
					hasStarted = true
					lastHLC = m.StartHLC
					lastID = m.StartEvent
					splitPos = pos + 1
				}
			}
			if splitPos > 0 && splitPos < len(idxs) {
				rotated := make([]QueueRow, len(idxs))
				for k := range idxs {
					rotated[k] = rows[idxs[(splitPos+k)%len(idxs)]]
				}
				for k, idx := range idxs {
					rows[idx] = rotated[k]
				}
			}
		}
		start = end
	}
	return rows
}

func placementsAndPools(st core.TournamentState, div core.Division, format string, rows []QueueRow, names map[core.EntityID]string) ([]Placement, []PoolStandingRow) {
	var out []Placement
	var poolRows []PoolStandingRow
	if format == "team" {
		return out, poolRows
	}
	for _, id := range slices.Sorted(maps.Keys(st.Stages)) {
		stage := st.Stages[id]
		if stage.DivisionID != div.ID {
			continue
		}
		if stage.Kind == core.RoundRobin {
			var stagePools []core.EntityID
			for _, pool := range slices.Sorted(maps.Keys(st.Pools)) {
				if st.Pools[pool].StageID == id {
					stagePools = append(stagePools, pool)
				}
			}
			for poolIdx, pool := range stagePools {
				standings, complete, err := st.PoolStandingsStatus(pool)
				if err != nil {
					continue
				}
				poolLabel := stage.Name
				if len(stagePools) > 1 {
					poolLabel = fmt.Sprintf("%s · Pool %d", stage.Name, poolIdx+1)
				}
				for _, r := range standings {
					p := Placement{Group: div.Name, Label: fmt.Sprintf("Pool place %d", r.Rank), Name: names[r.CompetitorID]}
					switch {
					case !complete:
						p.Pending = "Pool in progress"
					case r.NeedsScore:
						p.Pending = "Awaiting paper score"
					case r.NeedsPlayoff:
						p.Pending = "Awaiting playoff"
					}
					out = append(out, p)
					poolStatus := p.Pending
					if poolStatus == "" && r.ScoreUnreported {
						poolStatus = "Score unreported"
					}
					poolRows = append(poolRows, PoolStandingRow{
						Group:        div.Name,
						Pool:         poolLabel,
						Rank:         r.Rank,
						Name:         names[r.CompetitorID],
						Played:       r.Wins + r.Draws + r.Losses,
						Wins:         r.Wins,
						Draws:        r.Draws,
						Losses:       r.Losses,
						Points:       r.Points,
						IpponFor:     r.IpponFor,
						IpponAgainst: r.IpponAgainst,
						Status:       poolStatus,
					})
				}
			}
		}
		if stage.Kind != core.Elimination {
			continue
		}
		last := 0
		reviewMemo := map[core.EntityID]bool{}
		var underReview func(core.EntityID) bool
		underReview = func(mid core.EntityID) bool {
			if mid == "" {
				return false
			}
			if v, ok := reviewMemo[mid]; ok {
				return v
			}
			sm := st.Schedule[mid]
			reviewMemo[mid] = sm.ParticipantConflict
			for _, slot := range []core.ScheduleSlot{sm.Red, sm.White} {
				if underReview(slot.WinnerOf) || underReview(slot.LoserOf) || underReview(slot.FirstLossOf) {
					reviewMemo[mid] = true
					break
				}
			}
			return reviewMemo[mid]
		}
		label := "Champion"
		if stage.ConsolationOf != "" {
			label = "Consolation winner"
		}
		emit := func(label string, entrant, source core.EntityID) {
			p := Placement{Group: div.Name, Label: label, Name: names[entrant]}
			if underReview(source) {
				p.Name = ""
				p.Pending = "Pairing under review"
			} else if p.Name == "" {
				p.Pending = "Awaiting result"
			}
			out = append(out, p)
		}
		for _, scheduled := range st.Schedule {
			if scheduled.StageID == id {
				last = max(last, scheduled.Round)
			}
		}
		// 3-person opening split produces an opening pool whose rank 1 is sole
		// championship qualifier (no main ladder matches). Emit Champion from the pool.
		if last == 0 && format == "opening-split" && stage.ConsolationOf == "" {
			var openingPool core.EntityID
			for _, sid := range slices.Sorted(maps.Keys(st.Stages)) {
				if st.Stages[sid].DivisionID == div.ID && st.Stages[sid].Kind == core.RoundRobin {
					for _, pid := range slices.Sorted(maps.Keys(st.Pools)) {
						if st.Pools[pid].StageID == sid {
							openingPool = pid
							break
						}
					}
				}
			}
			if openingPool != "" {
				if standings, complete, err := st.PoolStandingsStatus(openingPool); err == nil {
					var champ core.EntityID
					if complete {
						for _, r := range standings {
							if r.Rank == 1 && !r.NeedsPlayoff && !r.NeedsScore {
								champ = r.CompetitorID
								break
							}
						}
					}
					emit(label, champ, "")
				}
			}
			continue
		}
		for _, mid := range slices.Sorted(maps.Keys(st.Schedule)) {
			r := st.Schedule[mid]
			if r.StageID == id && r.Round == last {
				m := st.Matches[r.ID]
				winner := core.EntityID("")
				if m.Result != nil {
					winner = m.Result.Winner
				} else if r.RedBye {
					winner = r.WhiteID
				} else if r.WhiteBye {
					winner = r.RedID
				}
				emit(label, winner, r.ID)
				if stage.ConsolationOf == "" {
					var runner core.EntityID
					if m.Result != nil && winner != "" {
						runner = m.RedID
						if runner == winner {
							runner = m.WhiteID
						}
					}
					emit("Runner-up", runner, r.ID)
				}
				if stage.ConsolationOf != "" {
					continue
				}
				var realSemis []core.ScheduleSlot
				for _, slot := range []core.ScheduleSlot{st.Schedule[r.ID].Red, st.Schedule[r.ID].White} {
					semiSched := st.Schedule[slot.WinnerOf]
					semi := st.Matches[slot.WinnerOf]
					if slot.WinnerOf == "" || semiSched.StageID != id || (format == "opening-split" && semiSched.Round == 1) {
						continue
					}
					if semi.ID == "" && (semiSched.RedBye || semiSched.WhiteBye || st.OmittedMatches[slot.WinnerOf]) {
						continue
					}
					realSemis = append(realSemis, slot)
				}
				thirdLabel := "Shared third"
				if len(realSemis) == 1 {
					thirdLabel = "Third place"
				}
				for _, slot := range realSemis {
					semi := st.Matches[slot.WinnerOf]
					var loser core.EntityID
					if semi.Result != nil && semi.Result.Winner != "" {
						loser = semi.RedID
						if loser == semi.Result.Winner {
							loser = semi.WhiteID
						}
					}
					emit(thirdLabel, loser, slot.WinnerOf)
				}
			}
		}
	}
	return out, poolRows
}
