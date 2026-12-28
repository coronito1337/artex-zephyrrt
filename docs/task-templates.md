# Task templates

Task templates prefill the description, goal, category, and task-level intercept/allow rules of a
new task. Applying a template copies its text into the form; no link is kept, so editing a template
never changes an existing task.

## Built-in templates

ZephyrRT ships six read-only assessment presets:

| Template | Intended starting point | Main outcome |
| --- | --- | --- |
| **External perimeter** | Internet-facing, normally unauthenticated assets in the approved scope | Validated external exposure and exploitable entry points |
| **Internal perimeter** | An operator-provided internal network position, routes, and accounts | Reachable internal weaknesses, segmentation gaps, and controlled privilege/lateral paths |
| **Web applications** | Browser-facing applications and their same-origin APIs | Validated authentication, authorization, input, business-logic, and client-side weaknesses |
| **API** | Documented or discovered APIs, specifications, and supplied credentials | Validated authentication, object/function authorization, input, and business-logic weaknesses |
| **Web + API** | One product whose browser application and backing APIs share users and trust boundaries | End-to-end findings and cross-layer attack chains without duplicate shallow coverage |
| **Infrastructure** | Approved hosts, platforms, containers, cloud services, storage, and management planes | Validated patch, configuration, identity, secret, and privilege-boundary weaknesses |

The catalog lives in `server/task_template_builtins.go`. It is merged into
`GET /api/task-templates` and is not stored in `task_templates`, so:

- updates ship with the application;
- no migration is needed;
- built-ins cannot be edited or deleted;
- a custom template may use the same display name.

Select a built-in in the new-task form, or open **Manage templates** to inspect it. **Duplicate as
custom template** creates an editable copy. Built-ins carry a **Built-in** label in the picker and
manager.

## Target placeholder

Built-in descriptions and goals contain the literal token `{{target}}`. When a template that uses
the token is selected, the form asks for one **Authorized target or scope** value and substitutes it
into both fields. Examples are `app.example.com`, `https://api.example.com`, or `10.20.0.0/24`.

The value is only text. It does **not** grant scope. Project scope, task scope, the target gate,
approval pins, allow/block rules, and the sandbox egress policy still decide what may be tested.
Create is refused while an unresolved `{{target}}` remains in the description or goal, and the
server's goal target check still applies after substitution.

Custom templates may also use `{{target}}`; they get the same prompt and substitution flow.

## Project intake selection

When a project intake folder is parsed, the translation model sees the six built-in templates,
including their scope, focus, and outcome text. It may return one `template` choice with:

- `uid` — the exact built-in identifier;
- `target` — the primary authorized target copied from the uploaded documents;
- `reason` — why the template fits;
- `confidence` — `high`, `medium`, or `low`.

The server validates the UID and target, substitutes `{{target}}`, applies the template's
description and goal, and appends the model's project-specific context and success criteria. If the
UID is unknown or the target is missing, intake keeps the model-written draft instead. The intake
tab shows the chosen template, target, confidence, and reason.

Only shipped built-ins are offered automatically. Custom templates can carry operator-specific
categories or stale allow/block rules, so they stay an explicit choice in the new-task form.

## What a template does not change

Applying a template does not change execution or safety settings. Task mode, coverage profile,
Turbo, the network target gate, timeout, LLM profiles, credentials, uploaded files, and scope remain
explicit operator choices. Built-ins have no category or intercept/allow rules; a custom template
can prefill those.

## API

`GET /api/task-templates` returns both kinds:

```json
{
  "templates": [
    {
      "uid": "builtin:external-perimeter",
      "key": "external-perimeter",
      "builtin": true,
      "name": "External perimeter",
      "description": "Authorized external perimeter assessment of {{target}}...",
      "goal": "Produce an evidence-backed external perimeter assessment of {{target}}...",
      "category_id": null,
      "intercept_rules": []
    },
    {
      "uid": "custom:12",
      "id": 12,
      "name": "My API review",
      "description": "Assess api.example.com",
      "goal": "Confirm authorization and injection issues on api.example.com",
      "category_id": 2,
      "intercept_rules": [],
      "created_at": "2026-12-28T10:00:00Z",
      "updated_at": "2026-12-28T10:00:00Z"
    }
  ]
}
```

Use `uid` as the stable identity in clients. `POST`, `PATCH`, and `DELETE` operate only on custom
templates through their numeric `id`; built-ins have no database id and cannot be changed through the
API.
