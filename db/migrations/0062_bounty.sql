-- Bounty workspace: programs, per-user platform accounts, versioned scope
-- snapshots, reports and payouts.
--
-- A program owns one internal project (projects.kind='bounty') so tasks,
-- findings, evidence, scope enforcement and costs reuse the pentest engine.
-- Bounty projects are hidden from the pentest project/task/finding views.

ALTER TABLE projects ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'pentest';
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_kind_check;
ALTER TABLE projects ADD CONSTRAINT projects_kind_check CHECK (kind IN ('pentest', 'bounty'));
CREATE INDEX IF NOT EXISTS idx_projects_kind ON projects(kind) WHERE archived_at IS NULL;

-- One per-user platform login. The API token itself is sealed in secure_blobs
-- under token_ref; token_hint is the only part returned to the browser.
CREATE TABLE IF NOT EXISTS bounty_accounts (
    id            BIGSERIAL PRIMARY KEY,
    owner_user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    platform      TEXT NOT NULL CHECK (platform IN ('hackerone', 'bugcrowd')),
    region        TEXT NOT NULL DEFAULT '' CHECK (region IN ('', 'us', 'eu')),
    label         TEXT NOT NULL DEFAULT '',
    username      TEXT NOT NULL DEFAULT '',
    token_ref     TEXT NOT NULL,
    token_hint    TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT bounty_accounts_token_ref_nonblank CHECK (btrim(token_ref) <> '')
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_bounty_account_label
    ON bounty_accounts(owner_user_id, platform, region, lower(btrim(label)));
CREATE INDEX IF NOT EXISTS idx_bounty_accounts_owner
    ON bounty_accounts(owner_user_id, platform);

-- A program is the long-lived scope/policy source; one internal project per
-- program is the isolation boundary for every run.
CREATE TABLE IF NOT EXISTS bounty_programs (
    id            BIGSERIAL PRIMARY KEY,
    project_id    BIGINT NOT NULL UNIQUE REFERENCES projects(id) ON DELETE CASCADE,
    platform      TEXT NOT NULL CHECK (platform IN ('hackerone', 'bugcrowd')),
    region        TEXT NOT NULL DEFAULT '' CHECK (region IN ('', 'us', 'eu')),
    handle        TEXT NOT NULL,
    name          TEXT NOT NULL,
    url           TEXT NOT NULL DEFAULT '',
    policy_url    TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused', 'archived')),
    sync_enabled  BOOLEAN NOT NULL DEFAULT true,
    account_id    BIGINT REFERENCES bounty_accounts(id) ON DELETE SET NULL,
    policy        JSONB NOT NULL DEFAULT '{}'::jsonb,
    policy_text   TEXT NOT NULL DEFAULT '',
    rewards       JSONB NOT NULL DEFAULT '{}'::jsonb,
    last_synced_at TIMESTAMPTZ,
    last_sync_error TEXT NOT NULL DEFAULT '',
    created_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT bounty_programs_handle_nonblank CHECK (btrim(handle) <> ''),
    CONSTRAINT bounty_programs_name_nonblank CHECK (btrim(name) <> '')
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_bounty_program_handle
    ON bounty_programs(platform, region, lower(btrim(handle)));
CREATE INDEX IF NOT EXISTS idx_bounty_programs_project ON bounty_programs(project_id);
CREATE INDEX IF NOT EXISTS idx_bounty_programs_sync ON bounty_programs(sync_enabled, last_synced_at);

-- Immutable snapshots. A fetch writes pending; approval makes it the scope the
-- target gate enforces. Rejected and superseded versions are retained for audit.
CREATE TABLE IF NOT EXISTS bounty_scope_versions (
    id          BIGSERIAL PRIMARY KEY,
    program_id  BIGINT NOT NULL REFERENCES bounty_programs(id) ON DELETE CASCADE,
    source      TEXT NOT NULL DEFAULT 'api' CHECK (source IN ('api', 'manual')),
    status      TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'superseded')),
    raw_sha256  TEXT NOT NULL DEFAULT '',
    policy_text TEXT NOT NULL DEFAULT '',
    policy_hash TEXT NOT NULL DEFAULT '',
    raw         JSONB NOT NULL DEFAULT '{}'::jsonb,
    fetched_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    approved_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    approved_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_bounty_scope_versions_program
    ON bounty_scope_versions(program_id, id DESC);

CREATE TABLE IF NOT EXISTS bounty_scope_entries (
    id                   BIGSERIAL PRIMARY KEY,
    version_id           BIGINT NOT NULL REFERENCES bounty_scope_versions(id) ON DELETE CASCADE,
    kind                 TEXT NOT NULL CHECK (kind IN ('domain', 'url', 'ip', 'cidr', 'mobile', 'source', 'hardware', 'other')),
    effect               TEXT NOT NULL DEFAULT 'allow' CHECK (effect IN ('allow', 'deny')),
    asset_type           TEXT NOT NULL DEFAULT '',
    value                TEXT NOT NULL DEFAULT '',
    normalized           JSONB NOT NULL DEFAULT '{}'::jsonb,
    eligible_bounty      BOOLEAN NOT NULL DEFAULT false,
    eligible_submission  BOOLEAN NOT NULL DEFAULT true,
    max_severity         TEXT NOT NULL DEFAULT '',
    instruction          TEXT NOT NULL DEFAULT '',
    reward_group         TEXT NOT NULL DEFAULT '',
    target_group         TEXT NOT NULL DEFAULT '',
    notes                TEXT NOT NULL DEFAULT '',
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_bounty_scope_entries_version
    ON bounty_scope_entries(version_id, kind, effect);
CREATE INDEX IF NOT EXISTS idx_bounty_scope_entries_value
    ON bounty_scope_entries(version_id, lower(value));

-- One report per finding. The finding keeps the pentest report body; this row
-- adds the platform submission, status and payout metadata.
CREATE TABLE IF NOT EXISTS bounty_reports (
    id                BIGSERIAL PRIMARY KEY,
    program_id        BIGINT NOT NULL REFERENCES bounty_programs(id) ON DELETE CASCADE,
    finding_id        BIGINT REFERENCES findings(id) ON DELETE CASCADE,
    task_id           BIGINT REFERENCES tasks(id) ON DELETE SET NULL,
    status            TEXT NOT NULL DEFAULT 'draft'
                      CHECK (status IN ('draft', 'ready', 'submitted', 'triaged', 'needs_info', 'duplicate', 'informative', 'resolved', 'paid', 'closed')),
    title             TEXT NOT NULL DEFAULT '',
    severity          TEXT NOT NULL DEFAULT '',
    cvss_vector       TEXT NOT NULL DEFAULT '',
    cvss_score        DOUBLE PRECISION,
    cwe               TEXT NOT NULL DEFAULT '',
    asset             TEXT NOT NULL DEFAULT '',
    body_md           TEXT NOT NULL DEFAULT '',
    impact_md         TEXT NOT NULL DEFAULT '',
    platform_fields   JSONB NOT NULL DEFAULT '{}'::jsonb,
    platform_report_id TEXT NOT NULL DEFAULT '',
    platform_url      TEXT NOT NULL DEFAULT '',
    submitted_at      TIMESTAMPTZ,
    triaged_at        TIMESTAMPTZ,
    resolved_at       TIMESTAMPTZ,
    duplicate_of      TEXT NOT NULL DEFAULT '',
    notes             TEXT NOT NULL DEFAULT '',
    created_by        BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_bounty_report_finding
    ON bounty_reports(finding_id) WHERE finding_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_bounty_reports_program
    ON bounty_reports(program_id, created_at DESC);

CREATE TABLE IF NOT EXISTS bounty_payouts (
    id         BIGSERIAL PRIMARY KEY,
    report_id  BIGINT NOT NULL REFERENCES bounty_reports(id) ON DELETE CASCADE,
    amount     NUMERIC(12, 2) NOT NULL DEFAULT 0,
    bonus      NUMERIC(12, 2) NOT NULL DEFAULT 0,
    currency   TEXT NOT NULL DEFAULT 'USD',
    awarded_at TIMESTAMPTZ,
    source     TEXT NOT NULL DEFAULT 'manual' CHECK (source IN ('api', 'manual')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_bounty_payouts_report ON bounty_payouts(report_id);
