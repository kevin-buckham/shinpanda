package core

import (
	"maps"
	"slices"
)

// TournamentSnapshot returns an independent deep copy of the verified read model.
func (r *WriteReducer) TournamentSnapshot() (TournamentState, error) {
	return cloneTournamentState(r.tournament), nil
}

func cloneTournamentState(s TournamentState) TournamentState {
	out := s
	out.changedMatches = nil
	out.Tournament.Timing = clonePointer(s.Tournament.Timing)

	if s.PlayoffDecisions != nil {
		out.PlayoffDecisions = make([]PoolPlayoff, len(s.PlayoffDecisions))
		for i, p := range s.PlayoffDecisions {
			p.Order = slices.Clone(p.Order)
			out.PlayoffDecisions[i] = p
		}
	}
	out.OmittedMatches = maps.Clone(s.OmittedMatches)
	if s.PoolExclusions != nil {
		out.PoolExclusions = make(map[EntityID][]EntityID, len(s.PoolExclusions))
		for id, ids := range s.PoolExclusions {
			out.PoolExclusions[id] = slices.Clone(ids)
		}
	}
	out.Clearances = maps.Clone(s.Clearances)
	out.Encounters = maps.Clone(s.Encounters)
	if s.Representatives != nil {
		out.Representatives = make(map[EntityID][]BoutParticipants, len(s.Representatives))
		for id, reps := range s.Representatives {
			out.Representatives[id] = slices.Clone(reps)
		}
	}
	out.TeamBouts = maps.Clone(s.TeamBouts)
	out.TeamForfeits = maps.Clone(s.TeamForfeits)
	out.TeamRemainders = maps.Clone(s.TeamRemainders)
	out.TeamCalls = maps.Clone(s.TeamCalls)

	if s.LatePlacements != nil {
		out.LatePlacements = make([]LatePlacement, len(s.LatePlacements))
		for i, lp := range s.LatePlacements {
			lp.AdditionalCompetitors = slices.Clone(lp.AdditionalCompetitors)
			lp.NewMatchIDs = slices.Clone(lp.NewMatchIDs)
			out.LatePlacements[i] = lp
		}
	}
	if s.Schedule != nil {
		out.Schedule = make(map[EntityID]ScheduledMatch, len(s.Schedule))
		for id, m := range s.Schedule {
			m.RedClosure = clonePointer(m.RedClosure)
			m.WhiteClosure = clonePointer(m.WhiteClosure)
			out.Schedule[id] = m
		}
	}
	if s.Lineups != nil {
		out.Lineups = make(map[EntityID]TeamLineup, len(s.Lineups))
		for id, l := range s.Lineups {
			l.Positions = slices.Clone(l.Positions)
			out.Lineups[id] = l
		}
	}
	if s.Pools != nil {
		out.Pools = make(map[EntityID]Pool, len(s.Pools))
		for id, p := range s.Pools {
			p.CompetitorIDs = slices.Clone(p.CompetitorIDs)
			out.Pools[id] = p
		}
	}
	out.Authority = s.Authority.clone()
	if s.Devices != nil {
		out.Devices = make(map[DeviceID]DeviceEnrollment, len(s.Devices))
		for id, dev := range s.Devices {
			dev.PublicKey = slices.Clone(dev.PublicKey)
			out.Devices[id] = dev
		}
	}
	if s.Invites != nil {
		out.Invites = make(map[EntityID]IssuedInvite, len(s.Invites))
		for id, inv := range s.Invites {
			inv.Invite.InviteKey = slices.Clone(inv.Invite.InviteKey)
			out.Invites[id] = inv
		}
	}
	out.ReviewInbox = slices.Clone(s.ReviewInbox)
	out.AdoptedSources = maps.Clone(s.AdoptedSources)
	out.AcceptedEvents = maps.Clone(s.AcceptedEvents)
	if s.PendingTransfers != nil {
		out.PendingTransfers = make(map[EntityID]PendingTransfer, len(s.PendingTransfers))
		for id, tr := range s.PendingTransfers {
			tr.MatchIDs = slices.Clone(tr.MatchIDs)
			tr.ExpectedGenerations = maps.Clone(tr.ExpectedGenerations)
			tr.MatchStatuses = maps.Clone(tr.MatchStatuses)
			tr.DeclineReasons = maps.Clone(tr.DeclineReasons)
			out.PendingTransfers[id] = tr
		}
	}
	out.MoveNotices = slices.Clone(s.MoveNotices)
	out.Announcements = maps.Clone(s.Announcements)
	out.SpiritAwards = maps.Clone(s.SpiritAwards)
	out.cutoffs = s.cutoffs.clone()
	out.emittedCutoffs = nil
	out.discoverForceCands = false
	out.Dojos = maps.Clone(s.Dojos)
	out.Courts = maps.Clone(s.Courts)
	if s.Competitors != nil {
		out.Competitors = make(map[EntityID]Competitor, len(s.Competitors))
		for id, c := range s.Competitors {
			c.ExternalIDs = slices.Clone(c.ExternalIDs)
			out.Competitors[id] = c
		}
	}
	if s.Divisions != nil {
		out.Divisions = make(map[EntityID]Division, len(s.Divisions))
		for id, d := range s.Divisions {
			d.Rules = cloneRuleOverride(d.Rules)
			d.PoolRules = clonePoolRules(d.PoolRules)
			out.Divisions[id] = d
		}
	}
	if s.Stages != nil {
		out.Stages = make(map[EntityID]Stage, len(s.Stages))
		for id, st := range s.Stages {
			st.CompetitorIDs = slices.Clone(st.CompetitorIDs)
			st.Rules = cloneRuleOverride(st.Rules)
			if st.RoundRules != nil {
				st.RoundRules = make(map[int]RuleOverride, len(st.RoundRules))
				for round, rr := range s.Stages[id].RoundRules {
					st.RoundRules[round] = cloneRuleOverride(rr)
				}
			}
			out.Stages[id] = st
		}
	}
	if s.Teams != nil {
		out.Teams = make(map[EntityID]Team, len(s.Teams))
		for id, tm := range s.Teams {
			tm.CompetitorIDs = slices.Clone(tm.CompetitorIDs)
			out.Teams[id] = tm
		}
	}
	if s.Matches != nil {
		out.Matches = make(map[EntityID]Match, len(s.Matches))
		for id, m := range s.Matches {
			out.Matches[id] = cloneMatch(m)
		}
	}
	out.Diagnostics = slices.Clone(s.Diagnostics)
	return out
}

func cloneRuleOverride(r RuleOverride) RuleOverride {
	r.DurationSeconds = clonePointer(r.DurationSeconds)
	r.IpponToWin = clonePointer(r.IpponToWin)
	r.Tie = clonePointer(r.Tie)
	r.HanteiBonusIppon = clonePointer(r.HanteiBonusIppon)
	r.FusenIppon = clonePointer(r.FusenIppon)
	r.KikenIppon = clonePointer(r.KikenIppon)
	return r
}

func clonePoolRules(p PoolRules) PoolRules {
	p.TiebreakOrder = slices.Clone(p.TiebreakOrder)
	p.WinPoints = clonePointer(p.WinPoints)
	p.DrawPoints = clonePointer(p.DrawPoints)
	return p
}
