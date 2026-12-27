package db

import "testing"

func TestCopilotLongTier(t *testing.T) {
	list := tierPrices{2, 0.1, 2.5, 10} // GPT-6.2 Sol, published base row
	cases := []struct {
		name    string
		format  string
		model   string
		prices  tierPrices
		input   int64
		want    tierPrices
		wantHit bool
	}{
		{"under the threshold keeps the base rate", "copilot", "gpt-6.2-sol", list, 100_000, list, false},
		{"at the threshold switches to the long row", "copilot", "gpt-6.2-sol", list, 272_000, tierPrices{4, 0.2, 5, 15}, true},
		{"above the threshold switches to the long row", "copilot", "gpt-6.2-sol", list, 400_000, tierPrices{4, 0.2, 5, 15}, true},
		{"display names resolve", "copilot", "GPT-6.2 Sol", list, 400_000, tierPrices{4, 0.2, 5, 15}, true},
		{"a model without a second tier is untouched", "copilot", "gpt-5.4-nano", tierPrices{0.2, 0.02, 0, 1.25}, 400_000, tierPrices{0.2, 0.02, 0, 1.25}, false},
		{"a custom price keeps its single rate", "copilot", "gpt-6.2-sol", tierPrices{3, 0.1, 2.5, 10}, 400_000, tierPrices{3, 0.1, 2.5, 10}, false},
		{"another provider is never tiered", "openai", "gpt-6.2-sol", list, 400_000, list, false},
		{"an empty model is untouched", "copilot", "", list, 400_000, list, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, hit := copilotLongTier(tc.format, tc.model, tc.prices, tc.input)
			if hit != tc.wantHit {
				t.Fatalf("hit = %v, want %v", hit, tc.wantHit)
			}
			if got != tc.want {
				t.Fatalf("prices = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestUsageCostMicrosCopilotTier(t *testing.T) {
	list := &LLMProfile{
		Format: "copilot", Model: "gpt-6.2-sol",
		PriceInputPerM: 2, PriceOutputPerM: 10, PriceCacheReadPerM: 0.1, PriceCacheWritePerM: 2.5,
	}
	cases := []struct {
		name  string
		p     *LLMProfile
		input int64
		want  int64
	}{
		{"base row under the threshold", list, 100_000, 1_200_000},
		// 300k fresh × $4 + 100k out × $15 = 2.70
		{"long row above the threshold", list, 300_000, 2_700_000},
		// 300k × $2 (custom) + 100k × $10 = 1.60
		{"custom input price is not tiered", &LLMProfile{
			Format: "copilot", Model: "gpt-6.2-sol",
			PriceInputPerM: 2.5, PriceOutputPerM: 10, PriceCacheReadPerM: 0.1, PriceCacheWritePerM: 2.5,
		}, 300_000, 1_750_000},
		// Same numbers on a non-Copilot profile stay at the base rate: 1.60.
		{"other formats are never tiered", &LLMProfile{
			Format: "openai", Model: "gpt-6.2-sol",
			PriceInputPerM: 2, PriceOutputPerM: 10, PriceCacheReadPerM: 0.1, PriceCacheWritePerM: 2.5,
		}, 300_000, 1_600_000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			micros, priced := UsageCostMicros(tc.input, 100_000, 0, 0, tc.p)
			if !priced {
				t.Fatal("expected a priced profile")
			}
			if micros != tc.want {
				t.Fatalf("micros = %d, want %d", micros, tc.want)
			}
		})
	}
}
