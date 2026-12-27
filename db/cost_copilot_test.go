package db

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"
)

// TestCostSummaryFlagsCopilotSpend pins the credit dimension of the ledger:
// only usage recorded through a format=copilot profile is marked, and its USD
// cost is reported separately so the Costs view can show AI credits without
// implying that every dollar is a Copilot charge.
func TestCostSummaryFlagsCopilotSpend(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { d.Close() })

	suffix := time.Now().UnixNano()
	name := fmt.Sprintf("t-cost-copilot-%d", suffix)
	model := fmt.Sprintf("t-copilot-model-%d", suffix)
	id, err := d.SaveProfile(&LLMProfile{
		Name: name, Format: "copilot", Model: model, APIKey: "github_pat_test",
		PriceInputPerM: 2, PriceOutputPerM: 4,
	})
	if err != nil {
		t.Fatalf("SaveProfile: %v", err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM llm_usage WHERE profile_name=$1`, name)
		_, _ = d.Exec(`DELETE FROM llm_profiles WHERE id=$1`, id)
	})

	// 1M input × $2 + 250k output × $4 = $3.00, i.e. 300 AI credits.
	usage := LLMUsage{ProfileName: name, Model: model, Status: "ok", InputTokens: 1_000_000, OutputTokens: 250_000}
	if err := d.InsertLLMUsage(&usage); err != nil {
		t.Fatalf("InsertLLMUsage: %v", err)
	}

	summary, err := d.CostSummary(context.Background(), 0)
	if err != nil {
		t.Fatalf("CostSummary: %v", err)
	}
	var row *CostModelRow
	for i := range summary.ByModel {
		if summary.ByModel[i].Model == model {
			row = &summary.ByModel[i]
		}
	}
	if row == nil {
		t.Fatalf("model %q missing from ByModel", model)
	}
	if !row.Copilot {
		t.Fatal("copilot usage was not flagged")
	}
	if math.Abs(row.CopilotCostUSD-3) > 1e-9 {
		t.Fatalf("copilot cost = %.4f, want 3.00", row.CopilotCostUSD)
	}
	if math.Abs(row.CostUSD-row.CopilotCostUSD) > 1e-9 {
		t.Fatalf("model cost %.4f and copilot share %.4f must match", row.CostUSD, row.CopilotCostUSD)
	}
	// The total carries at least this row's Copilot share (other tests may add
	// usage of their own to the shared suite database).
	if summary.Total.CopilotCostUSD+1e-9 < 3 {
		t.Fatalf("total copilot cost = %.4f, want at least 3.00", summary.Total.CopilotCostUSD)
	}
}

// TestCostSummaryAppliesCopilotLongContextTier pins the tier join: a Copilot
// profile on GitHub's list prices is billed at the model's long-context row once
// the call's input tokens reach the published threshold, while a custom price
// keeps its single rate.
func TestCostSummaryAppliesCopilotLongContextTier(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { d.Close() })

	costOf := func(t *testing.T, profile *LLMProfile, input, output int64) float64 {
		t.Helper()
		before, err := d.CostSummary(context.Background(), 0)
		if err != nil {
			t.Fatalf("CostSummary (before): %v", err)
		}
		usage := LLMUsage{ProfileName: profile.Name, Model: profile.Model, Status: "ok", InputTokens: int(input), OutputTokens: int(output)}
		if err := d.InsertLLMUsage(&usage); err != nil {
			t.Fatalf("InsertLLMUsage: %v", err)
		}
		after, err := d.CostSummary(context.Background(), 0)
		if err != nil {
			t.Fatalf("CostSummary (after): %v", err)
		}
		return after.Total.CostUSD - before.Total.CostUSD
	}
	save := func(t *testing.T, suffix string, inputPrice float64) *LLMProfile {
		t.Helper()
		name := fmt.Sprintf("t-cost-tier-%s-%d", suffix, time.Now().UnixNano())
		id, err := d.SaveProfile(&LLMProfile{
			Name: name, Format: "copilot", Model: "gpt-6.2-sol", APIKey: "github_pat_test",
			PriceInputPerM: inputPrice, PriceOutputPerM: 10, PriceCacheReadPerM: 0.1, PriceCacheWritePerM: 2.5,
		})
		if err != nil {
			t.Fatalf("SaveProfile: %v", err)
		}
		t.Cleanup(func() {
			_, _ = d.Exec(`DELETE FROM llm_usage WHERE profile_name=$1`, name)
			_, _ = d.Exec(`DELETE FROM llm_profiles WHERE id=$1`, id)
		})
		return &LLMProfile{Name: name, Format: "copilot", Model: "gpt-6.2-sol"}
	}

	// GPT-6.2 Sol list prices: base $2 in / $10 out, long $4 in / $15 out (>272K).
	list := save(t, "list", 2)
	if got := costOf(t, list, 100_000, 100_000); math.Abs(got-1.2) > 1e-6 {
		t.Fatalf("under the threshold: cost = %.4f, want 1.20", got)
	}
	if got := costOf(t, list, 300_000, 100_000); math.Abs(got-2.7) > 1e-6 {
		t.Fatalf("above the threshold: cost = %.4f, want 2.70", got)
	}
	// A non-list price is never rewritten by the tier: 300k × $2.50 + 100k × $10.
	custom := save(t, "custom", 2.5)
	if got := costOf(t, custom, 300_000, 100_000); math.Abs(got-1.75) > 1e-6 {
		t.Fatalf("custom price: cost = %.4f, want 1.75", got)
	}
}
