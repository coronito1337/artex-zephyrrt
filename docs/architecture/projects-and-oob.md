# Platform design: Projects, OOB nodes, and black-box engagements on ZephyrRT

- **Status:** Draft for review (revised 3 — adds skill refresh job)
- **Date:** 2026-12-26
- **Baseline:** [`BaaRai/ZephyrRT`](https://github.com/BaaRai/ZephyrRT) `main` @ `fbfc2a99f9e3db06994fe0b306f8d4893aa21d0e`
- **Scope:** Architecture and data model for:
  1. Clients → projects, with strict per-project isolation of credentials and all engagement data.
  2. A Burp-Collaborator-style, self-hostable OOB node usable on the operator's machine or on a remote host (e.g. an AWS EC2 instance), with arbitrary listener ports/protocols.
  3. A black-box engagement workflow built on top of projects, scope, recon, tasks, findings, and OOB.
  4. Reverse-shell callback capture and a guarded interactive session console on OOB nodes.
  5. Methodology knowledge registered as versioned ZephyrRT skills (black-box engagement, OOB blind testing, reverse-shell callbacks, OWASP Top 10:2025, common vulnerabilities).
  6. A system-scoped skill-refresh job that keeps existing skills current with reviewed vulnerability/attack-vector intelligence without touching project data.
- **Decisions locked in this revision**
  - Single-operator deployment initially (no multi-user RBAC in the first phases).
  - Clients group projects for navigation/reporting, but are never a scope/secret inheritance boundary.
  - OOB runs as a separate deployable node that the panel connects to over an admin/poll API; it does not require direct Postgres access.
  - The operator can open any TCP/UDP port on a node with a selectable protocol mode (HTTP/S, DNS, SMTP/S, LDAP/S, TLS, or raw capture).
  - **Single base OOB domain:** every project endpoint is a project subdomain under one deployment base OOB domain; custom/delegated project domains are out of scope for the initial release.
  - **Providers:** built-in `artex-oob` nodes plus an Interactsh-compatible service adapter; no Burp Collaborator adapter is required.
  - **Retention:** raw OOB interactions/bodies and captured traffic default to **7 days**, with operator-initiated deletion from the UI; evidence bound to a finding is pinned while bound.
  - **Discovery sources:** any relevant out-of-band source the operator configures (CT, passive DNS, attack-surface DBs, archives, code search, routing/registration, public DNS records, search/OSINT); every discovered value is a scope candidate until approved.
  - **Knowledge skills:** OWASP Top 10:2025, common vulnerability recipes, black-box engagement, OOB blind testing and reverse-shell callbacks are provided as draft skills in `skills/` (Section 7.4).
  - **Skill refresh:** a system-scoped background job polls operator-configured public security sources, drafts cited notes into one managed block in existing `SKILL.md` files, and stages diffs for operator approval by default (opt-in trusted-source auto-apply). Changes are versioned and rollback-able and never read project/client data (`docs/architecture/skill-refresh.md`).
  - **Reverse-shell callbacks:** interactive raw TCP/TLS listeners accept reverse shells. Sessions are attributed by probe sentinel token (or token in TLS SNI), falling back to weak `dns_ip_time` correlation or operator claim; unattributed connections stay in operator quarantine. Console access is operator-only (no agent-driven shell input in v1), requires approved scope + RoE + testing window + explicit confirmation, is audited/recorded, and can be terminated.

---

## 1. Summary

ZephyrRT currently organises work around **companies**. Companies own scope and assets; tasks can attach to one or more companies; assets are globally unique rows. OOB exists as two disconnected in-memory prototypes (`oob_probe` HTTP listener and global `dnslog` Interactsh client). Both are lost on restart and cannot be isolated per project.

The target platform changes this as follows:

1. **Projects are the engagement and isolation boundary.** A project owns scope, assets, tasks, findings, credentials, traffic, OOB resources, and reports. **Clients** are an optional grouping layer above projects (client → many projects) with no scope, assets, findings, or credentials of their own. Nothing secret or engagement-specific is inherited from a client or shared between sibling projects.
2. **OOB is a node + control-plane architecture.**
   - **`artex-oob` node** is a standalone service the operator runs on their own machine, a LAN box, or a remote cloud instance. It terminates callbacks on configured DNS/HTTP/SMTP/LDAP/raw TCP/UDP ports and buffers interactions locally in SQLite/files.
   - **ZephyrRT panel** registers one or more nodes: self-hosted `artex_node` instances and existing Interactsh-compatible services. It allocates project/task/intent-scoped probes, polls/normalises interactions from nodes, and feeds them into traffic correlation, planner wake-up, findings evidence, and UI.
   - Because the panel polls the node's admin API, the panel can sit behind NAT on a laptop while the node is a public AWS instance; a local node works the same way over loopback.
   - Any port can be opened on an `artex_node` in the panel UI: each listener has `port`, `transport (tcp/udp)`, `mode (http/https/dns/smtp/smtps/ldap/ldaps/tls/raw)`, and TLS flag. Unknown protocols are captured in raw mode.
   - **All project zones live under one base OOB domain** delegated to the node (e.g. `<project>.<base-oob-domain>`); there are no custom project domains in the initial release. An Interactsh-compatible provider issues its own probe hosts, which the panel maps to the same project-scoped probe records.
   - **Reverse shells are a first-class OOB callback type.** An `artex_node` listener marked `interactive` (`raw_tcp` or `tls`, any port) keeps accepted connections as shell sessions: the stager's first line (sentinel token) or TLS SNI attributes the session to a probe, the operator opens a guarded terminal from the project UI, and output is recorded as evidence. Unattributed shells go to an operator-only quarantine; sessions are terminated on probe close, project closure, or testing-window end.
3. **Black-box engagements are a project workflow, not just a task label.** A project has `engagement_mode = black_box` and a stage flow: **Scoping → Discovery → Testing → Reporting → Closed**. Discovered assets enter a scope-candidate queue; approved candidates become project scope/assets; only then can agents test them. OOB blind payloads and project-level reporting are integrated into the same workflow.
4. **Single operator, simple auth.** The existing single-account login/session stays. Every authenticated operator can access all projects; project isolation is still enforced rigorously in stores/queries/jobs and agent tools so data cannot leak between projects or be addressed by a model-supplied project id. Project membership/RBAC can be added later without changing the project data model.
5. **Short-lived data by default.** Raw OOB interactions/bodies and captured traffic are kept for 7 days, then pruned; the operator can delete them earlier from project UI. Evidence pinned to a finding survives while bound. Discovery methodology (OWASP Top 10:2025, common vulnerability recipes, black-box and OOB playbooks) is shipped as skills so agents and operators use the same playbook.

6. **Methodology skills stay current via a guarded refresh job.** A system-level background job polls operator-configured public security sources, drafts cited notes for existing skills into one managed block at the end of `SKILL.md`, and stages diffs for operator approval (opt-in trusted-source auto-apply). Every change is versioned and rollback-able; the job touches no project/client data, and intel notes never override scope, RoE, or evidence rules (`docs/architecture/skill-refresh.md`).

This is a fork/extension of ZephyrRT in the same repository, not an external wrapper: isolation and workflow must be enforced inside its stores, engine, tools, recorder, and UI.

---

## 2. What exists today (verified against the baseline)

| Area | Current implementation | Implication |
| --- | --- | --- |
| Company model | `companies`, `company_scope`, `assets.company_id`, `tasks.company_id`, `task_scope(kind='company')`, `task_scope_egress.company_id` (`db/schema.sql`, `db/companies.go`, `db/tasks.go`) | Company is the de facto scope owner. Scope moves to projects; companies become clients. |
| Global assets | `assets` has global uniqueness indexes (`uq_av2_root_domain`, `uq_av2_ip`, `uq_av2_subdomain`, `uq_av2_service_http`, `uq_av2_endpoint`) and one `company_id` | Same host in two projects would share one row. Uniqueness must include `project_id`; legacy rows need partitioning. |
| Tasks | `tasks.company_id` plus `CompanyIDs []int64` (multi-company tasks); task scope rows kind `'company'` | Enforce one task = one project; migrate multi-company tasks with a deterministic rule and report. |
| Findings | `findings.task_id` nullable, `asset_ids JSONB`; evidence via `finding_traffic_bindings`; no project id | Add `findings.project_id`; bind OOB interactions as evidence. |
| OOB HTTP probe | `oob.Store` in memory: 1024 global / 128 per task probes, 256 interactions, HTTP listener, random HMAC secret each process; env-gated `ARTEX_OOB_*` (`oob/`, `server/oob.go`) | Replace with node-backed, project-scoped persistent probes; keep redaction/task correlation ideas. |
| OOB correlation | `traffic` scans outgoing URL/headers/body for active tokens of the same task and binds `origin_exchange_id` (`traffic/observer.go:188`, `traffic/oob.go`); passive signal `OOB_INTERACTION_CONFIRMED` | Extend to project probes; persist origin binding. |
| DNSLog | Single global `dnslog_config`; Interactsh client; in-memory sessions (128 max / 16 per owner / 1 h TTL); 15 s background poller; hits recorded as activity + fact; planner woken via `NotifyOOB` (`server/dnslog.go`, `server/dnslog_oob.go`) | Reuse the delivery pattern; keep Interactsh as an optional provider adapter. |
| Identity | `users`/`user_sessions` tables exist (migration `0029_users.sql`) but login is still a single ZephyrRT account/JWT; no per-resource RBAC | Stay single-operator for now; no `project_members` in the initial schema. |
| Scope gating | `task_scope`, `task_scope_egress`, `intercept` target gate, scope approvals (`server/orchestrate`, `db/task_scope.go`, `db/company_scope.go`) | Reuse for project scope and black-box discovery approvals; add exclusions (`deny`) and a candidate queue. |

---

## 3. Target domain model

### 3.1 Principles

- **Project = engagement + isolation boundary.** Every tenant row carries `project_id`. No asset, scope rule, credential, finding, traffic view, OOB probe/interaction, report, or task crosses projects.
- **Client = grouping only.** `clients` have a name/logo/notes-like metadata only (no secrets). `projects.client_id` is optional. A client page lists its projects, but opening a client never exposes another project's scope, assets, credentials, findings, or OOB data.
- **No credential sharing between pentests.** `task_credentials` remain task-scoped; any future project-level secret vault is keyed by `project_id`, never `client_id`. Project templates/clones copy structure only, never credentials, OOB probes, interactions, traffic, facts, or findings.
- **One task belongs to one project.** Project context for agents and background jobs is derived from `tasks.project_id`, never supplied by a model.
- **Assets are project-owned.** Natural keys are unique per project; two projects testing the same domain have separate asset records and histories.
- **Single operator now, isolation still enforced.** Authentication is the existing operator account; authorization is all-or-nothing per project for now. Repository methods require an explicit project scope so future RBAC can plug in without rewriting queries.
- **OOB nodes are infrastructure; endpoints are project resources.** Nodes are global deployment resources configured by the operator. Each node serves one base OOB domain; a project gets one or more endpoints that are subdomains under that base domain (`<project-subdomain>.<base-oob-domain>`). No custom/delegated project domains in the initial release. Probes and interactions always belong to a project.
- **Callbacks are untrusted observations.** Never auto-findings. Interactions become redacted facts/signals after ingestion; findings bind them through verification.
- **Reverse shells are operator-attended sessions, not passive observations.** Only listeners explicitly marked `interactive` accept interactive shell sessions. Attaching a console is active access to a target: it requires a project-attributed session, approved scope (remote IP allow minus deny), RoE permission, stage Testing/Retest, an open test window, and explicit operator confirmation; actions are audited, output is recorded, and timeouts + a kill switch apply. Agents may propose and read session metadata in v1 but cannot type into a shell.
- **Short-lived raw data, pinned evidence.** Raw OOB interactions/bodies and captured traffic default to 7 days (`projects.retention_days`); the operator can delete them from the UI earlier. Interactions bound to a finding are pinned and not pruned while bound.
- **Black-box discovery never self-expands scope.** Discovered assets wait in a candidate queue until approved (or explicitly permitted by a conservative policy); exclusions always win and are checked at the target gate.
- **One methodology, shipped as skills.** OWASP Top 10:2025, common vulnerability recipes, black-box engagement, reverse-shell callbacks, and OOB blind-testing skills live in the repo; agents discover them through the skill index and prompts prefer them over ad-hoc advice.
- **Fresh methodology without a data-boundary leak.** A system-scoped skill-refresh job updates existing skills with current vulnerability/attack-vector knowledge from operator-configured public sources. It reads only source items and skill files, writes one bounded reviewed intel block per `SKILL.md`, and is versioned/rollback-able. It never reads project/client/task/finding/traffic/OOB data, never creates or deletes skills, and intel notes are guidance, never evidence.

### 3.2 Entity relationships

```mermaid
erDiagram
    CLIENTS ||--o{ PROJECTS : "groups (no data inheritance)"
    USERS ||--o{ PROJECTS : "created_by (single operator now)"
    PROJECTS ||--o{ PROJECT_SCOPE : "allow/deny rules"
    PROJECTS ||--o{ PROJECT_DISCOVERY_CANDIDATES : "pending scope additions"
    PROJECTS ||--o{ ASSETS : "owns"
    PROJECTS ||--o{ TASKS : "owns"
    PROJECTS ||--o{ FINDINGS : "owns"
    PROJECTS ||--o{ OOB_ENDPOINTS : "owns callback zones"
    OOB_NODES ||--o{ OOB_NODE_LISTENERS : "opens ports"
    OOB_NODES ||--o{ OOB_ENDPOINTS : "serves zones"
    OOB_ENDPOINTS ||--o{ OOB_PROBES : "allocates"
    TASKS ||--o{ OOB_PROBES : "bound to"
    OOB_PROBES ||--o{ OOB_INTERACTIONS : "receives"
    OOB_INTERACTIONS ||--o| OOB_OUTBOX : "delivered to task"
    FINDINGS ||--o{ FINDING_OOB_BINDINGS : "proved by"
    OOB_INTERACTIONS ||--o{ FINDING_OOB_BINDINGS : "binds"
    OOB_NODES ||--o{ OOB_SHELL_SESSIONS : "hosts"
    OOB_NODE_LISTENERS ||--o{ OOB_SHELL_SESSIONS : "accepts"
    OOB_PROBES ||--o{ OOB_SHELL_SESSIONS : "attributed to"
    OOB_SHELL_SESSIONS ||--o| OOB_INTERACTIONS : "finalised as"
    TASKS ||--o{ TASK_SCOPE : "effective scope"
    TASKS ||--o{ TASK_ASSET_LINKS : "links"
    ASSETS ||--o{ TASK_ASSET_LINKS : "linked by"
```

---

## 4. Data model

DDL below is a design sketch. Final migrations follow ZephyrRT's append-only numbered migration rules (`db/migrations/`, next free number after `0049`); this design adds `0050`–`0053`.

### 4.1 Clients, projects, and engagement metadata (`0050_projects.sql`)

```sql
CREATE TABLE clients (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL,
    nkey       TEXT NOT NULL UNIQUE,
    logo       TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE projects (
    id          BIGSERIAL PRIMARY KEY,
    client_id   BIGINT REFERENCES clients(id) ON DELETE SET NULL,
    name        TEXT NOT NULL,
    slug        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),

    -- Engagement workflow
    engagement_mode  TEXT NOT NULL DEFAULT 'grey_box'
                     CHECK (engagement_mode IN ('black_box', 'grey_box', 'white_box')),
    engagement_stage TEXT NOT NULL DEFAULT 'scoping'
                     CHECK (engagement_stage IN ('scoping', 'discovery', 'testing', 'reporting', 'closed')),
    scope_policy     TEXT NOT NULL DEFAULT 'operator_approval'
                     CHECK (scope_policy IN ('operator_approval', 'auto_subdomains')),
    retention_days   SMALLINT NOT NULL DEFAULT 7
                     CHECK (retention_days BETWEEN 1 AND 365),   -- raw traffic + OOB interactions; pinned evidence exempt
    authorization_ref TEXT NOT NULL DEFAULT '',
    roe              JSONB NOT NULL DEFAULT '{}'::jsonb,   -- rate limits, allowed techniques, window/contacts, interactive_shells policy
    window_start     TIMESTAMPTZ,
    window_end       TIMESTAMPTZ,
    scope_approved_at TIMESTAMPTZ,
    closed_at        TIMESTAMPTZ,

    settings    JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    archived_at TIMESTAMPTZ,
    CONSTRAINT projects_name_nonblank CHECK (btrim(name) <> ''),
    CONSTRAINT projects_slug_format CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    CONSTRAINT projects_window_order CHECK (window_end IS NULL OR window_start IS NULL OR window_end > window_start)
);
CREATE UNIQUE INDEX uq_projects_client_slug ON projects (COALESCE(client_id, 0), lower(slug));
CREATE UNIQUE INDEX uq_projects_client_name ON projects (COALESCE(client_id, 0), lower(btrim(name)));
```

No `project_members` or project roles yet (single operator). Future RBAC adds a membership table and guards without altering these rows.

**Project scope owns both allows and exclusions** (evolved from `company_scope`, reusing the same rule kinds):

```sql
CREATE TABLE project_scope (
    id                   BIGSERIAL PRIMARY KEY,
    project_id           BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    kind                 TEXT NOT NULL CHECK (kind IN ('domain','ip','cidr','icp','keyword')),
    effect               TEXT NOT NULL DEFAULT 'allow' CHECK (effect IN ('allow','deny')),
    origin               TEXT NOT NULL DEFAULT 'operator' CHECK (origin IN ('operator','discovered','imported')),
    domain               TEXT,
    net                  CIDR,
    value                TEXT,
    raw                  TEXT NOT NULL,
    reason               TEXT,
    approved_by_operator BOOLEAN NOT NULL DEFAULT FALSE,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT ck_project_scope_payload CHECK (
        (kind = 'domain' AND domain IS NOT NULL AND net IS NULL AND value IS NULL) OR
        (kind IN ('ip','cidr') AND domain IS NULL AND net IS NOT NULL AND value IS NULL) OR
        (kind IN ('icp','keyword') AND domain IS NULL AND net IS NULL AND value IS NOT NULL)
    )
);
-- Values are unique per project regardless of effect: exclusion wins if both could match.
CREATE UNIQUE INDEX uq_project_scope_domain ON project_scope(project_id, domain) WHERE kind = 'domain';
CREATE UNIQUE INDEX uq_project_scope_net    ON project_scope(project_id, net)    WHERE kind IN ('ip','cidr');
CREATE UNIQUE INDEX uq_project_scope_value  ON project_scope(project_id, kind, value) WHERE kind IN ('icp','keyword');
CREATE INDEX idx_project_scope_project      ON project_scope(project_id, effect);
```

### 4.2 Changes to existing tables

```sql
-- TASKS: one project, mandatory; add workflow stage for grouping recon/testing/retest.
ALTER TABLE tasks ADD COLUMN project_id BIGINT REFERENCES projects(id) ON DELETE RESTRICT;
ALTER TABLE tasks ADD COLUMN stage TEXT NOT NULL DEFAULT 'testing'
    CHECK (stage IN ('recon', 'testing', 'retest'));
-- backfill project_id, then:
ALTER TABLE tasks ALTER COLUMN project_id SET NOT NULL;
CREATE UNIQUE INDEX uq_tasks_id_project ON tasks(id, project_id);
CREATE INDEX idx_tasks_project_created ON tasks(project_id, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX idx_tasks_project_stage   ON tasks(project_id, stage, created_at DESC);
-- legacy tasks.company_id dropped after migration verification

-- ASSETS: project-owned; uniqueness scoped per project.
ALTER TABLE assets ADD COLUMN project_id BIGINT REFERENCES projects(id) ON DELETE RESTRICT;
ALTER TABLE assets ADD COLUMN project_source TEXT NOT NULL DEFAULT 'explicit'
    CHECK (project_source IN ('explicit','scope','discovered'));
-- backfill, then:
ALTER TABLE assets ALTER COLUMN project_id SET NOT NULL;
CREATE UNIQUE INDEX uq_assets_id_project ON assets(id, project_id);
DROP INDEX uq_av2_root_domain;  CREATE UNIQUE INDEX uq_av2_root_domain  ON assets(project_id, domain) WHERE type = 'root_domain';
DROP INDEX uq_av2_ip;           CREATE UNIQUE INDEX uq_av2_ip           ON assets(project_id, ip)     WHERE type = 'ip';
DROP INDEX uq_av2_subdomain;    CREATE UNIQUE INDEX uq_av2_subdomain    ON assets(project_id, domain, COALESCE(record_type,'')) WHERE type = 'subdomain';
DROP INDEX uq_av2_app_bundle;   CREATE UNIQUE INDEX uq_av2_app_bundle   ON assets(project_id, bundle_id) WHERE type = 'app' AND bundle_id IS NOT NULL;
DROP INDEX uq_av2_app_name;     CREATE UNIQUE INDEX uq_av2_app_name     ON assets(project_id, app_name)  WHERE type = 'app' AND bundle_id IS NULL;
DROP INDEX uq_av2_service_http; CREATE UNIQUE INDEX uq_av2_service_http ON assets(project_id, url) WHERE type = 'service' AND service_type = 'http';
DROP INDEX uq_av2_service_other; CREATE UNIQUE INDEX uq_av2_service_other ON assets(project_id, COALESCE(domain,''), COALESCE(ip,''), port, service_name) WHERE type = 'service' AND service_type = 'other';
DROP INDEX uq_av2_endpoint;     CREATE UNIQUE INDEX uq_av2_endpoint     ON assets(project_id, url, method) WHERE type = 'endpoint';
CREATE INDEX idx_assets_project ON assets(project_id);
-- legacy company_id/company_source columns removed after reference remap.

-- TASK_ASSET_LINKS: composite FKs make cross-project linking impossible at DB level.
ALTER TABLE task_asset_links ADD COLUMN project_id BIGINT;
-- backfill from tasks; then:
ALTER TABLE task_asset_links ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE task_asset_links ADD CONSTRAINT fk_tal_task_project
    FOREIGN KEY (task_id, project_id) REFERENCES tasks(id, project_id) ON DELETE CASCADE;
ALTER TABLE task_asset_links ADD CONSTRAINT fk_tal_asset_project
    FOREIGN KEY (asset_id, project_id) REFERENCES assets(id, project_id) ON DELETE CASCADE;

-- TASK_SCOPE: kind 'company' becomes 'project'; every row carries the task's project.
ALTER TABLE task_scope ADD COLUMN project_id BIGINT REFERENCES projects(id) ON DELETE CASCADE;
-- backfill project_id from tasks, replace kind='company' with 'project', replace legacy company FK/column,
-- add FK (task_id, project_id) -> tasks(id, project_id) ON DELETE CASCADE; unique indexes include project_id.
-- TASK_SCOPE_EGRESS: replace company_id with project_id REFERENCES projects(id) ON DELETE CASCADE.

-- FINDINGS: project id for list/detail/report/reporting without joining tasks.
ALTER TABLE findings ADD COLUMN project_id BIGINT REFERENCES projects(id) ON DELETE RESTRICT;
-- backfill from tasks.project_id; legacy task-less findings go to a "Legacy unassigned" project for triage.
ALTER TABLE findings ALTER COLUMN project_id SET NOT NULL;
CREATE INDEX idx_findings_project_time ON findings(project_id, created_at DESC);
-- Trigger/app invariant: if findings.task_id IS NOT NULL then findings.project_id = tasks.project_id.

-- TRAFFIC: recorded exchanges in the local traffic index gain project_id at write time (derived from the task),
-- and older exchanges are backfilled from their task id. No Postgres schema change for local index beyond metadata.
```

**Auxiliary tables:** `task_credentials` stays task-scoped and is reached only through the task (project-derived). Other tables referencing `company_id` (e.g. `rsi_lessons`, caches, templates) are audited individually: scope/learning data becomes `project_id`; pure client metadata becomes `client_id`. No client-level credentials or artifacts are introduced.

### 4.3 OOB nodes, listeners, probes, and interactions (`0051_project_oob.sql`, panel DB)

Nodes are deployment-level (global) configuration. Listeners are desired port/protocol bindings pushed to the node's admin API. Endpoints, probes, interactions, and evidence bindings are project-scoped.

```sql
CREATE TABLE oob_nodes (
    id             BIGSERIAL PRIMARY KEY,
    name           TEXT NOT NULL UNIQUE,
    kind           TEXT NOT NULL DEFAULT 'artex_node' CHECK (kind IN ('artex_node', 'interactsh')),
    api_url        TEXT NOT NULL,              -- admin/poll API base, e.g. https://oob.example.net:9443
    base_domain    TEXT NOT NULL,              -- the deployment's single base OOB domain, e.g. oob.example.net (for interactsh: provider host)
    auth_sealed    BYTEA,                      -- AES-GCM sealed admin token/credentials (db/secrets.go)
    capabilities   JSONB NOT NULL DEFAULT '{}'::jsonb, -- last heartbeat: version, public IPs, protocols, limits
    status         TEXT NOT NULL DEFAULT 'unknown' CHECK (status IN ('unknown','online','offline','degraded')),
    sync_cursor    TEXT NOT NULL DEFAULT '',   -- opaque interaction cursor returned by node poll API
    session_cursor TEXT NOT NULL DEFAULT '',   -- opaque shell-session cursor returned by node poll API
    last_poll_at   TIMESTAMPTZ,
    last_seen_at   TIMESTAMPTZ,
    last_error     TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Desired/observed listener configuration for artex_node nodes (any TCP/UDP port; privileged ports need node privileges).
CREATE TABLE oob_node_listeners (
    id            BIGSERIAL PRIMARY KEY,
    node_id       BIGINT NOT NULL REFERENCES oob_nodes(id) ON DELETE CASCADE,
    port          INTEGER NOT NULL CHECK (port BETWEEN 1 AND 65535),
    transport     TEXT NOT NULL CHECK (transport IN ('tcp', 'udp')),
    mode          TEXT NOT NULL CHECK (mode IN ('auto','http','https','dns','smtp','smtps','ldap','ldaps','tls','raw_tcp','raw_udp')),
    tls           BOOLEAN NOT NULL DEFAULT FALSE,
    enabled       BOOLEAN NOT NULL DEFAULT TRUE,
    interactive   BOOLEAN NOT NULL DEFAULT FALSE,   -- accept reverse-shell sessions (raw_tcp/tls over TCP only)
    record_input  BOOLEAN NOT NULL DEFAULT FALSE,   -- include operator keystrokes in session transcript when interactive
    max_sessions  INTEGER NOT NULL DEFAULT 16 CHECK (max_sessions BETWEEN 1 AND 256),
    idle_timeout_s INTEGER NOT NULL DEFAULT 900 CHECK (idle_timeout_s BETWEEN 30 AND 86400),
    status        TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','listening','error','disabled')),
    status_detail TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (node_id, port, transport),
    CONSTRAINT ck_oob_listeners_interactive
        CHECK (NOT interactive OR (transport = 'tcp' AND mode IN ('raw_tcp', 'tls')))
);

CREATE TABLE oob_endpoints (
    id          BIGSERIAL PRIMARY KEY,
    project_id  BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    node_id     BIGINT NOT NULL REFERENCES oob_nodes(id) ON DELETE RESTRICT,
    name        TEXT NOT NULL,
    subdomain   TEXT,                          -- project label under node.base_domain, e.g. p-7k3m2a9f (artex_node)
    domain      TEXT NOT NULL UNIQUE,          -- <subdomain>.<node.base_domain> for artex_node; provider-issued domain for interactsh
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('pending','active','disabled')),
    settings    JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    verified_at TIMESTAMPTZ,
    UNIQUE (project_id, name),
    UNIQUE (node_id, subdomain),
    UNIQUE (id, project_id)
);

CREATE TABLE oob_probes (
    id                UUID PRIMARY KEY,
    project_id        BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    endpoint_id       BIGINT NOT NULL REFERENCES oob_endpoints(id) ON DELETE CASCADE,
    task_id           BIGINT,
    intent_id         BIGINT,                       -- exploration_nodes.id belonging to the task
    label             TEXT NOT NULL DEFAULT 'probe',
    payload_class     TEXT NOT NULL DEFAULT '',
    target            TEXT NOT NULL DEFAULT '',
    param             TEXT NOT NULL DEFAULT '',
    note              TEXT NOT NULL DEFAULT '',
    token_hash        BYTEA NOT NULL UNIQUE,        -- sha256(token label); lookup key
    token_sealed      BYTEA,                        -- optional AES-GCM copy for re-display to operator
    callback_domain   TEXT NOT NULL,                -- <token>.<endpoint domain>
    callback_services JSONB NOT NULL DEFAULT '[]'::jsonb, -- snapshot of listeners at allocation: port/protocol/tls/interactive
    origin_exchange_id TEXT,
    origin_host       TEXT,
    origin_method     TEXT,
    origin_template   TEXT,
    origin_ambiguous  BOOLEAN NOT NULL DEFAULT FALSE,
    status            TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','closed','expired')),
    expires_at        TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_interaction_at TIMESTAMPTZ,
    UNIQUE (id, project_id),
    FOREIGN KEY (task_id, project_id) REFERENCES tasks(id, project_id) ON DELETE CASCADE
);
CREATE INDEX idx_oob_probes_task    ON oob_probes(task_id, status);
CREATE INDEX idx_oob_probes_project ON oob_probes(project_id, created_at DESC);

CREATE TABLE oob_interactions (
    id               BIGSERIAL PRIMARY KEY,
    project_id       BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    probe_id         UUID NOT NULL REFERENCES oob_probes(id) ON DELETE CASCADE,
    endpoint_id      BIGINT NOT NULL REFERENCES oob_endpoints(id) ON DELETE RESTRICT,
    node_id          BIGINT NOT NULL REFERENCES oob_nodes(id) ON DELETE RESTRICT,
    node_event_id    TEXT NOT NULL,                 -- node-local event id (shell sessions: 'session:<session_id>'); idempotent ingest
    interaction_kind TEXT NOT NULL DEFAULT 'callback' CHECK (interaction_kind IN ('callback','shell_session')),
    protocol         TEXT NOT NULL CHECK (protocol IN ('dns','http','https','smtp','smtps','ldap','ldaps','tcp','tls','udp','raw')),
    attribution      TEXT NOT NULL DEFAULT 'token' CHECK (attribution IN ('token','sni','dns_ip_time','operator_claim')),
    observed_at      TIMESTAMPTZ NOT NULL,          -- node clock
    received_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    remote_addr      INET,                          -- operator-only, restricted view
    remote_pseudonym TEXT,                          -- agent/planner/UI default (task/project scoped HMAC)
    remote_port      INTEGER,
    server_name      TEXT,                          -- Host / SNI
    query_name       TEXT,                          -- DNS qname (data + token + zone)
    qtype            TEXT,
    method           TEXT,
    path             TEXT,                          -- redacted; no query string/fragment
    status_code      INTEGER,
    mail_from        TEXT,
    rcpt_to          TEXT[],
    headers          JSONB NOT NULL DEFAULT '{}'::jsonb,  -- allowlisted + redacted
    body_sha256      BYTEA,
    body_size        INTEGER,
    body_ref         TEXT,                          -- encrypted evidence blob in ZephyrRT store (shell_session: recorded transcript)
    summary          TEXT NOT NULL DEFAULT '',
    dedupe_key       TEXT,
    expires_at       TIMESTAMPTZ NOT NULL,         -- observed_at + projects.retention_days (default 7); ignored while bound to a finding
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (node_id, node_event_id)
);
CREATE INDEX idx_oob_interactions_probe_time   ON oob_interactions(probe_id, observed_at DESC);
CREATE INDEX idx_oob_interactions_project_time ON oob_interactions(project_id, observed_at DESC);
CREATE INDEX idx_oob_interactions_expires      ON oob_interactions(expires_at);
CREATE INDEX idx_oob_interactions_remote_time  ON oob_interactions(node_id, remote_addr, observed_at)
    WHERE remote_addr IS NOT NULL;

-- Interactive reverse-shell sessions. A session starts unattributed (project_id NULL quarantine, operator-only);
-- once attributed/claimed it belongs to a project/probe and is finalised as a kind='shell_session' interaction
-- (which pins its transcript and is what findings bind). Unattributed rows are never returned by project APIs.
CREATE TABLE oob_shell_sessions (
    id                UUID PRIMARY KEY,                 -- node-generated session id (UUID/ULID)
    node_id           BIGINT NOT NULL REFERENCES oob_nodes(id) ON DELETE RESTRICT,
    project_id        BIGINT REFERENCES projects(id) ON DELETE CASCADE,
    probe_id          UUID,
    task_id           BIGINT,
    endpoint_id       BIGINT,
    listener_id       BIGINT REFERENCES oob_node_listeners(id) ON DELETE SET NULL,
    listener_port     INTEGER NOT NULL CHECK (listener_port BETWEEN 1 AND 65535),
    transport         TEXT NOT NULL CHECK (transport IN ('tcp','tls')),
    interaction_id    BIGINT UNIQUE REFERENCES oob_interactions(id) ON DELETE CASCADE,
    attribution       TEXT NOT NULL DEFAULT 'unattributed'
                      CHECK (attribution IN ('unattributed','token','sni','dns_ip_time','operator_claim')),
    attribution_note  TEXT NOT NULL DEFAULT '',
    state             TEXT NOT NULL DEFAULT 'live'
                      CHECK (state IN ('live','detached','closed','killed','expired','lost')),
    remote_addr       INET,                             -- operator raw view; pseudonym for agent/UI default
    remote_pseudonym  TEXT,
    remote_port       INTEGER,
    client_hint       TEXT NOT NULL DEFAULT '',         -- bounded escaped banner/prompt text; never HTML
    started_at        TIMESTAMPTZ NOT NULL,
    last_activity_at  TIMESTAMPTZ NOT NULL,
    ended_at          TIMESTAMPTZ,
    bytes_in          BIGINT NOT NULL DEFAULT 0,        -- operator -> target
    bytes_out         BIGINT NOT NULL DEFAULT 0,        -- target -> node
    transcript_state  TEXT NOT NULL DEFAULT 'pending'
                      CHECK (transcript_state IN ('pending','available','truncated','expired','purged')),
    transcript_sha256 BYTEA,
    transcript_ref    TEXT,                             -- encrypted evidence blob in ZephyrRT store
    transcript_size   BIGINT,
    recorded_input    BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at        TIMESTAMPTZ NOT NULL,             -- (ended_at or started_at) + project retention; live/pinned exempt
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (task_id, project_id) REFERENCES tasks(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (probe_id, project_id) REFERENCES oob_probes(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (endpoint_id, project_id) REFERENCES oob_endpoints(id, project_id) ON DELETE CASCADE
);
CREATE INDEX idx_oob_shell_sessions_project ON oob_shell_sessions(project_id, started_at DESC)
    WHERE project_id IS NOT NULL;
CREATE INDEX idx_oob_shell_sessions_probe   ON oob_shell_sessions(probe_id, started_at DESC);
CREATE INDEX idx_oob_shell_sessions_live    ON oob_shell_sessions(node_id, state)
    WHERE state IN ('live', 'detached');
CREATE INDEX idx_oob_shell_sessions_expires ON oob_shell_sessions(expires_at);

CREATE TABLE oob_outbox (
    id             BIGSERIAL PRIMARY KEY,
    interaction_id BIGINT NOT NULL UNIQUE REFERENCES oob_interactions(id) ON DELETE CASCADE,
    project_id     BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    task_id        BIGINT,
    intent_id      BIGINT,
    state          TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','delivering','delivered','dead')),
    attempts       INTEGER NOT NULL DEFAULT 0,
    available_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    delivered_at   TIMESTAMPTZ,
    last_error     TEXT
);
CREATE INDEX idx_oob_outbox_pending ON oob_outbox(state, available_at) WHERE state = 'pending';

CREATE TABLE finding_oob_bindings (
    finding_id     BIGINT NOT NULL REFERENCES findings(id) ON DELETE CASCADE,
    interaction_id BIGINT NOT NULL REFERENCES oob_interactions(id) ON DELETE RESTRICT,
    role           TEXT NOT NULL DEFAULT 'proof' CHECK (role IN ('proof','control')),
    note           TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (finding_id, interaction_id, role)
);
```

**Node-local storage** (inside `artex-oob`, not in ZephyrRT's Postgres): SQLite in WAL mode plus a bounded encrypted blob directory. Tables: `listeners` (actual bound sockets/errors), `events` (monotonic cursor id, token label, protocol, observed_at, remote addr/port, normalized metadata, body blob reference), `sessions` (interactive shell session id, listener, token hash/SNI label, state, byte counters, transcript blob reference), and `session_chunks` (per-session output sequence/ring buffer for resumable console attach). The node enforces its own queue limits (e.g. max 50,000 events or 512 MiB, and a 7-day maximum spool TTL), rate limits, and body caps; it prunes acknowledged/expired events after the panel's cursor passes them. Shell sessions/transcripts have separate caps (Section 6.4a) and are pruned once the panel has ingested a closed session's final transcript and its retention/ack expires. Panel Postgres is the canonical, project-scoped store and applies the 7-day default project retention. A node never needs database access to ZephyrRT.

### 4.4 Black-box discovery data (`0052_blackbox_workflow.sql` or folded into `0050`)

```sql
CREATE TABLE project_discovery_candidates (
    id            BIGSERIAL PRIMARY KEY,
    project_id    BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    kind          TEXT NOT NULL CHECK (kind IN ('domain','ip','cidr','icp','keyword')),
    value         TEXT NOT NULL,                   -- normalised (lowercase domain, canonical IP/CIDR...)
    source        TEXT NOT NULL DEFAULT 'manual',  -- ct, passive_dns, scan_db, archive, code_search, registry, routing, dns, search, osint, enrich, agent, import, manual
    source_detail TEXT NOT NULL DEFAULT '',
    evidence      JSONB NOT NULL DEFAULT '{}'::jsonb, -- source URLs/records/agent citation; untrusted provenance only
    confidence    SMALLINT CHECK (confidence BETWEEN 0 AND 100),
    status        TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected','duplicate','excluded')),
    decision_note TEXT NOT NULL DEFAULT '',
    decided_at    TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (project_id, kind, value)
);
CREATE INDEX idx_discovery_pending ON project_discovery_candidates(project_id, status, created_at);
CREATE INDEX idx_discovery_value   ON project_discovery_candidates(project_id, kind, value);
```

- Approving a candidate inserts a `project_scope` row (`effect='allow'`, `origin='discovered'`, `approved_by_operator` per policy) and marks the candidate `approved`. Rejecting keeps the row (`rejected`) for audit. If an exclusion rule matches, status is `excluded` automatically.
- `auto_subdomains` policy may auto-approve a discovered domain that is a strict subdomain of an already-approved `allow` domain, unless it matches any `deny` rule. Everything else requires operator approval. Default is `operator_approval`.
- Materialising approved candidates into `assets` happens via the normal project asset ingestion/enrichment path, tagged `project_source='discovered'` (or `'scope'` when derived from a rule).
- Discovery source adapters are described in Section 7.1; their provider API keys are deployment-level sealed settings, never project/client credentials, and every query result is written only inside the project that requested it.

### 4.5 Skill refresh, proposals, and revisions (`0053_skill_refresh.sql`)

System-scoped tables (`skill_refresh_sources`, `skill_refresh_source_items`, `skill_refresh_runs`, `skill_refresh_proposals`, `skill_refresh_proposal_sources`, `skill_revisions`) with **no `project_id`**: skills are shared deployment methodology assets, so the refresh subsystem neither carries nor reads engagement data. Source item bodies and `SKILL.md` revision snapshots live in the encrypted blob store; item bodies expire (30-day default), while applied/rejected proposals and revision snapshots persist as audit/rollback history. Full DDL, managed-block rules, and validation gates are in [`skill-refresh.md`](skill-refresh.md).

---

## 5. Isolation, credentials, and enforcement (single operator)

### 5.1 Access model now

- Keep the existing single-account login/JWT/session. No project membership table or role checks in the initial phases. Every authenticated operator request can access all projects.
- All project endpoints remain nested under `/api/projects/{id}/...` (or resolve project via task/finding/endpoint ownership) so a future RBAC layer can be inserted at one choke point.
- Project isolation is still mandatory for correctness and future multi-user: agents, background jobs, OOB dispatcher, traffic correlation, reporting, and node sync all carry a project id or derive it from a task.

### 5.2 Repository and agent enforcement

- Introduce explicit `ProjectID`/`ProjectScope` parameters on tenant stores (`AssetStore`, `TaskStore`, `FindingStore`, `ProjectStore`, `TrafficStore`, `OOBStore`). No tenant method silently defaults to "all projects".
- **Never accept `project_id` from an agent tool schema.** Workers/planner get project via `RunInfo.TaskID → tasks.project_id`. Project-scoped tool queries (asset DSL, graph overview, findings, OOB poll/allocate) filter by that project.
- Composite FKs (`(task_id, project_id)`, `(asset_id, project_id)`) prevent cross-project rows at the DB level for links; app/triggers cover nullable relations like `findings.task_id`.
- Add `db/project_isolation_test.go`: for each project-owned table, attempt cross-project reads, updates, links, OOB token use, shell-session attach/claim, and finding binding; all must fail. HTTP tests confirm task/finding/traffic/OOB/session endpoints never return another project's rows, and quarantine sessions are invisible to all project APIs.
- Background workers must not use global sweeps that mix results: attribution recompute, traffic retention, scheduler/triggers, dreamer/lessons, coverage stats, OOB node polling/ingest, and reporting iterate with explicit project or isolate by project in SQL.

### 5.3 Credentials and non-sharing rules

- `clients`: name, logo, directory metadata only. No scope, assets, credentials, secrets, findings, OOB zones, or probes.
- `task_credentials`: remain task-scoped (existing table), resolved through task → project. If a project-level credential store is added later (`project_credentials`), its FK is `project_id`, API is project-nested, and it is never visible to tasks in another project.
- OOB node auth tokens belong to the deployment (`oob_nodes`), not to projects/clients; project probes/interactions are isolated by `project_id` and task-derived checks.
- No implicit copy on project creation/cloning: credentials, OOB probes/interactions, shell sessions/transcripts, traffic, facts, findings, reports, and candidates are omitted. Only non-secret workflow configuration may be copied if clone is offered.
- Deleting a project deletes/retains according to policy (archive preferred; hard delete only explicit purge) and requires archiving dependent tasks/evidence; client deletion sets `projects.client_id = NULL`, never cascades into project data.

---

## 6. OOB node and blind-testing subsystem

### 6.1 Deployment modes (Burp-Collaborator-like)

An OOB node is a standalone `artex-oob` binary (Docker image too) with its own data directory. It does not need ZephyrRT's Postgres. Supported provider kinds are built-in `artex_node` and `interactsh` (compatible services).

- **Own machine / localhost**: node runs on the operator's machine or a LAN host. For targets that must reach it from the internet, expose it through a public IP/port-forward/tunnel; for local/lab targets loopback or LAN is enough. All project endpoints still sit under the node's one base OOB domain.
- **Remote host (e.g. AWS EC2)**: node runs on a public instance and is authoritative for the single base OOB domain (e.g. `oob.example.net`): the domain's NS records point to the node's public IP. ZephyrRT panel connects to the node's admin API over HTTPS; the panel itself can be behind NAT because it **pulls** from the node.
- **Interactsh-compatible service**: `kind='interactsh'` adapter wraps an existing Interactsh-compatible server (the one used today by `dnslog`) and uses its provider-issued callback hosts. External services do not support arbitrary listeners/ports; in ZephyrRT their interactions still map to project-scoped probes, findings, and the same UI. No Burp Collaborator adapter is planned.
- **One base domain, many project subdomains**: `artex-oob` is authoritative for the base OOB domain; all project endpoints are `<project-subdomain>.<base-oob-domain>` and probes are under that endpoint. No custom/delegated project domains in v1.

Setup flow:

1. On the node host: `artex-oob init` (generates admin token, node key for sealing local blobs, and `base_domain`, e.g. `oob.example.net`) then `artex-oob serve`.
2. Public DNS: delegate NS for `oob.example.net` to the node's public IP; the node's authoritative DNS synthesizes records for project subdomains. Security group/firewall allows DNS (UDP/TCP 53), the admin port, and whichever listener ports are enabled.
3. In ZephyrRT: System → OOB Nodes → **Add node** with name, admin API URL, admin token, and base OOB domain; panel calls `GET /v1/health`, seals the token in `oob_nodes.auth_sealed`, and marks the node online. An existing `dnslog_config` can seed an `interactsh` node instead.
4. In ZephyrRT: manage listeners on the node (add/edit port, transport, mode, TLS); panel pushes desired config to the node admin API and shows actual bind status/errors (privileged ports need `CAP_NET_BIND_SERVICE`/root; in-use ports report an error).
5. Creating a project auto-creates a project-subdomain endpoint on the default active `artex_node` (or the operator selects a node), e.g. `p-7k3m2a9f.oob.example.net`; the node obtains the per-project wildcard certificate via ACME DNS-01 on its own zone. Probe allocation then needs no node round-trip: the panel mints tokens locally and workers use the endpoint domain + listener snapshot.

### 6.2 OOB node admin API (pull model)

- Runs on a separate admin listener (`admin_addr`, default loopback or `:9443`), ideally TLS; remote nodes require TLS + bearer auth. Public protocol listeners carry no admin capability.
- `GET /v1/health` → version, base OOB domain, listener statuses, buffer counts, uptime.
- `GET /v1/listeners` / `PUT /v1/listeners` (or `POST /v1/listeners`, `DELETE /v1/listeners/{port}/{transport}`) → open/close/update any port at runtime. Panel stores desired state in `oob_node_listeners` and reconciles on heartbeat.
- `GET /v1/interactions?cursor=<opaque>&limit=<n>` → ordered node events after cursor plus `next_cursor`; events include `event_id`, parsed `token` label (if discoverable), protocol, listener port/transport, timestamps, remote addr/port (raw, TLS-protected), server name, redacted metadata, body preview or body reference/size. Panel acknowledges progress via the next poll's cursor; node prunes old events by TTL/count.
- Optional `GET /v1/interactions/{event_id}/body` for full bounded body retrieval if not inlined.
- `GET /v1/sessions?cursor=<opaque>&limit=<n>` → ordered shell-session metadata feed after cursor (`session_id`, state, listener/port/transport/tls, token hash or SNI hash, timestamps, byte counters, `client_hint`, transcript state/size, raw remote addr/port) plus `next_cursor`. `GET /v1/sessions/{id}` → one session; `GET /v1/sessions/{id}/transcript` → bounded finalized transcript (only after close and before node prune).
- `GET /v1/sessions/{id}/stream?since_seq=<n>` → authenticated WebSocket console relay for a live/detached session (binary stdin/stdout frames, JSON control frames). `POST /v1/sessions/{id}/terminate` (`{reason}`) and `POST /v1/sessions/terminate` (bulk/filter or all on node) close target sockets. Listener `PUT` accepts `interactive`, `record_input`, `max_sessions`, `idle_timeout_s`.
- The node never calls the panel; no inbound panel port is needed. An optional push/webhook mode could be added later for low latency, with polling as fallback. Public protocol listeners carry no session-control capability.

### 6.3 Arbitrary ports, protocols, and capture modes

Each listener is `(port, transport, mode, tls, enabled)`:

| Mode | Transport | Behavior |
| --- | --- | --- |
| `dns` | udp (and tcp) | Authoritative DNS for the base OOB domain and all its project subdomains, on any port. Captures qname/qtype and answers A/AAAA for valid zones; no recursion. |
| `http` / `https` | tcp | HTTP virtual-host/path capture; `https` terminates TLS with node wildcard/SNI cert via ACME DNS-01 or operator-provided cert. Generic 200/204 or tiny beacon response. |
| `smtp` / `smtps` | tcp | Accept-any local-part/domain for callback zone; captures envelope + bounded message; no relay/auth; MX records for managed zone point here. |
| `ldap` / `ldaps` | tcp | Capture bind/connect metadata (for JNDI/Log4Shell/blind LDAP); no gadget serving, no relay; records and closes. |
| `tls` | tcp | TLS with SNI capture, records handshake metadata and bounded decrypted/raw app bytes; interactive listeners keep the socket open as a TLS shell session. |
| `raw_tcp` | tcp | Raw capture: records connect and first N bytes, bounded; interactive listeners keep the socket open as a raw shell session. |
| `raw_udp` | udp | Captures datagram header/payload up to cap. |
| `auto` | tcp/udp | Detect TLS ClientHello vs HTTP vs plaintext; otherwise raw capture. |

**Interactive listeners (reverse shells):** `oob_node_listeners.interactive = TRUE` is allowed only for TCP `raw_tcp` and `tls` listeners, on any port (e.g. 4444, 8443, 443). A passive listener records bounded bytes and closes; an interactive listener accepts the TCP/TLS connection, opens a shell session, and keeps the socket open for the operator console (Section 6.4a). `raw_udp` and protocol-specific modes are never interactive in v1. `idle_timeout_s`, `max_sessions`, and `record_input` are per-listener; node-wide caps apply on top. `kind='interactsh'` nodes have no interactive listeners.

- **Token discovery per protocol:**
  - DNS: match the query name suffix against active endpoint domains (`<project-subdomain>.<base>`); the label immediately below the endpoint is the token (`<token>.<endpoint>`); extra leading labels (`<data>.<token>.<endpoint>`) carry exfil data.
  - HTTP(S)/TLS: token in `Host`/`:authority` (`<token>.<endpoint>`) or SNI; optional path `/o/<token>/...` for clients with fixed host.
  - SMTP(S): token in recipient domain (`x@<token>.<endpoint>`) or local-part; LDAP: token in hostname/SNI (and optionally base DN path).
  - Reverse shells (interactive listeners): the stager prints `OOB1:<probe_token>\n` as its first line before handing over to the shell. The node reads at most the first 512 bytes / first complete line within 2 s, hashes the token, strips the sentinel line from the transcript, and attributes the session (`token`). TLS stagers may instead/additionally connect with SNI `<token>.<endpoint>` (covered by the per-project wildcard cert) → attribution `sni`. No sentinel/SNI token → `dns_ip_time` heuristic if a matching probe lookup exists, otherwise unattributed quarantine; operator claim is audited and marked `operator_claim` (Section 6.4a).
  - Plain raw TCP/UDP with no hostname: the node reports a tokenless port event (source IP, port, time). Panel correlates it to a probe when that source IP recently produced a DNS query for exactly one probe on the same node within a short window (payloads should use the callback hostname so DNS fires first); attribution is marked `attribution='dns_ip_time'` and is treated as heuristic/ambiguous if multiple probes match. If unresolved, the event is dropped from project data (node health counters show unattributed counts).
- **TLS certificates**: the node obtains a wildcard cert per project endpoint for `*.<project-subdomain>.<base-oob-domain>` via ACME DNS-01 (it is authoritative for the base zone) and optionally an apex/base cert for beacon/info paths; operator-supplied certs are an alternative. Renewal is automatic; certificate reload does not restart public listeners. The wildcard covers both HTTPS virtual hosts and TLS shell SNI (`<token>.<endpoint>`). No custom-zone certificates are needed in v1.
- **NAT/cloud guidance**: UI shows required security-group/firewall openings for each enabled listener and DNS records; app cannot change cloud firewalls itself. Local machines behind NAT need port forwarding/tunnel or public IP for external targets.

### 6.4 Token and endpoint naming

- **Token**: 128-bit random, lowercase base32 (e.g. 26 chars, optionally prefixed `o1`), DNS-label safe and high entropy. Panel stores `sha256(token)` for lookup and optionally an AES-GCM sealed copy for re-display to the operator. Tokens carry no project/task ids.
- **One base domain**: each node has one `base_domain` (e.g. `oob.example.net`), authoritative on the node. Every project endpoint is a subdomain of it: `subdomain` is generated once per endpoint (e.g. `p-<random8>`), and `domain = <subdomain>.<node.base_domain>` (e.g. `p-7k3m2a9f.oob.example.net`). No custom project domains in v1; endpoint rotation disables the old subdomain and generates a new one.
- **Probe domain**: `<token>.<endpoint-domain>` (e.g. `<token>.p-7k3m2a9f.oob.example.net`). Data exfil: `<data>.<token>.<endpoint-domain>` — the token is the label immediately below the endpoint domain; DNS label limits apply (≤63 chars per label, ≤253 total name).
- **Interactsh endpoints**: the provider-issued callback host replaces the `<token>.<endpoint-domain>` form; the panel still stores one `oob_probes` row per allocation and maps provider interaction identifiers back to that probe/task/project.
- Probe allocation response includes `probe_id`, `callback_domain`, `callback_host` (node public IP/hostname used by reverse-shell stagers) and a `services` snapshot from node listeners (protocol, port, transport, tls, interactive), so workers/payload templates know every reachable port. `payload_class='reverse_shell'` requires at least one interactive TCP/TLS listener and fails with a clear error otherwise. If listeners change later, new allocations reflect it; existing probes keep their snapshot for display. Interactsh endpoints allocate passive probes only.

### 6.4a Reverse-shell callbacks and interactive sessions

A reverse shell is accepted only on an `artex_node` listener with `interactive=TRUE` (`raw_tcp` or `tls`, any TCP port). Unlike a passive callback, the connection stays open and carries a bidirectional byte stream.

**Stager and attribution**

- `oob_probe(allocate, payload_class='reverse_shell', ...)` requires an active interactive listener; it returns `probe_id`, token, `callback_host`, interactive listener port/transport/TLS, and `callback_domain` for TLS SNI.
- `oob_probe(payload, probe_id, template=...)` renders code-owned, non-obfuscated stager templates: `shell_bash`, `shell_sh`, `shell_python3`, `shell_perl`, `shell_php`, `shell_powershell`, `shell_nc`, `shell_socat`, `shell_socat_tls`, `shell_ncat_tls` (final names defined in code; templates must be tested). Each stager connects to the chosen interactive service, emits `OOB1:<token>\n` as the first line before shell I/O (TLS variants may also set SNI `<token>.<endpoint>`), and hands over to an interactive shell. No compiled payloads, encoders, or AV/EDR-evasion templates are generated.
- The node parses the sentinel within the first 512 bytes / 2 s (or reads the TLS SNI token), strips the sentinel line, stores only `sha256(token)` plus SNI hash in session metadata, and reports the hash to the panel. Tokens that do not map to an active probe on an active endpoint do not become interactive project sessions (connection closed, or held in quarantine without exposing raw bytes in any project).
- Attribution order: `token` (sentinel; strong) or `sni` (TLS; strong) → `dns_ip_time` (weak: same source IP made a DNS lookup for exactly one probe shortly before connecting; multiple matches = unresolved) → operator claim (`operator_claim`, requires a note and audit). Unresolved connections are `unattributed` quarantine sessions (`oob_shell_sessions.project_id IS NULL`) shown only in System → OOB → Quarantine; the operator can claim one to a project/probe from the project Sessions flow (audited) or purge it.
- A probe accepts new shell sessions only while active. `oob_probe(close)` terminates all live sessions attributed to that probe; probe TTL expiry, endpoint disable, listener disable/delete, project archive/closure, and testing-window end also terminate affected live sessions (best-effort push via node admin API; the panel also refuses input/attach outside those conditions).

**Session lifecycle and caps**

- On connect the node creates a UUID session id and records an encrypted output transcript locally. A per-session output ring buffer (default 2 MiB) lets a reconnecting console resume from `since_seq`; the full transcript cap defaults to 16 MiB, after which output is truncated (`transcript_state='truncated'`, in-band truncation marker + metadata).
- States: `live` (target connected, console attached or attached-able), `detached` (target connected, no console attached), `closed` (shell/socket ended normally), `killed` (operator/panel terminated; reason recorded), `expired` (timeout/window/retention), `lost` (node restart or transport failure dropped the socket; partial transcript kept).
- Per-listener: `max_sessions` (default 16), `idle_timeout_s` (default 900, no target output or operator input), `record_input` (default FALSE). Node-wide defaults: 64 live sessions, 256 MiB transcripts, bounded console clients; excess connections are refused or oldest detached sessions evicted, with counters in health/metrics. No PTY is allocated by the node; line-oriented shells work without echo/job-control niceties (stagers that request a PTY do so on the target side). The node never executes commands on behalf of a shell.

**Operator console and authorization**

- The console is **operator-only** (Project → OOB → Sessions). Agents/workers get no WebSocket access and no input/terminate/attach tool in v1; tools may list redacted session metadata and bounded transcript excerpts only.
- Attach flow: the browser calls `POST /api/projects/{id}/oob/sessions/{sessionId}/attach` with `confirm=true` and `reason`. The server requires:
  1. the session is attributed to a probe/task/endpoint in this project (never quarantine) and is `live`/`detached`;
  2. project stage is `testing` or `retest`, not archived, and the testing window is currently open;
  3. RoE `interactive_shells` is not `'denied'`; when `'operator_confirm'` or unset, the explicit confirmation checkbox is required; `'allowed'` still audits every attach;
  4. the session's raw `remote_addr` matches project scope `allow` minus `deny` (server-side; if out of scope the attach is refused and the operator must propose/approve target scope first — a shell never self-expands scope; a deny match is never overridable);
  5. attribution is `token`/`sni`, or for `dns_ip_time`/`operator_claim` the operator confirmation + note is already recorded.
  Success returns a single-use short-lived attach ticket and writes an audit/activity row.
- `GET /api/projects/{id}/oob/sessions/{sessionId}/ws?ticket=...` upgrades to WebSocket; the panel opens an authenticated WebSocket to the node admin API `/v1/sessions/{id}/stream?since_seq=N` and relays frames. Binary frames = stdin/stdout bytes; JSON text frames = control (`ping`, `detach`, `terminate`, `meta`). Panel enforces ticket validity/project ownership; the node verifies admin auth, session state, and caps.
- One console attaches at a time by default; a second attach returns `409` unless `force=1` (audited takeover). Closing the browser tab detaches but leaves the session `detached`/live until the operator terminates it or idle timeout fires. Attach/detach/terminate are audit-recorded (who, when, session id, reason, ticket id); keystrokes are never written to application logs.
- Terminal safety: the frontend terminal (xterm.js-style) disables OSC 52/clipboard, hyperlinks, window ops, and dynamic titles; stored transcript/history views render escaped text with control/ANSI sequences stripped (bounded excerpt), never HTML. Input is rate-limited and frame-capped. Raw transcript stays in encrypted evidence blobs.
- Kill switches: per-session Terminate, project "Terminate all sessions", and node/system "Terminate all" (System → OOB Nodes shows live counts). Termination closes the target socket and records the reason.

**Recording, evidence, and deletion**

- The node records output always, and operator input only when the listener has `record_input=TRUE`. When a session ends the panel fetches the transcript once, stores it in ZephyrRT's encrypted blob store with sha256, and finalises the session as an `oob_interactions` row with `interaction_kind='shell_session'`, `protocol='tcp'` or `'tls'`, the session's attribution, `body_ref` = transcript, a summary, and `node_event_id='session:<session_id>'`. The interaction row may exist earlier (created at attribution) and is updated on finalisation; an unattributed/quarantined session gets an interaction row only after operator claim. `oob_shell_sessions.interaction_id` links them.
- Quarantine sessions have no project/probe/task and no interaction row; only System → OOB → Quarantine lists them, with claim/purge actions and a 7-day retention default.
- Findings bind a session through `finding_oob_bindings` on its interaction row: binding pins metadata + transcript against the 7-day prune. Bind only after the session is closed and its transcript is available (or truncated with explicit note); open sessions can only be pinned after termination — so close/kill the shell before reporting. A `lost`/missing transcript cannot be sole proof.
- Deletion/purge in Section 6.9 covers sessions and transcripts: live sessions must be terminated before deletion; pinned sessions require unbind-and-delete (bumps finding evidence version). Deleting an interaction cascades to its session; blobs are removed first. Quarantine rows are purged separately under System and never expose other projects' data.

### 6.5 Panel polling, normalisation, and durable storage

**Node poller (new, panel-side):**

- For each `artex_node` in `oob_nodes`, periodically (e.g. every 1–2 s, configurable; HTTP keep-alive) call the node's interactions endpoint with `sync_cursor`. A node with `status='offline'` is retried with backoff; last error shown in UI.
- The same loop polls `GET /v1/sessions?cursor=session_cursor` for shell-session metadata (creates/updates `oob_shell_sessions`; idempotent on `(node_id, node_session_id)`; live state, attribution, counters, `client_hint`), resolves token hash/SNI to an active probe in the node's endpoint/project, and fetches the transcript on close into the evidence blob store before finalising the `shell_session` interaction (Section 6.4a). Unresolved sessions are mirrored into quarantine only for the System UI and are never joined to project rows.
- For each returned event:
  1. Resolve the endpoint by longest-suffix match of the event's Host/SNI/query name against `oob_endpoints.domain` (cached; `node.base_domain` identifies the node's zone) and extract the token label immediately below the endpoint domain (or from `/o/<token>/...`). Interactsh events map by provider session/correlation id. Look up `oob_probes` by `sha256(token)`; unknown or mismatched tokens are ignored and counted. This preserves project isolation: a token only maps to its own project and endpoint.
  2. Verify the probe belongs to that endpoint/project, is active/closed (not expired), the endpoint is active, and the node matches the endpoint's node. Reject/ignore mismatches.
  3. Redact/normalise protocol fields (reuse and expand `oob.RedactCallbackPath`, header allowlist, `truncateDNSLogUTF8`, NUL/control stripping). Compute `remote_pseudonym` (HMAC of remote IP keyed per project/task, like existing `AnonymizeRemoteIP`) and keep raw `remote_addr` only for operator raw view. Write bounded body bytes into ZephyrRT's encrypted evidence blob store and record `body_ref`, `body_sha256`, `body_size`.
  4. In one Postgres transaction: `INSERT oob_interactions ... ON CONFLICT (node_id, node_event_id) DO NOTHING` with `expires_at = observed_at + project.retention_days`; insert `oob_outbox` row if probe has a `task_id`; `UPDATE oob_probes SET last_interaction_at`; advance `oob_nodes.sync_cursor` and `last_poll_at`. Idempotent across retries and multiple panel restarts.
  5. `pg_notify('oob_events', project_id)` (optional wake-up for dispatcher/SSE). If panel crashes mid-transaction, cursor rolls back and events are re-fetched idempotently.
- Batch limits (e.g. 500 events/poll) and backpressure; body blobs fetched lazily if not inline. Node events are only deleted after cursor advancement/retention policy; node must tolerate re-fetch after missed polls.

**Outbox dispatcher (panel):**

- Claims pending `oob_outbox` rows safely: `UPDATE oob_outbox SET state='delivering' WHERE id IN (SELECT id FROM oob_outbox WHERE state='pending' AND available_at <= now() ORDER BY id FOR UPDATE SKIP LOCKED)` (reclaim stale `delivering` after visibility timeout).
- For task-bound interactions, reuse the transaction pattern of `ExplorationStore.RecordDNSLogOOBTx` (`db/exploration.go`): append `activity` row (`worker='oob'`, `kind='oob_callback'`, `tool='oob_probe'`), create a confirmed fact node (`yields` edge to `intent_id` when valid), include interaction id/protocol/probe label/class/target/param/origin exchange in payload, call `task.NotifyOOB(intentID, detail)` so the planner wakes, preserve `beginTaskOperation`/delete-barrier semantics. Delivery is idempotent via interaction id recorded on fact/activity; replays don't duplicate facts.
- Deduplicate repeated identical interactions for planner wake-up using `dedupe_key`/counts while keeping timeline rows. Cap facts per probe/task like existing `dnslogMaxNotified`; report omitted counts.
- If task is paused/deleted/archived, keep the interaction for project OOB history; mark outbox delivered-without-task or dead per policy; never create orphan facts.

**Traffic correlation and signals:**

- `traffic` recorder scans outgoing URL/headers/body for token labels (existing hook `traffic/observer.go:188` → `IndexOutgoing`). Replace in-memory OOB store lookup with a project-aware probe index: resolve exchange task → project, look up active probe by token (DB with short-TTL cache/projection loaded from `oob_probes`), and bind `origin_exchange_id`, `origin_host`, `origin_method`, `origin_template`. If a second different exchange carries the same token, set `origin_ambiguous = true` and never claim a unique emitter.
- `OOB_INTERACTION_CONFIRMED` passive signal generation (`traffic/oob.go`, `traffic/signals.go`) reads persisted interactions grouped by probe origin exchange for the task's project, preserving existing host matching, redaction, and ambiguity wording. Keep planner escalation as `UNCONSUMED_CAUSAL_LEAD` until a bound finding exists (`server/passive_signals.go:oobSignalConsumed`).
- `traffic_signals` details include protocol, probe label, payload class, callback path/host (redacted), `origin_exchange_id`, and whether attribution is token-based or `dns_ip_time` heuristic.

### 6.6 Finding verification and evidence binding

When a worker reports a finding with OOB evidence (`report_finding` accepts interaction ids, e.g. `oob_interaction_ids`):

1. All interactions must belong to the same project; preferably same task as the finding, or explicitly attached by the operator with a note.
2. Check protocol/class plausibility (Go policy table): e.g. `ssrf` → DNS/HTTP/SMTP/TCP; `xxe` → HTTP/DNS; `log4j`/`jndi` → LDAP/DNS/TLS; `blind_xss` → HTTP(S); `blind_cmd`/`ssti`/`sqli_oob` → DNS/HTTP/raw. For `interaction_kind='shell_session'`, protocol must be `tcp`/`tls` and the class must claim command execution (e.g. `rce`, `command_injection`, `deserialization_rce`, `ssti_rce`, `log4shell`); a shell session is never plausible proof for SSRF/XXE/XSS/SQLi classes. Ambiguous mappings require operator confirmation.
3. If the probe has an `origin_exchange_id`, re-read the recorded exchange/evidence snapshot and verify its request actually carries the probe token; do not trust model text. If multiple emitters (`origin_ambiguous`), downgrade to caveated/needs operator confirmation. For shell sessions, also require the stager callback to match the probe's interactive listener (port/transport/TLS) and, when the token was not in a recorded exchange, an operator note/confirmation that the stager was delivered to the target.
4. For tokenless `dns_ip_time` attribution, and for `operator_claim` sessions, require operator confirmation before using as proof; `sni` is token-strength (the SNI label is the probe token).
5. A shell session must be finalised (`closed`/`killed`/`expired`, `transcript_state` `available` or `truncated` with note) before binding; `lost`/missing transcript cannot be sole proof. Record the session id, attribution, and a sanitized transcript excerpt in the finding.
6. Store `finding_oob_bindings`, pin interaction metadata + blob (and the linked shell session/transcript) against retention (similar to traffic evidence snapshots), and include an interaction quote in the finding evidence/report.
7. Findings with OOB proof still follow existing severity/evidence gates and `prove_goal` capability rules; an OOB fact alone never proves a capability goal without a verified bound finding. Blind findings whose payload was delivered entirely out of band (no recorded outgoing exchange) are allowed but marked weaker/caveated unless the operator explicitly approves.

### 6.7 Blind payload tooling and worker tools

Evolve `oob_probe` (seeded for `worker`, `planner`, `pentest`, `assistant`; schema refresh setting like existing `tool_schema_refresh_v9_dnslog_oob_attr`) with actions:

- `allocate` (default): params `label`, `payload_class`, `target`, `param`, `note`, optional `ttl`; returns `probe_id`, `token`, `callback_domain`, `callback_host`, `services` (protocol/port/transport/tls/interactive list), `expires_at`. `payload_class='reverse_shell'` is accepted only when an interactive listener exists.
- `payload`: `probe_id` + `template`/`payload_class` → rendered payload candidates using code-owned versioned templates and callback hostname/ports. Templates include blind SSRF/XXE URLs and external DTDs, command injection (`curl`, `nslookup`/DNS exfil), JNDI/Log4Shell (`ldap://<token>.<zone>:<port>/...`), SSTI/OGNL/SpEL, OOB SQLi (per-DB DNS/HTTP exfil), blind XSS (`<script src=...>`, `<img ...>`; node HTTP listener can serve a built-in collector JS on a dedicated path that reports domain/cookies/URL back as bounded interactions), and reverse-shell stagers (`shell_bash`, `shell_python3`, `shell_powershell`, `shell_socat_tls`, etc.) that target an interactive listener and emit the sentinel before shell I/O. Template output includes multiple ports where relevant; no arbitrary server-side template execution, compiled payloads, or evasion encoders.
- `sessions`: `probe_id?` + optional `since` → redacted shell-session metadata for the task's project (session id, state, attribution, listener port/transport, started/ended, bytes, transcript state, `client_hint`) plus a bounded sanitized transcript excerpt when available. Read-only: agents cannot attach, send shell input, terminate, or claim sessions.
- `poll`: by `probe_id` or task-level `since` cursor → redacted interactions, omitted counts, `origin_exchange_id`, attribution kind (`shell_session` interactions included once finalized).
- `close`: close probe early; terminates live shell sessions attributed to the probe and reports the count.
- Keep legacy `dnslog` tool as compatibility alias mapping `create/poll/close` to the same service (using the task's project endpoint) for one release; stop advertising public callback services. Update prompts/skills (`skills/*`, `agent/worker.go`, `agent/planner.go`) to prefer `oob_probe` and project-scoped OOB.

### 6.8 Security, abuse, and operations

- **Node hardening**: public listeners are unauthenticated by nature; token entropy + per-token/per-endpoint/per-source rate limits, connection caps, body/header/line/time limits, DNS response-rate limiting, no recursion/relay/proxy, malformed input recovery. Admin API on separate port with bearer token (TLS for non-loopback; restrict security group to operator/VPN). Node runs with minimal privileges except required low-port capability; data dir permissions private.
- **Data protection**: bodies can contain exfiltrated client secrets. Node seals local blobs with its node key; admin API uses TLS; panel stores canonical bodies encrypted with ZephyrRT secret key/evidence store. Raw `remote_addr` and raw bodies are operator-only; agent/planner/UI default uses pseudonym + redacted summary. Back up node key/data dir and ZephyrRT `keys/` consistently.
- **Interactive reverse-shell access**: an interactive listener is an opt-in, high-risk capability. Public listeners stay unauthenticated but grant no control: the node console stream exists only on the admin API, authenticated with the node admin token (TLS on non-loopback) and tied to a session id. Panel attach/claim/terminate endpoints enforce project ownership, stage/window, RoE, scope (allow minus deny, deny never overridable), attribution confirmation, single-console locking, and rate/frame caps; every action is audited. Quarantine sessions are isolated from all project APIs. In v1 only the operator types into a console; no agent has shell input capability. Terminate on probe close, listener disable, project close, and window end.
- **Untrusted content boundary**: callback data and shell transcripts stay inside ZephyrRT's data envelope; strip NUL/control/bidi characters for display and never render callback or terminal content as HTML. Live terminal disables OSC 52/clipboard, hyperlinks, window ops and title changes. Never execute callback content or follow callback-supplied URLs; the node never executes anything from a shell other than forwarding bytes.
- **Retention and deletion**: see Section 6.9 (7-day default for interactions, shell sessions/transcripts and captured traffic; UI delete/purge; pinned finding evidence).
- **Observability**: node `/v1/health` and metrics (events by protocol, drops, listener errors, queue depth, TLS cert expiry, live/detached sessions, refused/evicted sessions, transcript bytes, WS clients); panel metrics for poll lag, session/outbox backlog, ingest failures, expired/deleted counts, attach/terminate counts; UI system page shows node status/listeners/quarantine.

### 6.9 Retention, expiry, and operator deletion

**Defaults**

- `projects.retention_days` defaults to **7** (range 1–365 in the initial schema). It applies to **raw OOB interaction records/bodies** (`oob_interactions` and their blobs), **reverse-shell sessions and transcripts** (`oob_shell_sessions` + transcript blobs), and **captured traffic exchanges/raw blobs** for that project.
- At ingest, `oob_interactions.expires_at = observed_at + projects.retention_days`; for shell-session interactions `observed_at = ended_at` (or `started_at` for a session without an end). `oob_shell_sessions.expires_at` is set to `(ended_at or started_at) + retention`; live sessions are exempt while connected. Quarantine sessions expire 7 days after node ingest (deployment default). Existing captured-traffic rows get an effective expiry from capture time + project retention. New projects use 7 days; the value is shown in project settings and OOB/Traffic page headers.
- **Pinned evidence is exempt while bound**: an interaction referenced by `finding_oob_bindings` is not auto-pruned; its linked shell session and transcript are also pinned. Traffic snapshots bound to a finding via `finding_traffic_bindings` follow ZephyrRT's existing evidence-snapshot retention/pinning. When a finding is deleted or unbound, the interaction/session becomes eligible for the normal prune on the next run (a short grace period is acceptable; document it in the UI).
- Node-local spool: acknowledged events are deleted from the node as the cursor advances; closed session transcripts are deleted from the node after the panel acknowledges ingest and the node spool TTL expires (max 7 days). Unacknowledged events/sessions are bounded by queue/session limits. Deleting an interaction/session in the panel does not rewind the node cursor, so it is not re-ingested.

**Automatic pruning**

- A periodic per-project prune job (same scheduler style as existing traffic retention) runs at least hourly: for each project, in bounded batches, select expired `oob_interactions`/`oob_shell_sessions` where `expires_at <= now()` and no `finding_oob_bindings` row binds the interaction, delete their encrypted blobs (body + transcript) first, then delete rows (outbox rows cascade; delivered facts/activity retain only redacted summaries and a note that raw evidence expired; deleting the interaction cascades its unbound session). Never prune live sessions; terminate them if they outlive the probe/window. Log counts per project; never scan across projects without a project id.
- Quarantine sessions (`project_id IS NULL`) are pruned by the system retention job after 7 days from node ingest, deleting node/local blobs first; no project job can see or delete them (except System purge).
- Traffic retention uses the project's `retention_days` for raw exchanges/blobs; finding-bound evidence snapshots remain as today. Prune also removes orphaned blobs.

**Operator deletion from the UI**

- **OOB Interactions and Sessions** (Project → OOB → Interactions / Sessions): delete a single interaction/session or bulk delete/purge by filter — probe, protocol, date range, "older than N days", state, or all — with explicit confirmation showing count and scope. Pinned interactions/sessions are blocked by default; the operator may choose **Unbind & delete**, which removes the `finding_oob_bindings` row, bumps the finding evidence version (so stale reports are flagged), and records the change. Live sessions must be terminated first (`409` otherwise).
- **Traffic** (Project → Traffic): delete a capture/exchange or bulk purge by filter, with the same confirmation and pinning rules for traffic bound to findings.
- **Quarantine** (System → OOB → Quarantine): unattributed shell sessions can be purged individually or all, with confirmation and audit; claiming a session requires a project/probe and a note (audited).
- **API**:
  - `DELETE /api/projects/{id}/oob/interactions/{interactionId}` → `204`/`409` if pinned unless `?unbind=1&confirm=1`.
  - `POST /api/projects/{id}/oob/interactions/purge` with `{probe_id?, protocol?, before?, older_than_days?, all?, confirm: true}` → returns `{deleted, pinned_skipped, blobs_deleted}`.
  - `POST /api/projects/{id}/oob/sessions/{sessionId}/terminate`; `DELETE /api/projects/{id}/oob/sessions/{sessionId}` (409 if live or pinned unless unbound); `POST /api/projects/{id}/oob/sessions/purge` with equivalent filters.
  - `POST /api/projects/{id}/oob/quarantine/{sessionId}/claim` with probe/task + note; `GET /api/oob/quarantine`, `DELETE /api/oob/quarantine/{sessionId}`, `POST /api/oob/quarantine/purge`.
  - `DELETE /api/projects/{id}/traffic/exchanges/{exchangeId}` and `POST /api/projects/{id}/traffic/purge` with equivalent filters/pinning semantics.
  - All are project-scoped (quarantine routes are operator/system-scoped and never return project data), require `confirm` for bulk actions, and write an audit/activity record (who, when, count, filter — never raw content).
- **Backups**: deletion removes data from the live database and blob store; it does not rewrite existing backups. The UI confirmation notes this, and operators should rely on backup rotation/expiry for old copies. Project archival/closure terminates live shell sessions, disables endpoints, and stops ingest but leaves pruning and deletion available until the project is explicitly purged.

---

## 7. Black-box engagement workflow

### 7.1 Lifecycle

`engagement_stage`: **Scoping → Discovery → Testing → Reporting → Closed**. For `black_box` projects the workflow is mandatory and gated; `grey_box`/`white_box` projects can use the same features optionally (e.g. skip Discovery or seed credentials/source).

1. **Scoping / setup**
   - Create project under a client (or no client), choose `engagement_mode = black_box`.
   - Define seed scope (`project_scope` allow rules: root domains, domains, IPs, CIDRs, ICP/keywords if applicable) and exclusions (`effect='deny'`).
   - Record authorization reference (`authorization_ref`), rules of engagement (`roe`: rate limits, allowed techniques, testing window `window_start`/`window_end`, contacts, `interactive_shells` policy — `denied`, `operator_confirm` (default when unset), or `allowed`), and `scope_policy`. Interactive reverse-shell sessions are only permitted when the RoE does not deny them and the operator confirms.
   - Black-box assumption: no credentials and no source code are provided up front. Existing `task_credentials` starts empty; source ingest tools remain available only if operator later adds source (which effectively becomes grey-box; UI notes this).
   - Operator confirms authorization/scope (`scope_approved_at`) to advance to Discovery.
2. **Discovery**
   - Launch a recon task (`tasks.stage='recon'`, normal engine, seeded with the `black-box-engagement` skill) using approved seed scope only. Out-of-band discovery may use any relevant configured source: certificate transparency, passive DNS, attack-surface/scan databases (Shodan, Censys, FOFA, ZoomEye, BinaryEdge, Netlas), web archives/url indexes (Wayback, Common Crawl, urlscan.io), code and package search, RDAP/WHOIS/BGP/ASN data, the seed's public DNS records (NS/MX/TXT/SPF/DMARC/SRV/CAA), and search/OSINT. Sources implement the `DiscoverySource` adapter contract (catalog and contract in `skills/black-box-engagement/reference.md`); provider API keys are global sealed settings, never engagement credentials. Unconfigured sources are skipped and reported as coverage gaps. Passive sources run first; AXFR and other active checks only run against already-approved seed names, within the RoE/window.
   - New agent tool `propose_scope_candidate(kind, value, source, evidence, confidence)` writes to `project_discovery_candidates` (`pending`). Agents cannot write scope directly. Recon tasks and standard workers can propose candidates when they encounter in-scope-adjacent assets; target gate still blocks testing anything not in approved scope.
   - Scope-approval UI lists candidates with provenance/confidence; approve/reject. Policy `auto_subdomains` may auto-approve strict subdomains of approved allow domains if not excluded. Deny rules always win.
   - Approved candidates become `project_scope` allow rules and are ingested/materialised into project assets (DNS resolve/HTTP fingerprint/port/service enrichment) through the existing project enrichment path; rejected/excluded remain in history.
   - Active scanning of a newly approved asset is allowed only after it exists in project scope; target gate and egress policy apply as today.
3. **Testing**
   - Operator starts testing (or auto-suggests partition into tasks by root domain/app/asset group); tasks have `stage='testing'` and inherit project scope (allow minus deny, within engagement window).
   - Agents can still propose new candidates during testing; they enter the queue and are not testable until approved.
   - Blind vulnerability testing uses OOB probes from the project's endpoint(s); interactions feed facts/signals/finding bindings as in Section 6. Reverse-shell callbacks require an interactive listener and the operator console; agents can render stagers and list sessions, but console attach/input is operator-only and gated by scope, stage, RoE and window (Section 6.4a). RCE findings bind the finalized shell-session transcript (`interaction_kind='shell_session'`).
4. **Reporting**
   - Extend `report/` with a project report aggregating findings across project tasks, engagement metadata (client, mode, window, authorization ref), scope summary (approved allow/deny rules, discovered-and-approved candidates, rejected/excluded and why), surface coverage summary, OOB evidence bindings (including shell-session attribution/transcripts), retests, and task list. Operator reviews and marks stage Reporting → Closed (sets `closed_at`); can reopen with audit. Live shell sessions are terminated before closure.
5. **Closed / archive**
   - Project becomes read-only by default (archived); OOB endpoints can be disabled; traffic retention/pinning still applies. Client page lists projects and their stage/status only.

### 7.2 Guardrails

- **Target gate integration**: project scope `allow` minus `deny` + engagement window + task scope determine reachability. `deny` matches before `allow`; exclusions cannot be bypassed by auto-approval or task scope additions. Existing `intercept` approval flow stays for out-of-scope requests; approvals can create `task_scope` rows as today, with project scope validation.
- **Discovery provenance is untrusted data**: candidate `source_detail`/`evidence` displayed inside the data envelope to agents; UI escapes it. Provenance never itself grants access.
- **No silent scope expansion**: only operator approvals, explicit `auto_subdomains` policy, or existing operator approval mechanisms add scope. Candidates from recon tasks never auto-test. A reverse shell arriving from an unapproved or NAT/proxy egress IP does not grant scope: the IP/CIDR must be proposed and approved first, and a deny match always blocks console attach.
- **Window/rate limits**: when `window_start`/`window_end` are set, target gate refuses calls outside the window. Project-level rate/noise defaults can map onto existing egress governor settings later; at minimum show RoE to agents and enforce window.
- **Black-box vs credentials**: no seeded credentials/source in black-box setup; operator can add them later, and the project can be reclassified to grey-box manually if desired (audit note).
- **Templates/playbooks**: built-in skills shipped in the repo: `black-box-engagement` (+ `reference.md` source catalog/adapter contract), `oob-blind-testing`, `owasp-top10-2025`, and `common-vulnerabilities` (Section 7.4). Existing skills (`ai-app-security`, `api-security`, `finding-evidence`, `nuclei-scan`, etc.) remain usable; worker/planner prompts reference the new skills by name.

### 7.3 API and UI additions

| Area | Endpoints / UI |
| --- | --- |
| Projects | `GET/POST /api/projects`, `GET/PATCH /api/projects/{id}`; create accepts `client_id`, `engagement_mode`, `scope_policy`, `retention_days` (default 7), scope seeds/exclusions, `authorization_ref`, `roe`, window. |
| Engagement | `GET/PUT /api/projects/{id}/engagement` (stage transitions, authorization confirm, window, policy); project wizard/stepper page. |
| Scope | `GET/PUT /api/projects/{id}/scope` with allow/deny; existing task scope APIs unchanged underneath. |
| Discovery | `GET /api/projects/{id}/discovery` (filters status/source); `POST /api/projects/{id}/discovery` manual candidate; `POST /api/projects/{id}/discovery/{candidateId}/approve|reject`; `POST /api/projects/{id}/recon` starts a recon task; `GET/PUT /api/settings/discovery-sources` manages provider enablement/keys (never returns key material). |
| Client | `GET/POST /api/clients`, `GET /api/clients/{id}/projects` (metadata only). |
| OOB nodes | `GET/POST /api/oob/nodes`, `PATCH/DELETE /api/oob/nodes/{id}`, `POST /api/oob/nodes/{id}/test`, `GET/PUT /api/oob/nodes/{id}/listeners` (including `interactive`, `record_input`, `max_sessions`, `idle_timeout_s`; System → OOB Nodes page; base OOB domain shown; token never returned after creation); `POST /api/oob/nodes/{id}/sessions/terminate`; quarantine `GET /api/oob/quarantine`, `DELETE /api/oob/quarantine/{sessionId}`, `POST /api/oob/quarantine/purge`. |
| Project OOB | `/api/projects/{id}/oob/endpoints`, `/api/projects/{id}/oob/probes`, `/api/projects/{id}/oob/interactions` (+ SSE stream); `DELETE /api/projects/{id}/oob/interactions/{interactionId}`; `POST /api/projects/{id}/oob/interactions/purge`. |
| Shell sessions | `GET /api/projects/{id}/oob/sessions` (+ SSE); `GET /api/projects/{id}/oob/sessions/{sessionId}`; `POST /api/projects/{id}/oob/sessions/{sessionId}/attach` → short-lived single-use ticket; `GET /api/projects/{id}/oob/sessions/{sessionId}/ws?ticket=...` (WebSocket terminal); `POST .../terminate`; `DELETE /api/projects/{id}/oob/sessions/{sessionId}`; `POST /api/projects/{id}/oob/sessions/purge`; `POST /api/projects/{id}/oob/quarantine/{sessionId}/claim`. |
| Retention / deletion | Traffic purge endpoints `DELETE /api/projects/{id}/traffic/exchanges/{exchangeId}` and `POST /api/projects/{id}/traffic/purge`; UI delete actions on OOB interactions, shell sessions, quarantine, and Traffic with confirmation and pinned-evidence guard; project `retention_days` default 7. |
| Reporting | `GET /api/projects/{id}/report?format=markdown|json|csv` (project-level aggregate), project Reports tab. |

**Frontend navigation**: replace `CompanySwitcher` with client + project selector (client groups projects; project switch scopes all pages). Main project tabs: **Overview / Engagement / Scope / Discovery / Assets / Tasks / Findings / Traffic / OOB / Reports**. The OOB page has **Endpoints / Probes / Interactions / Sessions / Payload helper** views; Sessions shows live/detached/closed rows with attribution badges, listener/port/TLS, scope check, transcript download, Open console (confirm dialog), Terminate, and delete/purge. The console is an operator-only terminal view (xterm.js-style, clipboard/links/OSC disabled) with reconnect/resume, detach, and kill controls. Client page: project list, no cross-project data table. System page: OOB Nodes + Ports/Listeners management (interactive flag), node health, live session counts, terminate-all, default node selection, discovery source settings (keys masked), and OOB Quarantine (claim/purge). OOB, Sessions and Traffic pages show retention (7 days default) and delete/purge controls with confirmation; pinned evidence shows a lock and requires explicit unbind.

### 7.4 Knowledge and methodology skills

Draft skill directories are created in the repo under `skills/` (ZephyrRT loads skills from the configured skills directory, default `BaseDir()/skills`, each `<name>/SKILL.md` in agentskills.io frontmatter format; the directory name matches `name`). They are versioned, code-reviewed, and mounted read-only into worker containers like existing skills. The embedded knowledge pack (`knowledge/data/wstg.json`, `cwe.json`, `attack.json`) stays the taxonomy source; the skills add the task workflow and OWASP Top 10:2025 (which the pack does not yet embed). The reverse-shell callbacks skill covers the interactive-session console and stager templates.

| Skill | Files | Purpose / when it triggers | Key contents |
| --- | --- | --- | --- |
| `black-box-engagement` | `SKILL.md`, `reference.md` | Project stage flow, recon, candidate discipline, reporting | Scoping/authorization/RoE checklist; Discovery → Testing → Reporting stage gates; out-of-band source catalog (CT, passive DNS, scan DBs, archives, code/package search, RDAP/BGP, seed DNS, OSINT); `DiscoverySource` adapter contract; confidence guide; candidate approval policy; report contents; tool index |
| `oob-blind-testing` | `SKILL.md` | Any blind/second-order test and OOB evidence binding | `oob_probe` allocate/payload/poll/close/sessions workflow; protocol/port selection and payload shapes; blind SSRF/XXE/XSS/cmd/SSTI/SQLi/Log4Shell/deserialization hints; reverse-shell session entry point; attribution semantics (token/SNI vs `dns_ip_time`/`operator_claim`, ambiguous origin); finding verification and pinning; safety and cleanup |
| `reverse-shell-callbacks` | `SKILL.md` | Proving RCE/command injection with a reverse shell on an interactive OOB listener and operator console | Preconditions (approved scope, Testing/Retest stage, RoE `interactive_shells`, open window); `oob_probe(allocate, payload_class='reverse_shell', ...)` + code-owned stagers (bash/sh/python/perl/php/powershell/nc/socat/TLS) with sentinel/SNI; session attribution/lifecycle/quarantine/claim; operator-only attach and confirmation; remote-IP scope check; transcript recording, sanitization and finding pinning; termination/cleanup; reporting wording; prohibitions (no compiled/obfuscated/evasion payloads, no destructive commands or real-secret exfil, no agent shell input) |
| `owasp-top10-2025` | `SKILL.md` | Broad web-app test planning and reporting coverage | All ten 2025 categories (A01 Broken Access Control, A02 Security Misconfiguration, A03 Software Supply Chain Failures, A04 Cryptographic Failures, A05 Injection, A06 Insecure Design, A07 Authentication Failures, A08 Software or Data Integrity Failures, A09 Security Logging & Alerting Failures, A10 Mishandling of Exceptional Conditions) with scope, mapped CWEs, test angles, OOB angle, evidence bar; attribution to OWASP (CC BY-SA 4.0) |
| `common-vulnerabilities` | `SKILL.md` | Concrete recipes while testing/reviewing a surface | Quick index plus recipes for access control/IDOR, SSRF, SQLi/NoSQLi, command injection (incl. reverse-shell callback option), XSS (incl. blind), XXE, SSTI/EL/OGNL, deserialization, auth/session/JWT/password reset, OAuth/OIDC/SAML, CORS/CSRF/postMessage, file upload/traversal, request smuggling/cache, business logic/races, API/GraphQL/WebSocket, exposed secrets/default services/subdomain takeover, cloud metadata; OOB channel matrix and interactive-shell protocol row |

Integration notes:

- `agent/worker.go` and `agent/planner.go` prompts mention the new skill names (including `reverse-shell-callbacks` for reverse-shell-capable interactive listeners) and prefer `oob_probe`; existing `dnslog` guidance in `agent/deferred.go`/skills (`ai-app-security`, etc.) should be updated to `oob_probe` in a follow-up sweep (the `dnslog` compatibility alias keeps old prompts working during transition).
- Skill index budget (`agent/deferred.go: skillIndexMax = 1200`) bounds only the **names-only** system-prompt block (`SkillIndexBlock`), not skill descriptions: names are comma-separated and cut on a name boundary with `(+N more, all listed in the Skill tool)`. The shipped 22 skill names use 318 characters; adding the five new names brings this to 426/1200, so no index change is required. Descriptions live in the `Skill` tool description (`reg.Tool()`); keep them concise to limit tool-schema tokens. If deployments install many/long-named skills, raise `skillIndexMax` or keep the overflow pointer (which changes only how many names are shown in the system prompt).
- Agents are told explicitly: no shell input tool exists; `oob_probe(sessions)` is read-only; reverse-shell console attach is an operator action in the UI.
- **Skill refresh (`docs/architecture/skill-refresh.md`, migration `0053_skill_refresh.sql`):** a system-level job polls configured public sources and appends/replaces one managed `<!-- artex:threat-intel:start v1 --> … <!-- artex:threat-intel:end -->` block at the end of an existing `SKILL.md`. Frontmatter, existing instructions, scripts, and reference files are never touched. The block states that notes supplement the skill, never override scope/RoE/safety/evidence rules, and are not proof of vulnerability. System → Skills → Updates shows sources, pending diffs/citations, history/revisions, and rollback; auto-apply is off by default and opt-in only for operator-flagged trusted sources. The job uses a global model profile, has no tools, reads no project data, and does not change skill names, descriptions, or the skill index. See [`skill-refresh.md`](skill-refresh.md) for data model, API/UI, tests, and ops (writable skill volume/export).
- Skill source licensing: `owasp-top10-2025` is adapted from OWASP Top 10:2025 (CC BY-SA 4.0) and keeps attribution; the other skills are original ZephyrRT project content referencing OWASP WSTG/CWE. If an OWASP Top 10 JSON is added to the embedded knowledge pack later, generate it from the official repo with the same attribution/source metadata as `knowledge/data/sources.json`.

---

## 8. Migration from current ZephyrRT

Goal: zero data loss, deterministic mapping. Run during a write freeze with backups of Postgres, `data/`, and `keys/`.

1. **Pre-flight audit**:
   - companies with zero assets/scope/tasks;
   - tasks with multiple company ids; tasks with null company;
   - assets with null company, assets linked to tasks of multiple companies, assets linked only via `task_ids`;
   - findings with null task/task-less, cross-company asset references in JSONB;
   - `rsi_lessons` and other company references;
   - in-memory `oob_probe`/`dnslog` sessions (nothing persistent to migrate; warn users/expire).
2. **Create clients/projects (`0050_projects.sql`)**:
   - Copy/rename `companies` → `clients` preserving IDs (mapping table if IDs change).
   - For each company create a project `{client_id, name, slug}`; copy `company_scope` rows to `project_scope` with `effect='allow'`, `origin='operator'`.
   - Create a `Legacy unassigned` project (client_id NULL) for ownerless data/triage.
   - Existing OOB tables empty (`0051_project_oob.sql`); node registration starts fresh.
3. **Tasks**: `project_id` = migrated project of `company_id`. Legacy multi-company tasks: assign to project of lowest/first company id; materialise concrete rules from `task_scope`/`task_scope_egress` for other companies as explicit rows in the assigned project; report all such tasks to the operator. (If audit shows this is common, require splitting before upgrade instead.)
4. **Assets and references**:
   - Owner project for each asset: `assets.company_id` → its project; else project of earliest linked task (`task_ids`/`task_asset_links`); else `Legacy unassigned`.
   - For each `(project, natural key)` create/keep one canonical asset row (`project_id`). When a task linked to an asset belongs to another project, create a copy in that task's project and remap `task_asset_links.asset_id/project_id`, `assets.task_ids`, `findings.asset_ids JSONB`, intercept/coverage/exploration anchors, pins/approval rows, notification/lesson references.
   - Recreate uniqueness indexes including `project_id`; verify no duplicates per project.
5. **Findings/scope/aux tables**: backfill `findings.project_id` from tasks; task-less findings → `Legacy unassigned`; convert `task_scope.kind='company'` → `'project'` and `company_id` → `project_id` column semantics; add task project to all task_scope rows; replace `task_scope_egress.company_id` with `project_id`; map remaining company references by audit.
6. **Cutover and rollback**: ship code reading only projects/clients; `/api/companies` deprecated alias to clients or 410 with migration hint. Validate row counts/per-project counts/no cross-project FKs. Rollback restores backup rather than reverse migration; keep old columns for one release only if needed.

No migration for existing in-memory OOB sessions; the `dnslog` provider config can seed an `interactsh` node row if credentials exist (optional).

---

## 9. Implementation plan

| Phase | Deliverables | Exit criteria |
| --- | --- | --- |
| **0. Baseline** | Fork in workspace; run `go test ./...` and web checks; add design-driven failing isolation/workflow tests as specs | Baseline green; design approved |
| **1. Clients & projects core** (`0050`) | `clients`, `projects`, `project_scope`, `project_discovery_candidates` (schema ready), project_id on tasks/assets/findings/task_scope/egress; stores/APIs; migration script + audit; update queries/engine/agent tools; project/client switcher UI | Migration dry-run/tests pass; two projects can test the same domain with separate assets/traffic/findings; isolation test suite green; single operator flow works |
| **2. OOB node (`artex-oob`) & node management** (`0051`) | Standalone Go node: admin API (health, listeners, interactions cursor poll, sessions feed/transcript/terminate, console WebSocket), SQLite spool + encrypted blobs + session ring buffers, one base OOB domain + project-subdomain endpoints, DNS/HTTP(S) listeners + per-project wildcard TLS via ACME DNS-01, arbitrary TCP/UDP listener manager with modes (`raw`, `tls`, `smtp`, `ldap`, etc.), opt-in **interactive** `raw_tcp`/`tls` listeners with sentinel/SNI parsing, session lifecycle/caps/timeouts, rate/body/spool caps (7-day max spool); Interactsh-compatible provider adapter; panel: `oob_nodes`/listeners registration, listener push/reconcile, node poller + ingest (interactions/sessions), project endpoints, OOB UI timeline, default 7-day retention + prune job and UI delete/purge (pinned guard) | Local and remote (EC2-like) node can be added; callbacks to `<token>.<project>.<base-domain>` on arbitrary ports appear durably in panel DB/UI; restarting panel/node loses nothing; arbitrary port open/close reflected in node health; cross-project token rejected; interactive listener accepts a lab reverse shell, parses sentinel/SNI, buffers/transcripts, enforces caps/timeouts/termination; Interactsh provider works; after the retention window unpinned interactions/traffic are pruned while pinned evidence survives; UI delete/purge removes data with audit and blocks pinned unless unbound |
| **3. OOB control plane & blind workflow** | `oob_probe` allocate/payload/poll/sessions/close + `dnslog` alias; project-scoped token index in traffic recorder; outbox dispatcher + activity/fact/`NotifyOOB`; persisted `OOB_INTERACTION_CONFIRMED` signals; `report_finding` OOB binding/verification/pinning; payload template library (incl. reverse-shell stagers); node `dns_ip_time` correlation; prompts/skills updates. **Shell sessions:** `oob_shell_sessions` ingest/sync, sentinel/SNI attribution + quarantine + operator claim, attach/terminate/ticket APIs, guarded WS console proxy + xterm terminal UI, attach checks (project/stage/window/RoE/scope-deny/attribution), transcript fetch/finalize/pin, lifecycle termination (probe/endpoint/listener/project/window), session delete/purge; `reverse-shell-callbacks` skill | End-to-end blind SSRF/XXE test: worker allocates, payload fires, planner wakes, exchange bound, finding requires verified interaction and survives traffic pruning; no auto-finding; local node and remote node tested. Reverse-shell test on an authorized lab target: stager connects, session attributed by sentinel (and TLS SNI), operator console attaches only after confirmation and scope/window/RoE checks (denied/out-of-scope/NAT-IP cases blocked), output recorded, probe close/window end kills session, finalized transcript binds to an RCE finding, pinned evidence survives prune; agent cannot attach/send shell input |
| **4. Black-box engagement workflow** (`0052` or folded) | Project mode/stage/policy/RoE/window fields (incl. `interactive_shells`); scope allow/deny UI; discovery queue + approve/reject + policy; `propose_scope_candidate` tool + recon task stage; `DiscoverySource` adapter framework and configured out-of-band sources (CT, passive DNS, scan DBs, archives, code/package search, RDAP/BGP, seed DNS); methodology skills (`black-box-engagement`, `oob-blind-testing`, `reverse-shell-callbacks`, `owasp-top10-2025`, `common-vulnerabilities`) installed and exposed via skill index; project report aggregate; engagement wizard/stepper UI; gate checks deny/exclusions/window | Black-box project can go Scoping→Discovery→Testing→Reporting→Closed; discovered subdomain is untestable until approved; configured passive sources produce pending candidates and approve→asset→testable; report aggregates findings/scope decisions (and shell-session evidence); deny always wins; five new skills load cleanly and appear in the skill index within budget |
| **5. Hardening & expansion** | SMTP(S)/LDAP(S)/TLS protocol edge cases on arbitrary ports, reverse-shell PTY/keepalive/TLS-stager compatibility and raw `dns_ip_time` correlation tuning, interactive-session security review, retention/backup/deletion hardening, metrics/dashboards, abuse/load tests, docs (`docs/oob.md`, `docs/black-box.md`, ops runbook incl. reverse-shell handling), AGPL publication checklist | Protocol and console integration tests pass; load/abuse tests respect caps; security review sign-off; docs updated |
| **6. Skill refresh job** (`0053`, [design](skill-refresh.md)) | System-scoped source fetcher (SSRF/egress guard, normalisers, conditional GET, backoff), encrypted source items with 30-day TTL, no-tools structured drafting on a global model profile/budget, deterministic block renderer + validators (citations, caps, protected bytes, parser round-trip, policy), pending proposal diff/citation UI, approve/reject/regenerate, atomic apply + immutable `skill_revisions` + rollback, trusted-source auto-apply/audit, scheduler with Postgres advisory lock, retention/prune, System → Skills → Updates UI, ops docs (volume/export/runbook) | Feed items produce cited pending proposals only for existing skills; injected/invalid candidates are rejected without file changes; approval/trusted auto-apply atomically updates `SKILL.md`, new agent runs see it, and rollback restores prior text; every shipped skill still parses; no project table is read by the refresh service |

**Testing strategy**

- Go unit tests: token format/lookup, redaction, protocol parsers, listener manager, cursor/idempotency, attribution policy, finding verification class matrix (incl. `shell_session` class rules), scope policy/exclusion logic, retention/expiry and pin predicates, discovery candidate dedupe/confidence, source adapter fixtures, skill frontmatter/loader; shell sentinel parser, SNI token extraction, transcript sanitizer (control/ANSI stripping, xterm safety policy), ring-buffer resume/truncation, session cap/idle/lifetime logic, attach-gate matrix (stage, window, RoE `interactive_shells`, allow/deny IP, attribution, quarantine), claim/audit rules.
- Postgres integration tests (`db/*_test.go` patterns): migration correctness, composite FKs, project isolation, candidate approval flow, outbox concurrency (`SKIP LOCKED`), prune job skips finding-pinned interactions/sessions and cascades blobs, delete/purge endpoints bump evidence version, livelock/live-session delete 409, session/plan cache invalidation, quarantine isolation (unattributed rows never join project APIs; claim sets project/probe/task atomically).
- Node integration tests: real loopback UDP/TCP listeners for DNS/HTTP/SMTP/raw on arbitrary ports, open/close/listener errors, TLS via test certs / ACME test CA for per-project wildcards, admin API auth, spool TTL/pinning/cursor resume, Interactsh adapter against a stub provider; real loopback interactive TCP and TLS shell sessions (sentinel/SNI/bad-token/no-token), concurrent console WS attach + resume `since_seq`, single-attach lock/force, idle timeout, max sessions/transcript truncation, idle/backpressure, terminate and admin auth rejection, transcript retrieval/encryption, node restart `lost` state.
- HTTP/UI tests: operator routes for projects/clients/OOB nodes/listeners/discovery/retention/purge/report/sessions/quarantine; 409 on deleting pinned interactions/sessions without unbind and on live-session delete; attach ticket single-use/expiry; WS proxy rejects wrong project/unattributed/quarantined session; terminal view never renders transcript as HTML; task/finding/traffic endpoints never leak cross-project rows; skill index includes the five new skills.
- Skill-refresh tests: feed normalisers; SSRF guard (private/metadata IPs, redirects, re-resolution, size/type caps); sanitization/redaction; deterministic block renderer and every validator rule (protected bytes outside the block, frontmatter/mcps untouched, citations required, marker injection/HTML/fenced code/control chars, forbidden directive/exploit content, size caps); structured-output validation/repair failure; advisory-lock concurrency; proposal supersede/stale/reject dedupe; atomic apply with temp-file+rename and failure restore; revision snapshots/rollback/operator-edit hooks; source-item TTL/prune; no project-table access in the refresh service; run with a prompt-injection feed and confirm it cannot alter skill bytes without passing validation and review.
- Manual/infra smoke: run node on a laptop and on a cloud VM with one delegated base test domain; verify blind SSRF/XXE/JNDI callbacks under project subdomains reach the node, wake the planner, appear in the UI, and are pruned after the 7-day retention (or deleted via UI); run an authorized lab reverse-shell test (e.g. a disposable container/VM where command injection/RCE is deliberately seeded) through an interactive listener, attach the console, bind the transcript to an RCE finding, verify kill/termination and prune behavior.

---

## 10. Resolved decisions and remaining risks

**Resolved in this revision**

- OOB zones: one base OOB domain per node/deployment; all project endpoints are subdomains of it; no custom/delegated project domains in v1.
- Providers: built-in `artex-oob` node plus Interactsh-compatible services; no Burp Collaborator adapter.
- Retention: 7-day default for raw OOB interactions/bodies and captured traffic, plus operator deletion/purge from the UI; finding-bound evidence is pinned while bound.
- Discovery sources: any relevant operator-configured out-of-band source via the `DiscoverySource` adapter contract; every discovered asset still requires candidate approval.
- Knowledge: OWASP Top 10:2025, common vulnerability recipes, reverse-shell callbacks, and black-box/OOB playbooks shipped as repo skills (Section 7.4).
- Reverse-shell callbacks: interactive raw TCP/TLS listeners with sentinel/SNI attribution, operator-only guarded console, recording/pinning, kill switches and 7-day retention; no agent shell input in v1.
- Skill refresh: system-scoped job updates existing skills only via a reviewed managed intel block; default manual approval, opt-in trusted auto-apply, versioned/rollback-able, sources allowlisted and fetched content untrusted, no project data and no skill index/name changes (Section 7.4, `docs/architecture/skill-refresh.md`).

**Risks and items to watch**

1. **OOB node public infrastructure.** Managed mode needs a base OOB domain delegated to the node and public reachability; EC2 security groups/firewall must allow enabled ports (including UDP/TCP 53 for DNS). Local machine mode works for local/LAN targets or requires port forwarding/tunnel for external targets. If no public IP/domain is available initially, the Interactsh adapter can be used while the node is prepared.
2. **Per-project certificate automation.** Wildcard certs for `*.<project>.<base-domain>` require the node to be authoritative for the base domain (ACME DNS-01) and may hit ACME issuance/renewal rate limits if many projects are activated at once. Mitigations: issue on endpoint activation, reuse/renew certs before expiry, allow operator-provided certs, stagger bulk project creates. This is a build-phase concern for Phase 2.
3. **Discovery source availability, cost and freshness.** Each provider has its own API keys, quotas, terms and stale data; "any relevant source" is implemented through adapters that are enabled when credentials exist, and uncovered sources are reported as coverage gaps. Third-party records are untrusted provenance and must never grant scope by themselves. Rate-limit and per-provider budgets are needed so recon tasks stay within RoE.
4. **Raw TCP/UDP attribution.** Tokenless protocols can only be correlated heuristically via a recent DNS lookup from the same source. For blind reverse shells, ensure payload templates use hostname-based callbacks or a first DNS lookup; UI/agents must clearly mark `dns_ip_time` attribution as weaker and requiring operator confirmation.
5. **Capture sensitivity/compliance.** Callback bodies and reverse-shell transcripts (and opt-in input recordings) may contain client secrets. Even with 7-day default retention and UI deletion, backups keep deleted data until rotated; node keys, ZephyrRT keys, operator raw-view audit, and data residency must be handled before remote/shared nodes carry client data. Keep `record_input` off unless needed and redact report excerpts.
6. **Legacy multi-company tasks/shared assets.** Sample production data before fixing migration rules; if many tasks span companies or assets are shared across many tasks/projects, consider blocking auto-migration and providing a guided split.
7. **Single-operator assumption.** Fine for now; project isolation is still enforced in code. If multi-user becomes needed, add `project_members` + role guards at the already project-nested APIs without schema changes to tenant tables.
8. **Prompt/tool compatibility and skill budget.** Replacing `dnslog`/`oob_probe`, adding `propose_scope_candidate`, adding the `sessions` action/stager templates, and adding five skills requires seeded tool migrations/refresh flags, prompt updates, and a skill-index check. The 1200-character `skillIndexMax` (`agent/deferred.go`) bounds only the names-only system-prompt block (22 shipped names = 318 chars; +5 new names = 426, well within budget); descriptions live in the `Skill` tool description and should stay concise to limit tool-schema tokens. Raising `skillIndexMax` is safe if many custom skills are installed; it only increases cached system-prompt size. Existing installations may have operator-edited tool bindings; follow `SeedTool`/`RefreshToolDefaults` patterns and keep `dnslog` as an alias for one release.
9. **Interactive reverse-shell access.** Interactive listeners provide real access to a target; a gating bug, leaked admin token, or forgotten session would leave an open channel. Mitigations: opt-in per listener, panel-side checks (project/stage/window/RoE/scope-deny/attribution), no agent input, single-console lock, short-lived single-use attach tickets, audited attach/claim/terminate, idle/lifetime caps, auto-terminate on probe close/listener disable/project close/window end, node admin WS only. Stager templates are plain text with no evasion; endpoint EDR may block them, which is a coverage limitation to note, not evade.
10. **Skill refresh content and supply chain.** Fetched feeds and model drafts are untrusted and could inject prompt instructions, wrong advice, exploit code, or copied licensed text into skills that guide agents against live targets. Mitigations: allowlisted sources, structured no-tools drafting, deterministic block rendering/validation, default operator diff review, trusted-only opt-in auto-apply, revision snapshots and one-click rollback, and treating intel as non-evidence. Operators must still review semantic accuracy; keep auto-apply off until source quality is proven. Ephemeral container deployments need a writable skill volume or export/commit of applied updates.
11. **AGPL-3.0.** Confirm distribution model and source-availability plan for network users; the OWASP-derived skill is CC BY-SA 4.0 and keeps attribution.

---

## 11. File map for implementation (starting points)

| Concern | Existing/new files |
| --- | --- |
| Schema/migrations | `db/schema.sql`, new `db/migrations/0050_projects.sql`, `0051_project_oob.sql`, `0052_blackbox_workflow.sql`, `0053_skill_refresh.sql` |
| Company → project/client stores | `db/companies.go`, `db/company_scope.go`, `db/tasks.go`, `db/assets.go`, `db/findings.go`, `db/task_scope.go`, `db/task_scope_egress.go`, `db/finding_assets.go`, `db/finding_traffic.go`, `db/rsi_lessons.go` |
| Server routes/handlers | `server/routes.go`, `server/assets.go`, `server/server.go`, `server/manager.go`, `server/engine.go`, `server/passive_signals.go`, `server/orchestration.go`, `server/dnslog.go`, `server/dnslog_oob.go`, `server/oob.go` |
| Black-box workflow | new `server/projects.go`, `server/engagement.go`, `server/discovery.go`, `server/report_project.go`, discovery source adapters (e.g. `discovery/`); `report/`; `intercept/target_gate.go`; `db/projects.go`, `db/discovery.go` |
| OOB node | new `cmd/artex-oob/`, `oob/node/` (listener manager, protocol parsers, node store, admin API client/server, shell session manager `session.go`/`shell.go`/`stream.go` with sentinel/SNI attribution, ring buffer, transcript/blob sealing, terminate/kill, WS relay), Interactsh provider adapter; `oob/oob.go`, `oob/listener.go` evolved/shared; payload stager templates (e.g. `oob/payload_shell*.go`) |
| OOB panel integration | new `server/oob_nodes.go`, `server/oob_poll.go`, `server/oob_outbox.go`, `server/oob_retention.go` (prune + delete/purge routes), `server/oob_sessions.go` (session sync, attach tickets, claim/quarantine, attach-gate checks, terminate), `server/oob_shell_ws.go` (browser↔node WS proxy), `db/oob_sessions.go`; evolve `server/oob.go`; `traffic/observer.go`, `traffic/observer_state.go`, `traffic/oob.go`, `traffic/signals.go`, `traffic/traffic.go` |
| Agent tools/prompts | `agent/tools.go`, `agent/toolcatalog.go`, `agent/worker.go`, `agent/planner.go`, `agent/frontier_gate.go`, `agent/passive_signals.go` (OOB/probe/scope-candidate tool seeding and prompts) |
| Methodology skills | new `skills/black-box-engagement/{SKILL.md,reference.md}`, `skills/oob-blind-testing/SKILL.md`, `skills/reverse-shell-callbacks/SKILL.md`, `skills/owasp-top10-2025/SKILL.md`, `skills/common-vulnerabilities/SKILL.md`; skill-index/prompt wiring in `agent/deferred.go`, `server/assembly.go`; existing `dnslog` mentions in prompts/skills updated to `oob_probe` |
| Skill refresh | new `db/skill_refresh.go`, `skillrefresh/` (guarded fetch, normalisers, drafting schema/prompt, block renderer, validators), `server/skill_refresh.go` (service/lease/budget), `server/skill_refresh_http.go`, `server/skill_refresh_apply.go` (atomic apply/revisions/rollback); hooks in `server/server_mgmt.go` for revisions/stale proposals; reuse `server/pathconfine.go`/`verifySkillFile`, settings/blob store |
| Frontend | `web/src/app/(main)/function/**`, new project/engagement/discovery/OOB pages, OOB Sessions list + operator terminal component (xterm.js-style with clipboard/links/OSC disabled) + attach confirm/terminate/detach controls, System OOB Nodes listeners (interactive toggle) + Quarantine page, System → Skills → Updates (sources, pending diff/citations, history/revisions, rollback), delete/purge controls on OOB/Quarantine/Traffic, `web/src/app/(main)/_components/sidebar/company-switcher.tsx` → project/client switcher, `web/src/stores/company/company-store.ts`, `web/src/lib/api.ts`, `web/src/lib/types.ts`, navigation/sidebar config |
| Docs/ops | new `docs/projects.md`, `docs/oob.md`, `docs/black-box.md`, `docs/architecture/skill-refresh.md`; update `docs/ARCHITECTURE.md`, `docs/OPS.md` (node deployment on laptop/AWS, base-domain DNS delegation, per-project wildcard ACME, privileged ports, backup/restore, 7-day retention + UI deletion, discovery source keys, interactive shell listener ops/runbook, console access, kill switch; skill refresh volume/export, source/provider config, rollback runbook) |
