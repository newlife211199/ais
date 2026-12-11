package core

import "testing"

func TestSelectBestAccountRankingAndTieBreaks(t *testing.T) {
	inv := ProviderInventory{
		Provider: "codex",
		Registered: []AccountEntry{
			{Provider: "codex", Name: "low5h", Kind: AccountRegistered, Active: true},
			{Provider: "codex", Name: "high5h", Kind: AccountRegistered, Active: false},
			{Provider: "codex", Name: "tie5h_highweek", Kind: AccountRegistered, Active: false},
		},
		Default: &AccountEntry{Provider: "codex", Name: "default", Kind: AccountDefault, Active: false},
		Unlinked: []AccountEntry{
			{Provider: "codex", Name: "ext", Kind: AccountUnlinked, DataDir: "/tmp/ext"},
		},
	}

	quotas := map[string][]QuotaGroup{
		UsageCacheKey("codex", AccountRegistered, "low5h", ""): {{
			Name: "Codex",
			Buckets: []QuotaBucket{
				{Name: "5h", Window: "5h", RemainingFraction: 0.25},
				{Name: "weekly", Window: "weekly", RemainingFraction: 0.90},
			},
		}},
		UsageCacheKey("codex", AccountRegistered, "high5h", ""): {{
			Name: "Codex",
			Buckets: []QuotaBucket{
				{Name: "5h", Window: "5h", RemainingFraction: 0.80},
				{Name: "weekly", Window: "weekly", RemainingFraction: 0.40},
			},
		}},
		UsageCacheKey("codex", AccountRegistered, "tie5h_highweek", ""): {{
			Name: "Codex",
			Buckets: []QuotaBucket{
				{Name: "5h", Window: "5h", RemainingFraction: 0.80},
				{Name: "weekly", Window: "weekly", RemainingFraction: 0.75},
			},
		}},
		UsageCacheKey("codex", AccountDefault, "default", ""): {{
			Name: "Codex",
			Buckets: []QuotaBucket{
				{Name: "5h", Window: "5h", RemainingFraction: 0.50},
				{Name: "weekly", Window: "weekly", RemainingFraction: 0.95},
			},
		}},
		UsageCacheKey("codex", AccountUnlinked, "ext", "/tmp/ext"): {{
			Name: "Codex",
			Buckets: []QuotaBucket{
				{Name: "5h", Window: "5h", RemainingFraction: 1.0},
				{Name: "weekly", Window: "weekly", RemainingFraction: 1.0},
			},
		}},
	}

	best, ok := SelectBestAccount("codex", inv, quotas)
	if !ok {
		t.Fatal("expected best account")
	}
	if best.Name != "tie5h_highweek" || best.Min5h != 0.80 || best.MinWeek != 0.75 {
		t.Fatalf("unexpected best account: %#v", best)
	}

	// On exact tie, active account wins.
	inv2 := ProviderInventory{
		Provider: "agy",
		Registered: []AccountEntry{
			{Provider: "agy", Name: "a1", Kind: AccountRegistered, Active: false},
			{Provider: "agy", Name: "b1", Kind: AccountRegistered, Active: true},
		},
	}
	q2 := map[string][]QuotaGroup{
		UsageCacheKey("agy", AccountRegistered, "a1", ""): {{Name: "G", Buckets: []QuotaBucket{{Window: "5h", RemainingFraction: 0.9}, {Window: "weekly", RemainingFraction: 0.9}}}},
		UsageCacheKey("agy", AccountRegistered, "b1", ""): {{Name: "G", Buckets: []QuotaBucket{{Window: "5h", RemainingFraction: 0.9}, {Window: "weekly", RemainingFraction: 0.9}}}},
	}
	best2, ok := SelectBestAccount("agy", inv2, q2)
	if !ok || best2.Name != "b1" {
		t.Fatalf("expected active account b1 on tie, got %#v (ok=%v)", best2, ok)
	}

	if _, ok := SelectBestAccount("codex", inv, map[string][]QuotaGroup{}); ok {
		t.Fatal("expected false when no valid quotas exist")
	}
}
