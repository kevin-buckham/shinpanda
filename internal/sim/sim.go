// Package sim records a fictional practice tournament using signed core events.
package sim

import (
	"cmp"
	"crypto/ed25519"
	"crypto/sha256"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

// Recording contains a replayable log and identities for continuing practice.
// SigningKeys are predictable practice keys and are scoped to this simulation.
type Recording struct {
	Events                                []core.Event
	Keys                                  core.KeyRing
	SigningKeys                           map[core.DeviceID]ed25519.PrivateKey `json:"-"`
	Main                                  core.DeviceID
	PoolStages                            []core.EntityID
	Elimination, Final, Encounter, Edited core.EntityID
}

// Generate records a 300-person tournament on four courts.
func Generate(seed uint64) (Recording, error) {
	return (Scenario{Entrants: 300, Courts: 4, PoolsPerCourt: 8}).Generate(seed)
}

// Scenario sizes a practice tournament with up to 300 entrants and eight courts.
type Scenario struct {
	Entrants, Courts, PoolsPerCourt int
}

type recorder struct {
	namespace string
	Recording
	log      *core.Log
	authors  map[core.DeviceID]*core.Author
	rng      *rand.Rand
	roster   []core.EntityID
	strength map[core.EntityID]int
	courts   []core.Court
	err      error
}

func (r *recorder) id(n int) core.EntityID {
	h := sha256.Sum256(fmt.Appendf(nil, "%s/entity/%d", r.namespace, n))
	h[6] = h[6]&15 | 128
	h[8] = h[8]&63 | 128
	return core.EntityID(fmt.Sprintf("%x-%x-%x-%x-%x", h[:4], h[4:6], h[6:8], h[8:10], h[10:16]))
}

// Generate records round robins followed by a single elimination for the pool winners.
// It requires at least four entrants, at least two fighters per pool and a power
// of two qualifying pools (at least two).
func (scenario Scenario) Generate(seed uint64) (Recording, error) {
	entrants, courtCount, poolsPerCourt := scenario.Entrants, scenario.Courts, scenario.PoolsPerCourt
	if entrants < 4 || entrants > 300 || courtCount < 1 || courtCount > 8 || poolsPerCourt < 1 || poolsPerCourt > (entrants/courtCount)/2 {
		return Recording{}, fmt.Errorf("practice needs 4–300 entrants, 1–8 courts and at least two fighters per pool")
	}
	pools := courtCount * poolsPerCourt
	if pools < 2 || pools&(pools-1) != 0 {
		return Recording{}, fmt.Errorf("the number of qualifying pools must be a power of two of at least two")
	}

	r := recorder{
		namespace: fmt.Sprintf("shinpanda/practice/v1/%d/%d/%d/%d", seed, entrants, courtCount, poolsPerCourt),
		Recording: Recording{Keys: core.KeyRing{}, SigningKeys: map[core.DeviceID]ed25519.PrivateKey{}},
		authors:   map[core.DeviceID]*core.Author{}, rng: rand.New(rand.NewPCG(seed, 0)), strength: map[core.EntityID]int{},
	}
	r.Elimination, r.Encounter = r.id(600), r.id(700)
	r.Main = core.DeviceID(r.id(401))
	r.enroll(r.Main)
	for i := range courtCount {
		c := core.Court{ID: r.id(500 + i), Name: fmt.Sprintf("Court %d", i+1), DeviceID: core.DeviceID(r.id(480 + i))}
		r.courts = append(r.courts, c)
		r.enroll(c.DeviceID)
	}
	r.log = core.NewLog(r.Keys)
	r.define(core.TournamentCreated, core.Tournament{ID: r.id(400), Name: "Practice Invitational", OfficialRecord: core.PaperRecord})
	for _, c := range r.courts {
		r.define(core.CourtDefined, c)
	}
	strengths := r.rng.Perm(entrants)
	for i, skill := range strengths {
		who := r.id(i + 1)
		r.roster = append(r.roster, who)
		r.strength[who] = skill
		r.define(core.CompetitorRegistered, core.Competitor{ID: who, Name: core.Name{Full: fmt.Sprintf("Practice Fighter %03d", i+1), Nafuda: fmt.Sprintf("P%03d", i+1)}})
	}
	r.team()
	r.pools(poolsPerCourt)
	r.ladder()
	if r.err != nil {
		return Recording{}, r.err
	}
	state := r.state()
	if r.err != nil {
		return Recording{}, r.err
	}
	if state.Matches[r.Final].Result == nil {
		return Recording{}, fmt.Errorf("final %s has no result", r.Final)
	}
	return r.Recording, nil
}

func (r *recorder) enroll(device core.DeviceID) {
	digest := sha256.Sum256(fmt.Appendf(nil, "%s/device/%s", r.namespace, device))
	key := ed25519.NewKeyFromSeed(digest[:])
	r.SigningKeys[device] = key
	r.Keys[device] = key.Public().(ed25519.PublicKey)
	r.authors[device] = core.NewAuthor(device, key, 0, core.NewClock(core.HLC{}))
}

func (r *recorder) state() core.TournamentState {
	s := core.FoldTournament(r.log, r.Main)
	if r.err == nil && len(s.Diagnostics) > 0 {
		r.err = fmt.Errorf("practice replay: %v", s.Diagnostics[0])
	}
	return s
}

func (r *recorder) define(t core.EventType, p any) { r.add(r.Main, t, p, "", nil) }

func (r *recorder) add(device core.DeviceID, t core.EventType, p any, initials string, target *core.EventID) {
	if r.err != nil {
		return
	}
	event, err := r.authors[device].New(t, p, initials, target, int64(len(r.Events)+1))
	if err == nil {
		_, err = r.log.Add(event)
	}
	if err != nil {
		r.err = fmt.Errorf("record %s on %s: %w", t, device, err)
		return
	}
	r.Events = append(r.Events, event)
}

func (r *recorder) recordScore(s *core.TournamentState, device core.DeviceID, t core.EventType, p core.ResultPayload, initials string, target *core.EventID) {
	if r.err != nil {
		return
	}
	raw, err := s.PrepareMatchPayload(t, p, initials, target)
	if err != nil {
		r.err = fmt.Errorf("prepare %s for %s: %w", t, p.MatchID, err)
		return
	}
	r.add(device, t, raw, initials, target)
}

func (r *recorder) score(s *core.TournamentState, device core.DeviceID, match core.EntityID, redWins bool) {
	points := core.BoutScore{RedIppon: 2}
	if !redWins {
		points = core.BoutScore{WhiteIppon: 2}
	}
	r.recordScore(s, device, core.MatchEnded, core.ResultPayload{MatchID: match, Outcome: core.RecordedOutcome{Kind: core.OutcomePoints}, Score: &points, Source: "paper"}, "CD", nil)
}

func (r *recorder) team() {
	div, stage := r.id(701), r.id(702)
	c := r.courts[0]
	r.define(core.DivisionDefined, core.Division{ID: div, Name: "Team exhibition", CourtID: c.ID, Team: true})
	r.define(core.StageDefined, core.Stage{ID: stage, Name: "Team encounter", DivisionID: div, Kind: core.TeamActivity})
	for i, name := range []string{"Practice Red", "Practice White"} {
		line := r.roster[2*i : 2*i+2]
		r.define(core.TeamDefined, core.Team{ID: r.id(710 + i), Name: name, CompetitorIDs: line})
		r.define(core.TeamLineupDefined, core.TeamLineup{ID: r.id(720 + i), TeamID: r.id(710 + i), Positions: line})
	}
	r.define(core.TeamEncounterDefined, core.TeamEncounterDefinition{ID: r.Encounter, StageID: stage, RedLineup: r.id(720), WhiteLineup: r.id(721), Format: core.PointMatch})
	for i := range 3 {
		if i == 2 {
			r.define(core.TeamRepresentativesSelected, core.TeamRepresentativeSelection{EncounterID: r.Encounter, BoutParticipants: core.BoutParticipants{RedID: r.roster[0], WhiteID: r.roster[2]}})
		}
		s := r.state()
		result, err := s.TeamEncounter(r.Encounter)
		if err != nil || len(result.Bouts) != i+1 {
			if r.err == nil {
				r.err = fmt.Errorf("team progression at bout %d: %v", i+1, err)
			}
			return
		}
		r.score(&s, c.DeviceID, result.Bouts[i].ID, i != 1)
	}
}

func (r *recorder) pools(count int) {
	if r.err != nil {
		return
	}
	for i, c := range r.courts {
		div, stage := r.id(510+i), r.id(520+i)
		r.PoolStages = append(r.PoolStages, stage)
		line := r.roster[i*len(r.roster)/len(r.courts) : (i+1)*len(r.roster)/len(r.courts)]
		r.define(core.DivisionDefined, core.Division{ID: div, Name: c.Name + " qualifiers", CourtID: c.ID})
		r.define(core.StageDefined, core.Stage{ID: stage, DivisionID: div, Name: "Pools", Kind: core.RoundRobin, CompetitorIDs: line})
		r.define(core.PoolsDrawn, core.DrawDefinition{StageID: stage, Seed: r.rng.Uint64(), PoolCount: count})
	}
	s := r.state()
	var bouts []core.Match
	for _, m := range s.Matches {
		if m.PoolID != "" {
			bouts = append(bouts, m)
		}
	}
	slices.SortFunc(bouts, func(a, b core.Match) int { return cmp.Or(cmp.Compare(a.Round, b.Round), cmp.Compare(a.ID, b.ID)) })
	for _, m := range bouts {
		r.score(&s, s.Courts[m.CourtID].DeviceID, m.ID, r.strength[m.RedID] > r.strength[m.WhiteID])
	}
	if len(bouts) == 0 {
		return
	}
	// Main transcribes one corrected paper total before the pool ranks advance.
	r.Edited = bouts[0].ID
	s = r.state()
	m := s.Matches[r.Edited]
	score := core.BoutScore{RedIppon: 1}
	if m.Score.WhiteIppon > 0 {
		score = core.BoutScore{WhiteIppon: 1}
	}
	r.recordScore(&s, r.Main, core.ResultCorrected, core.ResultPayload{MatchID: m.ID, Outcome: core.RecordedOutcome{Kind: core.OutcomePoints}, Score: &score, Source: "paper", Note: "Court sheet shows one point at time."}, "AB", &m.ResultEvent)
}

func (r *recorder) ladder() {
	if r.err != nil {
		return
	}
	s := r.state()
	var slots []core.ScheduleSlot
	for _, pool := range slices.Sorted(maps.Keys(s.Pools)) {
		slots = append(slots, core.ScheduleSlot{PoolID: pool, Rank: 1})
	}
	r.define(core.StageDefined, core.Stage{ID: r.Elimination, DivisionID: r.id(510), Kind: core.Elimination, Name: "Pool winners"})
	n := 800
	for round := 1; len(slots) > 1; round++ {
		var next []core.ScheduleSlot
		for i := 0; i < len(slots); i += 2 {
			m := r.id(n)
			n++
			c := r.courts[(i/2)%len(r.courts)]
			r.define(core.ScheduledMatchDefined, core.ScheduledMatchDefinition{ID: m, StageID: r.Elimination, CourtID: c.ID, Round: round, Red: slots[i], White: slots[i+1]})
			next = append(next, core.ScheduleSlot{WinnerOf: m})
		}
		s = r.state()
		for _, slot := range next {
			m := s.Schedule[slot.WinnerOf]
			r.score(&s, s.Courts[m.CourtID].DeviceID, m.ID, r.rng.IntN(2) == 0)
		}
		r.Final = next[0].WinnerOf
		slots = next
	}
}
