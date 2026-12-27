-- Chat conversations belong to a project, like tasks. Legacy rows stay NULL
-- ("Unassigned") and get no project-scoped tools until an operator assigns
-- them. Deleting a project removes its conversations; their session
-- directories are removed by the server before the row is deleted.
ALTER TABLE conversations ADD COLUMN IF NOT EXISTS project_id BIGINT REFERENCES projects(id) ON DELETE CASCADE;
CREATE INDEX IF NOT EXISTS idx_conversations_project ON conversations(project_id, updated_at DESC);
