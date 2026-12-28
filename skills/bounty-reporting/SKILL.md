---
name: bounty-reporting
description: "Use when turning a verified finding into a bug bounty report: decide whether it is reportable, map it to HackerOne or Bugcrowd fields, write reproducible evidence and measured impact, check for duplicates, redact secrets and leave submission to the operator."
---

# Bounty reporting

A report is a claim a triager can reproduce. The finding record and its evidence are the source of truth; this skill is the bridge from verified finding to platform draft.

## Reportability gate

Report only when all of these hold:

- The asset and action are in the approved scope and allowed by the program policy.
- The issue is exploitable in a real scenario, not theoretical, not a scanner message and not a version/CVE match.
- The mechanism was triggered with a reproducible request/command and the observed result shows the impact (data returned, state changed, privilege gained, command executed).
- The impact is measured, with the smallest proof that demonstrates the boundary and the numbers that show it ("3 of 20 variants returned another tenant's rows; 17 rejected").
- The finding is not a duplicate of an existing finding or a disclosed report for the same root cause, endpoint and parameter.

Do not report missing headers, self-XSS, clickjacking without a sensitive action, informational banners or low-impact oracles unless they chain into a real impact.

## Before writing

1. Read the finding, its evidence, the recorded traffic and the worker traces. Do not invent an unexecuted payload.
2. Run a duplicate pass: `list_task_findings`, the program's disclosed reports and the local Bounty reports. If it duplicates, extend the existing report or stop.
3. Confirm the affected asset's platform scope id, maximum severity and instructions.
4. Choose the severity from the demonstrated impact, not from the vulnerability class alone. Include a CVSS vector when it helps the triager.

## Report body

Use the platform's fields, but keep this order:

- **Title** — precise and exploit-oriented, naming the component and the failure.
- **Summary** — what happened, who is affected and why it matters, without repeating the title.
- **Affected asset** — exact host/path/parameter or mobile component, and the platform scope id.
- **Root cause** — the trust boundary or control that fails; cite the source when known.
- **Reproduction** — numbered steps with the exact request/command, parameters, accounts and observed responses. Redact credentials, cookies, tokens and personal data with `[REDACTED]` while preserving the mechanism.
- **Impact** — the attacker outcome, measured, with the denominator and what the defense blocked. Mark conditional effects as conditional.
- **Remediation** — the smallest fix that addresses the root cause.
- **Evidence** — links to the finding's evidence and traffic ids; quote only the decisive excerpt.

## Platform mapping

- **HackerOne**: title, severity (`none`/`low`/`medium`/`high`/`critical`), vulnerability information, impact, weakness (CWE), structured scope, required custom fields. Use `references/hackerone.md`.
- **Bugcrowd**: title, VRT category, target, severity (P1–P5), description, reproduction, impact. Draft submission is not available through the API yet; export for manual submission. Use `references/bugcrowd.md`.

## Submission

The agent never submits. Leave the report in `ready` status with the platform fields filled; the operator reviews, submits and records the platform report id/status. Never paste a real token, cookie or customer secret into a report or an attachment.
