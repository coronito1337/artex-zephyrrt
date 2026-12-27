// GitHub Copilot per-token prices, in USD per 1M tokens.
//
// Source: https://docs.github.com/en/copilot/reference/copilot-billing/models-and-pricing
// (data/tables/copilot/models-and-pricing.yml in github/docs, fetched 2026-12-27).
// Copilot bills in AI credits where 1 credit = $0.01, at these per-token rates;
// filling a profile's four price fields from this table makes the Costs view
// report the same numbers Copilot charges.
//
// Entries are keyed by a punctuation-insensitive form of the model name, so
// "GPT-5.4 nano" and the API's "gpt-5.4-nano" both resolve to the same row.
// Thirteen models also bill a higher long-context row above a published input
// threshold; that second row is carried in `long` and is applied by the cost
// ledger (db/copilot_pricing.go holds the same table server-side), not by the
// four profile fields.

export type CopilotPrice = {
  /** USD per 1M fresh input tokens. */
  input: number;
  /** USD per 1M cached input tokens. */
  cachedInput: number;
  /** USD per 1M cache-write tokens (0 = the model has no cache-write cost). */
  cacheWrite: number;
  /** USD per 1M output tokens. */
  output: number;
  /** Display name in GitHub's table. */
  label: string;
  /** Higher row billed from `threshold` input tokens upward. */
  long?: { threshold: number; input: number; cachedInput: number; cacheWrite: number; output: number };
};

/** Punctuation-insensitive lookup key for a model name or API model ID. */
export function copilotPriceKey(model: string): string {
  return model
    .toLowerCase()
    .replace(/\[\^[^\]]*\]/g, "")
    .replace(/[^a-z0-9]/g, "");
}

export const COPILOT_PRICES: Readonly<Record<string, CopilotPrice>> = {
  /* anthropic */
  claudefable51: { input: 10, cachedInput: 0.25, cacheWrite: 12.5, output: 50, label: "Claude Fable 5.1" },
  claudefable52: { input: 8, cachedInput: 0.2, cacheWrite: 10, output: 40, label: "Claude Fable 5.2" },
  claudehaiku45: { input: 1, cachedInput: 0.1, cacheWrite: 1.25, output: 5, label: "Claude Haiku 4.5" },
  claudehaiku55: { input: 0.1, cachedInput: 0.01, cacheWrite: 0.125, output: 0.5, label: "Claude Haiku 5.5", long: { threshold: 100000, input: 0.5, cachedInput: 0.05, cacheWrite: 0.625, output: 2.5 } },
  claudeopus48: { input: 5, cachedInput: 0.5, cacheWrite: 6.25, output: 25, label: "Claude Opus 4.8" },
  claudeopus55: { input: 4, cachedInput: 0.2, cacheWrite: 5, output: 20, label: "Claude Opus 5.5" },
  claudeopus56: { input: 4, cachedInput: 0.2, cacheWrite: 5, output: 20, label: "Claude Opus 5.6" },
  claudesonnet4: { input: 3, cachedInput: 0.3, cacheWrite: 3.75, output: 15, label: "Claude Sonnet 4" },
  claudesonnet46: { input: 3, cachedInput: 0.3, cacheWrite: 3.75, output: 15, label: "Claude Sonnet 4.6" },
  claudesonnet5: { input: 2, cachedInput: 0.2, cacheWrite: 2.5, output: 10, label: "Claude Sonnet 5" },
  claudesonnet55: { input: 2, cachedInput: 0.1, cacheWrite: 2.5, output: 10, label: "Claude Sonnet 5.5" },
  claudesonnet56: { input: 2, cachedInput: 0.1, cacheWrite: 2.5, output: 10, label: "Claude Sonnet 5.6" },
  /* google */
  gemini4carbon: { input: 4, cachedInput: 0.2, cacheWrite: 0, output: 20, label: "Gemini 4 Carbon" },
  gemini4hydrogen: { input: 1.5, cachedInput: 0.075, cacheWrite: 0, output: 7.5, label: "Gemini 4 Hydrogen" },
  gemini4neon: { input: 3, cachedInput: 0.15, cacheWrite: 0, output: 15, label: "Gemini 4 Neon" },
  geminihelium: { input: 1.5, cachedInput: 0.075, cacheWrite: 0, output: 7.5, label: "Gemini Helium" },
  /* microsoft */
  maicode2flash: { input: 0.05, cachedInput: 0.005, cacheWrite: 0, output: 0.25, label: "MAI Code 2 Flash" },
  maicode2: { input: 0.5, cachedInput: 0.025, cacheWrite: 0, output: 2.5, label: "MAI Code 2" },
  /* moonshot */
  kimik31pro: { input: 2, cachedInput: 0.2, cacheWrite: 0, output: 10, label: "Kimi K3.1 Pro" },
  /* openai */
  gpt53codex: { input: 1.75, cachedInput: 0.175, cacheWrite: 0, output: 14, label: "GPT-5.3-Codex" },
  gpt54nano: { input: 0.2, cachedInput: 0.02, cacheWrite: 0, output: 1.25, label: "GPT-5.4 nano" },
  gpt56luna: { input: 0.2, cachedInput: 0.02, cacheWrite: 0.25, output: 1.2, label: "GPT-5.6 Luna", long: { threshold: 200000, input: 0.4, cachedInput: 0.04, cacheWrite: 0.5, output: 1.8 } },
  gpt56sol: { input: 4, cachedInput: 0.4, cacheWrite: 5, output: 20, label: "GPT-5.6 Sol", long: { threshold: 272000, input: 8, cachedInput: 0.8, cacheWrite: 10, output: 30 } },
  gpt6astra: { input: 10, cachedInput: 1, cacheWrite: 12.5, output: 50, label: "GPT-6 Astra", long: { threshold: 272000, input: 20, cachedInput: 2, cacheWrite: 25, output: 75 } },
  gpt6luna: { input: 0.1, cachedInput: 0.01, cacheWrite: 0.125, output: 0.5, label: "GPT-6 Luna", long: { threshold: 272000, input: 0.2, cachedInput: 0.02, cacheWrite: 0.25, output: 0.75 } },
  gpt6sol: { input: 2, cachedInput: 0.2, cacheWrite: 2.5, output: 10, label: "GPT-6 Sol", long: { threshold: 272000, input: 4, cachedInput: 0.4, cacheWrite: 5, output: 15 } },
  gpt61sol: { input: 2, cachedInput: 0.1, cacheWrite: 2.5, output: 10, label: "GPT-6.1 Sol", long: { threshold: 272000, input: 4, cachedInput: 0.2, cacheWrite: 5, output: 15 } },
  gpt61terra: { input: 1, cachedInput: 0.05, cacheWrite: 1.25, output: 5, label: "GPT-6.1 Terra", long: { threshold: 272000, input: 2, cachedInput: 0.1, cacheWrite: 2.5, output: 7.5 } },
  gpt62astra: { input: 8, cachedInput: 0.4, cacheWrite: 10, output: 40, label: "GPT-6.2 Astra", long: { threshold: 272000, input: 16, cachedInput: 0.8, cacheWrite: 20, output: 60 } },
  gpt62sol: { input: 2, cachedInput: 0.1, cacheWrite: 2.5, output: 10, label: "GPT-6.2 Sol", long: { threshold: 272000, input: 4, cachedInput: 0.2, cacheWrite: 5, output: 15 } },
  gpt63astra: { input: 8, cachedInput: 0.4, cacheWrite: 10, output: 40, label: "GPT-6.3 Astra", long: { threshold: 272000, input: 16, cachedInput: 0.8, cacheWrite: 20, output: 60 } },
  /* xai */
  grok45: { input: 2, cachedInput: 0.5, cacheWrite: 0, output: 6, label: "Grok 4.5", long: { threshold: 200000, input: 4, cachedInput: 1, cacheWrite: 0, output: 12 } },
  grok47: { input: 2, cachedInput: 0.5, cacheWrite: 0, output: 6, label: "Grok 4.7", long: { threshold: 200000, input: 4, cachedInput: 1, cacheWrite: 0, output: 12 } },
};

/** Looks up GitHub's published price for a Copilot model ID or display name. */
export function copilotPriceFor(model: string): CopilotPrice | undefined {
  const key = copilotPriceKey(model);
  return key ? COPILOT_PRICES[key] : undefined;
}

/** The four profile price inputs, in the form's string shape. */
export type CopilotPriceFields = { input: string; output: string; cacheRead: string; cacheWrite: string };

/** The four price inputs for a published row. */
export function copilotPriceStrings(price: CopilotPrice): CopilotPriceFields {
  return {
    input: String(price.input),
    output: String(price.output),
    cacheRead: String(price.cachedInput),
    cacheWrite: String(price.cacheWrite),
  };
}

/**
 * Reports whether the four form prices still equal a published row. This is the
 * preset's fingerprint: only then may they follow a model change, and only
 * then does the sheet claim the profile bills at the published rate. A
 * hand-entered or discounted price must never be overwritten or endorsed.
 */
export function copilotPricesMatch(prices: CopilotPriceFields, price: CopilotPrice): boolean {
  const same = (raw: string, want: number) => Math.abs(Number(raw) - want) < 1e-9;
  return (
    same(prices.input, price.input) &&
    same(prices.output, price.output) &&
    same(prices.cacheRead, price.cachedInput) &&
    same(prices.cacheWrite, price.cacheWrite)
  );
}

/**
 * AI credits for a USD amount. GitHub bills Copilot at 1 credit = $0.01, so a
 * USD ledger figure converts exactly; it is a display conversion, not a second
 * accounting unit.
 */
export const COPILOT_USD_PER_CREDIT = 0.01;

export function usdToCopilotCredits(usd: number): number {
  return usd / COPILOT_USD_PER_CREDIT;
}
