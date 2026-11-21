package core

import "testing"

func TestRuleLayersAndConfiguredDecision(t *testing.T) {
	duration, target, bonus := 60, 1, 0
	policy := TiePolicy{AllowHikiwake: true, EnchoLimit: 1, EnchoSeconds: 30, AfterEncho: OutcomeHantei}
	stage := RuleOverride{IpponToWin: &target, Tie: &policy}
	rules := ResolveRules(RuleOverride{DurationSeconds: &duration}, stage, RuleOverride{HanteiBonusIppon: &bonus})
	if rules.DurationSeconds != 60 || rules.IpponToWin != 1 || rules.Tie != policy {
		t.Fatal(rules)
	}
	red, white := fixtureBoutSides()
	bonus = 1
	rules = ResolveRules(RuleOverride{}, stage, RuleOverride{HanteiBonusIppon: &bonus})
	for _, tc := range []struct {
		encho   int
		flagged bool
	}{{0, true}, {1, false}, {2, true}} {
		result := DeriveResult(red, white, BoutScore{Encho: tc.encho}, RecordedOutcome{Kind: OutcomeHantei, Winner: red}, rules)
		if result.RedIppon != 1 || (len(result.Flags) > 0) != tc.flagged {
			t.Fatal(result)
		}
	}
}

func TestRuleOverrideValidation(t *testing.T) {
	negative, zero := -1, 0
	for _, tc := range []struct {
		override RuleOverride
		valid    bool
	}{
		{RuleOverride{}, true},
		{RuleOverride{DurationSeconds: &zero}, false},
		{RuleOverride{IpponToWin: &negative}, false},
		{RuleOverride{HanteiBonusIppon: &negative}, false},
		{RuleOverride{FusenIppon: &zero}, true},
		{RuleOverride{Tie: &TiePolicy{EnchoLimit: -2}}, false},
		{RuleOverride{Tie: &TiePolicy{EnchoLimit: 0, AfterEncho: OutcomeHikiwake}}, false},
		{RuleOverride{Tie: &TiePolicy{EnchoLimit: 0, AllowHikiwake: true, AfterEncho: OutcomeHikiwake}}, true},
		{RuleOverride{Tie: &TiePolicy{EnchoLimit: -1}}, true},
	} {
		if err := tc.override.Validate(); (err == nil) != tc.valid {
			t.Errorf("%+v: %v", tc.override, err)
		}
	}
}
