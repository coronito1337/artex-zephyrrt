-- Projects/clients, engagement scope, discovery candidates, audit, secure blobs.
-- Projects are the isolation boundary. Clients are metadata-only grouping.

CREATE TABLE IF NOT EXISTS clients (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL,
    nkey       TEXT NOT NULL UNIQUE,
    logo       TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS projects (
    id          BIGSERIAL PRIMARY KEY,
    client_id   BIGINT REFERENCES clients(id) ON DELETE SET NULL,
    name        TEXT NOT NULL,
    slug        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),

    engagement_mode  TEXT NOT NULL DEFAULT 'grey_box'
                     CHECK (engagement_mode IN ('black_box', 'grey_box', 'white_box')),
    engagement_stage TEXT NOT NULL DEFAULT 'scoping'
                     CHECK (engagement_stage IN ('scoping', 'discovery', 'testing', 'reporting', 'closed')),
    scope_policy     TEXT NOT NULL DEFAULT 'operator_approval'
                     CHECK (scope_policy IN ('operator_approval', 'auto_subdomains')),
    retention_days   SMALLINT NOT NULL DEFAULT 7
                     CHECK (retention_days BETWEEN 1 AND 365),
    authorization_ref TEXT NOT NULL DEFAULT '',
    roe              JSONB NOT NULL DEFAULT '{}'::jsonb,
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
CREATE UNIQUE INDEX IF NOT EXISTS uq_projects_client_slug ON projects (COALESCE(client_id, 0), lower(slug));
CREATE UNIQUE INDEX IF NOT EXISTS uq_projects_client_name ON projects (COALESCE(client_id, 0), lower(btrim(name)));

CREATE TABLE IF NOT EXISTS project_scope (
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
CREATE UNIQUE INDEX IF NOT EXISTS uq_project_scope_domain ON project_scope(project_id, domain) WHERE kind = 'domain';
CREATE UNIQUE INDEX IF NOT EXISTS uq_project_scope_net    ON project_scope(project_id, net)    WHERE kind IN ('ip','cidr');
CREATE UNIQUE INDEX IF NOT EXISTS uq_project_scope_value  ON project_scope(project_id, kind, value) WHERE kind IN ('icp','keyword');
CREATE INDEX IF NOT EXISTS idx_project_scope_project      ON project_scope(project_id, effect);

-- Project id on tasks. Legacy tasks keep NULL until assigned; new project tasks set it.
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS project_id BIGINT REFERENCES projects(id) ON DELETE RESTRICT;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS stage TEXT NOT NULL DEFAULT 'testing'
    CHECK (stage IN ('recon', 'testing', 'retest'));
CREATE UNIQUE INDEX IF NOT EXISTS uq_tasks_id_project ON tasks(id, project_id);
CREATE INDEX IF NOT EXISTS idx_tasks_project_created ON tasks(project_id, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_tasks_project_stage   ON tasks(project_id, stage, created_at DESC);

CREATE TABLE IF NOT EXISTS project_audit (
    id         BIGSERIAL PRIMARY KEY,
    project_id BIGINT REFERENCES projects(id) ON DELETE CASCADE,
    actor      TEXT NOT NULL DEFAULT 'operator',
    action     TEXT NOT NULL,
    target     TEXT NOT NULL DEFAULT '',
    detail     JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_project_audit_project_time ON project_audit(project_id, created_at DESC);

-- Encrypted-at-rest blob table shared by OOB capture bodies/transcripts, skill source
-- items and skill revision snapshots. `data` is sealed with the deployment secret key.
CREATE TABLE IF NOT EXISTS secure_blobs (
    ref        TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    data       TEXT NOT NULL,
    size_bytes INTEGER NOT NULL CHECK (size_bytes >= 0),
    sha256     TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_secure_blobs_kind ON secure_blobs(kind, created_at);
