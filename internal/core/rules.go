package core

import "errors"

// TiePolicy describes what the court should offer when regulation ends level.
// EnchoLimit is the number of extensions before AfterEncho, or -1 for unlimited.
type TiePolicy struct {
	AllowHikiwake bool        `json:"allow_hikiwake"`
	EnchoLimit    int         `json:"encho_limit"`
	EnchoSeconds  int         `json:"encho_seconds"`
	AfterEncho    OutcomeKind `json:"after_encho,omitempty"`
}

// MatchRules is the effective snapshot for a bout.
type MatchRules struct {
	DurationSeconds  int       `json:"duration_seconds"`
	IpponToWin       int       `json:"ippon_to_win"`
	Tie              TiePolicy `json:"tie"`
	HanteiBonusIppon int       `json:"hantei_bonus_ippon"`
	FusenIppon       int       `json:"fusen_ippon"`
	KikenIppon       int       `json:"kiken_ippon"`
}

// RuleOverride uses explicit values, including zero. A nil field inherits.
type RuleOverride struct {
	DurationSeconds  *int       `json:"duration_seconds,omitempty"`
	IpponToWin       *int       `json:"ippon_to_win,omitempty"`
	Tie              *TiePolicy `json:"tie,omitempty"`
	HanteiBonusIppon *int       `json:"hantei_bonus_ippon,omitempty"`
	FusenIppon       *int       `json:"fusen_ippon,omitempty"`
	KikenIppon       *int       `json:"kiken_ippon,omitempty"`
}

// Validate checks the settings explicitly supplied at this level.
func (o RuleOverride) Validate() error {
	if o.DurationSeconds != nil && *o.DurationSeconds < 1 || o.IpponToWin != nil && *o.IpponToWin < 1 {
		return errors.New("match duration and ippon target must be positive")
	}
	for _, award := range []*int{o.HanteiBonusIppon, o.FusenIppon, o.KikenIppon} {
		if award != nil && *award < 0 {
			return errors.New("ippon award must be nonnegative")
		}
	}
	if t := o.Tie; t != nil {
		if t.EnchoLimit < -1 || t.EnchoSeconds < 0 {
			return errors.New("invalid encho count or duration")
		}
		if t.EnchoLimit >= 0 && t.AfterEncho != OutcomeHantei && t.AfterEncho != OutcomeHikiwake {
			return errors.New("finite encho needs a final decision")
		}
		if t.AfterEncho == OutcomeHikiwake && !t.AllowHikiwake {
			return errors.New("final draw requires hikiwake permission")
		}
	}
	return nil
}

// ResolveRules applies successively more specific settings to the club defaults.
func ResolveRules(division, stage, round RuleOverride) MatchRules {
	rules := MatchRules{DurationSeconds: 180, IpponToWin: 2, Tie: TiePolicy{EnchoLimit: -1, EnchoSeconds: 180}, FusenIppon: 2, KikenIppon: 2}
	for _, o := range []RuleOverride{division, stage, round} {
		if o.DurationSeconds != nil {
			rules.DurationSeconds = *o.DurationSeconds
		}
		if o.IpponToWin != nil {
			rules.IpponToWin = *o.IpponToWin
		}
		if o.Tie != nil {
			rules.Tie = *o.Tie
		}
		if o.HanteiBonusIppon != nil {
			rules.HanteiBonusIppon = *o.HanteiBonusIppon
		}
		if o.FusenIppon != nil {
			rules.FusenIppon = *o.FusenIppon
		}
		if o.KikenIppon != nil {
			rules.KikenIppon = *o.KikenIppon
		}
	}
	return rules
}
