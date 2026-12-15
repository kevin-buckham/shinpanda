package core

import (
	"errors"
	"math"
)

// OutcomeKind identifies how the referees decided a bout.
type OutcomeKind string

// Outcomes supported by the individual bout projection.
const (
	OutcomePoints   OutcomeKind = "points"
	OutcomeHikiwake OutcomeKind = "hikiwake"
	OutcomeHantei   OutcomeKind = "hantei"
	OutcomeFusen    OutcomeKind = "fusen"
	OutcomeKiken    OutcomeKind = "kiken"
)

// KikenCause records why the injured competitor could not continue.
type KikenCause string

// Recognized causes for a kiken decision.
const (
	KikenSelf         KikenCause = "self"
	KikenUnclear      KikenCause = "unclear"
	KikenOpponentFoul KikenCause = "opponent_foul"
)

// BoutScore counts direct ippon and fouls separately to avoid awarding the same penalty twice.
type BoutScore struct {
	RedIppon     int `json:"red_ippon"`
	WhiteIppon   int `json:"white_ippon"`
	RedHansoku   int `json:"red_hansoku"`
	WhiteHansoku int `json:"white_hansoku"`
	Encho        int `json:"encho"`
}

// Totals returns the combined ippon totals for red and white, including
// points awarded from opponent hansoku (two hansoku = one ippon).
func (s BoutScore) Totals() (red, white int) {
	return s.RedIppon + s.WhiteHansoku/2, s.WhiteIppon + s.RedHansoku/2
}

// Validate checks the counters and whether the combined ippon totals fit.
func (s BoutScore) Validate() error {
	if s.RedIppon < 0 || s.WhiteIppon < 0 || s.RedHansoku < 0 || s.WhiteHansoku < 0 || s.Encho < 0 {
		return errors.New("scores and extension count must be nonnegative")
	}
	if s.RedIppon > math.MaxInt-s.WhiteHansoku/2 || s.WhiteIppon > math.MaxInt-s.RedHansoku/2 {
		return errors.New("ippon total cannot be represented")
	}
	return nil
}

// RecordedOutcome is the court's decision, including any explicitly declared winner.
type RecordedOutcome struct {
	Kind     OutcomeKind `json:"kind"`
	Winner   EntityID    `json:"winner,omitempty"`
	Affected EntityID    `json:"affected,omitempty"` // Absent competitor for fusen, injured competitor for kiken.
	Cause    KikenCause  `json:"cause,omitempty"`
}

// Validate checks that the decision can be interpreted for this pair of competitors.
func (o RecordedOutcome) Validate(red, white EntityID) error {
	if o.Winner != "" && o.Winner != red && o.Winner != white {
		return errors.New("winner is not in the match")
	}
	if o.Kind != OutcomeKiken && o.Cause != "" {
		return errors.New("cause requires kiken")
	}
	if o.Kind != OutcomeKiken && o.Kind != OutcomeFusen && o.Affected != "" {
		return errors.New("affected competitor requires kiken or fusen")
	}
	switch o.Kind {
	case OutcomeHantei:
		if o.Winner == "" {
			return errors.New("hantei needs a winner")
		}
	case OutcomeHikiwake:
		if o.Winner != "" {
			return errors.New("a draw has no winner")
		}
	case OutcomeFusen, OutcomeKiken:
		if o.Affected != red && o.Affected != white {
			return errors.New("absent or injured competitor is not in the match")
		}
		if o.Kind == OutcomeKiken && o.Cause != KikenSelf && o.Cause != KikenUnclear && o.Cause != KikenOpponentFoul {
			return errors.New("kiken needs an injury cause")
		}
	case OutcomePoints:
	default:
		return errors.New("unknown outcome")
	}
	return nil
}

// ValidateScore checks whether the recorded decision identifies an outcome and its totals fit.
func (o RecordedOutcome) ValidateScore(red, white EntityID, score BoutScore, rules MatchRules) error {
	if err := o.Validate(red, white); err != nil {
		return err
	}
	if err := score.Validate(); err != nil {
		return err
	}
	r, w := score.Totals()
	if o.Kind == OutcomePoints && o.Winner == "" && r == w {
		return errors.New("level score needs a recorded winner or draw")
	}
	if o.Kind == OutcomeHantei {
		winnerIppon := r
		if o.Winner == white {
			winnerIppon = w
		}
		if winnerIppon > math.MaxInt-rules.HanteiBonusIppon {
			return errors.New("hantei award exceeds representable ippon total")
		}
	}
	return nil
}

// MatchResult is a confirmed decision with its standings contributions and advisories.
type MatchResult struct {
	ScoreUnreported      bool `json:",omitempty"`
	Kind                 OutcomeKind
	Winner               EntityID
	RedIppon, WhiteIppon int      // Pool totals including any configured decision award.
	Ineligible           EntityID // Injured competitor requires medical clearance before returning.
	Flags                []string
}

// DeriveResult applies a structurally valid decision to a match under its captured rules.
func DeriveResult(red, white EntityID, score BoutScore, o RecordedOutcome, rules MatchRules) MatchResult {
	return deriveResult(red, white, score, o, rules, false)
}

func deriveResult(red, white EntityID, score BoutScore, o RecordedOutcome, rules MatchRules, unreported bool) MatchResult {
	r, w := score.Totals()
	result := MatchResult{ScoreUnreported: unreported, Kind: o.Kind, RedIppon: r, WhiteIppon: w}
	if r > rules.IpponToWin || w > rules.IpponToWin || (r == rules.IpponToWin && w == rules.IpponToWin) {
		result.Flags = append(result.Flags, "Score exceeds the match's ippon limit.")
	}
	if rules.Tie.EnchoLimit >= 0 && score.Encho > rules.Tie.EnchoLimit {
		result.Flags = append(result.Flags, "More extensions were fought than the rules allow.")
	}
	switch o.Kind {
	case OutcomePoints:
		if unreported {
			result.Winner = o.Winner
		} else if r > w {
			result.Winner = red
		} else if w > r {
			result.Winner = white
		} else {
			result.Flags = append(result.Flags, "Points are level at the recorded decision.")
		}
	case OutcomeHikiwake:
		if !rules.Tie.AllowHikiwake || r != w || (!unreported && rules.Tie.AfterEncho == OutcomeHikiwake && score.Encho < rules.Tie.EnchoLimit) {
			result.Flags = append(result.Flags, "Draw outside the match rules.")
		}
	case OutcomeHantei:
		result.Winner = o.Winner
		if r != w || (!unreported && rules.Tie.EnchoLimit != score.Encho) || rules.Tie.AfterEncho != OutcomeHantei {
			result.Flags = append(result.Flags, "Referee decision outside the tie policy.")
		}
	case OutcomeKiken, OutcomeFusen:
		result.Winner = red
		if o.Affected == red {
			result.Winner = white
		}
		if o.Kind == OutcomeKiken {
			result.Ineligible = o.Affected
			if o.Cause == KikenOpponentFoul {
				result.Winner = o.Affected
			}
		}
	}
	if o.Winner != "" && result.Winner != o.Winner {
		result.Flags = append(result.Flags, "Recorded winner differs from the result implied by the score or cause.")
		result.Winner = o.Winner
	}
	award := &result.RedIppon
	if result.Winner == white {
		award = &result.WhiteIppon
	}
	switch o.Kind {
	case OutcomeHantei:
		*award += rules.HanteiBonusIppon
	case OutcomeFusen:
		*award = max(*award, rules.FusenIppon)
	case OutcomeKiken:
		if o.Cause != KikenOpponentFoul {
			*award = max(*award, rules.KikenIppon)
		}
	case OutcomeHikiwake, OutcomePoints:
	}
	return result
}
