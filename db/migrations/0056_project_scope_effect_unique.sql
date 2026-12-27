-- Allow and deny rules for the SAME value must coexist: deny always wins.
-- The original unique indexes keyed only on project_id + value, so the deny
-- insert was silently ignored (ON CONFLICT DO NOTHING) whenever an allow for
-- the same domain/net/value already existed. Include effect in the key.
DROP INDEX IF EXISTS uq_project_scope_domain;
DROP INDEX IF EXISTS uq_project_scope_net;
DROP INDEX IF EXISTS uq_project_scope_value;

CREATE UNIQUE INDEX IF NOT EXISTS uq_project_scope_domain
    ON project_scope(project_id, effect, domain) WHERE kind = 'domain';
CREATE UNIQUE INDEX IF NOT EXISTS uq_project_scope_net
    ON project_scope(project_id, effect, net) WHERE kind IN ('ip','cidr');
CREATE UNIQUE INDEX IF NOT EXISTS uq_project_scope_value
    ON project_scope(project_id, effect, kind, value) WHERE kind IN ('icp','keyword');
