# Bugcrowd report fields

The Bugcrowd Hacker API reads engagements, scope, briefs and submissions; draft submission is documented as "coming soon". ARTEX therefore exports a Bugcrowd-ready report for manual submission.

| Field | Source / rule |
|---|---|
| Engagement | The program's engagement UUID / code; do not mix Bugcrowd US and EU data |
| Title | Finding name; exploit-oriented and specific |
| VRT | The vulnerability-rating taxonomy id for the class; check the engagement's VRT scope rules |
| Target | The in-scope target id/name from `GET /v1/engagements/{id}/scope` |
| Severity | `p1_critical`, `p2_high`, `p2_severe`, `p3_moderate`, `p4_low`, `p5_informational` |
| Description | Summary, affected target, root cause, reproduction, evidence |
| Impact | Measured attacker outcome and affected parties |

Notes:

- Scope types include `website`, `api`, `ip_address`, `network`, `android`, `ios`, `source_code`, `hardware` and others. Only network targets are enforced by ARTEX's target gate; mobile/source/hardware work needs the operator's asset.
- While an engagement is paused, target values and descriptions are returned as `REDACTED`; do not infer them.
- Honor `safe_harbor_status`, the brief, announcements and VRT exclusions.
- Rate limits: 60 reads/minute, 20 writes/minute per token and per account; 120 requests/minute per IP. Respect `Retry-After`.

Draft only: export the report; the operator submits it on the platform and records the submission id/status in the Bounty report.
