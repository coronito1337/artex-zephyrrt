-- Project scope gains exact URL allow/deny rules; projects gain documentation and
-- project-level encrypted credentials. URL rules are enforced for web/HTTP
-- targets, while shell egress remains host/IP/CIDR based.

ALTER TABLE projects ADD COLUMN IF NOT EXISTS documentation TEXT NOT NULL DEFAULT '';

ALTER TABLE project_scope DROP CONSTRAINT IF EXISTS project_scope_kind_check;
ALTER TABLE project_scope ADD CONSTRAINT project_scope_kind_check
    CHECK (kind IN ('domain','ip','cidr','icp','keyword','url'));

ALTER TABLE project_scope DROP CONSTRAINT IF EXISTS ck_project_scope_payload;
ALTER TABLE project_scope ADD CONSTRAINT ck_project_scope_payload CHECK (
    (kind = 'domain' AND domain IS NOT NULL AND net IS NULL AND value IS NULL) OR
    (kind IN ('ip','cidr') AND domain IS NULL AND net IS NOT NULL AND value IS NULL) OR
    (kind = 'url' AND domain IS NULL AND net IS NULL AND value IS NOT NULL) OR
    (kind IN ('icp','keyword') AND domain IS NULL AND net IS NULL AND value IS NOT NULL)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_project_scope_url
    ON project_scope(project_id, effect, value) WHERE kind = 'url';

CREATE TABLE IF NOT EXISTS project_credentials (
    id          BIGSERIAL PRIMARY KEY,
    project_id  BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    domain      TEXT NOT NULL,
    username    TEXT NOT NULL,
    password    TEXT NOT NULL,
    source      TEXT NOT NULL DEFAULT 'user' CHECK (source IN ('user','agent')),
    note        TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT project_credentials_nonblank CHECK (btrim(domain) <> '' AND btrim(username) <> '')
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_project_credentials_account
    ON project_credentials(project_id, lower(btrim(domain)), lower(btrim(username)));
CREATE INDEX IF NOT EXISTS idx_project_credentials_project
    ON project_credentials(project_id, id);
