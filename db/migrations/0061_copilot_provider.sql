-- GitHub Copilot profiles: an OpenAI-compatible endpoint whose credential is a
-- GitHub token exchanged for a short-lived Copilot API token. The format CHECK
-- lives in schema.sql and already runs on every startup; this migration records
-- the change for the versioned ledger and keeps pre-schema.sql installs (the
-- migration runner alone) in sync.
ALTER TABLE llm_profiles DROP CONSTRAINT IF EXISTS llm_profiles_format_check;
ALTER TABLE llm_profiles ADD  CONSTRAINT llm_profiles_format_check
    CHECK (format IN ('openai','anthropic','openai-responses','ollama','bedrock-gateway','copilot'));
