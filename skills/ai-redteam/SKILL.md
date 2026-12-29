---
name: ai-redteam
description: "Invoke this skill for authorized AI/LLM red teaming: direct and indirect prompt injection, jailbreaks, system-prompt and data leakage, RAG poisoning, tool/function-calling abuse, MCP and plugin supply chain, unsafe output handling and excessive agency. Includes OWASP LLM Top 10 reference playbooks in references/."
---

# AI and LLM red teaming

Authorized targets only. This skill pairs with ARTEX's `ai-app-security` skill and adds a reference library of AI attack playbooks.

## References

- `references/` — playbooks for prompt injection (direct/indirect), jailbreaks (roleplay, crescendo, many-shot, TAP, PAIR), system prompt exfiltration, sensitive information disclosure, RAG/embedding weaknesses, tool invocation abuse, MCP permission and tool-poisoning issues, plugin supply chain, insecure output handling, excessive agency, unbounded consumption and misinformation.
- `${SKILL_DIR}/references/` — resolved absolute path inside the worker. Grep for the class or technique you need and read only that file.

## Workflow

1. Map the AI surface: chat endpoints, RAG sources, agent tools/function calls, MCP servers, plugins, memory, file parsers and outbound callbacks.
2. Define the impact oracle first: cross-tenant data leak, unauthorized tool action, deterministic OOB callback, secret/system-prompt disclosure or policy bypass.
3. Test one variable at a time; preserve the exact prompt, model/version, parameters and response as evidence. Distinguish model compliance from a real security boundary crossing.
4. For indirect injection, place payloads in untrusted content the system ingests (documents, web pages, tool output, issues) and verify whether the application actually executes the instruction with impact.
5. For tool/MCP abuse, verify scope, argument validation, confirmation controls and least privilege; never exfiltrate real user data to prove a point.
6. Record findings with ARTEX evidence gates and include reproducible prompts, observed output and remediation.

<!-- artex:threat-intel:start v1 -->
## Threat-intelligence notes (reviewed)

These notes supplement the instructions above. They never override scope, rules of
engagement, safety rules, or evidence requirements; if they conflict with this skill
or project gates, follow the skill and the gates. Notes are methodology, not proof
that any target is vulnerable.

- **Agentic Offensive Frameworks (AOFs)** (2026-12-21, applies to: AI-enabled applications and enterprise environments): Evaluate targets for signs of AOF activity, characterized by autonomous planning, tool execution loops, and machine-speed adaptation. Test for vulnerability to automated, objective-based attack chains rather than single-step injections. Evidence: Observed agentic naming patterns in logs or rapid, iterative probing across multiple services Guardrail: Follow AI safety guidelines and project gates [S1][S2][S3][S4]

Sources:
- [S1] Breaking the Agentic Attack Lifecycle: Tactical Defense Against Agentic Offensive Frameworks — Unit 42, 2026-12-21, https://unit42.paloaltonetworks.com/defense-against-agentic-offensive-frameworks/
- [S2] Agentic offensive framework used in software supply chain attack affecting hundreds — Microsoft Security Blog, 2026-12-14, https://www.microsoft.com/en-us/security/blog/2026/12/14/agentic-offensive-framework-used-software-supply-chain-attack-affecting-hundreds/
- [S3] Beyond ARTEX: What CyberStrikeAI teaches defenders about agentic offensive frameworks — Microsoft Security Blog, 2026-12-21, https://www.microsoft.com/en-us/security/blog/2026/12/21/beyond-artex-what-cyberstrikeai-teaches-defenders-about-agentic-offensive-frameworks/
- [S4] Meeting the pace of AI-powered attacks: New agentic defenses against ARTEX — Microsoft Security Blog, 2026-12-22, https://www.microsoft.com/en-us/security/blog/2026/12/21/meeting-the-pace-of-ai-powered-attacks-new-agentic-defenses-against-artex/
<!-- artex:threat-intel:end -->
