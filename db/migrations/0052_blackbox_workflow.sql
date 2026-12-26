-- Black-box discovery candidates: out-of-band facts proposed for operator scope approval.
-- Provenance is untrusted data; approving a candidate creates an allow rule in project_scope.

CREATE TABLE IF NOT EXISTS project_discovery_candidates (
    id            BIGSERIAL PRIMARY KEY,
    project_id    BIGINT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    kind          TEXT NOT NULL CHECK (kind IN ('domain','ip','cidr','icp','keyword')),
    value         TEXT NOT NULL,
    source        TEXT NOT NULL DEFAULT 'manual',
    source_detail TEXT NOT NULL DEFAULT '',
    evidence      JSONB NOT NULL DEFAULT '{}'::jsonb,
    confidence    SMALLINT CHECK (confidence BETWEEN 0 AND 100),
    status        TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected','duplicate','excluded')),
    decision_note TEXT NOT NULL DEFAULT '',
    decided_at    TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (project_id, kind, value)
);
CREATE INDEX IF NOT EXISTS idx_discovery_pending ON project_discovery_candidates(project_id, status, created_at);
CREATE INDEX IF NOT EXISTS idx_discovery_value   ON project_discovery_candidates(project_id, kind, value);

-- Add a project_id to existing task-scope rows when a task is attached to a project
-- (legacy rows keep NULL; project-scoped reads join tasks.project_id).
ALTER TABLE task_scope ADD COLUMN IF NOT EXISTS project_id BIGINT REFERENCES projects(id) ON DELETE CASCADE;
CREATE INDEX IF NOT EXISTS idx_task_scope_project ON task_scope(project_id);
