-- First-class URL path-prefix scope. An exact `url` rule still matches one
-- canonical URL; `url_prefix` matches that URL and its descendant paths on the
-- same scheme/host, on a path-segment boundary (/v1 covers /v1/users but not
-- /v10). Prefix rules are enforced by the same browser/sandbox URL policy as
-- exact URL rules; shell network scope remains host/IP/CIDR based.

ALTER TABLE project_scope DROP CONSTRAINT IF EXISTS project_scope_kind_check;
ALTER TABLE project_scope ADD CONSTRAINT project_scope_kind_check
    CHECK (kind IN ('domain', 'ip', 'cidr', 'icp', 'keyword', 'url', 'url_prefix'));

ALTER TABLE project_scope DROP CONSTRAINT IF EXISTS ck_project_scope_payload;
ALTER TABLE project_scope ADD CONSTRAINT ck_project_scope_payload CHECK (
    (kind = 'domain' AND domain IS NOT NULL AND net IS NULL AND value IS NULL) OR
    (kind IN ('ip', 'cidr') AND domain IS NULL AND net IS NOT NULL AND value IS NULL) OR
    (kind IN ('url', 'url_prefix') AND domain IS NULL AND net IS NULL AND value IS NOT NULL) OR
    (kind IN ('icp', 'keyword') AND domain IS NULL AND net IS NULL AND value IS NOT NULL)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_project_scope_url_prefix
    ON project_scope(project_id, effect, value) WHERE kind = 'url_prefix';
