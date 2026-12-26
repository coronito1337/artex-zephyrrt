---
name: reverse-shell-callbacks
description: "Invoke when command injection/RCE needs interactive proof and the RoE permits it: allocate a reverse_shell probe on an interactive OOB listener, render a code-owned stager with sentinel/SNI attribution, guide the operator-run console, and bind the recorded session transcript as finding evidence. Agents never type into shells."
---

# Reverse-shell callbacks and interactive sessions

A reverse shell is proof that code executes on the target. On this platform it is
an **interactive callback session** accepted by an `artex_node` listener that the
operator explicitly marked `interactive` (`raw_tcp` or `tls`, any TCP port). It is
not the same as a passive OOB callback:

- The stager connects out to the project's OOB node and prints a probe sentinel
  (or uses the probe token as TLS SNI) so the session is attributed to the probe.
- Only the **operator** can open the console and type commands. Agents and workers
  can allocate the probe, render stagers, read session metadata/excerpts, and bind
  the finalized transcript as evidence — nothing else.
- Interactive access is active access to a target. It requires approved scope,
  an open testing window, Testing/Retest stage, a permissive RoE, and explicit
  operator confirmation on attach. Read `oob-blind-testing` first for attribution
  and evidence basics.

## Preconditions (check every one before allocating)

1. **Target and injection point are in approved project scope** (allow minus deny,
   task scope) and the current time is inside the engagement window.
2. **Engagement stage is `testing` or `retest`** (not Scoping, Discovery,
   Reporting, Closed, or archived).
3. **RoE permits interactive access.** `roe.interactive_shells` must not be
   `'denied'`; unset or `'operator_confirm'` requires the operator's explicit
   confirmation on each attach; `'allowed'` still logs every attach. Never assume
   permission from the mere presence of a vulnerability.
4. **An interactive listener exists** in the probe's `services` snapshot
   (`interactive: true`, mode `raw_tcp` or `tls`). If not, ask the operator to add
   one — do not point the stager at an unrelated host or a passive listener.
5. **Less intrusive proof has been tried or is not applicable.** If a DNS/HTTP
   callback or an in-band response (e.g. `id` output) already proves execution
   with adequate evidence, prefer that. Use a reverse shell when interactive
   access is genuinely needed to confirm RCE/impact or the RoE asks for it.
6. **Target-side egress/EDR may block the connection.** That is a coverage
   limitation, not something to evade. Do not retry aggressively; record the
   negative result and try another protocol only if justified.

The operator connects the console's remote IP to the target's actual egress IP;
if the target reaches the node through NAT/proxy, the operator must add/approve
that IP in project scope first (or the attach is refused). A shell session never
expands scope.

## Workflow

1. **Allocate a reverse-shell probe**
   `oob_probe(allocate, label, payload_class='reverse_shell', target, param, note, ttl?)`
   - Returns `probe_id`, `token`, `callback_domain`, `callback_host`,
     `services` (interactive port/transport/TLS; pick one with `interactive: true`),
     and `expires_at`. Use a fresh probe per test intent; never reuse another
     project's or task's probe.

2. **Render the stager** (code-owned, versioned templates; do not hand-write one)
   `oob_probe(payload, probe_id, template='shell_bash', ...)`
   - Available templates (final names defined in code): `shell_bash`, `shell_sh`,
     `shell_python3`, `shell_perl`, `shell_php`, `shell_powershell`, `shell_nc`,
     `shell_socat`, `shell_socat_tls`, `shell_ncat_tls`.
   - Every template connects to the chosen interactive `callback_host:port`
     (TLS variants may set SNI `<token>.<endpoint>`), emits
     `OOB1:<probe_token>` as the first line before shell I/O, and then hands over
     to an interactive shell. The node strips that sentinel line, hashes the
     token, and routes the session to this probe/project.
   - Templates are plain, non-obfuscated stagers. No compiled payloads, no
     encoders, no AV/EDR-evasion tooling.
   - Adapt only the injection syntax (quotes, separators, shell/PowerShell
     context) around the rendered command; keep the callback host, port, and
     sentinel intact.

3. **Deliver minimally** through the confirmed injection point, once. Do not
   include real secrets, bulk data, or destructive commands. Prefer starting
   with a minimal proof (`id`/`whoami`/hostname) in the console after connect.

4. **Poll for the session**
   `oob_probe(sessions, probe_id)` → reads session metadata for the task's project:
   state (`live`, `detached`, `closed`, `killed`, `expired`, `lost`),
   attribution, listener/port/TLS, timestamps, byte counts, transcript state,
   and a bounded sanitized transcript excerpt.
   - A connection that sends no sentinel/SNI remains `unattributed` in the
     operator-only System → OOB → Quarantine; it is not visible in project data.
   - If nothing arrives, check the service was `interactive` and reachable, the
     port is open on the node, the target can egress, and the stager was
     delivered correctly. Do not spray repeated shells.

5. **Operator attaches the console** (Project → OOB → Sessions → Open console)
   - The agent cannot attach, type, terminate, or claim. Ask the operator to
     review and attach if they want interactive proof; the attach dialog
     requires confirmation and logs the reason.
   - The operator can run minimal commands, copy evidence, detach, or terminate.
     Closing the browser tab only detaches; the shell stays live until the
     operator terminates it, the probe closes, the project/window closes, or idle
     timeout fires.

6. **Finish and clean up**
   - Ask the operator to exit/terminate the shell (or close the probe:
     `oob_probe(close, probe_id)` terminates live sessions attributed to it).
   - Do not leave a session open beyond the test. Record negative results and
     limitations (e.g. egress blocked) as facts.
   - Only after the session is closed can its transcript be finalized and bound.

7. **Report and bind evidence**
   `report_finding(..., oob_interaction_ids=[<finalized shell_session interaction id>])`
   - The server checks that the session/interaction belongs to this project and
     task, is finalized (`closed`/`killed`/`expired` with transcript `available`
     or `truncated`), that the class claims execution (RCE/command injection/etc.),
     that protocol is `tcp`/`tls`, and that attribution/origin is acceptable
     (heuristic or claimed attribution requires operator confirmation).
   - Quote a short sanitized transcript excerpt in `update_finding_report` and
     explain what it proves (e.g. the command ran with the web server's user).
     Use the same exact quote as in the evidence; never invent commands/output.
   - Binding pins the interaction and transcript against the default 7-day
     retention. A live or `lost` session with no transcript cannot be sole proof.

## Attribution

| Attribution | Meaning | Strength / requirement |
| --- | --- | --- |
| `token` | Stager printed `OOB1:<token>` sentinel; node mapped `sha256(token)` to this probe | Strong; preferred |
| `sni` | TLS stager connected with SNI `<token>.<endpoint>` | Strong; token-strength |
| `dns_ip_time` | No token; matched a recent DNS lookup from the same source IP to exactly one probe | Weak/heuristic; operator confirmation required; ambiguous if multiple probes match |
| `operator_claim` | Operator claimed an unattributed/quarantine session to a probe, with note | Weak/attributed by operator; operator confirmation + note required |
| `unattributed` | Quarantine only; not part of any project | Not usable as project evidence |

## Guardrails for agents

- **Never** send shell input, open consoles, attach tickets, terminate sessions,
  or claim quarantine sessions — those are operator UI actions. There is no agent
  tool for them; attempting to script them is out of bounds.
- **Never** run a reverse shell when RoE denies interactive access or outside the
  approved scope/window/stage. Do not use a shell to reach other hosts, pivot,
  exfiltrate real data, dump credentials beyond minimal proof, install
  persistence, or modify systems except as explicitly authorized for the test.
- **Minimal impact:** proof commands only (identity/hostname, a harmless canary).
  Do not run destructive commands, scans, or data collection over the shell.
- **No evasion:** do not obfuscate stagers, encode payloads, or try to bypass
  EDR/AV. If blocked, record it as a limitation.
- **Sensitive output:** transcripts may contain secrets or terminal escape
  sequences. Quote minimally and redact secrets; never render transcript as HTML.
- **No retention bypass:** keep evidence within the project; pin findings before
  retention expiry; delete only through operator UI and never while pinned.

## Troubleshooting

| Symptom | Likely cause | Action |
| --- | --- | --- |
| `allocate` rejects `reverse_shell` | No active interactive TCP/TLS listener on the node/endpoint | Ask operator to enable `interactive` on a `raw_tcp`/`tls` listener in System → OOB Nodes |
| Session never appears | Egress blocked, wrong host/port, stager not delivered, listener disabled | Confirm service snapshot and payload syntax; record limitation; do not spray |
| Session appears as `unattributed` in quarantine | Sentinel stripped/malformed or not emitted first; SNI token absent | Operator may claim with a note if verified; prefer a fresh probe/template |
| TLS stager fails | Target lacks TLS client/cert trust, wrong TLS port/template, SNI mismatch | Use a TLS-capable template with verify-disabled options as rendered; confirm wildcard cert covers `<token>.<endpoint>`; otherwise use raw TCP listener |
| Console attach refused | Out-of-scope/NAT egress IP, RoE denied, stage/window closed, attribution needs confirmation, or session live on quarantine | Resolve the specific server message; approve scope first, wait for window/stage, or ask operator to confirm |
| Session `lost` or transcript truncated | Node restart/transport failure or output exceeded cap | Note limitation; use what was recorded; do not claim missing output |

## References

- `oob-blind-testing` skill (allocate/payload/poll/close, attribution, evidence)
- `common-vulnerabilities` skill (command injection recipes)
- `black-box-engagement` skill (stage gates, RoE, scope policy)
- OWASP WSTG (command injection / RCE testing) as embedded in ARTEX knowledge
