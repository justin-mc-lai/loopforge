package domain

import "testing"

func TestValidateTierDowngrade(t *testing.T) {
	highRisk := &TierDecision{Tier: DeliveryTierHighRisk, DecidedBy: 9}
	if err := ValidateDeliveryTier(DeliveryTier("unknown")); err == nil {
		t.Fatal("unknown tier accepted")
	}
	if err := ValidateTierDowngrade(highRisk, nil); err == nil {
		t.Fatal("missing decision accepted")
	}
	if err := ValidateTierDowngrade(nil, &TierDecision{Tier: DeliveryTierSmall}); err != nil {
		t.Fatalf("first decision rejected: %v", err)
	}
	if err := ValidateTierDowngrade(highRisk, &TierDecision{Tier: DeliveryTierComplex}); err == nil {
		t.Fatal("downgrade without an override was accepted")
	}
	if err := ValidateTierDowngrade(highRisk, &TierDecision{Tier: DeliveryTierComplex, DecidedBy: 9}); err == nil {
		t.Fatal("downgrade without a note was accepted")
	}
	if err := ValidateTierDowngrade(highRisk, &TierDecision{Tier: DeliveryTierComplex, OverrideNote: "范围已缩小"}); err == nil {
		t.Fatal("downgrade without a decider was accepted")
	}
	override := &TierDecision{Tier: DeliveryTierSmall, DecidedBy: 9, OverrideNote: "仅改文案"}
	if err := ValidateTierDowngrade(highRisk, override); err != nil {
		t.Fatalf("accountable downgrade rejected: %v", err)
	}
	if err := ValidateTierDowngrade(override, highRisk); err != nil {
		t.Fatalf("upgrade rejected: %v", err)
	}
}
