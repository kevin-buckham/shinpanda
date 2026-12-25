package session

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

// RegistrationPerson preserves one reviewed display name, optional name parts,
// and optional per-row dojo and division (used for multi-column spreadsheet/CSV imports).
type RegistrationPerson struct {
	Name   string  `json:"name"`
	Given  *string `json:"given,omitempty"`
	Family *string `json:"family,omitempty"`
	Dojo   string  `json:"dojo,omitempty"`
	Group  string  `json:"group,omitempty"`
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
	TiePreset         string               `json:"tiePreset,omitempty"`
	OrderMode         string               `json:"orderMode,omitempty"`
	Seed              uint64               `json:"seed,omitempty"`
	ActiveDivision    string               `json:"activeDivision,omitempty"`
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

// DrawPreviewPair summarizes one opening pairing or pool in a draw preview.
type DrawPreviewPair struct {
	Label    string `json:"label"`
	Red      string `json:"red"`
	White    string `json:"white"`
	SameDojo bool   `json:"sameDojo,omitempty"`
}

// DrawPreview shows the exact pairings and dojo-separation count before generating matches.
type DrawPreview struct {
	Group         string            `json:"group"`
	Format        string            `json:"format"`
	OrderMode     string            `json:"orderMode"`
	Seed          uint64            `json:"seed"`
	EntrantCount  int               `json:"entrantCount"`
	MatchCount    int               `json:"matchCount"`
	SameDojoPairs int               `json:"sameDojoPairs"`
	Entrants      []core.EntityID   `json:"entrants"`
	Pairs         []DrawPreviewPair `json:"pairs"`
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
		case "discard-draw":
			return l.discardDraw(st, req, c)
		case "active-division":
			return l.setActiveDivision(st, req, c)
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

func resolveExistingDojo(st core.TournamentState, raw string) (string, core.EntityID, bool) {
	if raw == "" {
		return "", "", false
	}
	ids := slices.Sorted(maps.Keys(st.Dojos))
	for _, id := range ids {
		d := st.Dojos[id]
		if d.Name == raw {
			return d.Name, id, true
		}
	}
	for _, id := range ids {
		d := st.Dojos[id]
		if strings.EqualFold(d.Name, raw) {
			return d.Name, id, true
		}
	}
	return "", "", false
}

func (l *local) registerCompetitors(st core.TournamentState, req, name string, c PreparationCommand) error {
	defaultGroup := strings.TrimSpace(c.Group)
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

	// Build case-insensitive lookups for existing divisions and dojos so
	// CSV/spreadsheet imports ("juniors", "uvic") reuse canonical names cleanly.
	existingDivisions := map[string]string{}
	for _, d := range st.Divisions {
		if !isFreeMatchesDivision(st, d) {
			existingDivisions[strings.ToLower(d.Name)] = d.Name
		}
	}
	for _, comp := range st.Competitors {
		if comp.DivisionGroup != "" {
			key := strings.ToLower(comp.DivisionGroup)
			if _, ok := existingDivisions[key]; !ok {
				existingDivisions[key] = comp.DivisionGroup
			}
		}
	}
	defaultDojo := strings.TrimSpace(c.Dojo)
	type resolvedPerson struct {
		person RegistrationPerson
		full   string
		group  string
		dojo   string
		dojoID core.EntityID
	}
	resolved := make([]resolvedPerson, 0, len(people))
	newDivisions := map[string]string{} // lowercase -> canonical name in batch
	var newDivisionOrder []string
	batchDojos := map[string]string{} // lowercase -> canonical dojo name in batch
	newDojos := map[string]core.EntityID{}
	var newDojoOrder []string

	for _, person := range people {
		full := strings.TrimSpace(person.Name)
		if full == "" {
			return validationError("enter a name for every competitor")
		}
		rawGroup := strings.TrimSpace(person.Group)
		if rawGroup == "" {
			rawGroup = defaultGroup
		}
		if rawGroup == "" {
			return validationError("choose a division")
		}
		lowerGroup := strings.ToLower(rawGroup)
		if strings.EqualFold(rawGroup, "Team 1") || strings.EqualFold(rawGroup, "Team 2") {
			return validationError("this name is reserved for team training")
		}
		canonGroup := rawGroup
		if existing, ok := existingDivisions[lowerGroup]; ok {
			canonGroup = existing
		} else if pending, ok := newDivisions[lowerGroup]; ok {
			canonGroup = pending
		} else {
			if _, ok := findDivisionByName(st, rawGroup); !ok {
				if err := divisionNameCollides(st, rawGroup, true); err != nil {
					return err
				}
			}
			newDivisions[lowerGroup] = rawGroup
			newDivisionOrder = append(newDivisionOrder, rawGroup)
		}

		rawDojo := strings.TrimSpace(person.Dojo)
		if rawDojo == "" {
			rawDojo = defaultDojo
		}
		dojo := rawDojo
		var dojoID core.EntityID
		if rawDojo != "" {
			lowerDojo := strings.ToLower(rawDojo)
			if existingName, existingID, ok := resolveExistingDojo(st, rawDojo); ok {
				dojo = existingName
				dojoID = existingID
			} else if pending, ok := batchDojos[lowerDojo]; ok {
				dojo = pending
				dojoID = newDojos[pending]
			} else {
				batchDojos[lowerDojo] = rawDojo
				dojoID = stable(l.id, "dojo", dojo)
				newDojos[dojo] = dojoID
				newDojoOrder = append(newDojoOrder, dojo)
			}
		}
		resolved = append(resolved, resolvedPerson{
			person: person,
			full:   full,
			group:  canonGroup,
			dojo:   dojo,
			dojoID: dojoID,
		})
	}

	var writes []store.WriteRequest
	for i, dojo := range newDojoOrder {
		dojoID := newDojos[dojo]
		reqKey := "preparation/" + req + "/dojo"
		if i > 0 {
			reqKey = fmt.Sprintf("preparation/%s/dojo/%d", req, i)
		}
		writes = append(writes, store.WriteRequest{
			ID:    reqKey,
			Draft: store.EventDraft{Type: core.DojoDefined, Payload: core.Dojo{ID: dojoID, Name: dojo}},
		})
	}
	for i, divName := range newDivisionOrder {
		reqKey := "preparation/" + req + "/division"
		if i > 0 {
			reqKey = fmt.Sprintf("preparation/%s/division/%d", req, i)
		}
		writes = append(writes, store.WriteRequest{
			ID: reqKey,
			Draft: store.EventDraft{
				Type:    core.DivisionDefined,
				Payload: core.Division{ID: divisionID(l.id, divName), CourtID: l.courtID(st), Name: divName},
			},
		})
	}
	for i, item := range resolved {
		comp := core.Competitor{
			ID:            stable(l.id, req, "person", fmt.Sprint(i)),
			DivisionGroup: item.group,
			DojoID:        item.dojoID,
			Name:          core.Name{Full: item.full, Nafuda: item.full},
		}
		if item.person.Given != nil {
			comp.Name.Given = strings.TrimSpace(*item.person.Given)
		}
		if item.person.Family != nil {
			comp.Name.Family = strings.TrimSpace(*item.person.Family)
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
	applied, retry, err := l.db.AppliedRequestFor(l.device, "preparation/"+req)
	if err != nil {
		return err
	}
	var writes []store.WriteRequest
	dojo := strings.TrimSpace(c.Dojo)
	var dojoID core.EntityID
	if dojo != "" {
		if existingName, existingID, ok := resolveExistingDojo(st, dojo); ok {
			dojo = existingName
			dojoID = existingID
		} else {
			dojoID = stable(l.id, "dojo", dojo)
			if st.Dojos[dojoID].ID == "" {
				writes = append(writes, store.WriteRequest{
					ID:    "preparation/" + req + "/dojo",
					Draft: store.EventDraft{Type: core.DojoDefined, Payload: core.Dojo{ID: dojoID, Name: dojo}},
				})
			}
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
		CompetitorID: c.EntrantID,
	}
	if retry {
		var orig core.CompetitorPatch
		if err := json.Unmarshal(applied.Payload, &orig); err == nil {
			patch = orig
		}
	} else {
		if full != existing.Name.Full {
			patch.Full = &full
			if existing.Name.Nafuda == "" || existing.Name.Nafuda == existing.Name.Full {
				nafuda := full
				patch.Nafuda = &nafuda
			}
		}
		if group != existing.DivisionGroup {
			patch.DivisionGroup = &group
		}
		if dojoID != existing.DojoID {
			patch.DojoID = &dojoID
		}
		if notReady != existing.NotReady {
			patch.NotReady = &notReady
		}
		if withdrawn != existing.Withdrawn {
			patch.Withdrawn = &withdrawn
		}
		if c.Given != nil {
			g := strings.TrimSpace(*c.Given)
			if g != existing.Name.Given {
				patch.Given = &g
			}
		}
		if c.Family != nil {
			f := strings.TrimSpace(*c.Family)
			if f != existing.Name.Family {
				patch.Family = &f
			}
		}
		// If nothing actually changed, send Full so the patch remains a valid no-op event.
		if patch.Full == nil && patch.Nafuda == nil && patch.DivisionGroup == nil && patch.DojoID == nil && patch.NotReady == nil && patch.Withdrawn == nil && patch.Given == nil && patch.Family == nil {
			patch.Full = &full
		}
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
	appliedStage, retry, err := l.db.AppliedRequestFor(l.device, "preparation/"+req+"/stage/0")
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
		_, hasSecondStage, err := l.db.AppliedRequestFor(l.device, "preparation/"+req+"/stage/1")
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
				if c.OrderMode == "shuffle" && len(entrants) >= 2 {
					poolsArg := 0
					if c.Format == "opening-split" {
						poolsArg = -1
					}
					ordered, err := st.PreviewDrawOrder(entrants, c.Seed, nil, poolsArg)
					if err != nil {
						return err
					}
					entrants = ordered
				}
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
		stage := core.Stage{ID: mainStageID, DivisionID: div.ID, Name: group, Kind: core.RoundRobin, CompetitorIDs: slices.Clone(entrants)}
		if div.Rules.Tie == nil {
			stage.Rules.Tie = tieHikiwake
		}
		stages = append(stages, stage)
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
		stage := core.Stage{ID: mainStageID, DivisionID: div.ID, Name: group, Kind: core.TeamActivity, CompetitorIDs: unique}
		if div.Rules.Tie == nil {
			stage.Rules.Tie = tieHikiwake
		}
		stages = append(stages, stage)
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

	codePrefix := divisionCodePrefix(st, div.ID, group)
	nextNum := 1
	assignCode := func() string {
		code := fmt.Sprintf("%s-%d", codePrefix, nextNum)
		nextNum++
		return code
	}
	for i := range matches {
		matches[i].MatchCode = assignCode()
	}
	for i := range schedule {
		if schedule[i].Red.Bye || schedule[i].White.Bye {
			continue
		}
		schedule[i].MatchCode = assignCode()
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
	disp := core.DisplayPreferences{NameOrder: c.NameOrder, MarkNotation: c.MarkNotation, CircleRule: c.CircleRule}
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
		if c.ExpectedSettings.CircleRule != "" || c.CircleRule != "" {
			current.CircleRule = eff.CircleRule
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
	if disp.NameOrder != "" || disp.MarkNotation != "" || disp.CircleRule != "" {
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
	applied, retry, err := l.db.AppliedRequestFor(l.device, "preparation/"+req)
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
	applied, retry, err := l.db.AppliedRequestFor(l.device, "preparation/"+req)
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
		if tie, err := tiePolicyFromPreset(c.TiePreset); err != nil {
			return err
		} else if tie != nil {
			d.Rules.Tie = tie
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
	if tie, err := tiePolicyFromPreset(c.TiePreset); err != nil {
		return err
	} else if tie != nil {
		rules.Tie = tie
	}
	return l.write("preparation/"+req, store.EventDraft{
		Type:    core.DivisionRulesChanged,
		Payload: core.DivisionRuleChange{DivisionID: div.ID, Rules: &rules},
	})
}

func tiePolicyFromPreset(preset string) (*core.TiePolicy, error) {
	switch strings.TrimSpace(preset) {
	case "":
		return nil, nil
	case "draw":
		return &core.TiePolicy{AllowHikiwake: true, EnchoLimit: 0, AfterEncho: core.OutcomeHikiwake}, nil
	case "encho-hantei":
		return &core.TiePolicy{AllowHikiwake: false, EnchoLimit: 1, EnchoSeconds: 120, AfterEncho: core.OutcomeHantei}, nil
	case "encho-unlimited":
		return &core.TiePolicy{AllowHikiwake: false, EnchoLimit: -1, EnchoSeconds: 180}, nil
	default:
		return nil, validationError("choose a valid tie rule preset")
	}
}

func parseCodeParts(code string) (string, int) {
	if i := strings.LastIndexByte(code, '-'); i > 0 && i+1 < len(code) {
		var n int
		if _, err := fmt.Sscanf(code[i+1:], "%d", &n); err == nil && n > 0 {
			return code[:i], n
		}
	}
	return "", 0
}

func divisionCodePrefix(st core.TournamentState, divID core.EntityID, name string) string {
	// Keep an existing prefix if this division already has coded bouts.
	for _, m := range st.Matches {
		if st.Stages[m.StageID].DivisionID == divID && m.MatchCode != "" {
			if p, _ := parseCodeParts(m.MatchCode); p != "" {
				return p
			}
		}
	}
	for _, sm := range st.Schedule {
		if st.Stages[sm.StageID].DivisionID == divID && sm.MatchCode != "" {
			if p, _ := parseCodeParts(sm.MatchCode); p != "" {
				return p
			}
		}
	}
	used := map[string]bool{}
	for _, m := range st.Matches {
		if st.Stages[m.StageID].DivisionID != divID && m.MatchCode != "" {
			if p, _ := parseCodeParts(m.MatchCode); p != "" {
				used[p] = true
			}
		}
	}
	for _, sm := range st.Schedule {
		if st.Stages[sm.StageID].DivisionID != divID && sm.MatchCode != "" {
			if p, _ := parseCodeParts(sm.MatchCode); p != "" {
				used[p] = true
			}
		}
	}
	clean := func(s string) string {
		var b strings.Builder
		for _, r := range strings.ToUpper(strings.TrimSpace(s)) {
			if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	words := strings.Fields(name)
	var initials strings.Builder
	for _, w := range words {
		if cw := clean(w); cw != "" {
			initials.WriteByte(cw[0])
		}
	}
	raw := clean(name)
	var candidates []string
	if raw != "" {
		candidates = append(candidates, raw[:1])
	}
	if ini := initials.String(); len(ini) >= 2 {
		candidates = append(candidates, ini[:min(3, len(ini))])
	}
	if len(raw) >= 2 {
		candidates = append(candidates, raw[:2])
	}
	if len(raw) >= 3 {
		candidates = append(candidates, raw[:3])
	}
	for _, cand := range candidates {
		if !used[cand] {
			return cand
		}
	}
	base := "D"
	if raw != "" {
		base = raw[:1]
	}
	for i := 1; ; i++ {
		cand := fmt.Sprintf("%s%d", base, i)
		if !used[cand] {
			return cand
		}
	}
}

func nextDivisionMatchCodeNumber(st core.TournamentState, divID core.EntityID) int {
	maxNum := 0
	for _, m := range st.Matches {
		if st.Stages[m.StageID].DivisionID == divID && st.Stages[m.StageID].Kind != core.FreeMatches {
			if _, n := parseCodeParts(m.MatchCode); n > maxNum {
				maxNum = n
			}
		}
	}
	for _, sm := range st.Schedule {
		if st.Stages[sm.StageID].DivisionID == divID {
			if _, n := parseCodeParts(sm.MatchCode); n > maxNum {
				maxNum = n
			}
		}
	}
	return maxNum + 1
}

func (l *local) discardDraw(st core.TournamentState, req string, c PreparationCommand) error {
	group := strings.TrimSpace(c.Group)
	div, ok := findDivisionByName(st, group)
	if !ok {
		return notFoundError("division not found", nil)
	}
	return l.write("preparation/"+req, store.EventDraft{
		Type:    core.DrawDiscarded,
		Payload: core.DrawDiscard{DivisionID: div.ID},
	})
}

func (l *local) setActiveDivision(st core.TournamentState, req string, c PreparationCommand) error {
	val := core.EntityID(strings.TrimSpace(c.ActiveDivision))
	if val != "" && st.Divisions[val].ID == "" {
		if d, ok := findDivisionByName(st, string(val)); ok {
			val = d.ID
		} else {
			return notFoundError("division not found", nil)
		}
	}
	return l.write("preparation/"+req, store.EventDraft{
		Type:    core.TournamentSettingsChanged,
		Payload: core.TournamentSettings{ActiveDivision: &val},
	})
}

// PreviewDraw computes a read-only preview of matchups and same-dojo pairs before generating a draw.
func (s *Service) PreviewDraw(id, group, format, orderMode string, seed uint64) (DrawPreview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return DrawPreview{}, errors.New("session service is closed")
	}
	rtx, err := s.beginCatalogRead()
	if err != nil {
		return DrawPreview{}, err
	}
	l, err := s.openLocked(rtx, id, false, CreateOptions{})
	_ = rtx.Rollback()
	if err != nil {
		return DrawPreview{}, err
	}
	st, err := l.state()
	if err != nil {
		return DrawPreview{}, err
	}
	group = strings.TrimSpace(group)
	if format == "" {
		if d, ok := findDivisionByName(st, group); ok && d.PlannedFormat != "" {
			format = d.PlannedFormat
		} else {
			format = "single"
		}
	}
	if orderMode == "" {
		orderMode = "shuffle"
	}
	var entrants []core.EntityID
	for _, p := range st.Competitors {
		if p.DivisionGroup == group && !p.Withdrawn {
			entrants = append(entrants, p.ID)
		}
	}
	slices.SortFunc(entrants, func(a, b core.EntityID) int {
		return cmp.Or(cmp.Compare(st.Competitors[a].RegistrationOrder, st.Competitors[b].RegistrationOrder), cmp.Compare(a, b))
	})
	if len(entrants) < 2 {
		return DrawPreview{}, validationError("add at least two competitors before generating matches")
	}
	if orderMode == "shuffle" {
		poolsArg := 0
		if format == "opening-split" {
			poolsArg = -1
		}
		ordered, err := st.PreviewDrawOrder(entrants, seed, nil, poolsArg)
		if err != nil {
			return DrawPreview{}, err
		}
		entrants = ordered
	}
	_, labels := rosterFor(st, activeInjuryHolds(st))
	labelWithDojo := func(eid core.EntityID) string {
		if eid == "" {
			return "Bye"
		}
		name := labels[eid]
		if dojo := st.Dojos[st.Competitors[eid].DojoID].Name; dojo != "" && !strings.Contains(name, dojo) {
			name += " (" + dojo + ")"
		}
		return name
	}
	sameDojo := func(a, b core.EntityID) bool {
		if a == "" || b == "" {
			return false
		}
		da, db := st.Competitors[a].DojoID, st.Competitors[b].DojoID
		return da != "" && da == db
	}
	out := DrawPreview{
		Group:         group,
		Format:        format,
		OrderMode:     orderMode,
		Seed:          seed,
		EntrantCount:  len(entrants),
		SameDojoPairs: st.SameDojoOpeningPairs(entrants, format),
		Entrants:      entrants,
	}
	dummyStage := core.EntityID("00000000-0000-4000-8000-000000000001")
	dummyCourt := l.courtID(st)
	switch format {
	case "round-robin":
		pool := core.Pool{ID: dummyStage, StageID: dummyStage, CourtID: dummyCourt, CompetitorIDs: entrants}
		bouts := core.PoolDrawMatchDefs(pool)
		out.MatchCount = len(bouts)
		for i, b := range bouts {
			if i >= 10 {
				break
			}
			out.Pairs = append(out.Pairs, DrawPreviewPair{
				Label:    fmt.Sprintf("Match %d", i+1),
				Red:      labelWithDojo(b.RedID),
				White:    labelWithDojo(b.WhiteID),
				SameDojo: sameDojo(b.RedID, b.WhiteID),
			})
		}
	case "single":
		sched := core.EliminationDrawMatches(dummyStage, dummyCourt, entrants)
		for _, sm := range sched {
			if !sm.Red.Bye && !sm.White.Bye {
				out.MatchCount++
			}
			if sm.Round == 1 {
				out.Pairs = append(out.Pairs, DrawPreviewPair{
					Label:    fmt.Sprintf("Round 1 · #%d", sm.Position),
					Red:      labelWithDojo(sm.Red.CompetitorID),
					White:    labelWithDojo(sm.White.CompetitorID),
					SameDojo: sameDojo(sm.Red.CompetitorID, sm.White.CompetitorID),
				})
			}
		}
	case "opening-split":
		plan := core.OpeningSplitPlan(dummyStage, dummyCourt, group, "Consolation", "Opening pool", entrants)
		out.MatchCount = len(plan.Matches)
		for _, sm := range plan.Schedule {
			if !sm.Red.Bye && !sm.White.Bye {
				out.MatchCount++
			}
		}
		for _, sm := range plan.Schedule {
			if sm.Round == 1 && sm.Red.CompetitorID != "" && sm.White.CompetitorID != "" {
				out.Pairs = append(out.Pairs, DrawPreviewPair{
					Label:    fmt.Sprintf("Opening pair %d", sm.Position),
					Red:      labelWithDojo(sm.Red.CompetitorID),
					White:    labelWithDojo(sm.White.CompetitorID),
					SameDojo: sameDojo(sm.Red.CompetitorID, sm.White.CompetitorID),
				})
			}
		}
		for i, b := range plan.Matches {
			out.Pairs = append(out.Pairs, DrawPreviewPair{
				Label:    fmt.Sprintf("Opening pool · %d", i+1),
				Red:      labelWithDojo(b.RedID),
				White:    labelWithDojo(b.WhiteID),
				SameDojo: sameDojo(b.RedID, b.WhiteID),
			})
		}
	}
	return out, nil
}

func (l *local) placeLate(st core.TournamentState, req string, c PreparationCommand) error {
	if applied, retry, err := l.db.AppliedRequestFor(l.device, "preparation/"+req); err != nil {
		return err
	} else if retry && applied.Type == core.LateArrivalPlaced {
		return nil
	}
	o := c.Option.LateOption
	if o.CompetitorID != c.EntrantID {
		return validationError("placement belongs to another entrant")
	}
	p := core.LatePlacement{LateOption: o}
	n := 0
	switch o.Kind {
	case core.LatePool:
		n = len(st.ActivePoolMembers(o.PoolID))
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
	divID := st.Stages[o.StageID].DivisionID
	prefix := divisionCodePrefix(st, divID, st.Divisions[divID].Name)
	nextNum := nextDivisionMatchCodeNumber(st, divID)
	for i := range n {
		p.NewMatchIDs = append(p.NewMatchIDs, stable(l.id, req, "late", fmt.Sprint(i)))
		p.NewMatchCodes = append(p.NewMatchCodes, fmt.Sprintf("%s-%d", prefix, nextNum+i))
	}
	return l.write("preparation/"+req, store.EventDraft{Type: core.LateArrivalPlaced, Payload: p})
}
