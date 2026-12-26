-- System-scoped skill refresh job (no project_id anywhere: never reads engagement data).
-- Source items, proposals, revisions and audit history.

CREATE TABLE IF NOT EXISTS skill_refresh_sources (
    id              BIGSERIAL PRIMARY KEY,
    name            TEXT NOT NULL,
    kind            TEXT NOT NULL CHECK (kind IN ('rss','atom','json_api','html_page','attack','owasp')),
    url             TEXT NOT NULL UNIQUE,
    enabled         BOOLEAN NOT NULL DEFAULT FALSE,
    trust           TEXT NOT NULL DEFAULT 'community'
                    CHECK (trust IN ('official','vendor','research','community')),
    auto_apply      BOOLEAN NOT NULL DEFAULT FALSE,
    poll_interval_s INTEGER NOT NULL DEFAULT 86400 CHECK (poll_interval_s BETWEEN 3600 AND 2592000),
    target_skills   TEXT[] NOT NULL DEFAULT '{}',
    auth_sealed     TEXT,
    etag            TEXT NOT NULL DEFAULT '',
    last_modified   TEXT NOT NULL DEFAULT '',
    last_polled_at  TIMESTAMPTZ,
    last_success_at TIMESTAMPTZ,
    next_poll_at    TIMESTAMPTZ,
    last_error      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_skill_refresh_sources_due ON skill_refresh_sources(enabled, next_poll_at);

CREATE TABLE IF NOT EXISTS skill_refresh_source_items (
    id             BIGSERIAL PRIMARY KEY,
    source_id      BIGINT NOT NULL REFERENCES skill_refresh_sources(id) ON DELETE CASCADE,
    external_id    TEXT NOT NULL DEFAULT '',
    canonical_url  TEXT NOT NULL,
    title          TEXT NOT NULL,
    publisher      TEXT NOT NULL DEFAULT '',
    summary        TEXT NOT NULL DEFAULT '',
    content_sha256 TEXT NOT NULL,
    content_bytes  INTEGER NOT NULL CHECK (content_bytes >= 0),
    published_at   TIMESTAMPTZ,
    fetched_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    license        TEXT NOT NULL DEFAULT '',
    body_ref       TEXT,
    expires_at     TIMESTAMPTZ NOT NULL,
    status         TEXT NOT NULL DEFAULT 'new'
                   CHECK (status IN ('new','selected','skipped','proposed','expired')),
    attempts       SMALLINT NOT NULL DEFAULT 0,
    UNIQUE (source_id, content_sha256)
);
CREATE INDEX IF NOT EXISTS idx_skill_source_items_scan ON skill_refresh_source_items(status, fetched_at);
CREATE INDEX IF NOT EXISTS idx_skill_source_items_expiry ON skill_refresh_source_items(expires_at);

CREATE TABLE IF NOT EXISTS skill_refresh_runs (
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

CREATE TABLE IF NOT EXISTS skill_refresh_proposals (
    id              BIGSERIAL PRIMARY KEY,
    run_id          BIGINT REFERENCES skill_refresh_runs(id) ON DELETE SET NULL,
    skill_name      TEXT NOT NULL,
    base_revision   INTEGER NOT NULL,
    base_sha256     TEXT NOT NULL,
    payload         TEXT NOT NULL,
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
CREATE UNIQUE INDEX IF NOT EXISTS uq_skill_refresh_pending ON skill_refresh_proposals(skill_name) WHERE status IN ('pending','applying');
CREATE UNIQUE INDEX IF NOT EXISTS uq_skill_refresh_block ON skill_refresh_proposals(skill_name, block_sha256);
CREATE INDEX IF NOT EXISTS idx_skill_refresh_proposals_status ON skill_refresh_proposals(status, created_at);

CREATE TABLE IF NOT EXISTS skill_refresh_proposal_sources (
    proposal_id      BIGINT NOT NULL REFERENCES skill_refresh_proposals(id) ON DELETE CASCADE,
    ref_key          TEXT NOT NULL,
    canonical_url    TEXT NOT NULL,
    title            TEXT NOT NULL,
    publisher        TEXT NOT NULL DEFAULT '',
    published_at     TIMESTAMPTZ,
    content_sha256   TEXT NOT NULL,
    evidence_excerpt TEXT NOT NULL DEFAULT '',
    item_id          BIGINT REFERENCES skill_refresh_source_items(id) ON DELETE SET NULL,
    PRIMARY KEY (proposal_id, ref_key),
    UNIQUE (proposal_id, canonical_url)
);

CREATE TABLE IF NOT EXISTS skill_revisions (
    id             BIGSERIAL PRIMARY KEY,
    skill_name     TEXT NOT NULL,
    revision       INTEGER NOT NULL CHECK (revision >= 1),
    content_sha256 TEXT NOT NULL,
    snapshot_ref   TEXT NOT NULL,
    size_bytes     INTEGER NOT NULL,
    source         TEXT NOT NULL CHECK (source IN ('baseline','proposal','operator','rollback','recovery')),
    proposal_id    BIGINT REFERENCES skill_refresh_proposals(id) ON DELETE SET NULL,
    applied_by     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    applied_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    note           TEXT NOT NULL DEFAULT '',
    UNIQUE (skill_name, revision)
);
