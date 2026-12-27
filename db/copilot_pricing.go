package db

import "strings"

// Long-context pricing for GitHub Copilot.
//
// Copilot's published table charges a higher rate for some models once a call's
// input tokens cross a threshold (100K, 200K or 272K). A profile carries one
// price per bucket, so this table supplies the second tier. It is applied only
// while the profile still bills at GitHub's published base row — a discounted
// or hand-entered price keeps its single rate, because a tier the operator did
// not choose must not silently override their number.
//
// Source: https://docs.github.com/en/copilot/reference/copilot-billing/models-and-pricing
// (data/tables/copilot/models-and-pricing.yml in github/docs, fetched 2026-12-27).
// Regenerate with the same source as web/src/app/(main)/system/llm/_state/copilot-pricing.ts.

type tierPrices struct {
	input      float64 // USD per 1M fresh input tokens
	cached     float64 // USD per 1M cached input tokens
	cacheWrite float64 // USD per 1M cache-write tokens
	output     float64 // USD per 1M output tokens
}

type copilotTier struct {
	modelKey  string // punctuation-insensitive model key, see copilotPriceKey
	threshold int64  // input tokens at or above which the long-context row applies
	base      tierPrices
	long      tierPrices
}

var copilotTiers = []copilotTier{
	{modelKey: "claudehaiku55", threshold: 100000, base: tierPrices{0.1, 0.01, 0.125, 0.5}, long: tierPrices{0.5, 0.05, 0.625, 2.5}},
	{modelKey: "gpt56luna", threshold: 200000, base: tierPrices{0.2, 0.02, 0.25, 1.2}, long: tierPrices{0.4, 0.04, 0.5, 1.8}},
	{modelKey: "gpt56sol", threshold: 272000, base: tierPrices{4, 0.4, 5, 20}, long: tierPrices{8, 0.8, 10, 30}},
	{modelKey: "gpt61sol", threshold: 272000, base: tierPrices{2, 0.1, 2.5, 10}, long: tierPrices{4, 0.2, 5, 15}},
	{modelKey: "gpt61terra", threshold: 272000, base: tierPrices{1, 0.05, 1.25, 5}, long: tierPrices{2, 0.1, 2.5, 7.5}},
	{modelKey: "gpt62astra", threshold: 272000, base: tierPrices{8, 0.4, 10, 40}, long: tierPrices{16, 0.8, 20, 60}},
	{modelKey: "gpt62sol", threshold: 272000, base: tierPrices{2, 0.1, 2.5, 10}, long: tierPrices{4, 0.2, 5, 15}},
	{modelKey: "gpt63astra", threshold: 272000, base: tierPrices{8, 0.4, 10, 40}, long: tierPrices{16, 0.8, 20, 60}},
	{modelKey: "gpt6astra", threshold: 272000, base: tierPrices{10, 1, 12.5, 50}, long: tierPrices{20, 2, 25, 75}},
	{modelKey: "gpt6luna", threshold: 272000, base: tierPrices{0.1, 0.01, 0.125, 0.5}, long: tierPrices{0.2, 0.02, 0.25, 0.75}},
	{modelKey: "gpt6sol", threshold: 272000, base: tierPrices{2, 0.2, 2.5, 10}, long: tierPrices{4, 0.4, 5, 15}},
	{modelKey: "grok45", threshold: 200000, base: tierPrices{2, 0.5, 0, 6}, long: tierPrices{4, 1, 0, 12}},
	{modelKey: "grok47", threshold: 200000, base: tierPrices{2, 0.5, 0, 6}, long: tierPrices{4, 1, 0, 12}},
}

// copilotPriceKey mirrors the web table's lookup key: lower-case, letters and
// digits only, so "GPT-5.4 nano", "gpt-5.4-nano" and a footnote marker all
// resolve to the same row. It is also the SQL expression the cost query uses.
func copilotPriceKey(model string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(model) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sameTierPrice(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 1e-9
}

func sameTierPrices(a, b tierPrices) bool {
	return sameTierPrice(a.input, b.input) &&
		sameTierPrice(a.cached, b.cached) &&
		sameTierPrice(a.cacheWrite, b.cacheWrite) &&
		sameTierPrice(a.output, b.output)
}

// copilotLongTier reports the long-context rates to use for a call, or ok=false
// when the profile is not a Copilot profile, names a model without a second
// tier, no longer bills at the published base row, or stayed under the
// threshold.
func copilotLongTier(format, model string, prices tierPrices, inputTokens int64) (tierPrices, bool) {
	if !strings.EqualFold(strings.TrimSpace(format), "copilot") {
		return prices, false
	}
	key := copilotPriceKey(model)
	if key == "" {
		return prices, false
	}
	for _, tier := range copilotTiers {
		if tier.modelKey != key {
			continue
		}
		if !sameTierPrices(prices, tier.base) || inputTokens < tier.threshold {
			return prices, false
		}
		return tier.long, true
	}
	return prices, false
}

// copilotTierValues is the SQL twin of copilotTiers, joined into the cost ledger
// query on the same key and price fingerprint.
const copilotTierValues = `
    ('claudehaiku55', 100000::bigint, 0.1::numeric, 0.01::numeric, 0.125::numeric, 0.5::numeric, 0.5::numeric, 0.05::numeric, 0.625::numeric, 2.5::numeric),
    ('gpt56luna', 200000::bigint, 0.2::numeric, 0.02::numeric, 0.25::numeric, 1.2::numeric, 0.4::numeric, 0.04::numeric, 0.5::numeric, 1.8::numeric),
    ('gpt56sol', 272000::bigint, 4::numeric, 0.4::numeric, 5::numeric, 20::numeric, 8::numeric, 0.8::numeric, 10::numeric, 30::numeric),
    ('gpt61sol', 272000::bigint, 2::numeric, 0.1::numeric, 2.5::numeric, 10::numeric, 4::numeric, 0.2::numeric, 5::numeric, 15::numeric),
    ('gpt61terra', 272000::bigint, 1::numeric, 0.05::numeric, 1.25::numeric, 5::numeric, 2::numeric, 0.1::numeric, 2.5::numeric, 7.5::numeric),
    ('gpt62astra', 272000::bigint, 8::numeric, 0.4::numeric, 10::numeric, 40::numeric, 16::numeric, 0.8::numeric, 20::numeric, 60::numeric),
    ('gpt62sol', 272000::bigint, 2::numeric, 0.1::numeric, 2.5::numeric, 10::numeric, 4::numeric, 0.2::numeric, 5::numeric, 15::numeric),
    ('gpt63astra', 272000::bigint, 8::numeric, 0.4::numeric, 10::numeric, 40::numeric, 16::numeric, 0.8::numeric, 20::numeric, 60::numeric),
    ('gpt6astra', 272000::bigint, 10::numeric, 1::numeric, 12.5::numeric, 50::numeric, 20::numeric, 2::numeric, 25::numeric, 75::numeric),
    ('gpt6luna', 272000::bigint, 0.1::numeric, 0.01::numeric, 0.125::numeric, 0.5::numeric, 0.2::numeric, 0.02::numeric, 0.25::numeric, 0.75::numeric),
    ('gpt6sol', 272000::bigint, 2::numeric, 0.2::numeric, 2.5::numeric, 10::numeric, 4::numeric, 0.4::numeric, 5::numeric, 15::numeric),
    ('grok45', 200000::bigint, 2::numeric, 0.5::numeric, 0::numeric, 6::numeric, 4::numeric, 1::numeric, 0::numeric, 12::numeric),
    ('grok47', 200000::bigint, 2::numeric, 0.5::numeric, 0::numeric, 6::numeric, 4::numeric, 1::numeric, 0::numeric, 12::numeric)
`
