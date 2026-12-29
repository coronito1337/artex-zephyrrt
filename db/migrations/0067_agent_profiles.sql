-- Agent Profiles: named bundles of per-agent model choices ("local setup",
-- "cloud setup", "cheap", ...). A profile is the complete set of agent
-- bindings it captured: a NULL llm_profile_id row means "explicitly unbound"
-- (follow the run/task chain, else the global active profile), while a missing
-- row means the agent did not exist when the profile was saved.
CREATE TABLE IF NOT EXISTS agent_profiles (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
DROP TRIGGER IF EXISTS trg_agent_profiles_upd ON agent_profiles;
CREATE TRIGGER trg_agent_profiles_upd BEFORE UPDATE ON agent_profiles
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE IF NOT EXISTS agent_profile_bindings (
    profile_id     BIGINT NOT NULL REFERENCES agent_profiles(id) ON DELETE CASCADE,
    agent_key      TEXT   NOT NULL REFERENCES agents(key) ON DELETE CASCADE,
    llm_profile_id BIGINT REFERENCES llm_profiles(id) ON DELETE SET NULL,
    PRIMARY KEY (profile_id, agent_key)
);
CREATE INDEX IF NOT EXISTS idx_agent_profile_bindings_profile
    ON agent_profile_bindings(profile_id);
CREATE INDEX IF NOT EXISTS idx_agent_profile_bindings_llm
    ON agent_profile_bindings(llm_profile_id)
    WHERE llm_profile_id IS NOT NULL;

-- Per-module default Agent Profile. module is a feature key ('bounty',
-- 'pentest', ...); a module with no row follows the current agent bindings.
CREATE TABLE IF NOT EXISTS agent_profile_defaults (
    module     TEXT PRIMARY KEY,
    profile_id BIGINT NOT NULL REFERENCES agent_profiles(id) ON DELETE CASCADE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Per-run snapshot of the selected profile. It is copied at task creation so
-- later profile edits never rewrite a running task, and it travels with the
-- task row in archives. Shape:
--   {"id": 3, "name": "Cloud", "bindings": {"worker": 2, "planner": 3}}
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS agent_profile JSONB;
