-- Projects belong to a company (the engagement owner / department). A company
-- can own many projects and each project is one pentest. Nullable so legacy
-- projects can be assigned explicitly.
ALTER TABLE projects ADD COLUMN IF NOT EXISTS company_id BIGINT REFERENCES companies(id) ON DELETE RESTRICT;
CREATE INDEX IF NOT EXISTS idx_projects_company ON projects(company_id);

-- Backfill legacy projects whose client name matches an existing company. This
-- keeps the existing Local project visible under the Local company after the
-- company -> projects relationship is introduced.
UPDATE projects p
SET company_id = c.id
FROM clients cl
JOIN companies c ON c.nkey = cl.nkey
WHERE p.client_id = cl.id
  AND p.company_id IS NULL;
