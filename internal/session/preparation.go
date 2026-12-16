package session

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

// RegistrationPerson preserves one reviewed display name and its optional parts.
type RegistrationPerson struct {
	Name   string  `json:"name"`
	Given  *string `json:"given,omitempty"`
	Family *string `json:"family,omitempty"`
}

// SettingsSnapshot mirrors the editable settings displayed together on the Session settings form
// for optimistic concurrency checks in the session layer.
type SettingsSnapshot struct {
	DisplayView
	Name              string            `json:"name"`
	Date              string            `json:"date"`
	Court             string            `json:"court"`
	AttributionPolicy string            `json:"attributionPolicy,omitempty"`
	Timing            core.TimingBudget `json:"timing"`
}

// PreparationCommand carries the values accepted by the organizer on the roster/divisions screens.
type PreparationCommand struct {
	DisplayView
	AttributionPolicy string               `json:"attributionPolicy,omitempty"`
	ExpectedSettings  *SettingsSnapshot    `json:"expectedSettings,omitempty"`
	Date              string               `json:"date"`
	Court             string               `json:"court"`
	Minutes           int                  `json:"minutes"`
	Given             *string              `json:"given,omitempty"`
	Family            *string              `json:"family,omitempty"`
	IDs               []core.EntityID      `json:"ids"`
	People            []RegistrationPerson `json:"people,omitempty"`
	Names             []string             `json:"names"`
	Group             string               `json:"group"`
	Dojo              string               `json:"dojo"`
	EntrantID         core.EntityID        `json:"entrantID"`
	Status            string               `json:"status"`
	Format            string               `json:"format"`
	Entrants          []core.EntityID      `json:"entrants"`
	RedLine           []core.EntityID      `json:"redLine"`
	WhiteLine         []core.EntityID      `json:"whiteLine"`
	Timing            core.TimingBudget    `json:"timing"`
	Option            PlacementOption      `json:"option"`
	OpponentID        core.EntityID        `json:"opponentID"`
}

func findDivisionByName(st core.TournamentState, group string) (core.Division, bool) {
	for _, d := range st.Divisions {
		if !isFreeMatchesDivision(st, d) && d.Name == group {
			return d, true
		}
	}
	return core.Division{}, false
}

func divisionNameCollides(st core.TournamentState, group string, isNew bool) error {
	if strings.EqualFold(group, "Team 1") || strings.EqualFold(group, "Team 2") {
		return validationError("this name is reserved for team training")
	}
	collides := func(existing string) bool {
		return strings.EqualFold(existing, group) && (isNew || existing != group)
	}
	for _, d := range st.Divisions {
		if !isFreeMatchesDivision(st, d) && collides(d.Name) {
			return conflictError("a division already uses this name")
		}
	}
	for _, c := range st.Competitors {
		if collides(c.DivisionGroup) {
			return conflictError("a division already uses this name")
		}
	}
	return nil
}

// Prepare applies an organizer’s roster, timing, division, draw or late-placement decision
// using canonical tournament events.
func (s *Service) Prepare(id, action, req, name string, c PreparationCommand) (View, error) {
	if strings.TrimSpace(req) == "" {
		return View{}, validationError("missing request ID")
	}
	return s.change(id, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		courtID := l.courtID(st)
		switch action {
		case "register":
			return l.registerCompetitors(st, req, name, c)
		case "edit":
			return l.editCompetitor(st, req, name, c)
		case "prepare":
			return l.prepareDraw(st, courtID, req, c)
		case "absence":
			return l.applyWithdrawal(st, req, c)
		case "settings":
			return l.updateSettings(st, courtID, req, name, c)
		case "division-format":
			return l.updateDivisionFormat(st, courtID, req, c)
		case "division", "add-division":
			return l.upsertDivision(st, courtID, req, action == "add-division", c)
		case "timing":
			if err := c.Timing.Validate(); err != nil {
				return validationError(err.Error())
			}
			t := c.Timing
			return l.write("preparation/"+req, store.EventDraft{Type: core.TournamentSettingsChanged, Payload: core.TournamentSettings{Timing: &t}})
		case "late":
			return l.placeLate(st, req, c)
		default:
			return validationError("unknown preparation action")
		}
	})
}

func (l *local) registerCompetitors(st core.TournamentState, req, name string, c PreparationCommand) error {
	group := strings.TrimSpace(c.Group)
	if group == "" {
		return validationError("choose a division")
	}
	people := c.People
	if people != nil {
		if c.Names != nil || name != "" || c.Given != nil || c.Family != nil {
			return validationError("supply each name and its optional parts in the people list")
		}
	} else {
		names := c.Names
		if names == nil && name != "" {
			names = []string{name}
		}
		for _, n := range names {
			people = append(people, RegistrationPerson{Name: n, Given: c.Given, Family: c.Family})
		}
	}
	if len(people) == 0 {
		return validationError("enter at least one name")
	}
	for _, person := range people {
		if strings.TrimSpace(person.Name) == "" {
			return validationError("enter a name for every competitor")
		}
	}
	var writes []store.WriteRequest
	dojo := strings.TrimSpace(c.Dojo)
	var dojoID core.EntityID
	if dojo != "" {
		dojoID = stable(l.id, "dojo", dojo)
		if st.Dojos[dojoID].ID == "" {
			writes = append(writes, store.WriteRequest{
				ID:    "preparation/" + req + "/dojo",
				Draft: store.EventDraft{Type: core.DojoDefined, Payload: core.Dojo{ID: dojoID, Name: dojo}},
			})
		}
	}
	// Ensure the target division exists as a canonical Division if the organizer
	// registered directly into a new group name.
	if _, ok := findDivisionByName(st, group); !ok {
		if err := divisionNameCollides(st, group, true); err != nil {
			return err
		}
		writes = append(writes, store.WriteRequest{
			ID: "preparation/" + req + "/division",
			Draft: store.EventDraft{
				Type:    core.DivisionDefined,
				Payload: core.Division{ID: divisionID(l.id, group), CourtID: l.courtID(st), Name: group},
			},
		})
	}
	for i, person := range people {
		full := strings.TrimSpace(person.Name)
		comp := core.Competitor{
			ID:            stable(l.id, req, "person", fmt.Sprint(i)),
			DivisionGroup: group,
			DojoID:        dojoID,
			Name:          core.Name{Full: full, Nafuda: full},
		}
		if person.Given != nil {
			comp.Name.Given = strings.TrimSpace(*person.Given)
		}
		if person.Family != nil {
			comp.Name.Family = strings.TrimSpace(*person.Family)
		}
		writes = append(writes, store.WriteRequest{
			ID:    fmt.Sprintf("preparation/%s/person/%d", req, i),
			Draft: store.EventDraft{Type: core.CompetitorRegistered, Payload: comp},
		})
	}
	return l.writeBatch(writes)
}

func (l *local) editCompetitor(st core.TournamentState, req, name string, c PreparationCommand) error {
	if c.People != nil {
		return validationError("supply each name and its optional parts in the people list")
	}
	existing, ok := st.Competitors[c.EntrantID]
	if !ok {
		return notFoundError("competitor not found", nil)
	}
	full := strings.TrimSpace(name)
	group := strings.TrimSpace(c.Group)
	if full == "" || group == "" {
		return validationError("enter a name and division")
	}
	if c.Status != "ready" && c.Status != "waiting" && c.Status != "withdrawn" {
		return validationError("choose an attendance status")
	}
	applied, retry, err := l.db.AppliedRequest("preparation/" + req)
	if err != nil {
		return err
	}
	var writes []store.WriteRequest
	dojo := strings.TrimSpace(c.Dojo)
	var dojoID core.EntityID
	if dojo != "" {
		dojoID = stable(l.id, "dojo", dojo)
		if st.Dojos[dojoID].ID == "" {
			writes = append(writes, store.WriteRequest{
				ID:    "preparation/" + req + "/dojo",
				Draft: store.EventDraft{Type: core.DojoDefined, Payload: core.Dojo{ID: dojoID, Name: dojo}},
			})
		}
	}
	if _, divExists := findDivisionByName(st, group); !divExists {
		if err := divisionNameCollides(st, group, true); err != nil {
			return err
		}
		writes = append(writes, store.WriteRequest{
			ID: "preparation/" + req + "/division",
			Draft: store.EventDraft{
				Type:    core.DivisionDefined,
				Payload: core.Division{ID: divisionID(l.id, group), CourtID: l.courtID(st), Name: group},
			},
		})
	} else if !retry {
		if existingDiv, _ := findDivisionByName(st, group); existingDiv.Team {
			return validationError("this name is reserved for team training")
		}
	}
	notReady := c.Status == "waiting"
	withdrawn := c.Status == "withdrawn"
	patch := core.CompetitorPatch{
		CompetitorID:  c.EntrantID,
		Full:          &full,
		DivisionGroup: &group,
		DojoID:        &dojoID,
		NotReady:      &notReady,
		Withdrawn:     &withdrawn,
	}
	includeNafuda := existing.Name.Nafuda == "" || existing.Name.Nafuda == existing.Name.Full
	if retry {
		var orig core.CompetitorPatch
		if err := json.Unmarshal(applied.Payload, &orig); err == nil {
			includeNafuda = orig.Nafuda != nil
		}
	}
	if includeNafuda {
		nafuda := full
		patch.Nafuda = &nafuda
	}
	if c.Given != nil {
		g := strings.TrimSpace(*c.Given)
		patch.Given = &g
	}
	if c.Family != nil {
		f := strings.TrimSpace(*c.Family)
		patch.Family = &f
	}
	writes = append(writes, store.WriteRequest{
		ID:    "preparation/" + req,
		Draft: store.EventDraft{Type: core.CompetitorEdited, Payload: patch},
	})
	return l.writeBatch(writes)
}

func (l *local) prepareDraw(st core.TournamentState, courtID core.EntityID, req string, c PreparationCommand) error {
	group := strings.TrimSpace(c.Group)
	if group == "" {
		return validationError("choose a division")
	}
	if c.Format != "round-robin" && c.Format != "single" && c.Format != "opening-split" && c.Format != "team" {
		return validationError("unknown draw format")
	}
	if c.Format != "team" && len(c.WhiteLine) > 0 {
		return validationError("unexpected team lineup")
	}

	// Retry idempotency: inspect the canonical applied stage event if present.
	appliedStage, retry, err := l.db.AppliedRequest("preparation/" + req + "/stage/0")
	if err != nil {
		return err
	}

	var div core.Division
	divExists := false
	if existing, ok := findDivisionByName(st, group); ok {
		div = existing
		divExists = true
	} else {
		div = core.Division{ID: divisionID(l.id, group), CourtID: courtID, Name: group, Team: c.Format == "team", PlannedFormat: c.Format}
	}
	if !retry {
		if c.Format == "team" && divExists && !div.Team && div.PlannedFormat != "" && div.PlannedFormat != "team" {
			return conflictError("cannot prepare a team encounter in an individual division")
		}
		if c.Format != "team" {
			if divExists && div.Team {
				return validationError("this name is reserved for team training")
			}
			if !divExists {
				if err := divisionNameCollides(st, group, true); err != nil {
					return err
				}
			}
		}
		if len(divisionStages(st, div.ID)) > 0 {
			return conflictError("this group already has a prepared draw")
		}
	}

	var origStage core.Stage
	if retry {
		if err := json.Unmarshal(appliedStage.Payload, &origStage); err != nil {
			return err
		}
		_, hasSecondStage, err := l.db.AppliedRequest("preparation/" + req + "/stage/1")
		if err != nil {
			return err
		}
		wantKind := core.Elimination
		switch c.Format {
		case "round-robin":
			wantKind = core.RoundRobin
		case "team":
			wantKind = core.TeamActivity
		}
		if origStage.Name != group || origStage.Kind != wantKind || (c.Format == "opening-split") != hasSecondStage {
			return wrapCode(CodeConflict, store.ErrRequestConflict.Error(), store.ErrRequestConflict)
		}
	}

	var entrants []core.EntityID
	if c.Format == "team" {
		if len(c.RedLine) != 5 || len(c.WhiteLine) != 5 {
			return validationError("select five players per side")
		}
		for _, w := range c.WhiteLine {
			if slices.Contains(c.RedLine, w) {
				return validationError("a competitor can appear on only one side of an encounter")
			}
		}
		entrants = c.RedLine
	} else {
		entrants = c.Entrants
		if len(entrants) == 0 {
			if retry {
				entrants = origStage.CompetitorIDs
			} else {
				for _, p := range st.Competitors {
					if p.DivisionGroup == group && !p.Withdrawn {
						entrants = append(entrants, p.ID)
					}
				}
				slices.SortFunc(entrants, func(a, b core.EntityID) int {
					return cmp.Or(cmp.Compare(st.Competitors[a].RegistrationOrder, st.Competitors[b].RegistrationOrder), cmp.Compare(a, b))
				})
			}
		}
		if len(entrants) < 2 {
			return validationError("activity needs at least two registered entrants")
		}
		seen := make(map[core.EntityID]bool, len(entrants))
		for _, eid := range entrants {
			if seen[eid] {
				return validationError("duplicate entrant in draw")
			}
			seen[eid] = true
		}
	}
	if !retry {
		for _, eid := range append(slices.Clone(entrants), c.WhiteLine...) {
			comp := st.Competitors[eid]
			if comp.ID == "" || comp.Withdrawn {
				return validationError("withdrawn or unknown entrant in activity")
			}
		}
	}

	var writes []store.WriteRequest
	tieHikiwake := &core.TiePolicy{AllowHikiwake: true, AfterEncho: core.OutcomeHikiwake}
	if !retry {
		if !divExists {
			if c.Format == "round-robin" || c.Format == "team" {
				div.Rules.Tie = tieHikiwake
			}
			writes = append(writes, store.WriteRequest{
				ID:    "preparation/" + req + "/division",
				Draft: store.EventDraft{Type: core.DivisionDefined, Payload: div},
			})
		} else {
			needRuleChange := false
			change := core.DivisionRuleChange{DivisionID: div.ID}
			if div.PlannedFormat != c.Format {
				f := c.Format
				change.PlannedFormat = &f
				needRuleChange = true
			}
			if (c.Format == "round-robin" || c.Format == "team") && div.Rules.Tie == nil {
				rules := div.Rules
				rules.Tie = tieHikiwake
				change.Rules = &rules
				needRuleChange = true
			}
			if needRuleChange {
				writes = append(writes, store.WriteRequest{
					ID:    "preparation/" + req + "/div-rules",
					Draft: store.EventDraft{Type: core.DivisionRulesChanged, Payload: change},
				})
			}
		}
	}

	var stages []core.Stage
	var pools []core.Pool
	var matches []core.MatchDefinition
	var schedule []core.ScheduledMatchDefinition

	mainStageID := core.DrawEntityID(div.ID, "main", 0, 0)
	switch c.Format {
	case "round-robin":
		stages = append(stages, core.Stage{ID: mainStageID, DivisionID: div.ID, Name: group, Kind: core.RoundRobin, CompetitorIDs: slices.Clone(entrants)})
		pool := core.Pool{ID: core.DrawEntityID(mainStageID, "pool", 0, 0), StageID: mainStageID, CourtID: courtID, CompetitorIDs: slices.Clone(entrants)}
		pools = append(pools, pool)
		matches = append(matches, core.PoolDrawMatchDefs(pool)...)
	case "single":
		stages = append(stages, core.Stage{ID: mainStageID, DivisionID: div.ID, Name: group, Kind: core.Elimination, CompetitorIDs: slices.Clone(entrants)})
		schedule = append(schedule, core.EliminationDrawMatches(mainStageID, courtID, entrants)...)
	case "team":
		var unique []core.EntityID
		for _, eid := range append(slices.Clone(c.RedLine), c.WhiteLine...) {
			if !slices.Contains(unique, eid) {
				unique = append(unique, eid)
			}
		}
		stages = append(stages, core.Stage{ID: mainStageID, DivisionID: div.ID, Name: group, Kind: core.TeamActivity, CompetitorIDs: unique})
		for i := range 5 {
			mid := core.DrawEntityID(mainStageID, "match", 1, i+1)
			schedule = append(schedule, core.ScheduledMatchDefinition{
				ID: mid, StageID: mainStageID, CourtID: courtID, Round: 1, Position: i + 1,
				Red: core.ScheduleSlot{CompetitorID: c.RedLine[i]}, White: core.ScheduleSlot{CompetitorID: c.WhiteLine[i]},
			})
		}
	case "opening-split":
		plan := core.OpeningSplitPlan(div.ID, courtID, group, "Consolation", "Opening pool", entrants)
		stages = plan.Stages
		pools = plan.Pools
		matches = plan.Matches
		schedule = plan.Schedule
	}

	for i, stg := range stages {
		writes = append(writes, store.WriteRequest{
			ID:    fmt.Sprintf("preparation/%s/stage/%d", req, i),
			Draft: store.EventDraft{Type: core.StageDefined, Payload: stg},
		})
	}
	for i, pool := range pools {
		writes = append(writes, store.WriteRequest{
			ID:    fmt.Sprintf("preparation/%s/pool/%d", req, i),
			Draft: store.EventDraft{Type: core.PoolDefined, Payload: pool},
		})
	}
	for i, m := range matches {
		writes = append(writes, store.WriteRequest{
			ID:    fmt.Sprintf("preparation/%s/match/%d", req, i),
			Draft: store.EventDraft{Type: core.MatchDefined, Payload: m},
		})
	}
	for i, sm := range schedule {
		writes = append(writes, store.WriteRequest{
			ID:    fmt.Sprintf("preparation/%s/sched/%d", req, i),
			Draft: store.EventDraft{Type: core.ScheduledMatchDefined, Payload: sm},
		})
	}
	return l.writeBatch(writes)
}

func (l *local) applyWithdrawal(st core.TournamentState, req string, c PreparationCommand) error {
	div, ok := findDivisionByName(st, strings.TrimSpace(c.Group))
	divID := divisionID(l.id, strings.TrimSpace(c.Group))
	if ok {
		divID = div.ID
	}
	return l.write("preparation/"+req, store.EventDraft{
		Type: core.WithdrawalRevised,
		Payload: core.WithdrawalRevision{
			DivisionID:   divID,
			CompetitorID: c.EntrantID,
			MatchIDs:     c.IDs,
		},
	})
}

func (l *local) updateSettings(st core.TournamentState, courtID core.EntityID, req, name string, c PreparationCommand) error {
	trimmedName := strings.TrimSpace(name)
	trimmedCourt := strings.TrimSpace(c.Court)
	if trimmedName == "" || trimmedCourt == "" || st.Courts[courtID].ID == "" {
		return validationError("enter a session name, date and court")
	}
	if _, err := time.Parse(time.DateOnly, c.Date); err != nil {
		return validationError("enter a session name, date and court")
	}
	disp := core.DisplayPreferences{NameOrder: c.NameOrder, MarkNotation: c.MarkNotation}
	if err := disp.Validate(); err != nil {
		return validationError(err.Error())
	}
	attrPolicy := core.AttributionPolicy(c.AttributionPolicy)
	if err := attrPolicy.Validate(); err != nil {
		return validationError(err.Error())
	}
	if err := c.Timing.Validate(); err != nil {
		return validationError(err.Error())
	}
	retry, err := l.hasAppliedRequest("preparation/" + req + "/settings")
	if err != nil {
		return err
	}
	if !retry && c.ExpectedSettings != nil {
		curDate := st.Tournament.Date
		if curDate == "" {
			curDate = datePrefix(l.date)
		}
		current := SettingsSnapshot{
			Name:   st.Tournament.Name,
			Date:   curDate,
			Court:  st.Courts[courtID].Name,
			Timing: st.Timing(),
		}
		eff := st.Display()
		if c.ExpectedSettings.NameOrder != "" || c.NameOrder != "" {
			current.NameOrder = eff.NameOrder
		}
		if c.ExpectedSettings.MarkNotation != "" || c.MarkNotation != "" {
			current.MarkNotation = eff.MarkNotation
		}
		if c.ExpectedSettings.AttributionPolicy != "" || c.AttributionPolicy != "" {
			current.AttributionPolicy = string(st.Attribution())
		}
		if *c.ExpectedSettings != current {
			return staleError("settings changed in another window; reload the page and reopen Session settings")
		}
	}
	t := c.Timing
	settings := core.TournamentSettings{
		Name:   &trimmedName,
		Date:   &c.Date,
		Timing: &t,
	}
	if disp.NameOrder != "" || disp.MarkNotation != "" {
		settings.Display = &disp
	}
	if attrPolicy != "" {
		settings.AttributionPolicy = &attrPolicy
	}
	writes := []store.WriteRequest{
		{ID: "preparation/" + req + "/settings", Draft: store.EventDraft{Type: core.TournamentSettingsChanged, Payload: settings}},
		{ID: "preparation/" + req + "/court", Draft: store.EventDraft{Type: core.CourtRenamed, Payload: core.CourtRename{CourtID: courtID, Name: trimmedCourt}}},
	}
	return l.writeBatch(writes)
}

func (l *local) updateDivisionFormat(st core.TournamentState, courtID core.EntityID, req string, c PreparationCommand) error {
	group := strings.TrimSpace(c.Group)
	if group == "" {
		return validationError("enter a division name")
	}
	if c.Format != "round-robin" && c.Format != "opening-split" && c.Format != "single" {
		return validationError("choose an individual draw format")
	}
	applied, retry, err := l.db.AppliedRequest("preparation/" + req)
	if err != nil {
		return err
	}
	if retry && applied.Type == core.DivisionDefined {
		return l.write("preparation/"+req, store.EventDraft{
			Type:    core.DivisionDefined,
			Payload: core.Division{ID: divisionID(l.id, group), CourtID: courtID, Name: group, PlannedFormat: c.Format},
		})
	}
	div, exists := findDivisionByName(st, group)
	if !exists {
		if !retry {
			if err := divisionNameCollides(st, group, true); err != nil {
				return err
			}
		}
		return l.write("preparation/"+req, store.EventDraft{
			Type:    core.DivisionDefined,
			Payload: core.Division{ID: divisionID(l.id, group), CourtID: courtID, Name: group, PlannedFormat: c.Format},
		})
	}
	if !retry && len(divisionStages(st, div.ID)) > 0 {
		return conflictError("this division already has a draw")
	}
	f := c.Format
	return l.write("preparation/"+req, store.EventDraft{
		Type:    core.DivisionRulesChanged,
		Payload: core.DivisionRuleChange{DivisionID: div.ID, PlannedFormat: &f},
	})
}

func (l *local) upsertDivision(st core.TournamentState, courtID core.EntityID, req string, isNew bool, c PreparationCommand) error {
	group := strings.TrimSpace(c.Group)
	if group == "" || group != c.Group || c.Minutes < 0 || c.Minutes > 1440 {
		return validationError("enter a division name and valid duration")
	}
	applied, retry, err := l.db.AppliedRequest("preparation/" + req)
	if err != nil {
		return err
	}
	if retry && applied.Type == core.DivisionDefined {
		d := core.Division{ID: divisionID(l.id, group), CourtID: courtID, Name: group}
		if c.Minutes > 0 {
			sec := c.Minutes * 60
			d.Rules.DurationSeconds = &sec
		}
		return l.write("preparation/"+req, store.EventDraft{Type: core.DivisionDefined, Payload: d})
	}
	if !retry {
		if err := divisionNameCollides(st, group, isNew); err != nil {
			return err
		}
	}
	div, exists := findDivisionByName(st, group)
	if isNew || !exists {
		d := core.Division{ID: divisionID(l.id, group), CourtID: courtID, Name: group}
		if c.Minutes > 0 {
			sec := c.Minutes * 60
			d.Rules.DurationSeconds = &sec
		}
		return l.write("preparation/"+req, store.EventDraft{Type: core.DivisionDefined, Payload: d})
	}
	rules := div.Rules
	if retry && applied.Type == core.DivisionRulesChanged {
		var orig core.DivisionRuleChange
		if err := json.Unmarshal(applied.Payload, &orig); err == nil && orig.Rules != nil {
			rules = *orig.Rules
		}
	}
	if c.Minutes > 0 {
		sec := c.Minutes * 60
		rules.DurationSeconds = &sec
	} else {
		rules.DurationSeconds = nil
	}
	return l.write("preparation/"+req, store.EventDraft{
		Type:    core.DivisionRulesChanged,
		Payload: core.DivisionRuleChange{DivisionID: div.ID, Rules: &rules},
	})
}

func (l *local) placeLate(st core.TournamentState, req string, c PreparationCommand) error {
	o := c.Option.LateOption
	if o.CompetitorID != c.EntrantID {
		return validationError("placement belongs to another entrant")
	}
	p := core.LatePlacement{LateOption: o}
	n := 0
	switch o.Kind {
	case core.LatePool:
		n = len(st.Pools[o.PoolID].CompetitorIDs)
		for _, prior := range st.LatePlacements {
			if prior.LateOption == o {
				n = len(prior.NewMatchIDs)
				break
			}
		}
	case core.LatePlayIn:
		n = 1
	case core.LateFriendly:
		n = 1
		p.DestinationID = stable(l.id, "friendly", string(st.Stages[o.StageID].DivisionID))
		p.FriendlyOpponentID = c.OpponentID
	case core.LateConsolation:
		for _, sid := range slices.Sorted(maps.Keys(st.Stages)) {
			stage := st.Stages[sid]
			if stage.ConsolationOf == o.StageID {
				p.DestinationID = stage.ID
				break
			}
		}
	case core.LateBye:
	case core.LateNewPool:
		return validationError("choose a placement for this entrant")
	default:
		return validationError("choose a placement")
	}
	for i := range n {
		p.NewMatchIDs = append(p.NewMatchIDs, stable(l.id, req, "late", fmt.Sprint(i)))
	}
	return l.write("preparation/"+req, store.EventDraft{Type: core.LateArrivalPlaced, Payload: p})
}
