-- Task-scoped tool packs. The pack filters the worker's *bound* built-in tool
-- list; it never adds a tool, never changes scope/approval settings, and "auto"
-- preserves the pre-existing behavior. Custom/MCP tools and the write-back /
-- evidence core are always kept by the runtime.
ALTER TABLE tasks
    ADD COLUMN IF NOT EXISTS tool_pack TEXT NOT NULL DEFAULT 'auto';
