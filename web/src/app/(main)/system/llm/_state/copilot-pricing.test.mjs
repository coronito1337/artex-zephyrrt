import { COPILOT_PRICES, COPILOT_USD_PER_CREDIT, copilotPriceFor, copilotPriceKey, copilotPriceStrings, copilotPricesMatch, usdToCopilotCredits } from "./copilot-pricing.ts";
import assert from "node:assert/strict";
import test from "node:test";

test("pricing keys ignore punctuation so display names and API ids match", () => {
  assert.equal(copilotPriceKey("GPT-5.4 nano"), copilotPriceKey("gpt-5.4-nano"));
  assert.equal(copilotPriceKey("Claude Opus 5.5"), copilotPriceKey("claude-opus-5.5"));
  assert.equal(copilotPriceKey("GPT-5.3-Codex"), "gpt53codex");
});

test("known Copilot models resolve to GitHub's published prices", () => {
  const sol = copilotPriceFor("gpt-6.2-sol");
  assert.ok(sol, "GPT-6.2 Sol must resolve");
  assert.deepEqual(
    { input: sol.input, cachedInput: sol.cachedInput, cacheWrite: sol.cacheWrite, output: sol.output },
    { input: 2, cachedInput: 0.1, cacheWrite: 2.5, output: 10 },
  );

  const opus = copilotPriceFor("Claude Opus 5.5");
  assert.equal(opus?.output, 20);
  // Anthropic models carry a cache-write price; Google models do not.
  assert.ok((opus?.cacheWrite ?? 0) > 0);
  assert.equal(copilotPriceFor("gemini-4-neon")?.cacheWrite, 0);
});

test("unknown or empty models do not resolve", () => {
  assert.equal(copilotPriceFor("some-private-model"), undefined);
  assert.equal(copilotPriceFor("   "), undefined);
});

test("every row is well formed", () => {
  for (const [key, price] of Object.entries(COPILOT_PRICES)) {
    assert.equal(key, copilotPriceKey(key), `key ${key} must be normalized`);
    assert.ok(price.input >= 0 && price.output > 0, `price ${key} must be positive`);
    assert.ok(price.cachedInput >= 0 && price.cacheWrite >= 0, `cache prices ${key} must not be negative`);
    assert.ok(price.label.trim().length > 0, `label ${key} must be set`);
  }
});

test("credits convert at GitHub's 1 credit = $0.01", () => {
  assert.equal(COPILOT_USD_PER_CREDIT, 0.01);
  assert.equal(usdToCopilotCredits(1), 100);
  assert.equal(usdToCopilotCredits(0.37), 37);
  assert.equal(usdToCopilotCredits(0), 0);
});

test("price fields follow the published row, and the fingerprint only matches it", () => {
  const sol = copilotPriceFor("gpt-6.2-sol");
  assert.ok(sol);
  const fields = copilotPriceStrings(sol);
  assert.deepEqual(fields, { input: "2", output: "10", cacheRead: "0.1", cacheWrite: "2.5" });
  assert.equal(copilotPricesMatch(fields, sol), true);
  // Another model's row is a different fingerprint.
  assert.equal(copilotPricesMatch(fields, copilotPriceFor("gpt-6.3-astra")), false);
  // A near-miss (a custom or discounted price) is not the published value.
  assert.equal(copilotPricesMatch({ ...fields, output: "10.01" }, sol), false);
  assert.equal(copilotPricesMatch({ ...fields, cacheWrite: "" }, sol), false);
});

test("the long-context row is carried where GitHub publishes one", () => {
  const sol = copilotPriceFor("GPT-6.2 Sol");
  assert.ok(sol?.long, "GPT-6.2 Sol has a long-context row");
  assert.equal(sol.long.threshold, 272000);
  assert.deepEqual(
    { input: sol.long.input, cachedInput: sol.long.cachedInput, cacheWrite: sol.long.cacheWrite, output: sol.long.output },
    { input: 4, cachedInput: 0.2, cacheWrite: 5, output: 15 },
  );
  // Models without a second row leave it undefined, and the base fingerprint
  // never depends on it.
  assert.equal(copilotPriceFor("gpt-5.4-nano")?.long, undefined);
  assert.equal(copilotPricesMatch(copilotPriceStrings(sol), sol), true);
});
