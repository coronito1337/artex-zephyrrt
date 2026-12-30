---
name: browser-tools
description: "Use when a task needs a browser. Sends headless scraping/automation to a headless browser (e.g. blood-browser, when installed) and every human-verification step — CAPTCHA, 'verify you are human', email/SMS OTP, 2FA, SSO/MFA or interactive login — to the shared Chromium browser with operator take-over (Function → Browser). Read before choosing a browser so a human check does not stall the run."
---

# Browser tools

Two browser paths exist. Choose by whether a human has to act.

## Headless browser — scraping and automation

Use a headless browser for work that needs no human: JS-rendered HTML, bulk crawling,
extracting data, screenshots, running page JavaScript, and forms you can complete
autonomously.

- If `blood-browser` is installed in the worker image, prefer it for bulk/headless work:
  - `blood-browser html <url>`
  - `blood-browser screenshot <url> --full-page -o page.png`
  - `blood-browser eval <url> --script 'document.title'`
  - `blood-browser serve --cdp` (Playwright/Puppeteer) or `blood-browser mcp` for scripted/MCP use.
  It is headless-only and cannot hand a page to the operator.
- Otherwise use the browser MCP tools.

## Shared Chromium browser — human verification

For anything that needs the operator — a CAPTCHA, a "verify you are human" page, an
email/SMS OTP, a 2FA prompt, SSO/MFA, or an interactive login — use the shared Chromium
browser. The operator watches it live and takes over the same tab.

1. Drive the page with the browser MCP tools (the shared Chromium browser).
2. At the human step, call `ask_operator` with a screenshot and a precise ask.
3. The request points the operator at Function → Browser: Take over, then Hand back.
4. Continue in the same tab after their reply.

## Rules

- Never try to solve or bypass a CAPTCHA, OTP or 2FA.
- Do not use a headless-only browser (e.g. blood-browser) for a step that needs the
  operator: it has no live view and cannot hand off.
- If the shared browser is disabled, stop and tell the operator; do not silently
  substitute a headless browser for a human step.


## Record findings for future agents

When you discover a vulnerability or business-logic issue, record it as a formal
finding so later tasks can learn from it through the RSI lessons system:

1. **Create a finding with a descriptive `vulnclass`** (for example
   `business_logic`, `auth_bypass`, `input_validation`, `race_condition`). The
   frontend falls back to `vulnclass` when the name is empty.
2. **Set status to `confirmed`** once you are sure the issue is real. Changing a
   finding's status re-runs lesson extraction for its task automatically, so the
   lesson is available without waiting for the task to close.
3. **Optional: retest with a verdict** for richer lessons. A completed retest with
   `reproduced` adds a positive lesson; `fixed` or `inconclusive` adds a caution.
4. **Keep `vulnclass` names consistent** across agents so the dedupe key
   (`kind|category|company|cue|action`) stays stable and lessons merge instead of
   piling up near-duplicates.

## Save a lesson during the run

You can record a lesson immediately while you are still working instead of
waiting for task closure and a manual extract:

- Call `browser_save_lesson` (or `POST /api/tasks/{id}/lessons/save`) with:
  - `cue` — a short descriptor, usually the `vulnclass` or finding summary;
  - `action` — what to do about it;
  - `kind` — `positive`, `negative`, or `caution` (default `positive`);
  - optional `category_id` and `company_id` to scope it (defaults to the task's).
- The lesson lands in the shared `rsi_lessons` table immediately and is visible to
  every task that starts afterwards, because `ARTEX_RSI_LESSONS=inject` is on by
  default. Repeated saves are idempotent.

This is most useful for business-logic patterns, multi-step issues, and anything
future agents should know without waiting for the current task to finish.
