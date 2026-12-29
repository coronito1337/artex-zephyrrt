# Agent Profiles

An **Agent Profile** is a named bundle of per-agent model choices. It exists so
an operator can switch the whole agent list between working modes ("local",
"cloud", "cheap", "best") without editing every agent, and so a single task or
Bounty run can use its own set while other runs keep theirs.

Profiles store **models only**: for every agent key, the LLM profile id it should
run on, or an explicit "unbound" mark. Prompts, tools, MCP visibility and turn
limits are not part of a profile.

## Two ways to use a profile

### 1. Apply it globally (Agent page)

`System → Agent` has an **Agent profile** toolbar:

- **Apply to agents** writes the profile's bindings to `agents.llm_profile_id`
  for every agent the profile contains.
- **Save current as profile** captures the current agents as a new profile.
- **Manage profiles** edits the per-agent mapping, renames, duplicates
  (by "New profile" + "Set all agents to"), deletes, and stores each module's
  default profile.

Applying is immediate and does not change the globally active LLM profile. The
toolbar shows `Applied` when every agent matches the profile, or how many agents
differ.

### 2. Attach it to one run

The New task sheet (Pentest / tasks) and the Bounty run form have an optional
**Agent profile** select:

- The selected profile is **snapshotted onto the task** at creation
  (`tasks.agent_profile` JSONB). Editing or deleting the saved profile later
  does not change a running task.
- The optional **Also make this the global agent setup** checkbox writes the same
  bindings to the agents table in the task-creation transaction.
- A module's saved default (`agent_profile_defaults`) prefills the select; the
  selection stays editable per run.

## Resolution precedence

For task/worker/planner/goals calls (`server/task_llm.go`):

```text
stall escalation
  → run Agent Profile binding           (the snapshot on the task)
  → Bounty chain override              (only when the run has an LLM chain)
  → agent global binding
  → task LLM chain
  → global active profile / environment
```

Consequences:

- Roles the profile binds use its models even if the agent has a global binding
  or the Bounty run selected a chain.
- Roles the profile leaves unbound keep the existing precedence, so a Bounty run
  with both a profile and a chain uses the profile for bound roles and the chain
  for the rest.
- A profile id that no longer resolves (deleted LLM profile) falls through
  silently; a run never breaks because a profile was cleaned up.
- The UI model preview (`resolveTaskRoleLLM`) follows the same order and reports
  `source: "agent_profile"`.

Global apply does not affect chat: a conversation still runs on its agent
binding or its own pinned LLM profile.

Triggered conversations (for example the report writer fired by a task) are
independent chat runs: a run-level profile changes the task's own agents, while
the triggered chat follows the global agent binding. Tick **Also make this the
global agent setup** when the whole workflow, report writer included, should run
on the profile's models.

## Storage

```text
agent_profiles(id, name unique, description, timestamps)
agent_profile_bindings(profile_id, agent_key, llm_profile_id NULL,
                       primary key (profile_id, agent_key))
agent_profile_defaults(module primary key, profile_id)
tasks.agent_profile JSONB   -- {"id":3,"name":"Cloud","bindings":{"worker":2}}
```

- A binding row with `llm_profile_id IS NULL` means **explicitly unbound**: the
  agent follows the run/task chain, else the global active profile.
- A **missing** row means the agent did not exist when the profile was saved;
  applying the profile leaves that agent alone and the run ignores it.
- `ON DELETE CASCADE` from `agents(key)` removes bindings of deleted custom
  agents. `ON DELETE SET NULL` from `llm_profiles(id)` turns a deleted model into
  an unbound role.
- Task archives carry `tasks.agent_profile` with the task row; restore prunes
  bindings whose LLM profile was deleted while the task was archived.

## Adding a module

1. Add `{Key: "<module>", Label: "<label>"}` to `agentProfileModules` in
   `server/agent_profiles.go`.
2. In the module's task-creation request, accept `agent_profile_id` and
   `apply_agent_profile`, validate them with `resolveAgentProfileForRun`, and
   pass `AgentProfileID` / `ApplyAgentProfile` to `db.TaskCreateOptions`.
3. In the module's launch form, render `<AgentProfileSelect module="<module>"
   ... />` from `web/src/components/agent-profile-select.tsx`.

No other wiring is needed: the snapshot is created inside
`CreateTaskWithContext`, and the runtime reads it from the task row.

## API

```text
GET    /api/agent-profiles
POST   /api/agent-profiles                     {name,description,bindings}
PUT    /api/agent-profiles/{id}
DELETE /api/agent-profiles/{id}
POST   /api/agent-profiles/capture             {name,description}
POST   /api/agent-profiles/{id}/apply
GET    /api/agent-profile-defaults
PUT    /api/agent-profile-defaults             {module, profile_id|null}
```

`bindings` is a JSON object mapping agent key to LLM profile id or `null`:

```json
{ "worker": 2, "planner": 3, "goals": null }
```

All endpoints require an authenticated principal, matching `/api/agents`.
