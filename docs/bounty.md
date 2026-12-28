# Bounty workspace

The Bounty workspace hunts authorized bug bounty and disclosure programs. It is separate from the pentest Projects view: a program owns a hidden internal project, and its tasks, findings, evidence and costs use the normal engine without appearing in the pentest lists. The agent and skill system is shared.

## Program model

| Object | Meaning |
|---|---|
| Program | Platform, handle, policy, current scope snapshot and reports |
| Scope snapshot | Immutable fetch of in/out-of-scope entries and the policy text |
| Approved snapshot | The snapshot whose entries are materialized into `project_scope` |
| Run | A normal task with `task_mode=bounty`, linked to the program's project |
| Report | Platform submission draft, status, ids and payouts for one finding |

The program page creates a project with `kind='bounty'`. The pentest Projects, Tasks and Findings lists filter that kind out; the program page reads the project's runs and findings directly, and **Bounty → Tasks** lists every run across the user's programs. **Remove program** (on the Bounty list and the program page) deletes the program, its hidden project, approved scope, runs, findings and reports after a confirmation; the handler deletes terminal runs and their files itself, because bounty runs are hidden from the pentest Tasks list. A run that is still running, paused or queued blocks the removal until it is stopped.

## Accounts and scope

Platform accounts are per user. HackerOne uses HTTP Basic (`username:token`); Bugcrowd uses `Authorization: Token …` on the US or EU hacking platform. Tokens are sealed in `secure_blobs` and only a masked hint is returned to the browser.

Sync is explicit from the program page, and the daily check (every hour, at most one fetch per program per 24 h) only fetches; it never tests a target. A fetch writes a **pending** snapshot. The approved snapshot remains enforced until an operator approves the diff; removed entries are denied immediately after approval. Deny rules win over allow rules.

Scope mapping:

- domains and `*.` wildcards become `project_scope` domain rules (a wildcard is stored on the registrable/declared host and covers its subdomains);
- IPs and CIDRs become IP/CIDR rules;
- URL assets with no path become host rules; path-bearing URLs become `url_prefix` rules, and a URL with a query stays exact `url`;
- mobile, source, hardware and "other" entries are kept for the operator but are not materialized as network rules.

A `url_prefix` rule matches the prefix URL and its descendant paths on a path-segment boundary (`/v1` covers `/v1/users`, not `/v10`). It is enforced by the same browser/sandbox/custom-tool URL policy as exact URL rules.

## Platform APIs

- HackerOne Hacker API: `/v1/hackers/programs`, `/programs/{handle}`, `/structured_scopes`, `/policy_versions`, `/bounty_table`, `/scope_exclusions`, `/weaknesses`; report creation at `POST /v1/hackers/reports`. The program object is accepted both bare and wrapped in `data` (the live API has returned both), and the newest policy version supplies the policy body, introduction, safe harbor, disclosure declaration and excluded categories when the program's `policy` attribute is empty. A program response without attributes is an error rather than a silent empty policy.
- Bugcrowd Hacker API: `/v1/engagements`, `/{id}/scope`, `/{id}/brief`, `/submissions`; draft submission is not available yet. US and EU are separate base URLs and tokens.

Both are rate limited; the adapters honor `Retry-After`, cap response size and never fetch a user-supplied host.

## Agent and policy

A program run uses `task_mode=bounty`. The planner and worker receive a code-owned **BountyGuidance** block (program, approved snapshot, policy excerpt, confirmed flags) and the `bugbounty-hunter`, `bounty-scope-policy` and `bounty-reporting` skills. The `bounty` built-in assistant is a scope-agnostic interactive hunter: the program policy and scope gate decide what may be tested, the matching skill decides how to test that asset type, and the prompt owns target selection, hypothesis validation, duplicate checks, report drafting and timeboxing. It ships with web search enabled and a 3600-second run budget, and its wrap-up hands off confirmed findings, open leads and the next best test.

The agent is told to prioritize reportable high-impact classes, verify with a reproducible PoC, measure impact, avoid duplicates and never submit. The operator-confirmed policy flags (automated scanning, brute force, max requests/second) are advisory in the prompt; the project scope, target gate, egress policy and interception rules are the enforced boundary. A run starts with `coverage_enabled=false` and `target_gate=true`. Turbo follows the program's **Auto-accept approvals** flag (off by default), can be selected per run in the start form, and can be toggled from the program's **Runs** list while the run is live (or in the task Overview); Turbo still leaves block rules, deny rules and human-only approvals to the operator.

The start form can also pin an LLM profile for the run. On a Bounty run that profile applies to the planner, workers, goal decomposer and reporter, even when those agents have their own global LLM bindings. Without a pinned profile, the usual agent binding → task chain → global precedence applies.

Bounty findings use the normal finding notification events. In **System → Notifications**, the project filter now lists each Bounty program's hidden project (marked **Bounty**) so a Telegram or other channel can include it. A channel with no project selected already covers every project. Existing events are not replayed when a channel is added; configure the channel before the findings you want pushed.

Bounty runs can also use Gmail or Outlook mailboxes. Connect one under **Bounty → Mailboxes**, assign it to the program on the same page, and optionally enable **Allow agent send (queued)**. The agent can search and read mail, but a send is only queued for operator approval and is never auto-approved by Turbo. See [mailboxes.md](mailboxes.md).

## Costs and payouts

The program page shows the number of allow/deny entries, open reports, **spend** from the LLM ledger attributed to the program's project, **paid** from recorded payouts, and **net** (paid minus spend). The Bounty list shows the same spend and paid figures per program. Spend uses the same priced `llm_usage` rows as the Costs page; while the Bounty workspace is enabled, Bounty projects are also included in the main Costs dashboard.

## Reports and submission

`Create report` on a finding copies its report body into a `bounty_reports` draft. The operator edits title, severity, CWE, asset, CVSS, body and impact, then can:

- copy the Markdown;
- submit to HackerOne with the program's numeric `weakness_id` and `structured_scope_id` (and required custom fields);
- record the platform report id/status and payouts.

Bugcrowd reports are exported for manual submission until its draft API is available. The agent never calls a submission endpoint.

## Limitations

- Mobile/source/hardware scopes are tracked but not automatically tested; supply the asset and use the normal skills/tools.
- Shell HTTP tools still use host/IP/CIDR egress; `url_prefix` and exact URL rules apply to browser and custom-tool URL checks. The target gate continues to enforce host-level target approval.
- Duplicate detection is local plus the program's disclosed reports; it is not a guarantee.

## Disabling the workspace

Set ARTEX_BOUNTY=off in .env (or the process environment) and restart.
The Bounty routes, daily sync, navigation entry and the built-in ounty
agent are not created; /bounty redirects to the dashboard. Existing
ounty_* tables and any saved programs/accounts remain, so setting
ARTEX_BOUNTY=on again restores the workspace without a schema change.
