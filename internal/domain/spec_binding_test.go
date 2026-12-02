package domain

import (
	"testing"
	"time"
)

func TestCanonicalChangeHashIsStable(t *testing.T) {
	first := map[string]string{
		"proposal.md":    "aaa",
		".openspec.yaml": "bbb",
		"specs/api/spec": "ccc",
	}
	second := map[string]string{
		"specs/api/spec": "ccc",
		".openspec.yaml": "bbb",
		"proposal.md":    "aaa",
	}
	if got, want := CanonicalChangeHash(first), CanonicalChangeHash(second); got != want {
		t.Fatalf("hash depends on map order: %s != %s", got, want)
	}
	changed := map[string]string{
		"proposal.md":    "aaa",
		".openspec.yaml": "bbb",
		"specs/api/spec": "ddd",
	}
	if CanonicalChangeHash(changed) == CanonicalChangeHash(first) {
		t.Fatal("changed file content did not change hash")
	}
	if CanonicalChangeHash(nil) == "" {
		t.Fatal("empty change has no hash")
	}
}

func TestSpecBindingStateTransitions(t *testing.T) {
	var absent *SpecBinding
	if absent.Confirmed() || absent.Invalidated() || absent.IsStale("anything") {
		t.Fatal("nil binding must be neither confirmed, invalidated nor stale")
	}
	now := time.Now().UTC()
	binding := &SpecBinding{ChangeHash: "confirmed-hash", ConfirmedAt: &now, ConfirmedBy: 7}
	if !binding.Confirmed() || binding.Invalidated() {
		t.Fatal("fresh confirmation state is wrong")
	}
	if binding.IsStale("confirmed-hash") || !binding.IsStale("other-hash") || binding.IsStale("") {
		t.Fatal("staleness comparison is wrong")
	}
	later := now.Add(time.Minute)
	binding.InvalidatedAt = &later
	binding.InvalidReason = InvalidReasonSpecChanged
	if !binding.Confirmed() || !binding.Invalidated() {
		t.Fatal("invalidated binding must still record its confirmation")
	}
	binding.ConfirmedAt = &later
	binding.InvalidatedAt = nil
	binding.InvalidReason = ""
	if !binding.Confirmed() || binding.InvalidReason != "" {
		t.Fatal("reconfirmation did not clear invalidation")
	}
	unconfirmed := &SpecBinding{ChangeHash: "confirmed-hash"}
	if unconfirmed.Confirmed() || unconfirmed.IsStale("confirmed-hash") {
		t.Fatal("unconfirmed binding should not be confirmed or stale")
	}
}
