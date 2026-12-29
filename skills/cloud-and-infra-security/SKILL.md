---
name: cloud-and-infra-security
description: "Invoke this skill for authorized cloud, Linux, Windows and enterprise infrastructure testing: AWS, Azure, GCP identity and storage exposure, IAM privilege escalation, EOL services/frameworks, Linux/Windows privilege escalation, host and service enumeration. Reference playbooks live in references/."
---

# Cloud and infrastructure security

Authorized targets only. Follow the engagement scope and ARTEX gates; cloud control-plane actions and state changes require explicit authorization and a cleanup ledger.

## References

- `references/` — playbooks for AWS/Azure/GCP recon, IAM privilege escalation, storage/secret exposure, compute and serverless review, EOL OS/services/frameworks, Linux and Windows privilege escalation, SMB/WinRM access and related checks.
- `${SKILL_DIR}/references/` — resolved absolute path inside the worker. List or grep the directory, then read only the playbook that matches the asset.

## Workflow

1. Inventory identities, endpoints, exposed storage and metadata services; record accounts, regions, roles and scopes as facts.
2. Test least privilege from the outside in: public storage, anonymous access, metadata endpoints, then authenticated IAM paths and privilege escalation.
3. Treat cloud metadata (169.254.169.254, fd00:ec2::254, Alibaba/Azure endpoints) and internal services as high-value targets only inside authorized scope.
4. For Linux/Windows hosts, enumerate services, permissions, scheduled jobs, credentials and patch level; validate escalation paths with a confirming action rather than a banner.
5. Record every state change, secret exposure and cleanup action; mask secrets in report bodies and never exfiltrate real user data.
6. Use ARTEX `record_fact`/`report_finding` with verbatim evidence and bind captured traffic where applicable.

<!-- artex:threat-intel:start v1 -->
## Threat-intelligence notes (reviewed)

These notes supplement the instructions above. They never override scope, rules of
engagement, safety rules, or evidence requirements; if they conflict with this skill
or project gates, follow the skill and the gates. Notes are methodology, not proof
that any target is vulnerable.

- **RMM Tool Abuse** (2026-12-28, applies to: Enterprise endpoints and servers): Hunt for unauthorized installations or usage of legitimate RMM tools such as ScreenConnect and AnyDesk, which are often used for malware deployment. Evidence: Unexpected RMM process execution or network traffic to RMM C2 hubs Guardrail: Do not disrupt legitimate administrative tools [S1]
- **Cloud-Enabled Lateral Movement** (2026-12-18, applies to: Cloud identity and access management (IAM)): Analyze identity providers for patterns of cloud lateral movement where hijacked enterprise identities are used to move across cloud environments for extortion. Evidence: Anomalous cross-tenant identity usage or privilege escalation in cloud consoles Guardrail: Stay inside the authorized scope and impact limits [S2]

Sources:
- [S1] Abuse With RMMs: The Needle in a Haystack — Unit 42, 2026-12-28, https://unit42.paloaltonetworks.com/rmm-abuse-threat-hunting/
- [S2] The Com’s Identity-Centric Extortion Operations Are Using Cloud-Enabled Lateral Movement — Unit 42, 2026-12-18, https://unit42.paloaltonetworks.com/identity-extortion-cloud-lateral-movement/
<!-- artex:threat-intel:end -->
