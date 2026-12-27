-- Move isolation ownership from companies to projects.
--
-- Companies become a pure grouping/filter layer. Projects own scope, assets
-- and tasks. Legacy company scope is copied to each of the company's projects,
-- legacy task_scope_egress/company task scope rows are folded into approved
-- per-task scope rows, and orphan data is attached to a fallback project so no
-- capability is lost during the upgrade.

-- A company delete must only detach its projects, never delete project data.
DO $$
DECLARE cname text;
BEGIN
    FOR cname IN
        SELECT conname FROM pg_constraint
        WHERE conrelid = 'projects'::regclass
          AND contype = 'f'
          AND confrelid = 'companies'::regclass
    LOOP
        EXECUTE format('ALTER TABLE projects DROP CONSTRAINT %I', cname);
    END LOOP;
END $$;
ALTER TABLE projects
    ADD CONSTRAINT projects_company_id_fkey
    FOREIGN KEY (company_id) REFERENCES companies(id) ON DELETE SET NULL;

-- Asset ownership becomes the project. project_id is nullable only while the
-- historical rows below are attached to a project.
ALTER TABLE assets ADD COLUMN IF NOT EXISTS project_id BIGINT REFERENCES projects(id) ON DELETE CASCADE;

-- Ensure every company that carried legacy scope or orphaned tasks/assets has
-- at least one project to own them.
DO $$
DECLARE
    co RECORD;
    pid BIGINT;
BEGIN
    -- Idempotency: a re-run on an already-migrated database no longer has these
    -- legacy columns.
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_schema=current_schema() AND table_name='tasks' AND column_name='company_id') THEN
        RETURN;
    END IF;
    FOR co IN
        SELECT c.id
        FROM companies c
        WHERE (
                EXISTS (SELECT 1 FROM tasks t WHERE t.project_id IS NULL AND t.company_id = c.id)
             OR EXISTS (SELECT 1 FROM assets a WHERE a.project_id IS NULL AND a.company_id = c.id)
             OR (EXISTS (SELECT 1 FROM company_scope cs WHERE cs.company_id = c.id)
                 AND NOT EXISTS (SELECT 1 FROM projects p WHERE p.company_id = c.id))
              )
          AND NOT EXISTS (SELECT 1 FROM projects p WHERE p.company_id = c.id)
        ORDER BY c.id
    LOOP
        INSERT INTO projects(company_id, name, slug, description, engagement_mode, engagement_stage)
        VALUES (co.id, 'Legacy import company #' || co.id, 'legacy-import-company-' || co.id,
                'Created automatically when scope ownership moved from companies to projects.',
                'grey_box', 'testing')
        RETURNING id INTO pid;
    END LOOP;
END $$;

-- Assign every task a project. Tasks keep the company filter they had before.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_schema=current_schema() AND table_name='tasks' AND column_name='company_id') THEN
        RETURN;
    END IF;
    UPDATE tasks t
    SET project_id = p.id
    FROM (
        SELECT DISTINCT ON (company_id) company_id, id
        FROM projects
        WHERE company_id IS NOT NULL
        ORDER BY company_id, id
    ) p
    WHERE t.project_id IS NULL AND t.company_id IS NOT NULL AND p.company_id = t.company_id;
END $$;

-- Any task with no company (or a company that somehow has no project) goes to
-- one global fallback project.
DO $$
DECLARE
    pid BIGINT;
BEGIN
    IF EXISTS (SELECT 1 FROM tasks WHERE project_id IS NULL) THEN
        SELECT id INTO pid FROM projects
        WHERE company_id IS NULL AND slug = 'legacy-import'
        ORDER BY id LIMIT 1;
        IF pid IS NULL THEN
            INSERT INTO projects(company_id, name, slug, description, engagement_mode, engagement_stage)
            VALUES (NULL, 'Legacy import', 'legacy-import',
                    'Fallback project for legacy tasks and assets that had no company.',
                    'grey_box', 'testing')
            RETURNING id INTO pid;
        END IF;
        UPDATE tasks SET project_id = pid WHERE project_id IS NULL;
    END IF;
END $$;

-- Attach legacy assets to the project of a task they were observed on (when
-- that task's project belongs to the asset's company, if it had one), otherwise
-- to the oldest project of their company. Assets without any company fall back
-- to the global legacy project.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_schema=current_schema() AND table_name='assets' AND column_name='company_id') THEN
        RETURN;
    END IF;
    UPDATE assets a
    SET project_id = m.project_id
    FROM (
        SELECT DISTINCT ON (a2.id) a2.id AS asset_id, t.project_id
        FROM assets a2
        JOIN unnest(a2.task_ids) AS tid(task_id) ON TRUE
        JOIN tasks t ON t.id = tid.task_id AND t.project_id IS NOT NULL
        JOIN projects p ON p.id = t.project_id
        WHERE a2.project_id IS NULL
          AND (a2.company_id IS NULL OR p.company_id = a2.company_id)
        ORDER BY a2.id, t.id
    ) m
    WHERE a.id = m.asset_id;

    UPDATE assets a
    SET project_id = p.id
    FROM (
        SELECT DISTINCT ON (company_id) company_id, id
        FROM projects
        WHERE company_id IS NOT NULL
        ORDER BY company_id, id
    ) p
    WHERE a.project_id IS NULL AND a.company_id IS NOT NULL AND p.company_id = a.company_id;
END $$;

DO $$
DECLARE
    pid BIGINT;
BEGIN
    IF EXISTS (SELECT 1 FROM assets WHERE project_id IS NULL) THEN
        SELECT id INTO pid FROM projects
        WHERE company_id IS NULL AND slug = 'legacy-import'
        ORDER BY id LIMIT 1;
        IF pid IS NULL THEN
            INSERT INTO projects(company_id, name, slug, description, engagement_mode, engagement_stage)
            VALUES (NULL, 'Legacy import', 'legacy-import',
                    'Fallback project for legacy tasks and assets that had no company.',
                    'grey_box', 'testing')
            RETURNING id INTO pid;
        END IF;
        UPDATE assets SET project_id = pid WHERE project_id IS NULL;
    END IF;
END $$;

ALTER TABLE assets ALTER COLUMN project_id SET NOT NULL;

-- Copy legacy company scope rules into every project of that company. Each
-- company rule becomes an allow rule for the project, preserving operator
-- approval and reason.
DO $$
BEGIN
    IF to_regclass('company_scope') IS NULL THEN
        RETURN;
    END IF;
    INSERT INTO project_scope(project_id, kind, effect, origin, domain, net, value, raw, reason, approved_by_operator)
    SELECT p.id, cs.kind, 'allow',
           CASE WHEN cs.approved_by_operator THEN 'operator' ELSE 'imported' END,
           cs.domain, cs.net, cs.value, cs.raw, cs.reason, cs.approved_by_operator
    FROM company_scope cs
    JOIN projects p ON p.company_id = cs.company_id
    ON CONFLICT DO NOTHING;
END $$;

-- Assets are unique inside one project, never globally across projects.
DROP INDEX IF EXISTS uq_av2_root_domain;
DROP INDEX IF EXISTS uq_av2_ip;
DROP INDEX IF EXISTS uq_av2_subdomain;
DROP INDEX IF EXISTS uq_av2_app_bundle;
DROP INDEX IF EXISTS uq_av2_app_name;
DROP INDEX IF EXISTS uq_av2_service_http;
DROP INDEX IF EXISTS uq_av2_service_other;
DROP INDEX IF EXISTS uq_av2_endpoint;

CREATE UNIQUE INDEX IF NOT EXISTS uq_av2_project_root_domain
    ON assets(project_id, domain) WHERE type = 'root_domain';
CREATE UNIQUE INDEX IF NOT EXISTS uq_av2_project_ip
    ON assets(project_id, ip) WHERE type = 'ip';
CREATE UNIQUE INDEX IF NOT EXISTS uq_av2_project_subdomain
    ON assets(project_id, domain, COALESCE(record_type,'')) WHERE type = 'subdomain';
CREATE UNIQUE INDEX IF NOT EXISTS uq_av2_project_app_bundle
    ON assets(project_id, bundle_id) WHERE type = 'app' AND bundle_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_av2_project_app_name
    ON assets(project_id, app_name) WHERE type = 'app' AND bundle_id IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_av2_project_service_http
    ON assets(project_id, url) WHERE type = 'service' AND service_type = 'http';
CREATE UNIQUE INDEX IF NOT EXISTS uq_av2_project_service_other
    ON assets(project_id, COALESCE(domain,''), COALESCE(ip,''), port, service_name)
    WHERE type = 'service' AND service_type = 'other';
CREATE UNIQUE INDEX IF NOT EXISTS uq_av2_project_endpoint
    ON assets(project_id, url, method) WHERE type = 'endpoint';

CREATE INDEX IF NOT EXISTS idx_av2_project      ON assets(project_id);
CREATE INDEX IF NOT EXISTS idx_av2_project_type ON assets(project_id, type);
DROP INDEX IF EXISTS idx_av2_company;
DROP INDEX IF EXISTS idx_av2_company_type;

ALTER TABLE assets DROP CONSTRAINT IF EXISTS assets_company_source_check;
ALTER TABLE assets DROP COLUMN IF EXISTS company_source;
ALTER TABLE assets DROP COLUMN IF EXISTS company_id;

-- Fold legacy per-task egress snapshots and company task links into approved
-- per-task scope additions. Project scope itself is now live from project_scope.
DO $$
BEGIN
    IF to_regclass('task_scope_egress') IS NULL THEN
        RETURN;
    END IF;
    INSERT INTO task_scope(task_id, kind, domain, net, value, source, reason, expanded, approved_by_operator)
    SELECT e.task_id,
           CASE WHEN e.kind = 'domain' THEN 'root_domain'
                WHEN masklen(e.value::cidr) = CASE WHEN family(e.value::cidr) = 4 THEN 32 ELSE 128 END THEN 'ip'
                ELSE 'cidr' END,
           CASE WHEN e.kind = 'domain' THEN lower(trim(e.value)) ELSE NULL END,
           CASE WHEN e.kind = 'domain' THEN NULL ELSE e.value::cidr END,
           NULL,
           'manual', 'migrated from legacy task egress grant', false, true
    FROM task_scope_egress e
    WHERE EXISTS (SELECT 1 FROM tasks t WHERE t.id = e.task_id)
    ON CONFLICT DO NOTHING;
END $$;

DO $$
BEGIN
    IF to_regclass('company_scope') IS NULL OR NOT EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema=current_schema() AND table_name='task_scope' AND column_name='company_id'
    ) THEN
        RETURN;
    END IF;
    INSERT INTO task_scope(task_id, kind, domain, net, value, source, reason, expanded, approved_by_operator)
    SELECT ts.task_id,
           CASE cs.kind
               WHEN 'domain' THEN 'root_domain'
               WHEN 'ip' THEN CASE WHEN masklen(cs.net) = CASE WHEN family(cs.net) = 4 THEN 32 ELSE 128 END THEN 'ip' ELSE 'cidr' END
               WHEN 'cidr' THEN CASE WHEN masklen(cs.net) = CASE WHEN family(cs.net) = 4 THEN 32 ELSE 128 END THEN 'ip' ELSE 'cidr' END
               ELSE cs.kind
           END,
           CASE WHEN cs.kind = 'domain' THEN cs.domain ELSE NULL END,
           CASE WHEN cs.kind IN ('ip','cidr') THEN cs.net ELSE NULL END,
           CASE WHEN cs.kind IN ('icp','keyword') THEN cs.value ELSE NULL END,
           CASE WHEN ts.source = 'turbo' THEN 'turbo' ELSE ts.source END,
           'migrated from legacy company task link: ' || COALESCE(ts.reason, 'associated company'),
           false,
           ts.approved_by_operator AND cs.approved_by_operator
    FROM task_scope ts
    JOIN company_scope cs ON cs.company_id = ts.company_id
    WHERE ts.kind = 'company' AND ts.company_id IS NOT NULL
    ON CONFLICT DO NOTHING;
END $$;

DELETE FROM task_scope WHERE kind = 'company';
DROP TABLE IF EXISTS company_scope;

-- Collapse duplicates introduced once company_id is no longer part of the key,
-- preferring an operator-approved row.
DELETE FROM task_scope ts
USING (
    SELECT id,
           row_number() OVER (
               PARTITION BY task_id, kind, COALESCE(domain,''), COALESCE(net::text,''), COALESCE(value,'')
               ORDER BY approved_by_operator DESC,
                        CASE source WHEN 'manual' THEN 0 WHEN 'turbo' THEN 1 WHEN 'agent' THEN 2 ELSE 3 END,
                        expanded ASC, id ASC
           ) AS rn
    FROM task_scope
) d
WHERE ts.id = d.id AND d.rn > 1;

DROP INDEX IF EXISTS idx_ts_company;
DROP INDEX IF EXISTS uq_task_scope_v2;
ALTER TABLE task_scope DROP COLUMN IF EXISTS company_id;
ALTER TABLE task_scope DROP CONSTRAINT IF EXISTS task_scope_kind_check;
ALTER TABLE task_scope ADD CONSTRAINT task_scope_kind_check
    CHECK (kind IN ('root_domain','subdomain','exact_host','ip','cidr','icp','keyword','app'));
CREATE UNIQUE INDEX IF NOT EXISTS uq_task_scope_v2 ON task_scope(
    task_id, kind, COALESCE(domain,''), COALESCE(net::text,''), COALESCE(value,''));

DROP TABLE IF EXISTS task_scope_egress;

-- Every task now requires a project; the company filter derives through it.
ALTER TABLE tasks ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE tasks DROP COLUMN IF EXISTS company_id;

-- Compatibility fallback: direct SQL inserts that predate project ownership
-- land in the shared legacy project instead of failing. Application writes set
-- project_id explicitly, and the API still requires a project for new tasks.
CREATE OR REPLACE FUNCTION artex_legacy_project_id() RETURNS BIGINT
LANGUAGE plpgsql AS $$
DECLARE
    pid BIGINT;
BEGIN
    SELECT id INTO pid FROM projects WHERE slug = 'legacy-import' ORDER BY id LIMIT 1;
    IF pid IS NULL THEN
        INSERT INTO projects(name, slug, description, engagement_mode, engagement_stage)
        VALUES ('Legacy import', 'legacy-import',
                'Fallback project for legacy rows that carry no project.',
                'grey_box', 'testing')
        ON CONFLICT DO NOTHING
        RETURNING id INTO pid;
        IF pid IS NULL THEN
            SELECT id INTO pid FROM projects WHERE slug = 'legacy-import' ORDER BY id LIMIT 1;
        END IF;
    END IF;
    RETURN pid;
END $$;

ALTER TABLE assets ALTER COLUMN project_id SET DEFAULT artex_legacy_project_id();
ALTER TABLE tasks ALTER COLUMN project_id SET DEFAULT artex_legacy_project_id();

-- rsi_lessons.company_id remains a grouping key; it can no longer be scoped by
-- task_scope kind='company' and is resolved through tasks -> projects.
