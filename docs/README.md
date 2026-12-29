# Documentation

Every document here is in English. For the code itself start with
[ARCHITECTURE.md](ARCHITECTURE.md); to run a deployment start with
[OPS.md](OPS.md). The root [README](../README.md) is the overview,
[INSTALL.md](../INSTALL.md) has the step-by-step install paths, [DEPLOY.md](../DEPLOY.md)
the fresh-deploy path, and the README covers configuration.

## Operating a deployment

- [ZephyrRT operations](OPS.md)
- [Bounty workspace](bounty.md)
- [Local ZephyrRT systemd deployment](local-systemd-deployment.md)
- [Task archive storage](task-archive-storage.md)
- [LLM data retention](llm-data-retention.md)
- [Running ZephyrRT on a self-hosted model](local-models.md)
- [Provider cache affinity](maas-cache-affinity.md)
- [Installation video script](install-video-script.md)

## Security model and sandbox

- [ZephyrRT Sandbox MVP (`deploy/compose/docker-compose.sandbox.yml`)](SANDBOX.md)
- [Worker filesystem policy (Landlock)](LANDLOCK.md)
- [Sandbox runtime evaluation: current decision and historical research](sandbox-runtime-evaluation.md)
- [Execution backend decision: Docker supersedes the bubblewrap plan](bubblewrap-backend-plan.md)
- [Explicit network access requests](network-access.md)
- [Script target extraction in required Docker mode](runtime-script-targets.md)
- [Login guard](login-guard.md)

## Traffic, evidence and verification

- [Traffic HAR 1.2 Import and Export](traffic-har.md)
- [Capture-proxy rewrite rules](traffic-rewrite-rules.md)
- [Opt-in SOCKS5 Inbound Proxy & Raw TCP Recording (P4.1a)](traffic-socks5.md)
- [Opt-in SOCKS5 UDP ASSOCIATE & Raw UDP Recording (P4.1c)](traffic-socks5-udp.md)
- [Opt-in Linux Transparent TCP Inbound & Raw TCP Recording (P4.1b)](traffic-transparent.md)
- [Constrained Go Tampering Hooks (P4.2 — PR1 Backend, API & Trace)](traffic-tamper-hooks.md)
- [Vulnerability Multi-Traffic Evidence](vulnerability-traffic-evidence.md)
- [Comparing authorization-test traffic](identity-diff.md)
- [Injection checks decided in code](injection-probes.md)
- [Clean-room re-verification of findings](clean-room-retest.md)

## Agents, tasks and memory

- [CTF / lab mode](ctf-mode.md)
- [Task templates](task-templates.md)
- [Dreamer: background consolidation with candidate write-back](dreamer-background.md)
- [Proposal: Dreamer for background memory consolidation](dreamer-proposal.md)
- [Dreamer task settings](dreamer-settings.md)
- [RSI lessons (shadow mode)](rsi-lessons.md)
- [LLM Context Size Telemetry (P3.5 Phase A)](context-telemetry.md)

## Integrations

- [Gmail and Outlook mailboxes](mailboxes.md)
- [Chat Bot (Inbound Chat Bridge)](chat-bridge.md)
- [Ghidra static binary analysis](ghidra.md)
- [World model sidecar (artex-jepa)](jepa.md)
- [ZephyrRT MCP Stdio Server (`artex-mcp-server`)](MCP_SERVER.md)
- [Task-scoped stdio MCP (Docker)](MCP-CONTAINERS.md)
- [Browse a local VEDAS catalog](vedas-catalog.md)
- [Android targets (the android_apk profile)](android.md)
- [Browser navigation](browser-navigation.md)

## Method and review notes

- [Black-box external attack-surface methodology (field lessons)](external-surface-methodology.md)
- [Reviewing a published vulnerability advisory](operator-advisory-review.md)
- [Managed execution scope and access audit](managed-execution-scope-and-audit.md)
- [Target HTTP headers](scanner-user-agent.md)
- [AI PR Review: REA Analysis and ZephyrRT Integration Plan](ai-pr-review-technology.md)

## Testing and benchmarking

- [Repeating the Go transport and cooldown tests](go-test-isolation.md)
- [Running XBOW Benchmarks Against ZephyrRT](XBOW_BENCHMARK.md)

## Design notes

- [ZephyrRT architecture (code-level companion)](ARCHITECTURE.md)
- [Platform design: Projects, OOB nodes, and black-box engagements on ZephyrRT](architecture/projects-and-oob.md)
- [Design: skill refresh job (current vulnerability and attack-vector knowledge)](architecture/skill-refresh.md)
