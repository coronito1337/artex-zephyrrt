---
name: bounty-scope-policy
description: "Use when hunting an authorized bug bounty or disclosure program: read and confirm the program scope and policy, classify in-scope and out-of-scope assets, respect rate limits and prohibited techniques, and stop when the approved snapshot is missing or has changed."
---

# Bounty scope and policy

The program page is the contract. ARTEX scope, the target gate, the egress policy and the interception rules are the code-enforced boundary; this skill explains how to work inside them and when to stop.

## Before the first request

1. Read the program's **in-scope** and **out-of-scope** sections and its **policy** (rules, safe harbor, disclosure, test accounts, prohibited techniques, rate limits).
2. Confirm the program page shows an **approved scope snapshot**. If it says pending, missing or changed, stop and ask the operator to review the diff; do not guess.
3. Note the asset type of every target: domain, wildcard, URL, IP/CIDR, mobile app, source code, hardware or other. Only network assets are enforced by the target gate; mobile/source/hardware entries are manual work and need the operator's asset.
4. Confirm the operator-approved flags: automated scanning, brute force, state-changing requests, test accounts, maximum request rate.

## Rules that override the goal

- **Deny wins.** A denied host, path or CIDR is never tested, even when an allow rule or a redirect reaches it. A DNS alias, CDN hostname or proxy route does not make an out-of-scope target in scope.
- **Stay on the approved snapshot.** A new subdomain found by recon is in scope only if the approved wildcard/domain covers it and the target gate accepts it. Do not widen scope yourself.
- **Respect rate limits and forbidden techniques.** No DoS, no social engineering, no physical testing, no third-party data, no credential brute force or automated scanning unless the program and operator allow it.
- **Use only the accounts the program allows.** Test accounts belong to the program; never create accounts, contact users or use real customer credentials unless explicitly authorized.
- **Minimal impact.** Prove on your own objects/accounts first. Touch at most the minimum non-owned data needed to demonstrate the boundary, prefer reversible changes and restore what you changed.
- **Stop on policy ambiguity.** If the policy is unclear, the scope changed, or a target answers in a way that suggests a gateway/VPN requirement, stop and ask the operator.

## Scope changes

When a sync shows a pending diff, the current approved scope remains in force until the operator approves the new version. Report the diff; do not start work on added assets. Removed assets are denied immediately.

## Hand-off

State the program, the approved snapshot id, the targets tested, the requests made and any blocked direction. Do not report a finding outside the approved scope.
