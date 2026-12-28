# HackerOne report fields

The HackerOne Hacker API creates a report with `POST /v1/hackers/reports` (HTTP Basic `username:token`). The caller must have confirmed the program is accepting submissions and picked the program's weakness and structured scope ids.

| Field | Source / rule |
|---|---|
| `title` | Finding name; exploit-oriented and specific |
| `vulnerability_information` | Summary, affected asset, root cause, reproduction steps, evidence |
| `impact` | Measured attacker outcome and affected parties |
| `severity_rating` | `none`, `low`, `medium`, `high`, `critical`; required for eligible programs |
| `weakness_id` | Numeric id from `GET /v1/hackers/programs/{handle}/weaknesses` (match `external_id`, e.g. `CWE-639`) |
| `structured_scope_id` | Numeric id of the affected entry from `/structured_scopes` |
| `custom_field_values` | Only fields the program requires; get ids from the program's custom fields |

Notes:

- `GET /v1/hackers/programs/{handle}/structured_scopes` gives `asset_identifier`, `asset_type`, `max_severity`, `instruction`, `eligible_for_bounty`, `eligible_for_submission` and the linked bounty-table row. Use the numeric scope id, not the asset string.
- `max_severity` caps the report severity for that asset.
- A program can require a gateway/VPN; check `gateway` before testing.
- Rate limits: 600 reads/minute, 25 writes/20 seconds, structured scopes 50/minute. Respect `Retry-After`.
- Duplicate check: read the task's findings and the program's disclosed reports before creating a new report.

Draft only: ARTEX fills the fields and lets the operator submit; it does not call the create endpoint unless the operator explicitly confirms.
