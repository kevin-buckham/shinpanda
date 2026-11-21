package core

import "testing"

func TestDeriveResult(t *testing.T) {
	red, white := fixtureBoutSides()
	rules := ResolveRules(RuleOverride{}, RuleOverride{}, RuleOverride{})
	for _, tc := range []struct {
		name            string
		score           BoutScore
		record          RecordedOutcome
		winner, injured EntityID
		r, w            int
		flag            bool
	}{
		{"second foul awards opponent a point", BoutScore{RedHansoku: 2}, RecordedOutcome{Kind: OutcomePoints}, white, "", 0, 1, false},
		{"shinpan decision stands", BoutScore{WhiteIppon: 1}, RecordedOutcome{Kind: OutcomePoints, Winner: red}, red, "", 0, 1, true},
		{"hantei adds no ippon", BoutScore{RedIppon: 1, WhiteIppon: 1}, RecordedOutcome{Kind: OutcomeHantei, Winner: white}, white, "", 1, 1, true},
		{"draw despite unlimited encho", BoutScore{}, RecordedOutcome{Kind: OutcomeHikiwake}, "", "", 0, 0, true},
		{"no show", BoutScore{}, RecordedOutcome{Kind: OutcomeFusen, Affected: red}, white, "", 0, 2, false},
		{"withdrawal tops up existing ippon", BoutScore{WhiteIppon: 1}, RecordedOutcome{Kind: OutcomeKiken, Affected: red, Cause: KikenUnclear}, white, red, 0, 2, false},
		{"opponent foul loses", BoutScore{WhiteIppon: 1}, RecordedOutcome{Kind: OutcomeKiken, Affected: red, Cause: KikenOpponentFoul}, red, red, 0, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := DeriveResult(red, white, tc.score, tc.record, rules)
			if result.Winner != tc.winner || result.Ineligible != tc.injured || result.RedIppon != tc.r || result.WhiteIppon != tc.w || (len(result.Flags) > 0) != tc.flag {
				t.Fatalf("got %+v", result)
			}
		})
	}
}

func fixtureBoutSides() (EntityID, EntityID) {
	return "00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002"
}

func TestRecordedOutcomeValidation(t *testing.T) {
	red, white := fixtureBoutSides()
	for _, tc := range []struct {
		outcome RecordedOutcome
		valid   bool
	}{
		{RecordedOutcome{Kind: OutcomePoints, Winner: red}, true},
		{RecordedOutcome{Kind: OutcomePoints, Winner: "stranger"}, false},
		{RecordedOutcome{Kind: OutcomeHantei}, false},
		{RecordedOutcome{Kind: OutcomeHikiwake, Winner: red}, false},
		{RecordedOutcome{Kind: OutcomeKiken, Affected: red}, false},
		{RecordedOutcome{Kind: OutcomeFusen, Affected: red, Cause: KikenSelf}, false},
		{RecordedOutcome{Kind: OutcomeFusen}, false},
		{RecordedOutcome{Kind: OutcomeKiken, Affected: white, Cause: KikenSelf}, true},
		{RecordedOutcome{Kind: "other"}, false},
	} {
		if err := tc.outcome.Validate(red, white); (err == nil) != tc.valid {
			t.Errorf("%+v: %v", tc.outcome, err)
		}
	}
}

func TestNonstandardForfeitAwards(t *testing.T) {
	red, white := fixtureBoutSides()
	zero, four := 0, 4
	rules := ResolveRules(RuleOverride{FusenIppon: &zero, KikenIppon: &four}, RuleOverride{}, RuleOverride{})
	for _, tc := range []struct {
		record RecordedOutcome
		points int
	}{
		{RecordedOutcome{Kind: OutcomeFusen, Affected: white}, 0},
		{RecordedOutcome{Kind: OutcomeKiken, Affected: white, Cause: KikenSelf}, 4},
	} {
		r := DeriveResult(red, white, BoutScore{}, tc.record, rules)
		if r.Winner != red || r.RedIppon != tc.points || len(r.Flags) != 0 {
			t.Errorf("got %+v", r)
		}
	}
}

func TestScoreValidationAtDecision(t *testing.T) {
	red, white := fixtureBoutSides()
	rules := ResolveRules(RuleOverride{}, RuleOverride{}, RuleOverride{})
	rules.HanteiBonusIppon = 1
	maximum := int(^uint(0) >> 1)
	for _, tc := range []struct {
		outcome RecordedOutcome
		score   BoutScore
		valid   bool
	}{
		{RecordedOutcome{Kind: OutcomePoints}, BoutScore{}, false},
		{RecordedOutcome{Kind: OutcomePoints, Winner: red}, BoutScore{}, true},
		{RecordedOutcome{Kind: OutcomeHikiwake}, BoutScore{}, true},
		{RecordedOutcome{Kind: OutcomePoints, Winner: red}, BoutScore{RedHansoku: -1}, false},
		{RecordedOutcome{Kind: OutcomePoints}, BoutScore{RedIppon: maximum, WhiteHansoku: 2}, false},
		{RecordedOutcome{Kind: OutcomeHantei, Winner: red}, BoutScore{RedIppon: maximum}, false},
	} {
		if err := tc.outcome.ValidateScore(red, white, tc.score, rules); (err == nil) != tc.valid {
			t.Errorf("%+v %+v: %v", tc.outcome, tc.score, err)
		}
	}
}

func TestDrawBeforeScheduledExtension(t *testing.T) {
	red, white := fixtureBoutSides()
	rules := ResolveRules(RuleOverride{Tie: &TiePolicy{AllowHikiwake: true, EnchoLimit: 1, AfterEncho: OutcomeHikiwake}}, RuleOverride{}, RuleOverride{})
	r := DeriveResult(red, white, BoutScore{}, RecordedOutcome{Kind: OutcomeHikiwake}, rules)
	if r.Kind != OutcomeHikiwake || len(r.Flags) == 0 {
		t.Fatal(r)
	}
}
