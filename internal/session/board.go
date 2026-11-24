package session

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

// Board is the session’s roster, draw, reporting order and placements.
type Board struct {
	core.PracticeDisplay
	Divisions   []core.PracticeDivision      `json:"divisions"`
	EmptyPlaces []emptyPlaceView             `json:"emptyPlaces,omitempty"`
	Playoffs    []playoffView                `json:"playoffs,omitempty"`
	Absences    []absenceView                `json:"absences"`
	Roster      []core.PracticeEntry         `json:"roster"`
	Activities  []ActivityView               `json:"activities"`
	Queue       []QueueRow                   `json:"queue"`
	Timing      core.PracticeTiming          `json:"timing"`
	Placements  []Placement                  `json:"placements"`
	Options     map[string][]PlacementOption `json:"options"`
}

// ActivityView summarizes one accepted draw and its actual bout count.
type ActivityView struct {
	ID     core.EntityID `json:"id"`
	Group  string        `json:"group"`
	Format string        `json:"format"`
	Count  int           `json:"count"`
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
	ID        core.EntityID `json:"id"`
	StageID   core.EntityID `json:"stageID"`
	Group     string        `json:"group"`
	Label     string        `json:"label"`
	Stage     string        `json:"stage"`
	Round     int           `json:"round"`
	Position  int           `json:"position"`
	RedID     core.EntityID `json:"redID"`
	WhiteID   core.EntityID `json:"whiteID"`
	Red       string        `json:"red"`
	White     string        `json:"white"`
	RedFeed   string        `json:"redFeed,omitempty"`
	WhiteFeed string        `json:"whiteFeed,omitempty"`
	Ready     bool          `json:"ready"`
	Done      bool          `json:"done"`
	Started   bool          `json:"started"`
	Conflict  bool          `json:"conflict"`
}

func rosterFor(st core.TournamentState) ([]core.PracticeEntry, map[core.EntityID]string) {
	var roster []core.PracticeEntry
	display := st.ClubDisplay()
	counts := map[string]int{}
	for _, id := range slices.Sorted(maps.Keys(st.Competitors)) {
		c := st.Competitors[id]
		status := "ready"
		if c.Withdrawn {
			status = "withdrawn"
		} else if c.NotReady || (c.ExpectedLate && !c.CheckedIn) {
			status = "waiting"
		}
		group := c.PracticeGroup
		if group == "" {
			group = "Adults"
		}
		displayName := display.FormatName(c.Name)
		roster = append(roster, core.PracticeEntry{DisplayName: displayName, ID: id, Name: c.Name.Full, Given: &c.Name.Given, Family: &c.Name.Family, Dojo: st.Dojos[c.DojoID].Name, DojoID: c.DojoID, Group: group, Status: status})
		counts[displayName]++
	}
	slices.SortStableFunc(roster, func(a, b core.PracticeEntry) int {
		return cmp.Compare(st.Competitors[a.ID].PracticeOrder, st.Competitors[b.ID].PracticeOrder)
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

type absenceView struct {
	core.PracticeAbsence
	Group string `json:"group"`
	Name  string `json:"name"`
}

func boardFor(st core.TournamentState) Board {
	b := Board{PracticeDisplay: st.ClubDisplay(), Timing: st.ClubTiming(), Options: map[string][]PlacementOption{}}
	roster, names := rosterFor(st)
	b.Roster = roster
	b.Playoffs = playoffViews(st)
	activities := slices.Clone(st.PracticeActivities)
	order := []string{"Juniors", "Adults"}
	configured := map[string]core.PracticeDivision{}
	add := func(group string) {
		if group != "" && group != "Team 1" && group != "Team 2" && !slices.Contains(order, group) {
			order = append(order, group)
		}
	}
	for _, d := range st.PracticeDivisions {
		add(d.Group)
		configured[d.Group] = d
	}
	for _, p := range roster {
		add(p.Group)
	}
	for _, a := range activities {
		add(a.Group)
	}
	for _, group := range order {
		division := configured[group]
		division.Group = group
		b.Divisions = append(b.Divisions, division)
	}
	order = append(order, "Team 1", "Team 2")
	slices.SortStableFunc(activities, func(a, b core.PracticeActivity) int {
		return cmp.Compare(slices.Index(order, a.Group), slices.Index(order, b.Group))
	})
	for _, a := range activities {
		for _, p := range roster {
			if ids := st.PendingAbsence(a.ID, p.ID); len(ids) > 0 {
				b.Absences = append(b.Absences, absenceView{core.PracticeAbsence{DivisionID: a.ID, EntrantID: p.ID, IDs: ids}, a.Group, names[p.ID]})
			}
		}
		rows := activityQueue(st, a, names)
		b.EmptyPlaces = append(b.EmptyPlaces, emptyPlaceViews(st, rows, names)...)
		b.Activities = append(b.Activities, ActivityView{a.ID, a.Group, a.Format, len(rows)})
		b.Placements = append(b.Placements, placements(st, a, rows, names)...)
		b.Queue = append(b.Queue, rows...)
		for _, p := range roster {
			if p.Group != a.Group || p.Status == "withdrawn" || slices.Contains(a.Entrants, p.ID) {
				continue
			}
			for _, id := range slices.Sorted(maps.Keys(st.Stages)) {
				stage := st.Stages[id]
				if stage.DivisionID != a.ID || stage.ConsolationOf != "" || stage.Name == "Opening pool" {
					continue
				}
				for _, o := range st.LateOptions(id, p.ID) {
					desc := ""
					switch o.Kind {
					case core.LatePool:
						desc = fmt.Sprintf("Join pool · %d additional bouts", len(st.Pools[o.PoolID].CompetitorIDs))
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
						added = len(st.Pools[o.PoolID].CompetitorIDs)
					}
					desc += fmt.Sprintf(" · +%d min", added*(st.BoutMinutes(a.Group)+b.Timing.Change))
					b.Options[string(p.ID)] = append(b.Options[string(p.ID)], PlacementOption{o, a.Group, desc})
				}
			}
		}
	}
	return b
}

func activityQueue(st core.TournamentState, a core.PracticeActivity, names map[core.EntityID]string) []QueueRow {
	raw := st.DivisionReportingOrder(a.ID)
	if a.Format == "team" {
		for _, p := range st.Schedule {
			if st.Stages[p.StageID].DivisionID == a.ID {
				raw = append(raw, core.ReportingBout{ScheduledMatch: p, ReadyToCall: true})
			}
		}
		slices.SortFunc(raw, func(x, y core.ReportingBout) int {
			return cmp.Or(cmp.Compare(x.Position, y.Position), cmp.Compare(x.ID, y.ID))
		})
	}
	// Opening-pool ranks feed both ladders in an odd-sized split.
	if a.Format == "opening-split" {
		slices.SortStableFunc(raw, func(x, y core.ReportingBout) int {
			priority := func(r core.ReportingBout) int {
				if st.Stages[r.StageID].Name == "Opening pool" {
					return 1
				}
				if st.Stages[r.StageID].Kind == core.Elimination && r.Round == 1 && st.Stages[r.StageID].ConsolationOf == "" {
					return 0
				}
				return 2
			}
			return cmp.Compare(priority(x), priority(y))
		})
	}
	var rows []QueueRow
	firstOpen := map[core.EntityID]int{}
	stagesizes := map[core.EntityID]map[int]int{}
	available := func(id core.EntityID) bool {
		p := st.Competitors[id]
		return id != "" && !p.Withdrawn && !p.NotReady && (!p.ExpectedLate || p.CheckedIn) && len(st.InjuryHolds(id)) == 0
	}
	for _, p := range raw {
		m := st.Matches[p.ID]
		if st.PracticeOmitted[p.ID] || ((p.RedBye || p.WhiteBye) && m.ID == "") {
			continue
		}
		if stagesizes[p.StageID] == nil {
			stagesizes[p.StageID] = map[int]int{}
		}
		stagesizes[p.StageID][p.Round]++
		if m.Result == nil && (firstOpen[p.StageID] == 0 || p.Round < firstOpen[p.StageID]) {
			firstOpen[p.StageID] = p.Round
		}
	}
	labels := map[core.EntityID]string{}
	index := map[core.EntityID]int{}
	for _, p := range raw {
		m := st.Matches[p.ID]
		if st.PracticeOmitted[p.ID] || ((p.RedBye || p.WhiteBye) && m.ID == "") {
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
			label = fmt.Sprintf("Round %d · Bout %d", p.Round, pos)
			switch stagesizes[p.StageID][p.Round] {
			case 4:
				label = fmt.Sprintf("Quarterfinal %d", pos)
			case 2:
				label = fmt.Sprintf("Semifinal %d", pos)
			case 1:
				label = fmt.Sprintf("Round %d · Bout %d", p.Round, pos)
				if p.Round == slices.Max(slices.Collect(maps.Keys(stagesizes[p.StageID]))) {
					label = "Final"
				}
			}
			if a.Format == "opening-split" && stage.ConsolationOf == "" && p.Round == 1 {
				label = fmt.Sprintf("Opening pair %d", pos)
			}
		}
		if a.Format == "team" && pos >= 1 && pos <= 5 {
			label = []string{"Senpo", "Jiho", "Chuken", "Fukusho", "Taisho"}[pos-1]
		}
		red, white := p.RedID, p.WhiteID
		if m.ID != "" {
			red, white = m.RedID, m.WhiteID
		}
		ready := p.ReadyToCall && m.Result == nil && !m.Started && available(red) && available(white) && !p.ParticipantConflict
		if stage.Kind == core.Elimination && firstOpen[stage.ID] != p.Round {
			ready = false
		}
		rows = append(rows, QueueRow{ID: p.ID, StageID: p.StageID, Group: a.Group, Stage: stage.Name, Label: label, Position: pos, Round: p.Round, RedID: red, WhiteID: white, Red: names[red], White: names[white], Ready: ready, Done: m.Result != nil, Started: m.Started, Conflict: p.ParticipantConflict})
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
		var last uint64
		split := start
		for i := start; i < end; i++ {
			if seq := st.Matches[rows[i].ID].StartEvent.Seq; seq > last {
				last = seq
				split = i + 1
			}
		}
		if split > start && split < end {
			rotated := slices.Concat(rows[split:end], rows[start:split])
			copy(rows[start:end], rotated)
		}
		start = end
	}
	return rows
}

func placements(st core.TournamentState, a core.PracticeActivity, rows []QueueRow, names map[core.EntityID]string) []Placement {
	var out []Placement
	if a.Format == "team" {
		return out
	}
	for _, id := range slices.Sorted(maps.Keys(st.Stages)) {
		stage := st.Stages[id]
		if stage.DivisionID != a.ID {
			continue
		}
		if stage.Kind == core.RoundRobin {
			for _, pool := range slices.Sorted(maps.Keys(st.Pools)) {
				if st.Pools[pool].StageID != id {
					continue
				}
				standings, err := st.PoolStandings(pool)
				if err != nil {
					continue
				}
				pairs := len(standings) * (len(standings) - 1) / 2
				for _, m := range st.Matches {
					if m.PoolID == pool && m.Result != nil && !slices.Contains(st.PracticePoolExclusions[pool], m.RedID) && !slices.Contains(st.PracticePoolExclusions[pool], m.WhiteID) {
						pairs--
					}
				}
				for _, r := range standings {
					p := Placement{Group: a.Group, Label: fmt.Sprintf("Pool place %d", r.Rank), Name: names[r.CompetitorID]}
					switch {
					case pairs > 0:
						p.Pending = "Pool in progress"
					case r.NeedsScore:
						p.Pending = "Awaiting paper score"
					case r.NeedsPlayoff:
						p.Pending = "Awaiting playoff"
					}
					out = append(out, p)
				}
			}
		}
		if stage.Kind != core.Elimination {
			continue
		}
		last := 0
		review := map[core.EntityID]bool{}
		for _, r := range rows {

			if r.Conflict {
				review[r.ID] = true
			}
		}
		label := "Champion"
		if stage.ConsolationOf != "" {
			label = "Consolation winner"
		}
		emit := func(label string, entrant, source core.EntityID) {
			p := Placement{Group: a.Group, Label: label, Name: names[entrant]}
			if review[source] {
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
				for _, slot := range []core.ScheduleSlot{st.Schedule[r.ID].Red, st.Schedule[r.ID].White} {
					semi := st.Matches[slot.WinnerOf]
					if slot.WinnerOf == "" || st.Schedule[slot.WinnerOf].StageID != id || (a.Format == "opening-split" && st.Schedule[slot.WinnerOf].Round == 1) {
						continue
					}
					var loser core.EntityID
					if semi.Result != nil && semi.Result.Winner != "" {
						loser = semi.RedID
						if loser == semi.Result.Winner {
							loser = semi.WhiteID
						}
					}
					emit("Shared third", loser, semi.ID)
				}
			}
		}
	}
	return out
}
