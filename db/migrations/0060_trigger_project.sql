-- Scheduled triggers run in a project, like every other conversation. Event
-- triggers derive the project from the source task; a scheduled (interval)
-- trigger uses this column. Existing interval triggers stay NULL (unassigned)
-- until an operator assigns one. A deleted project leaves its schedule
-- unassigned rather than deleting the operator's schedule.
ALTER TABLE agent_triggers ADD COLUMN IF NOT EXISTS project_id BIGINT REFERENCES projects(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_agent_triggers_project ON agent_triggers(project_id) WHERE project_id IS NOT NULL;
