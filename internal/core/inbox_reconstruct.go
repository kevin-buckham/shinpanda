package core

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// MatchIDsForEvent returns every distinct valid match ID referenced by ev,
// covering both single-match events (match_id) and transfer events
// (match_ids, accepted_match_ids, declined_match_ids).
func MatchIDsForEvent(ev Event) []EntityID {
	var refs struct {
		MatchID          EntityID            `json:"match_id"`
		MatchIDs         []EntityID          `json:"match_ids"`
		AcceptedMatchIDs []EntityID          `json:"accepted_match_ids"`
		DeclinedMatchIDs map[EntityID]string `json:"declined_match_ids"`
	}
	if err := json.Unmarshal(ev.Payload, &refs); err != nil {
		return nil
	}
	var out []EntityID
	add := func(id EntityID) {
		if id.Valid() && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	add(refs.MatchID)
	for _, id := range refs.MatchIDs {
		add(id)
	}
	for _, id := range refs.AcceptedMatchIDs {
		add(id)
	}
	for id := range refs.DeclinedMatchIDs {
		add(id)
	}
	return out
}

// SameAdoptionProposal reports whether two ResultAdoption payloads represent the
// same official result proposal, allowing only the operator Note to differ.
func SameAdoptionProposal(a, b ResultAdoption) bool {
	if a.MatchID != b.MatchID ||
		a.SourceTournamentID != b.SourceTournamentID ||
		a.SourceMatchID != b.SourceMatchID ||
		a.SourceEventID != b.SourceEventID ||
		a.RedID != b.RedID ||
		a.WhiteID != b.WhiteID ||
		a.Outcome != b.Outcome ||
		a.ScoreUnreported != b.ScoreUnreported {
		return false
	}
	if (a.Score == nil) != (b.Score == nil) {
		return false
	}
	if a.Score != nil && *a.Score != *b.Score {
		return false
	}
	if (a.Scorecard == nil) != (b.Scorecard == nil) {
		return false
	}
	if a.Scorecard != nil && !slices.Equal(*a.Scorecard, *b.Scorecard) {
		return false
	}
	return true
}

// StrandedResultPreview holds the canonical replay preview and ready-to-submit
// ResultAdoption payload for a stranded result event in ReviewInbox.
type StrandedResultPreview struct {
	RedID              EntityID
	WhiteID            EntityID
	Result             MatchResult
	Outcome            RecordedOutcome
	Score              BoutScore
	Scorecard          []ScoreMark
	ScoreUnreported    bool
	CanAdopt           bool
	SupersededBySource bool
	Warning            string
	Adoption           *ResultAdoption
}

// ReconstructStrandedResult replays a stranded match-result event using core's
// canonical scorecard, swap, torikeshi, cancel-start, and result-derivation rules
// so the Head Table preview and the adopted ResultAdoption payload always agree.
// matchEvents must contain all ordered log events for target.MatchID.
func ReconstructStrandedResult(st TournamentState, matchEvents []Event, target Event) StrandedResultPreview {
	ref, err := decode[MatchRef](target)
	if err != nil || !ref.MatchID.Valid() {
		return StrandedResultPreview{Warning: "Could not read match reference from stranded event."}
	}
	matchID := ref.MatchID
	if st.OmittedMatches[matchID] {
		return StrandedResultPreview{Warning: "This bout was omitted after a withdrawal."}
	}

	// Check whether the reporting station later voided or replaced this result.
	for _, ev := range matchEvents {
		if ev.ID.Device == target.ID.Device && ev.ID.Seq > target.ID.Seq && isResultEvent(ev.Type) {
			return StrandedResultPreview{
				SupersededBySource: true,
				Warning:            "This station later updated or erased this result — inspect the latest report instead.",
			}
		}
	}

	// Determine canonical match pairing and effective bout rules (including Round and team bouts).
	canonMatch, hasCanon := st.Matches[matchID]
	if !hasCanon {
		sm, ok := st.Schedule[matchID]
		if !ok {
			sm, ok = st.teamScheduledBout(matchID)
		}
		if !ok || !sm.RedID.Valid() || !sm.WhiteID.Valid() {
			return StrandedResultPreview{Warning: "Competitor pairing is not resolved yet — record from paper after pairing settles."}
		}
		canonMatch = Match{
			ID:      matchID,
			StageID: sm.StageID,
			CourtID: sm.CourtID,
			Round:   sm.Round,
			RedID:   sm.RedID,
			WhiteID: sm.WhiteID,
		}
	}
	rules := st.effectiveBoutRules(canonMatch)
	if canonMatch.Rules != nil {
		rules = *canonMatch.Rules
	}
	canonMatch.Rules = &rules

	targetCtx, _ := decode[boutContext](target)

	// Inspect the reporting station's own event sequence up to target to see
	// when it first touched this match and whether it started the bout fresh.
	var firstSourceHLC HLC
	var firstSourceID EventID
	hasFirstSource := false
	sourceStartedFresh := false
	for _, ev := range matchEvents {
		if ev.ID.Device != target.ID.Device || ev.ID.Seq > target.ID.Seq {
			continue
		}
		if !hasFirstSource {
			firstSourceHLC = ev.HLC
			firstSourceID = ev.ID
			hasFirstSource = true
		}
		if ev.ID.Seq < target.ID.Seq && ev.Type == MatchStarted {
			sourceStartedFresh = true
		}
	}

	// Build exact accepted ownership-generation ordering for this match from
	// accepted transfer events (gen 0 = initial pre-transfer generation).
	// Using st.AcceptedEvents guarantees rejected transfers/cancels/marks are
	// never mistaken for accepted canonical history.
	genOrder := map[EventID]int{}
	nextGen := 1
	for _, ev := range matchEvents {
		if !st.AcceptedEvents[ev.ID] {
			continue
		}
		switch ev.Type {
		case OwnershipTransferAcked, OwnershipForced:
			if _, exists := genOrder[ev.ID]; !exists {
				genOrder[ev.ID] = nextGen
				nextGen++
			}
		}
	}
	targetGenOrd := genOrder[targetCtx.OwnerGeneration]
	canonGenOrd := genOrder[canonMatch.OwnerGeneration]

	work := Match{
		ID:      canonMatch.ID,
		StageID: canonMatch.StageID,
		CourtID: canonMatch.CourtID,
		Round:   canonMatch.Round,
		RedID:   canonMatch.RedID,
		WhiteID: canonMatch.WhiteID,
		Rules:   &rules,
	}

	// Track the explicit participant pairing reported by target's device (if any)
	// so we can detect exact Red/White swaps vs genuinely different pairings (A vs B vs A vs C).
	var reportedRed, reportedWhite EntityID
	hasReportedPair := false

	// Find the latest canonically ACCEPTED BoutStartCancelled before target's first event
	// whose ownership generation is NOT later than target's. A cancel from a later
	// generation (e.g., A->B gen 1 -> A gen 2 cancel) is NEVER treated as an earlier reset
	// and instead flags ambiguity so auto-adoption fails closed.
	lastAcceptedCancelIdx := -1
	laterGenCancel := false
	for i, ev := range matchEvents {
		if ev.ID == target.ID {
			break
		}
		if ev.Type == BoutStartCancelled && st.AcceptedEvents[ev.ID] {
			evCtx, _ := decode[boutContext](ev)
			evGenOrd := genOrder[evCtx.OwnerGeneration]
			if ev.ID.Device != target.ID.Device && evCtx.OwnerGeneration != targetCtx.OwnerGeneration {
				if evGenOrd > targetGenOrd || (evCtx.OwnerGeneration.Valid() && (!targetCtx.OwnerGeneration.Valid() || evGenOrd == 0 || targetGenOrd == 0 || evGenOrd >= targetGenOrd)) {
					laterGenCancel = true
					continue
				}
			}
			if !hasFirstSource || CompareEventOrder(ev.HLC, ev.ID, firstSourceHLC, firstSourceID) < 0 {
				lastAcceptedCancelIdx = i
			}
		}
	}

	// Replay accepted pre-takeover events (strictly when target's device continued
	// an already-started bout rather than starting fresh) and all of target's own
	// events prior to target. Any ambiguous/rejected/concurrent/later-generation
	// other-device scoring event blocks live-mark auto-adoption.
	ambiguousOtherDevice := laterGenCancel
	for i, ev := range matchEvents {
		if ev.ID == target.ID {
			break
		}
		if ev.ID.Device == target.ID.Device {
			if ev.ID.Seq >= target.ID.Seq {
				continue
			}
		} else {
			if !isScoreOrPairingEvent(ev.Type) {
				continue
			}
			// An event rejected by the canonical fold (whether or not it entered ReviewInbox)
			// is NEVER inherited. Ignored if it was a rejected cancel; otherwise flags ambiguity.
			if !st.AcceptedEvents[ev.ID] {
				if ev.Type != BoutStartCancelled {
					ambiguousOtherDevice = true
				}
				continue
			}
			// An earlier accepted start that was cleanly cancelled before target started
			// does not contaminate this bout.
			if lastAcceptedCancelIdx >= 0 && i <= lastAcceptedCancelIdx {
				continue
			}
			// If target's station started the bout fresh on its own, another device's
			// scoring events belong to a separate/competing start, not inherited state.
			if sourceStartedFresh {
				ambiguousOtherDevice = true
				continue
			}
			// Reject events from a later or non-earlier ownership generation
			// (e.g., A -> B gen 1 -> A gen 2 where A scored in gen 2 with an earlier HLC).
			evCtx, _ := decode[boutContext](ev)
			evGenOrd := genOrder[evCtx.OwnerGeneration]
			if evCtx.OwnerGeneration != targetCtx.OwnerGeneration {
				if evGenOrd > targetGenOrd {
					ambiguousOtherDevice = true
					continue
				}
				if canonGenOrd > 0 && evGenOrd == canonGenOrd && targetGenOrd < canonGenOrd {
					ambiguousOtherDevice = true
					continue
				}
				// If target has a known generation and ev has a non-zero generation that
				// is not provably strictly earlier than target, fail closed.
				if evCtx.OwnerGeneration.Valid() && (!targetCtx.OwnerGeneration.Valid() || evGenOrd == 0 || targetGenOrd == 0 || evGenOrd >= targetGenOrd) {
					ambiguousOtherDevice = true
					continue
				}
			}
			if hasFirstSource && CompareEventOrder(ev.HLC, ev.ID, firstSourceHLC, firstSourceID) > 0 {
				ambiguousOtherDevice = true
				continue
			}
		}

		if err := applyReplayEvent(&work, ev, rules, canonMatch.RedID, canonMatch.WhiteID); err != nil {
			return StrandedResultPreview{
				RedID:   canonMatch.RedID,
				WhiteID: canonMatch.WhiteID,
				Warning: "Could not cleanly replay prior edits on this scorecard — record verified paper result manually.",
			}
		}
		// Record explicit pairing set by target's device (or reset on cancel).
		if ev.ID.Device == target.ID.Device {
			switch ev.Type {
			case MatchStarted:
				if p, err := decode[BoutParticipants](ev); err == nil && p.RedID.Valid() && p.WhiteID.Valid() {
					reportedRed, reportedWhite = p.RedID, p.WhiteID
					hasReportedPair = true
				}
			case ParticipantCorrected:
				if p, err := decode[ParticipantCorrection](ev); err == nil && p.RedID.Valid() && p.WhiteID.Valid() {
					reportedRed, reportedWhite = p.RedID, p.WhiteID
					hasReportedPair = true
				}
			case BoutStartCancelled:
				reportedRed, reportedWhite = "", ""
				hasReportedPair = false
			}
		}
	}

	// Check explicit RedID/WhiteID embedded on the target result event itself
	// (e.g., paper/scheduled results or live results carrying boutContext).
	if targetCtx.RedID.Valid() || targetCtx.WhiteID.Valid() {
		if !targetCtx.RedID.Valid() || !targetCtx.WhiteID.Valid() || targetCtx.RedID == targetCtx.WhiteID {
			return StrandedResultPreview{
				RedID:   canonMatch.RedID,
				WhiteID: canonMatch.WhiteID,
				Warning: "Stranded result has an incomplete competitor pairing — verify paper and enter manually.",
			}
		}
		if hasReportedPair && (reportedRed != targetCtx.RedID || reportedWhite != targetCtx.WhiteID) {
			return StrandedResultPreview{
				RedID:   canonMatch.RedID,
				WhiteID: canonMatch.WhiteID,
				Warning: "Stranded result pairing disagrees with its bout history — verify paper and enter manually.",
			}
		}
		reportedRed, reportedWhite = targetCtx.RedID, targetCtx.WhiteID
		hasReportedPair = true
		work.RedID, work.WhiteID = reportedRed, reportedWhite
	}

	// Verify reported participant set agrees with canonical match (exact match or
	// exact Red/White swap). Reject genuinely different pairings (e.g. A vs B when
	// bracket changed to A vs C).
	swapped := false
	if hasReportedPair {
		switch {
		case reportedRed == canonMatch.RedID && reportedWhite == canonMatch.WhiteID:
			swapped = false
		case reportedRed == canonMatch.WhiteID && reportedWhite == canonMatch.RedID:
			swapped = true
		default:
			return StrandedResultPreview{
				RedID:   canonMatch.RedID,
				WhiteID: canonMatch.WhiteID,
				Warning: "Competitor pairing changed since this report was recorded — verify the bracket and enter from paper.",
			}
		}
	} else if work.RedID != canonMatch.RedID || work.WhiteID != canonMatch.WhiteID {
		if work.RedID == canonMatch.WhiteID && work.WhiteID == canonMatch.RedID {
			swapped = true
		} else {
			return StrandedResultPreview{
				RedID:   canonMatch.RedID,
				WhiteID: canonMatch.WhiteID,
				Warning: "Competitor pairing changed since this report was recorded — verify the bracket and enter from paper.",
			}
		}
	}

	rp, err := decode[ResultPayload](target)
	if err != nil {
		return StrandedResultPreview{
			RedID:   canonMatch.RedID,
			WhiteID: canonMatch.WhiteID,
			Warning: "Could not decode stranded result payload.",
		}
	}
	if target.Type == HanteiDecided && rp.Outcome.Kind != OutcomeHantei ||
		target.Type == Fusen && rp.Outcome.Kind != OutcomeFusen ||
		target.Type == Kiken && rp.Outcome.Kind != OutcomeKiken {
		return StrandedResultPreview{
			RedID:   canonMatch.RedID,
			WhiteID: canonMatch.WhiteID,
			Warning: "Stranded decision kind does not match its event type.",
		}
	}

	unreported := rp.ScoreUnreported ||
		(target.Type == ResultCorrected && rp.Scorecard == nil && rp.Score == nil && work.Result != nil && work.Result.ScoreUnreported)

	var finalScore BoutScore
	var finalCard []ScoreMark
	hasExplicitScore := rp.Score != nil || rp.Scorecard != nil

	if !unreported {
		if rp.Scorecard != nil {
			tallied, err := tallyCard(work, *rp.Scorecard, EventID{})
			if err != nil {
				return StrandedResultPreview{
					RedID:   canonMatch.RedID,
					WhiteID: canonMatch.WhiteID,
					Warning: "Stranded scorecard could not be tallied cleanly — enter verified paper result manually.",
				}
			}
			if rp.Score != nil && *rp.Score != tallied {
				return StrandedResultPreview{
					RedID:   canonMatch.RedID,
					WhiteID: canonMatch.WhiteID,
					Warning: "Stranded totals and scorecard marks disagree — enter verified paper result manually.",
				}
			}
			finalScore = tallied
			finalCard = stripMarkOrigins(*rp.Scorecard)
		} else if rp.Score != nil {
			finalScore = *rp.Score
		} else {
			if ambiguousOtherDevice {
				return StrandedResultPreview{
					RedID:   canonMatch.RedID,
					WhiteID: canonMatch.WhiteID,
					Warning: "Multiple stations recorded marks for this bout — check paper and enter the verified result manually.",
				}
			}
			if target.Type == ResultCorrected && len(work.OfficialScorecard) > 0 {
				finalScore = work.Score
				finalCard = stripMarkOrigins(work.OfficialScorecard)
			} else if target.Type == ResultCorrected && work.Result != nil {
				finalScore = work.Score
			} else {
				finalScore = work.LiveScore
				if len(work.Scorecard) > 0 {
					finalCard = stripMarkOrigins(work.Scorecard)
				}
			}
		}
	}

	// Guard against any stray mark referencing a competitor outside the canonical pair.
	for _, mk := range finalCard {
		if mk.CompetitorID != "" && mk.CompetitorID != canonMatch.RedID && mk.CompetitorID != canonMatch.WhiteID {
			return StrandedResultPreview{
				RedID:   canonMatch.RedID,
				WhiteID: canonMatch.WhiteID,
				Warning: "Scorecard references a competitor no longer in this pairing — check paper and enter manually.",
			}
		}
	}

	// Align with canonical match sides if the offline station fought with swapped Red/White tasuki.
	if swapped {
		if len(finalCard) > 0 {
			tallied, err := tallyCard(canonMatch, finalCard, EventID{})
			if err != nil {
				return StrandedResultPreview{
					RedID:   canonMatch.RedID,
					WhiteID: canonMatch.WhiteID,
					Warning: "Stranded scorecard could not be aligned after a Red/White swap — record from paper manually.",
				}
			}
			finalScore = tallied
		} else if !unreported {
			finalScore.RedIppon, finalScore.WhiteIppon = finalScore.WhiteIppon, finalScore.RedIppon
			finalScore.RedHansoku, finalScore.WhiteHansoku = finalScore.WhiteHansoku, finalScore.RedHansoku
		}
	}

	if err := rp.Outcome.ValidateScore(canonMatch.RedID, canonMatch.WhiteID, finalScore, rules); err != nil {
		return StrandedResultPreview{
			RedID:   canonMatch.RedID,
			WhiteID: canonMatch.WhiteID,
			Warning: fmt.Sprintf("Stranded result cannot be auto-adopted (%v) — check paper and enter manually.", err),
		}
	}
	res := deriveResult(canonMatch.RedID, canonMatch.WhiteID, finalScore, rp.Outcome, rules, unreported)

	adoption := &ResultAdoption{
		MatchID:         matchID,
		RedID:           canonMatch.RedID,
		WhiteID:         canonMatch.WhiteID,
		SourceEventID:   target.ID,
		Outcome:         rp.Outcome,
		ScoreUnreported: unreported,
		Note:            strings.TrimSpace(rp.Note),
	}
	if !unreported {
		if len(finalCard) > 0 {
			marksCopy := slices.Clone(finalCard)
			adoption.Scorecard = &marksCopy
		} else if hasExplicitScore || finalScore != (BoutScore{}) {
			scCopy := finalScore
			adoption.Score = &scCopy
		}
	}

	return StrandedResultPreview{
		RedID:           canonMatch.RedID,
		WhiteID:         canonMatch.WhiteID,
		Result:          res,
		Outcome:         rp.Outcome,
		Score:           finalScore,
		Scorecard:       finalCard,
		ScoreUnreported: unreported,
		CanAdopt:        true,
		Adoption:        adoption,
	}
}

func isScoreOrPairingEvent(t EventType) bool {
	switch t {
	case MatchStarted, BoutStartCancelled, PointAwarded, HansokuGiven, EnchoStarted, ScorecardCorrected, ParticipantCorrected,
		MatchEnded, HanteiDecided, Fusen, Kiken, ResultCorrected, ResultVoided:
		return true
	}
	return false
}

func stripMarkOrigins(in []ScoreMark) []ScoreMark {
	if len(in) == 0 {
		return nil
	}
	out := make([]ScoreMark, len(in))
	for i, mk := range in {
		mk.Origin = EventID{}
		out[i] = mk
	}
	return out
}

func applyReplayEvent(work *Match, e Event, rules MatchRules, initRed, initWhite EntityID) error {
	switch e.Type {
	case MatchStarted:
		p, err := decode[BoutParticipants](e)
		if err != nil {
			return err
		}
		if !work.Started {
			if p.RedID.Valid() && p.WhiteID.Valid() && p.RedID != p.WhiteID {
				work.RedID = p.RedID
				work.WhiteID = p.WhiteID
			}
			work.Started = true
		}
	case BoutStartCancelled:
		// Canonical fold clears live scorecard, scores, and start state on cancel.
		work.Started = false
		work.Scorecard = nil
		work.ScorecardEvent = EventID{}
		work.LiveScore = BoutScore{}
		work.Score = BoutScore{}
		work.RedID = initRed
		work.WhiteID = initWhite
	case ParticipantCorrected:
		p, err := decode[ParticipantCorrection](e)
		if err != nil {
			return err
		}
		if !p.RedID.Valid() || !p.WhiteID.Valid() || p.RedID == p.WhiteID {
			return fmt.Errorf("invalid participant correction")
		}
		oldRed, oldWhite := work.RedID, work.WhiteID
		marks := slices.Clone(work.Scorecard)
		if p.KeepMarksWithSide && p.RedID == oldWhite && p.WhiteID == oldRed {
			for i := range marks {
				switch marks[i].CompetitorID {
				case oldRed:
					marks[i].CompetitorID = p.RedID
				case oldWhite:
					marks[i].CompetitorID = p.WhiteID
				}
			}
		}
		work.RedID = p.RedID
		work.WhiteID = p.WhiteID
		work.Scorecard = marks
		if len(marks) > 0 {
			tallied, err := tallyCard(*work, marks, EventID{})
			if err != nil {
				return err
			}
			work.LiveScore = tallied
		} else {
			work.LiveScore = BoutScore{}
		}
	case PointAwarded, HansokuGiven:
		p, err := decode[ScoreAction](e)
		if err != nil {
			return err
		}
		if p.CompetitorID != work.RedID && p.CompetitorID != work.WhiteID {
			return fmt.Errorf("competitor not in bout")
		}
		mk := ScoreMark{
			Origin:       e.ID,
			Kind:         e.Type,
			CompetitorID: p.CompetitorID,
			Target:       strings.TrimSpace(p.Target),
		}
		if err := work.LiveScore.addMark(*work, mk); err != nil {
			return err
		}
		work.Scorecard = append(work.Scorecard, mk)
		work.ScorecardEvent = e.ID
	case EnchoStarted:
		mk := ScoreMark{Origin: e.ID, Kind: EnchoStarted}
		if err := work.LiveScore.addMark(*work, mk); err != nil {
			return err
		}
		work.Scorecard = append(work.Scorecard, mk)
		work.ScorecardEvent = e.ID
	case ScorecardCorrected:
		p, err := decode[ScorecardEdit](e)
		if err != nil {
			return err
		}
		marks, err := p.editedMarks(*work, e.ID)
		if err != nil {
			return err
		}
		tallied, err := tallyCard(*work, marks, EventID{})
		if err != nil {
			return err
		}
		work.Scorecard = marks
		work.LiveScore = tallied
		work.ScorecardEvent = e.ID
	case MatchEnded, HanteiDecided, Fusen, Kiken, ResultCorrected:
		p, err := decode[ResultPayload](e)
		if err != nil {
			return err
		}
		unrep := p.ScoreUnreported
		sc := work.LiveScore
		var card []ScoreMark
		if !unrep {
			if p.Scorecard != nil {
				tallied, err := tallyCard(*work, *p.Scorecard, EventID{})
				if err != nil {
					return err
				}
				sc = tallied
				card = slices.Clone(*p.Scorecard)
			} else if p.Score != nil {
				sc = *p.Score
			} else if len(work.Scorecard) > 0 {
				card = slices.Clone(work.Scorecard)
			}
		}
		res := deriveResult(work.RedID, work.WhiteID, sc, p.Outcome, rules, unrep)
		work.Result = &res
		work.Outcome = &p.Outcome
		work.Score = sc
		work.OfficialScorecard = card
	case ResultVoided:
		work.Result = nil
		work.Outcome = nil
		work.Score = BoutScore{}
		work.OfficialScorecard = nil
	}
	return nil
}
