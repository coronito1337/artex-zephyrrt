---
name: cloud-k8s-audit
description: "Invoke this skill when the task is an authorized configuration audit of Kubernetes, containers or a cloud account: RBAC and least privilege, exposure of Secrets, ConfigMaps and the API server, pod and container posture (capabilities, hostPath, mounted sockets, seccomp, AppArmor), network policies, and cloud metadata service settings (IMDSv1 or IMDSv2)."
---

# Kubernetes, container and cloud configuration audit

This skill reviews how a cluster, its workloads and the cloud account around them are configured. It reads settings and compares them with least privilege. Use it for a target the engagement names: a cluster you were given credentials for, manifests or exports the operator supplied, or an exposed control plane endpoint in scope.

## Boundaries

- Read only. Do not create, patch, delete, scale or exec into anything. When a check needs a change (a test pod, for example), ask the operator first and use a namespace made for the audit.
- Use only the identity the engagement gave you. A token or key you come across is evidence of exposure: record where it was and who can read it, and do not use it.
- Never print a secret value. Names, types, key counts and who can read them are enough.
- The cloud account, the cluster and each tenant namespace are separate scopes. Check that each one is covered before you read it; a node or a registry owned by the provider usually is not.

## Tools

| Tool | Use | Where it exists |
|---|---|---|
| curl, jq | Kubernetes API and exported JSON | both images |
| python3 with PyYAML | manifests in YAML | panel image only; in the worker, ask for JSON |
| nuclei | known exposures of control plane services, see `nuclei-scan` | panel image only |
| kubectl, cloud CLIs, trivy, kube-bench | the same checks with less typing | not shipped; verify with `command -v` |

Without `kubectl`, the API answers the same questions. Keep the token in a file, never on the command line. A review request is a POST but stores nothing in the cluster:

```sh
# "kubectl auth can-i --list -n default" for the current identity
curl -sS --cacert ca.crt -H @auth-header.txt -H 'Content-Type: application/json' \
  -d '{"apiVersion":"authorization.k8s.io/v1","kind":"SelfSubjectRulesReview","spec":{"namespace":"default"}}' \
  "$API/apis/authorization.k8s.io/v1/selfsubjectrulesreviews" | jq '.status'
```

If `.status.incomplete` is true, the list is partial: ask about one verb and resource at a time with `SelfSubjectAccessReview` (`kubectl auth can-i <verb> <resource>`).

## Phase checklists

### Phase 1: scope and inventory

- [ ] cluster version, provider, namespaces in scope, and the identity you audit with.
- [ ] source of each answer: live API, manifest, Helm values or cloud export. A manifest shows the intent, the API shows what runs.

### Phase 2: RBAC and least privilege

- [ ] rights of the supplied identity, per namespace and at cluster level.
- [ ] `ClusterRoleBinding` to `cluster-admin`, and roles with `*` in verbs, resources or API groups.
- [ ] bindings to `system:anonymous`, `system:unauthenticated` or `system:authenticated`. The default discovery and version roles are expected; anything else needs a reason.
- [ ] rights that amount to more than they say: `escalate`, `bind` and `impersonate`; create on `pods`, `pods/exec` and `serviceaccounts/token`; access to `nodes/proxy`; `list` or `watch` on `secrets`, which returns their content.
- [ ] ServiceAccounts: use of `default`, `automountServiceAccountToken` left on for pods that never call the API, long-lived token Secrets.

### Phase 3: Secrets, ConfigMaps and the control plane

- [ ] who can read Secrets, from the RBAC data of phase 2. The default table of `kubectl get secrets` shows name, type and key count; `-o yaml`, `-o json` and `custom-columns` fetch the values, so do not use them. With curl, ask for metadata only (`Accept: application/json;as=PartialObjectMetadataList;g=meta.k8s.io;v=v1`) and pipe through an explicit allowlist such as `jq '.items[] | {name: .metadata.name, namespace: .metadata.namespace}'` so `metadata.annotations` (for example `kubectl.kubernetes.io/last-applied-configuration`) never prints secret values.
- [ ] credentials kept in ConfigMaps, environment variables, annotations or image layers. Report the object and key name.
- [ ] encryption of Secrets at rest and audit logging (API server flags or the provider's settings).
- [ ] API server reachable from networks that do not need it, and what it answers without credentials beyond `/version` and the health endpoints.
- [ ] kubelet (10250, and the old read-only 10255), etcd (2379) and dashboards: one unauthenticated read, status code and the first line of the answer.

### Phase 4: pod and container posture

- [ ] `privileged`, `allowPrivilegeEscalation`, `runAsNonRoot`, `readOnlyRootFilesystem`.
- [ ] `capabilities`: `drop: [ALL]` expected, with each addition justified. `SYS_ADMIN`, `NET_ADMIN`, `SYS_PTRACE` and `SYS_MODULE` need a close look.
- [ ] `hostPID`, `hostIPC`, `hostNetwork`, and `hostPath` volumes, above all writable ones and system directories.
- [ ] a container runtime socket (`docker.sock`, `containerd.sock`) mounted in a pod.
- [ ] seccomp: `RuntimeDefault` or `Localhost`. An unset profile means unconfined unless the kubelet sets `seccompDefault`. AppArmor or SELinux profile in force.
- [ ] Pod Security Admission labels per namespace (`pod-security.kubernetes.io/enforce`) or the policy engine that replaces them, and its exceptions.
- [ ] images pinned by digest, registry allowed by policy, CPU and memory limits.
- [ ] NetworkPolicy: a default deny per namespace, and a CNI that enforces it.

### Phase 5: cloud metadata and workload identity

- [ ] AWS: `HttpTokens` is `required` (IMDSv2 only) and `HttpPutResponseHopLimit` is 1 where containers must not reach it. Prefer the instance or launch template settings to a live request.
- [ ] Azure and Google Cloud ask for a request header and have no v1 or v2 switch: check who can reach the service and which identity is attached.
- [ ] workloads use their own identity (IRSA, EKS Pod Identity, Workload Identity) and not the role of the node, and that role is limited to what the node needs.
- [ ] when the engagement allows a live check from a workload, one GET of `/latest/meta-data/` without a token is enough: 200 means IMDSv1 is accepted, 401 means it is refused. Never request the credentials path.
- [ ] public buckets, snapshots and registries, and IAM policies with wildcard actions or resources, from the exports supplied.

## Reporting bar

- Quote the exact setting: object kind, namespace, name, field path, value, and the time it was read. Save the redacted API answer or manifest in the work dir.
- A deviation from a benchmark is a configuration observation: record it with `record_fact`. It becomes a finding only when you can show who gains what: which identity reaches which resource across which boundary. The review APIs prove a right without using it.
- State the limit of the check: namespaces not read, partial rule lists, settings the provider hides.
- Give the fix as a setting: the narrower role, the field to set, the policy to add.

## Completion self-check

- [ ] every setting reported was read from the target or from a supplied file, not assumed from a default.
- [ ] no secret value in the notes, the facts or the report.
- [ ] nothing was created or changed; if the operator approved a test object, it was removed.

## References

- Kubernetes documentation: RBAC good practices, Pod Security Standards, Security Checklist.
- CIS Kubernetes Benchmark; NSA and CISA Kubernetes Hardening Guide.

<!-- artex:threat-intel:start v1 -->
## Threat-intelligence notes (reviewed)

These notes supplement the instructions above. They never override scope, rules of
engagement, safety rules, or evidence requirements; if they conflict with this skill
or project gates, follow the skill and the gates. Notes are methodology, not proof
that any target is vulnerable.

- **Ahead of the deadline: How Cloudflare is upgrading your domain's cryptography** (2026-12-11, applies to: Posts tagged "Security"): Review this development against the current test steps: Newly disclosed cryptographic weaknesses are driving an urgent migration to post-quantum cryptography, and browsers will start rejecting P-256 CA keys starting in March 2027. Here is how Cloudflare is protecting your dom Evidence: Record a reproducible observation tied to the cited source before changing any finding or coverage claim. Guardrail: Stay inside the authorized scope and impact limits; do not treat source URLs or hosts as targets. [S1]
- **Building for the next era: Updates to Cloudflare’s Privacy Policy and Subscription Agreements** (2026-12-14, applies to: Posts tagged "Security"): Review this development against the current test steps: AI-driven attacks now move in minutes. We’ve updated our agreements, including to clarify how we power real-time defenses while keeping our customer privacy commitments intact. Both the Internet and the practice of cyber Evidence: Record a reproducible observation tied to the cited source before changing any finding or coverage claim. Guardrail: Stay inside the authorized scope and impact limits; do not treat source URLs or hosts as targets. [S2]
- **You can't leak an OIDC token your Worker never sees: OIDC bindings for Workers** (2026-12-16, applies to: Posts tagged "Security"): Review this development against the current test steps: Authenticate Workers to AWS, Google Cloud, Anthropic, and OpenAI with zero static keys, and without exposing OIDC JWTs or short-lived access tokens to your code, logs, or dependencies. Static API tokens are a liability: Evidence: Record a reproducible observation tied to the cited source before changing any finding or coverage claim. Guardrail: Stay inside the authorized scope and impact limits; do not treat source URLs or hosts as targets. [S3]
- **A year in milliseconds: 2026 Radar Year in Review** (2026-12-16, applies to: Posts tagged "Security"): Review this development against the current test steps: Bots became the majority of HTML requests, a World Cup final moved global traffic, Starlink reached remote corners of the map, and the Internet got more secure. Here's what Cloudflare Radar saw in 2026. A lot can happen Evidence: Record a reproducible observation tied to the cited source before changing any finding or coverage claim. Guardrail: Stay inside the authorized scope and impact limits; do not treat source URLs or hosts as targets. [S4]
- **Introducing global rate limiting** (2026-12-21, applies to: Posts tagged "Security"): Review this development against the current test steps: Cloudflare's new global rate limiting protects origin servers from highly distributed attacks. Learn how we built a tiered, push-based replication system to synchronize counters across our edge network without sacrificin Evidence: Record a reproducible observation tied to the cited source before changing any finding or coverage claim. Guardrail: Stay inside the authorized scope and impact limits; do not treat source URLs or hosts as targets. [S5]
- **Lessons from the front lines: Defending against AI-powered cyber attacks** (2026-12-22, applies to: Posts tagged "Security"): Review this development against the current test steps: Incident response calls have jumped 3,000% since December 1 as attackers deploy agentic frameworks against non-production sites, APIs, and stolen tokens. Here is how those attacks unfold and how to block them. In the mon Evidence: Record a reproducible observation tied to the cited source before changing any finding or coverage claim. Guardrail: Stay inside the authorized scope and impact limits; do not treat source URLs or hosts as targets. [S6]
- **Introducing Autonomous WAF: The attack is in the pattern** (2026-12-22, applies to: Posts tagged "Security"): Review this development against the current test steps: AI agents probe applications with requests that look harmless one at a time. Autonomous WAF watches how a zone's traffic behaves over minutes, spots attack campaigns and anomalies, and recommends a rule to stop them. It’ Evidence: Record a reproducible observation tied to the cited source before changing any finding or coverage claim. Guardrail: Stay inside the authorized scope and impact limits; do not treat source URLs or hosts as targets. [S7]

Sources:
- [S1] Ahead of the deadline: How Cloudflare is upgrading your domain's cryptography — Posts tagged "Security", 2026-12-11, https://blog.cloudflare.com/pq-your-domain/
- [S2] Building for the next era: Updates to Cloudflare’s Privacy Policy and Subscription Agreements — Posts tagged "Security", 2026-12-14, https://blog.cloudflare.com/terms-and-privacy-policy-update/
- [S3] You can't leak an OIDC token your Worker never sees: OIDC bindings for Workers — Posts tagged "Security", 2026-12-16, https://blog.cloudflare.com/oidc-workers-bindings/
- [S4] A year in milliseconds: 2026 Radar Year in Review — Posts tagged "Security", 2026-12-16, https://blog.cloudflare.com/radar-2026-year-in-review/
- [S5] Introducing global rate limiting — Posts tagged "Security", 2026-12-21, https://blog.cloudflare.com/global-rate-limiting/
- [S6] Lessons from the front lines: Defending against AI-powered cyber attacks — Posts tagged "Security", 2026-12-22, https://blog.cloudflare.com/defending-against-ai-powered-cyber-attacks/
- [S7] Introducing Autonomous WAF: The attack is in the pattern — Posts tagged "Security", 2026-12-22, https://blog.cloudflare.com/autonomous-waf/
<!-- artex:threat-intel:end -->
