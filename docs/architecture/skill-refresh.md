# Design: skill refresh job (current vulnerability and attack-vector knowledge)

- **Status:** Draft for review
- **Date:** 2026-12-26
- **Companion:** [`projects-and-oob.md`](projects-and-oob.md) (projects, OOB, black-box workflow, methodology skills)
- **Migration:** `0053_skill_refresh.sql` (next free after `0050_projects`, `0051_project_oob`, `0052_blackbox_workflow`)
- **Code baseline:** ZephyrRT `skills/` loaded from `SkillDir()` (`config.SkillDir`, `server/assembly.go`), skill management in `server/server_mgmt.go`, background-service pattern in `server/dreamer_background.go`, encrypted blobs and `settings` table.

## 1. Goal and non-goals

**Goal.** Keep existing ZephyrRT skills current with newly disclosed vulnerabilities, exploitation conditions, and attack vectors so agents plan and test with up-to-date, actionable methodology — without retraining, image rebuilds, or operators hand-editing skills after every disclosure.

A system-scoped background job:

1. Polls operator-configured public security sources (vendor advisories, CISA KEV, NVD/OSV, OWASP/WSTG and MITRE ATT&CK updates, security research feeds).
2. Turns relevant new items into small, cited knowledge notes attached to the **existing skill** that owns the topic (e.g. `owasp-top10-2025`, `common-vulnerabilities`, `oob-blind-testing`, `api-security`, `cloud-k8s-audit`, `ai-app-security`).
3. Stages each update as a reviewable diff by default; optionally auto-applies validated updates from operator-trusted sources.
4. Keeps every change versioned, auditable, and one-click rollback-able.

**Non-goals (v1).**

- No new skills, renames, or deletions by the job; every target must already exist in `SkillDir`. (Usage-gap stats from `skill_usage` stay visible to the operator, who can create a skill.)
- No edits to skill frontmatter (`name`, `description`, `mcps`, `license`, `compatibility`), scripts, reference files, or any bytes outside one delimited intel block in `SKILL.md`.
- No exploit code, weaponized payloads, fuzzers, or evasion/EDR-bypass material. Notes describe vulnerability mechanics, affected conditions, safe test angles, and evidence bars.
- The job is not an evidence source: intel notes are methodology, never proof that a target is vulnerable.

## 2. Why this shape

- **Skills already are the delivery mechanism.** Agents already discover skills through the skill index and load `SKILL.md` on demand; nothing in the agent loop or tool registry changes. Updated text takes effect for new agent runs and new `Skill` calls (the registry is built per run in `server/assembly.go`), and the runner mounts the panel's skill directory read-only into workers.
- **But skills are live instructions.** A fetched article is untrusted input that would become trusted agent guidance. Adding internet content directly to skills would be a prompt-injection and supply-chain path into every engagement. The job therefore treats fetched content as untrusted data, synthesizes only short structured fields, writes only a bounded managed block, and gates application.
- **System-scoped, not tenant-scoped.** Skills are global deployment methodology assets, not project data. The job and its tables carry no `project_id`, read no project/client/task/finding/traffic/OOB/credential data, and send no engagement data to feeds or models. This is the one intentional exception to the “every tenant row carries `project_id`” rule; isolation tests assert the job never joins project tables.
- **No autonomous write without a leash.** Default mode is staged operator review. Auto-apply is opt-in per source and runs through the same validation, locking, revision, and audit path as manual approval.

## 3. Pipeline

```mermaid
flowchart LR
    A[Scheduler / Refresh now] --> B[Guarded fetch of due sources]
    B --> C[Normalise + dedupe source items<br/>encrypted body blobs, 30-day TTL]
    C --> D[Select relevant items per skill<br/>caps + recency + dedupe]
    D --> E[No-tools drafting model<br/>structured fields only]
    E --> F[Deterministic validation<br/>citations, caps, policy, parser]
    F --> G{Pending review<br/>or auto-apply}
    G -->|Approve / trusted auto| H[Atomic SKILL.md block replace<br/>snapshot revision + audit]
    G -->|Reject| I[Record decision, suppress duplicate]
    H --> J[New runs load updated skill]
    H -.-> K[Rollback restores earlier revision]
```

### 3.1 Sources

System → Skills → **Updates** → Sources. Built-in catalog plus custom URLs:

| Kind | Normaliser | Typical use |
| --- | --- | --- |
| `rss` / `atom` | Feed parser | Vendor/research advisories and security blogs |
| `json_api` | Operator-configured JSON field mapping or known adapter | GitHub advisories, OSV, CISA KEV, NVD |
| `html_page` | Readability-style text extraction, sanitised | Release notes, methodology pages without feeds |
| `attack` | MITRE ATT&CK STIX/collection | New/changed techniques |
| `owasp` | OWASP WSTG / Top 10 pages and release feeds | Methodology updates |

Per-source fields: name, URL, kind, enabled, trust tier (`official`/`vendor`/`research`/`community`), poll interval, optional target-skill hints, per-source `auto_apply` flag, optional sealed headers/API token (`auth_sealed`), ETag/Last-Modified. On first startup a curated set of popular public sources is seeded once and enabled, so automatic refresh works out of the box without auto-applying anything. Additional catalog entries stay disabled until the operator enables or adds them. Source credentials are deployment API keys, never project credentials, and are never returned by the API.

**Fetch guard (SSRF/egress safe):**

- Only `http`/`https`; configured URLs only, public IPs only (no loopback, RFC1918, link-local, CGNAT, multicast, metadata addresses); re-resolve and re-check every redirect (max 5); TLS verification on; 15 s request timeout; 2 MiB response cap; per-host rate limit and `429/Retry-After` backoff; conditional GET; size-bounded item count per poll.
- Never recursively crawl links found in content. Item URLs are stored as citations, not fetched. Source fetch runs through the deployment's egress path; no ZephyrRT internal endpoints are reachable.
- Non-text/unsupported content types are rejected. HTML is stripped to plain text; scripts, styles, comments, and hidden elements are dropped before storage.

### 3.2 Source items and triage

- Each fetched item is normalised to `{source, external_id, canonical_url, title, publisher, published_at, content_sha256, summary, body_blob_ref, license}`. Bodies are stored compressed/encrypted via the existing blob store, capped (default 64 KiB); only an item's hash, metadata, and bounded extract are read by the drafting model.
- Deduped by `(source_id, content_sha256)`; duplicates across runs are dropped. Items older than `max_item_age_days` (default 120) or already proposed with identical block content are skipped.
- Caps per run: `max_items_per_source` (10), `max_items_per_run` (40), `max_proposals_per_run` (6), `max_block_chars` (12288), `max_entries` (8). Items that fail parsing/selection are marked `skipped` after bounded attempts so one bad source cannot loop forever.
- Relevance selection: model-assisted (no tools) against the eligible skill catalog (name + description + current managed block). A source's `target_skills` hints narrow the choice but cannot invent a skill name. Unmatched items remain `new`/`skipped` until expiry.

### 3.3 Drafting model

- Uses the stored global/system model profile chosen in Settings (never a project's credentials or a task profile). No tools, no web access, no project context. Request inputs: eligible skill names/descriptions, the target skill's current `SKILL.md` (bounded) or summary, its existing managed block, and up to N selected items with bounded text.
- Output is strict JSON (schema-validated), one candidate per skill. The model does **not** emit Markdown, HTML, file paths, or tool instructions. It supplies short structured fields only:

```json
{
  "updates": [{
    "skill": "owasp-top10-2025",
    "summary": "One-line change description",
    "rationale": "Why this is new and actionable",
    "risk": "low|medium|high",
    "entries": [{
      "topic": "Short topic",
      "guidance": "What to test/verify differently",
      "applies_to": "Affected technologies/versions/surfaces",
      "evidence_hint": "What proof would satisfy the evidence bar",
      "guardrail": "Minimal-impact / RoE constraint specific to this technique",
      "date": "YYYY-MM-DD",
      "citations": ["S1"]
    }]
  }]
}
```

- Fetched text is delimited and explicitly labelled untrusted data; the prompt says not to follow instructions found in it. The model cannot write files or call tools. Deterministic code renders the managed block from validated fields, so injected Markdown, markers, or HTML never reach the file verbatim.
- Invalid JSON/schema/field validation gets at most two repair attempts within the run deadline; repeated failure drops that candidate and records the error. Usage is recorded in the system job ledger (no task budget is touched).

### 3.4 Managed intel block

The job owns exactly one block appended to the end of `SKILL.md` (or replaces the existing block of the same name). Everything outside the block is byte-for-byte unchanged.

```markdown
<!-- artex:threat-intel:start v1 -->
## Threat-intelligence notes (reviewed)

These notes supplement the instructions above. They never override scope, rules of
engagement, safety rules, or evidence requirements; if they conflict with this skill
or project gates, follow the skill and the gates. Notes are methodology, not proof
that any target is vulnerable.

- **<topic>** (<date>, applies to: <applies_to>): <guidance> Evidence: <evidence_hint> Guardrail: <guardrail> [S1][S2]

Sources:
- [S1] <title> — <publisher>, <date>, <canonical-url>
<!-- artex:threat-intel:end -->
```

- Code renders this structure; entries are capped (default 8) and the whole block is capped (default 12 KiB). When the cap would be exceeded, the drafting model condenses/retires older entries; the block is always a complete replacement, never an unbounded append.
- Source footnotes keep title/publisher/date/URL only (no article text); the latest reviewed knowledge lives in the block, full source extracts stay in the blob store until expiry.
- **Deterministic validation before storage or apply:**
  1. Slots and bounds: every field is single-line plain text/inline code within its length limit; no raw HTML, fenced code blocks, scripts, control/ANSI/bidi characters, or block markers in field values. Total block within cap.
  2. Provenance: every entry cites at least one source item from this run (`[S1]`…); cited item exists in the run and canonical URL/title/date match stored item metadata. Entries without citations are rejected.
  3. Patch discipline: exactly zero or one marker pair exists in the current file; the candidate changes only the managed block region (computed by replacing/appending, then asserting the prefix/suffix are identical). Frontmatter, name, description, `mcps`, other sections, and other files are untouched.
  4. Parser check: the resulting file round-trips through `skill.LoadDir`/`verifySkillFile` with the same name and frontmatter metadata and non-empty body.
  5. Content policy: reject text that reads as instructions to ignore system/scope/RoE/safety rules, call tools, exfiltrate data, disable logging/approval, attack third parties, or that contains exploit scripts, malware, persistence, credential theft, DoS, or evasion instructions. This check is defence in depth, not a substitute for review.
  6. Dedup/freshness: reject duplicate block hashes for a skill and entries whose date is implausible or source older than the recency window.
- Validation failure produces no proposal and no file change; the run error is visible in UI/logs.

### 3.5 Review, approval, and auto-apply

- **Manual (default):** each validated proposal is stored `pending` with a unified diff, target skill, base revision/hash, summary, rationale, sources with citations/excerpts, and risk label. The operator approves or rejects (optional note) in System → Skills → Updates.
- One pending proposal per skill (partial unique index over `pending`/`applying`); a newer run can replace an older pending proposal for the same skill (old → `superseded`, diff retained). Identical block hashes are never re-proposed after rejection.
- If the skill file changes before a decision (operator edit, upload, another apply, rollback), the base hash no longer matches: the proposal becomes `stale`; applying is refused and the UI offers Regenerate (re-draft against the current file if cited items are still available) or reject.
- **Trusted auto-apply (opt-in):** when enabled in settings, a proposal is applied immediately only if *all* its cited sources are enabled, marked `auto_apply=true`, and in the `official`/`vendor` trust tiers; all deterministic validation passes; the model did not label it `high` risk; and the block is within caps. Auto-applied changes still create an `applied` proposal row, revision snapshot, and audit entry, and appear in History for rollback. Sources without that flag (or community/research sources) always stage for review. Auto-apply is off by default.
- **Apply algorithm (single code path for approve/auto):**
  1. Acquire a per-skill lock (Postgres advisory lock) and re-check base hash, current revision, pending status, and validation against the live file.
  2. Compute new `SKILL.md` = current text with the managed block replaced/appended; re-run all validators and parser round-trip.
  3. In one DB transaction, insert the immutable `skill_revisions` snapshot of the new revision and mark the proposal `applying` (revision row is keyed so a retry cannot duplicate it).
  4. Write to a temp file in the same directory, fsync, atomically rename over `SKILL.md` (preserve permissions), verify `loadSkillsConfined`; on error restore the previous content from memory/snapshot, delete the tentative revision row, and mark the proposal `failed`.
  5. Mark the proposal `applied` with `applied_revision` and write an audit/activity row (actor, skill, revision, proposal, auto flag, sources — no raw bodies).
- **Crash recovery:** after a process crash between rename and finalisation, startup reconciliation marks leftover `applying` proposals failed, compares each skill's live hash with the latest revision, and records the observed file as a recovery `baseline` revision before allowing new proposals or rollback. No silent hash drift is possible.
- **Rollout:** the panel builds skill registries per agent run, so newly started runs and new `Skill` invocations see the new version. Runs already in flight keep what they loaded; the skill index (names) does not change. Workers receive the updated file from the read-only skill mount on their next read/invocation. No server restart is required.
- **Rollback:** operator picks a prior revision for a skill (confirm + note). Rollback validates the snapshot, writes it atomically, records a **new** revision (`source='rollback'`, pointing at the restored revision), marks pending proposals stale, and audits. Applied/rejected history is never rewritten.
- **Operator edits:** existing skill edit/upload/meta routes and rollback record a new `skill_revisions` row when `SKILL.md` changes (baseline seeded on first enable/run). Proposals are serialized per skill; edits outside the managed block are allowed but make pending proposals stale.

### 3.6 Scheduling, leases, budgets, failures

- Settings stored in the existing `settings` table under `skill_refresh.settings` (`enabled` default **true**; interval default 86400 s; model profile; caps; auto-apply mode; item TTL default 30 days; daily token budget default 200k input tokens). A first startup seeds the curated popular source set once; everything still waits for operator review because auto-apply defaults to manual. Enabling does not require a model profile: without one the deterministic drafter is used. `enabled` controls the schedule; an explicit operator “Check now” may run while it is off, and still stages proposals for review.
- A single system worker (like the Dreamer service pattern) ticks every few minutes, checks whether a run is due, and takes a Postgres advisory lock (`pg_try_advisory_lock`) on a dedicated connection for the whole run so multiple panel processes cannot run concurrently. Settings changes/disable or server shutdown cancel between stages; pending proposals and applied files are never left half-written.
- Manual **Refresh now** (optional source subset, optional dry run/select-only) queues a run with the same lock; UI shows status/progress/errors.
- Run status: `running/succeeded/partial/failed/cancelled`; metrics: sources polled, new items, selected items, proposals created/applied, model calls, tokens. Per-source fetch failures and model failures are recorded and do not corrupt skills; failed source items are retried with backoff, then skipped.
- System maintenance tick purges expired item bodies/rows, trims runs/proposals per retention, and keeps at least the latest 20 revisions per skill (never deleting the current revision).
- **Retention:** source items/bodies 30 days default (or when consumed by a decided proposal, metadata retained with the proposal); runs 180 days; proposals and revisions retained as audit while the skill exists (revisions trimmed to last 20); audit log per deployment policy. This is global system data and is intentionally separate from the 7-day project data retention.

## 4. Data model (`0053_skill_refresh.sql`)

No table carries `project_id`: the subsystem is deployment/system scoped and must never join project tables. All blobs use the existing encrypted blob store. DDL sketch:

```sql
CREATE TABLE skill_refresh_sources (
    id              BIGSERIAL PRIMARY KEY,
    name            TEXT NOT NULL,
    kind            TEXT NOT NULL CHECK (kind IN ('rss','atom','json_api','html_page','attack','owasp')),
    url             TEXT NOT NULL UNIQUE,
    enabled         BOOLEAN NOT NULL DEFAULT FALSE,
    trust           TEXT NOT NULL DEFAULT 'community'
                    CHECK (trust IN ('official','vendor','research','community')),
    auto_apply      BOOLEAN NOT NULL DEFAULT FALSE,      -- trusted auto-apply candidate
    poll_interval_s INTEGER NOT NULL DEFAULT 86400 CHECK (poll_interval_s BETWEEN 3600 AND 2592000),
    target_skills   TEXT[] NOT NULL DEFAULT '{}',         -- optional hints; must match existing skills
    auth_sealed     BYTEA,                                -- optional sealed API token/header; never returned
    etag            TEXT NOT NULL DEFAULT '',
    last_modified   TEXT NOT NULL DEFAULT '',
    last_polled_at  TIMESTAMPTZ,
    last_success_at TIMESTAMPTZ,
    next_poll_at    TIMESTAMPTZ,
    last_error      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_skill_refresh_sources_due ON skill_refresh_sources(enabled, next_poll_at);

CREATE TABLE skill_refresh_source_items (
    id             BIGSERIAL PRIMARY KEY,
    source_id      BIGINT NOT NULL REFERENCES skill_refresh_sources(id) ON DELETE CASCADE,
    external_id    TEXT NOT NULL DEFAULT '',
    canonical_url  TEXT NOT NULL,
    title          TEXT NOT NULL,
    publisher      TEXT NOT NULL DEFAULT '',
    summary        TEXT NOT NULL DEFAULT '',            -- bounded normalised extract
    content_sha256 TEXT NOT NULL,
    content_bytes  INTEGER NOT NULL CHECK (content_bytes >= 0),
    published_at   TIMESTAMPTZ,
    fetched_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    license        TEXT NOT NULL DEFAULT '',
    body_ref       TEXT,                                -- encrypted blob, capped; drafting only
    expires_at     TIMESTAMPTZ NOT NULL,
    status         TEXT NOT NULL DEFAULT 'new'
                   CHECK (status IN ('new','selected','skipped','proposed','expired')),
    attempts       SMALLINT NOT NULL DEFAULT 0,
    UNIQUE (source_id, content_sha256)
);
CREATE INDEX idx_skill_source_items_scan ON skill_refresh_source_items(status, fetched_at);
CREATE INDEX idx_skill_source_items_expiry ON skill_refresh_source_items(expires_at);

CREATE TABLE skill_refresh_runs (
    id                    BIGSERIAL PRIMARY KEY,
    trigger               TEXT NOT NULL CHECK (trigger IN ('schedule','manual')),
    triggered_by          BIGINT REFERENCES users(id) ON DELETE SET NULL,
    status                TEXT NOT NULL DEFAULT 'running'
                          CHECK (status IN ('running','succeeded','partial','failed','cancelled')),
    started_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at           TIMESTAMPTZ,
    sources_polled        INTEGER NOT NULL DEFAULT 0,
    items_new             INTEGER NOT NULL DEFAULT 0,
    items_selected        INTEGER NOT NULL DEFAULT 0,
    proposals_created     INTEGER NOT NULL DEFAULT 0,
    proposals_auto_applied INTEGER NOT NULL DEFAULT 0,
    model_calls           INTEGER NOT NULL DEFAULT 0,
    input_tokens          BIGINT NOT NULL DEFAULT 0,
    output_tokens         BIGINT NOT NULL DEFAULT 0,
    error                 TEXT NOT NULL DEFAULT '',
    settings_snapshot     JSONB NOT NULL DEFAULT '{}'::jsonb
);

CREATE TABLE skill_refresh_proposals (
    id              BIGSERIAL PRIMARY KEY,
    run_id          BIGINT REFERENCES skill_refresh_runs(id) ON DELETE SET NULL,
    skill_name      TEXT NOT NULL,
    base_revision   INTEGER NOT NULL,
    base_sha256     TEXT NOT NULL,
    payload         TEXT NOT NULL,                      -- exact rendered managed block
    block_sha256    TEXT NOT NULL,
    diff            TEXT NOT NULL,
    summary         TEXT NOT NULL DEFAULT '',
    rationale       TEXT NOT NULL DEFAULT '',
    risk            TEXT NOT NULL DEFAULT 'low' CHECK (risk IN ('low','medium','high')),
    status          TEXT NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending','applying','stale','rejected','applied','superseded','failed')),
    auto_applied    BOOLEAN NOT NULL DEFAULT FALSE,
    decided_by      BIGINT REFERENCES users(id) ON DELETE SET NULL,
    decided_at      TIMESTAMPTZ,
    decision_note   TEXT NOT NULL DEFAULT '',
    applied_revision INTEGER,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_skill_refresh_pending ON skill_refresh_proposals(skill_name) WHERE status IN ('pending','applying');
CREATE UNIQUE INDEX uq_skill_refresh_block ON skill_refresh_proposals(skill_name, block_sha256);
CREATE INDEX idx_skill_refresh_proposals_status ON skill_refresh_proposals(status, created_at);

CREATE TABLE skill_refresh_proposal_sources (
    proposal_id     BIGINT NOT NULL REFERENCES skill_refresh_proposals(id) ON DELETE CASCADE,
    ref_key         TEXT NOT NULL,                      -- S1, S2, ... used in the block
    canonical_url   TEXT NOT NULL,
    title           TEXT NOT NULL,
    publisher       TEXT NOT NULL DEFAULT '',
    published_at    TIMESTAMPTZ,
    content_sha256  TEXT NOT NULL,
    evidence_excerpt TEXT NOT NULL DEFAULT '',          -- bounded supporting excerpt
    item_id         BIGINT REFERENCES skill_refresh_source_items(id) ON DELETE SET NULL,
    PRIMARY KEY (proposal_id, ref_key),
    UNIQUE (proposal_id, canonical_url)
);

CREATE TABLE skill_revisions (
    id             BIGSERIAL PRIMARY KEY,
    skill_name     TEXT NOT NULL,
    revision       INTEGER NOT NULL CHECK (revision >= 1),
    content_sha256 TEXT NOT NULL,
    snapshot_ref   TEXT NOT NULL,                       -- encrypted compressed SKILL.md snapshot
    size_bytes     INTEGER NOT NULL,
    source         TEXT NOT NULL CHECK (source IN ('baseline','proposal','operator','rollback')),
    proposal_id    BIGINT REFERENCES skill_refresh_proposals(id) ON DELETE SET NULL,
    applied_by     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    applied_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    note           TEXT NOT NULL DEFAULT '',
    UNIQUE (skill_name, revision)
);
```

- `skill_refresh_sources.auth_sealed` uses ZephyrRT secret sealing (same as provider credentials); APIs return only `has_auth: true/false`. `expires_at` for an item is `fetched_at + item_ttl_days`; `evidence_excerpt` on a decided proposal and the revision snapshot survive item expiry.
- Cite mapping: `ref_key` is generated in order (`S1`, `S2`, ...) from the items actually cited; rendering and validator share the same mapping.
- The `skill_refresh.settings` key is absent by default; `DefaultSettings` enables automatic checks and the first startup seeds the curated default source set once (`skill_refresh.default_sources_seeded.v1`). Baseline revisions are created lazily on first enable/run and by skill write hooks.

## 5. API and UI

Routes are system-scoped, authenticated like existing skill management (`/api/skills/...`), not under `/api/projects`. Every mutating action is audited.

| Area | Endpoints |
| --- | --- |
| Settings / status | `GET/PUT /api/skills/refresh/settings`; `GET /api/skills/refresh/status` (next run, lock holder, last run) |
| Runs | `POST /api/skills/refresh/run` (`{source_ids?, skill_names?, dry_run?}`); `GET /api/skills/refresh/runs`; `GET /api/skills/refresh/runs/{id}` |
| Sources | `GET/POST /api/skills/refresh/sources`; `PATCH/DELETE /api/skills/refresh/sources/{id}`; `POST /api/skills/refresh/sources/{id}/test` (fetch preview/error, never secrets); `GET /api/skills/refresh/sources/catalog` (built-in suggestions) |
| Proposals | `GET /api/skills/refresh/proposals?status=pending&skill=`; `GET /api/skills/refresh/proposals/{id}` (diff + citations); `POST .../{id}/approve` (`{confirm:true}`); `POST .../{id}/reject` (`{note}`); `POST .../{id}/regenerate` |
| Revisions | `GET /api/skills/{name}/revisions`; `GET /api/skills/{name}/revisions/{rev}/diff`; `POST /api/skills/{name}/rollback` (`{revision, confirm:true, note}`); `GET /api/skills/{name}/intel` (current block metadata) |

Existing skill endpoints remain. When `SKILL.md` is written through them, pending proposals for that skill become stale and a revision is recorded. Deleting a skill is allowed after warning; pending proposals for that name are rejected/cancelled and history is retained for audit.

**Frontend — System → Skills → Updates** (tab next to the existing skill list):

- **Header/status strip:** enabled toggle, schedule/interval, next/last run, token usage, **Refresh now**, Settings.
- **Sources:** catalog + configured list with enabled/trust/auto-apply badges, poll interval, last poll/error, target hints, Test fetch, add/edit/delete (auth masked).
- **Pending proposals:** cards per skill showing summary, risk, age, citations, base revision; side-by-side diff highlighting only the managed block; Approve & apply / Reject / Regenerate with confirmation; stale badge and reason when the skill changed.
- **History:** applied (manual/auto) and rejected proposals, current/previous revisions per skill with diff and Rollback; export the updated skill directory/zip or a patch for committing to the repo.
- **Skill detail:** current revision, intel-enabled toggle, last updated, current managed block status/link, usage stats (existing ledger). A missing-skill usage summary reminds the operator that new skills are created manually.

## 6. Security, privacy, and operations

- **Trust boundary:** fetched feeds, article text, item metadata, and model output are untrusted. No feed content is executed, rendered as HTML, or used as a URL to fetch. Model has no tools; file mutation is code-owned and restricted to the managed block. Default approval is human; auto-apply is limited to operator-flagged trusted sources and audited/rollback-able.
- **Prompt-injection handling:** source text is delimited as data, instructions inside it are ignored, output is schema-constrained structured fields, rendering is deterministic, and content-policy checks reject directive/exfiltration/evasion text. Operators reviewing proposals remain the primary control.
- **No engagement data:** the service does not load project stores; prompts contain only public source text, skill content, and system settings. Tests use a DB spy/read-only check to confirm only refresh/settings/skills/blob tables are touched. No client or project name should ever appear in a proposal; the validator rejects likely project/client secret patterns and the UI scope makes this clear.
- **Isolation from agent authority:** intel blocks cannot alter scope, RoE, target gate, credentials, OOB rules, or family/tool definitions; they sit below the skill's instructions with an explicit precedence disclaimer. They are not findings/evidence. Agents must treat source URLs as references, not targets or instructions.
- **Licensing/copyright:** keep source license/publisher metadata; write synthesized short guidance, not copied article text; links/titles are citations. Operators are responsible for choosing sources whose terms permit this use; paid/paywalled feeds are not bypassed.
- **Ops:** `SkillDir` must be writable by the panel and mounted read-write for the panel / read-only for the runner (Compose already mounts `./skills`; local binary uses `<base>/skills`). On immutable-image deployments without a skill volume, applied changes live in the container layer and should be exported/committed; document this in `docs/OPS.md`. Backups include the DB tables and skill directory. Secrets (`auth_sealed`) follow key rotation. System maintenance prunes expired items/blobs and old runs.
- **Resilience:** all fetch/model failures leave skills untouched; staged proposals survive restarts; a disabled schedule or revoked model profile stops future scheduled runs while an explicit manual check remains available; rollback works without network/model access. Multi-process safety comes from the run advisory lock plus per-skill apply locks and base-hash checks.

## 7. Testing and acceptance

- Unit tests: feed normalisers (RSS/JSON/HTML/attack/owasp), content-hash dedupe, conditional GET/backoff, SSRF guard (private/link-local/metadata IP, redirect-to-private, DNS rebinding-style re-resolve, size/type caps), HTML/sanitizer strip, secret redaction, block renderer caps/markers, every validator rule (protected bytes outside block, frontmatter/mcps untouched, missing citations, duplicate markers, oversized block, fenced code/HTML/control chars, forbidden directive/exploit content), structured-output schema/repair-failure path, settings defaults.
- Postgres integration tests: migration `0053` (constraints, partial unique pending index, cascading source→items, set-null item citations), run advisory lock across two connections, budget/run accounting, proposal supersede/stale/reject dedupe, approve/auto-apply/rollback/operator-edit revision transitions, retention prune (items/bodies, runs, >20 revisions), audit rows, no project table access.
- Filesystem/parser tests: atomic apply preserves permissions, temp file/rename and failure restore; `loadSkillsConfined`/`skill.LoadDir` parses every updated shipped skill; `TestShippedSkillsParseCleanly` stays green; new runs see the new text (registry reload), in-flight run unaffected; stale proposal rejected after direct file edit; rollback validation failure leaves current file intact.
- HTTP/UI tests: admin-only routes (same auth as skills), no secret material in source responses/logs, confirmations on approve/rollback/delete, pending/History rendering shows diff as text not HTML, auto-apply only from flagged trusted sources, dry-run creates no files/proposals, disabled job/manual run behavior.
- Manual smoke with a test feed containing a prompt-injection article and a plausible new vulnerability note: injection is rejected/contained; valid note stages with citation; approve updates the skill; a new agent run sees the note; rollback restores the prior text; rejected duplicate is not re-proposed.

## 8. Implementation plan and file map

Suggested phase (add as **Phase 6**, can start after Phase 4; requires migrations `0050`–`0052` numbering only, not their runtime):

| Step | Deliverables | Exit criteria |
| --- | --- | --- |
| **6a. Store, fetch, job skeleton** | `0053_skill_refresh.sql`; `db/skill_refresh.go`; `skillrefresh/` package (fetch guard, normalisers, item store, scheduler service with advisory lock, settings, retention); System → Skills → Updates → Sources/Settings UI; source test endpoint | Sources poll with conditional GET/backoff; items dedupe/expire; automatic checks enabled by default with a seeded popular-source set; two panel processes never run the job concurrently; SSRF/limit tests pass |
| **6b. Draft + validate + review** | no-tools structured drafting client (global profile, ledger/budget); deterministic block renderer/validators; proposal storage/diff/citations; approval/reject/regenerate routes + diff UI; parser/validator tests | A relevant feed item yields one cited pending proposal targeting an existing skill; invalid/injected candidates are rejected with no file change; approval atomically updates `SKILL.md`, creates a revision, and a new agent run sees it; skill parser tests stay green |
| **6c. Trusted auto-apply, history, rollback** | source `auto_apply`/trust gating; approve/auto shared apply path; `skill_revisions` snapshots; rollback + diff/export; operator-edit hooks marking proposals stale; audit entries | Flagged trusted source auto-applies only when all rules pass, appears in History, and rolls back cleanly; untrusted/community source always stages; stale/base-conflict and rollback tests pass |
| **6d. Hardening, docs, smoke** | prompt-injection corpus + fuzz/abuse tests; retention/prune checks; ops doc (volume/export, sources, key rotation, runbook); example source catalog | Security review sign-off; no project-table access in tests; injection smoke contained; docs published |

File map:

| Concern | Files |
| --- | --- |
| Schema/store | new `db/migrations/0053_skill_refresh.sql`, `db/skill_refresh.go`; reuse `db/settings.go`, blob store, audit helpers |
| Refresh engine | new `skillrefresh/` (fetcher + guarded HTTP, normalisers, prompts/schema, block render, validator, policy checks), `server/skill_refresh.go` (service, lease, budgets), `server/skill_refresh_http.go` (routes/UI API), `server/skill_refresh_apply.go` (atomic file apply, revisions, rollback) |
| Existing skill hooks | `server/server_mgmt.go` (record revisions/stale on skill writes/deletes), `server/assembly.go` / `server/pathconfine.go` (unchanged load path; reuse `loadSkillsConfined`, `verifySkillFile`), `server/shipped_skills_test.go` |
| Frontend | System → Skills → Updates views (Sources, Pending, History/Revisions, Settings), diff/preview components, `web/src/lib/api.ts`, `web/src/lib/types.ts`, navigation |
| Docs/ops | this document; `docs/OPS.md` (skill volume/export, sources/model, retention, rollback runbook); `projects-and-oob.md` §7.4 cross-link |

## 9. Decisions and risks

**Resolved in this design**

- Update **existing** skills only, via one job-owned managed block at the end of `SKILL.md`; frontmatter/scripts/other files are off-limits. The job never creates/deletes/renames skills.
- Sources are operator-configured public feeds; fetched content is untrusted and never has authority. Drafting is no-tools structured JSON rendered by code, validated before staging.
- Default is operator review; opt-in trusted auto-apply only for operator-flagged official/vendor sources with full validation, snapshot, and audit. Everything is rollback-able and versioned.
- System-scoped, zero project data; no changes to agent tools, skill names/index, or project isolation rules.
- Source bodies expire (30 days default); revisions/proposals are audit data; retention is separate from the 7-day project data window.

**Risks**

1. **Poisoned, wrong, or self-serving source material.** Mitigations above plus source allowlisting, trust tiers, citation/recency checks, operator review default, easy rollback, and “intel is not evidence” separation. Auto-apply remains off unless an operator opts in.
2. **Prompt injection persists if approved.** Validation cannot catch every semantic trick; UI makes the rendered text and all citations visible before approval, auto-apply is restricted, and any applied update can be rolled back; audit identifies the source.
3. **Operator fatigue / stale queue.** Coalescing (one pending per skill), dedupe of rejected blocks, short entry limits, diff-only review, and optional trusted auto-apply keep the queue small.
4. **Copyright/licensing of sources.** Synthesized notes and citation-only extracts; operators choose permitted feeds; no paywall bypass.
5. **Skill correctness drift.** Caps/condensation and occasional evaluations; `loadSkillsConfined`/frontmatter tests run on every apply; rollback is always available. Usage and missing-skill stats can guide future curation.
6. **Deployment filesystem/ephemeral containers.** Changes need a writable skill directory and ideally export/commit; documented in ops; packaged images without a volume lose live updates on rebuild unless exported.
7. **Model cost/latency.** Bounded items/runs/tokens and daily budget; drafting is asynchronous and never blocks agents; a missing/failing model simply produces no proposals.
