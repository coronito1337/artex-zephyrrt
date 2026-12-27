-- Project intake folders: upload engagement documents, extract text, translate
-- them into a paused task draft, pending scope candidates and pending
-- project-credential proposals. Nothing is auto-authorized.

CREATE TABLE IF NOT EXISTS project_intake_runs (
    id          BIGSERIAL PRIMARY KEY,
    project_id  BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    task_id     BIGINT REFERENCES tasks(id) ON DELETE SET NULL,
    status      TEXT NOT NULL DEFAULT 'uploading'
                CHECK (status IN ('uploading','queued','extracting','translating','ready','failed','cancelled')),
    error       TEXT NOT NULL DEFAULT '',
    model       TEXT NOT NULL DEFAULT '',
    file_count  INTEGER NOT NULL DEFAULT 0,
    total_bytes BIGINT NOT NULL DEFAULT 0,
    draft       JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at  TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_project_intake_active
    ON project_intake_runs(project_id) WHERE status IN ('uploading','queued','extracting','translating');
CREATE INDEX IF NOT EXISTS idx_project_intake_project
    ON project_intake_runs(project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS project_intake_files (
    id         BIGSERIAL PRIMARY KEY,
    run_id     BIGINT NOT NULL REFERENCES project_intake_runs(id) ON DELETE CASCADE,
    rel_path   TEXT NOT NULL,
    stored_path TEXT NOT NULL,
    size       BIGINT NOT NULL DEFAULT 0,
    sha256     TEXT NOT NULL DEFAULT '',
    mime       TEXT NOT NULL DEFAULT '',
    status     TEXT NOT NULL DEFAULT 'stored'
               CHECK (status IN ('stored','extracted','skipped','failed')),
    text_chars INTEGER NOT NULL DEFAULT 0,
    error      TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT project_intake_files_path_nonblank CHECK (btrim(rel_path) <> '')
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_project_intake_file_path
    ON project_intake_files(run_id, rel_path);
CREATE INDEX IF NOT EXISTS idx_project_intake_files_run
    ON project_intake_files(run_id, id);

-- Credentials extracted from documents stay pending until the operator approves
-- them. Existing rows are approved.
ALTER TABLE project_credentials ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'approved';
ALTER TABLE project_credentials DROP CONSTRAINT IF EXISTS project_credentials_status_check;
ALTER TABLE project_credentials ADD CONSTRAINT project_credentials_status_check
    CHECK (status IN ('pending','approved'));
ALTER TABLE project_credentials DROP CONSTRAINT IF EXISTS project_credentials_source_check;
ALTER TABLE project_credentials ADD CONSTRAINT project_credentials_source_check
    CHECK (source IN ('user','agent','intake'));
CREATE INDEX IF NOT EXISTS idx_project_credentials_pending
    ON project_credentials(project_id, status, id);

-- Intake-discovered scope can include exact web URLs.
ALTER TABLE project_discovery_candidates DROP CONSTRAINT IF EXISTS project_discovery_candidates_kind_check;
ALTER TABLE project_discovery_candidates ADD CONSTRAINT project_discovery_candidates_kind_check
    CHECK (kind IN ('domain','ip','cidr','icp','keyword','url'));
