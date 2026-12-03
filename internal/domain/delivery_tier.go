package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// DeliveryTier is the preset delivery risk level. It is intentionally a small
// closed set so a requirement and its template cannot silently drift into a
// weaker process.
type DeliveryTier string

const (
	DeliveryTierSmall    DeliveryTier = "small"
	DeliveryTierComplex  DeliveryTier = "complex"
	DeliveryTierHighRisk DeliveryTier = "high_risk"
)

func (t DeliveryTier) Valid() bool {
	switch t {
	case DeliveryTierSmall, DeliveryTierComplex, DeliveryTierHighRisk:
		return true
	default:
		return false
	}
}

// Rank orders tiers by delivery rigor. A lower rank is a downgrade.
func (t DeliveryTier) Rank() int {
	switch t {
	case DeliveryTierSmall:
		return 1
	case DeliveryTierComplex:
		return 2
	case DeliveryTierHighRisk:
		return 3
	default:
		return 0
	}
}

func ValidateDeliveryTier(tier DeliveryTier) error {
	if !tier.Valid() {
		return fmt.Errorf("不支持的交付风险档 %q", string(tier))
	}
	return nil
}

// TierDecision is the single-owner record of a requirement's delivery tier.
// DecidedBy and OverrideNote are mandatory when a high-risk requirement is
// downgraded; an upgrade or a same-tier change needs no override.
type TierDecision struct {
	Tier         DeliveryTier `json:"tier"`
	Reason       string       `json:"reason,omitempty"`
	DecidedBy    int64        `json:"decidedBy,omitempty"`
	DecidedAt    time.Time    `json:"decidedAt,omitempty"`
	OverrideNote string       `json:"overrideNote,omitempty"`
}

// ValidateTierDowngrade rejects a weaker tier without an accountable override.
func ValidateTierDowngrade(previous, requested *TierDecision) error {
	if requested == nil {
		return errors.New("缺少交付风险档决定")
	}
	if err := ValidateDeliveryTier(requested.Tier); err != nil {
		return err
	}
	if previous == nil {
		return nil
	}
	if err := ValidateDeliveryTier(previous.Tier); err != nil {
		return err
	}
	if requested.Tier.Rank() >= previous.Tier.Rank() {
		return nil
	}
	if previous.Tier != DeliveryTierHighRisk {
		return nil
	}
	if strings.TrimSpace(requested.OverrideNote) == "" || requested.DecidedBy <= 0 {
		return fmt.Errorf("blocked: 从高风险降到 %s 必须填写降级说明并由已登录用户确认", requested.Tier)
	}
	return nil
}
