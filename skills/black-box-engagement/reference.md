# Black-box discovery reference: out-of-band sources and adapter contract

Companion to `skills/black-box-engagement/SKILL.md`. Everything here is untrusted
provenance: a candidate is only an assertion that something *may* exist. It never
grants scope and never replaces operator approval.

## 1. Source catalog

"Out-of-band" means the source observes the target (or its ecosystem) without
ARTEX sending testing traffic to the target. Some sources need API keys; a source
that is not configured is skipped, not faked. Prefer official APIs over scraping.

| Family | Examples | What it can reveal | Access / caveats |
| --- | --- | --- | --- |
| Certificate Transparency | crt.sh, CertSpotter, Google CT search, Censys certificates | Subdomains, wildcard names, issuance dates, historical hosts | Mostly unauthenticated; rate-limited; expired certs may be stale |
| Passive DNS | SecurityTrails, VirusTotal, AlienVault OTX, RiskIQ/PassiveTotal, Farsight DNSDB | Historical A/AAAA/CNAME/MX/TXT, IP co-hosting, subdomains that no longer resolve | API key per provider; respect ToS; records may be old |
| Attack-surface / scan databases | Shodan, Censys, FOFA, ZoomEye, BinaryEdge, Netlas | Open ports/services, banners, TLS certs, hostnames, products | API key; snapshots are third-party observations and may be stale |
| Web archives / URL indexes | Wayback Machine CDX, Common Crawl, urlscan.io, PublicWWW | Historical URLs, query parameters, JS files, forgotten endpoints, technology | Public or keyed; archived content may contain PII or old secrets — quote minimally |
| Code / secret search | GitHub/GitLab code search, grep.app, Sourcegraph, package registries (npm, PyPI, Maven, NuGet, RubyGems), container registries | Subdomains, hardcoded endpoints, configs, cloud keys, mobile API hosts | Token for code search; **never use a discovered credential** — report the exposure |
| Routing and registration | RDAP/WHOIS, BGPView, Hurricane Electric BGP, PeeringDB, reverse DNS | ASNs, announced netblocks, CIDRs, nameservers, registrant metadata | Public; WHOIS redaction limits value; only propose ranges the client owns |
| DNS records of approved seed | NS, SOA, MX, TXT (SPF, DMARC, DKIM), SRV, CAA, DNSSEC | Mail/SaaS providers, verification records, service discovery names | Querying the seed's DNS is low-noise; AXFR is active — only if in scope and RoE allows |
| Search engines / OSINT | Search engine dorks, job posts, docs/support sites, social/professional pages, app store listings, public issue trackers | Brand domains, subdomains, API endpoints, technology, mobile backend hosts | Manual or approved API; respect rate limits; never social-engineer |
| Cloud and public storage indexes | GrayhatWarfare-style bucket indexes, public cloud storage search | Public buckets/blob containers tied to the brand | Only public indexes; do not attempt write/list beyond proof; verify ownership before reporting |
| Passive TLS / trust data | TLS certificates observed in scan databases, CAA records, SPF/DMARC include chains | Related domains, SaaS tenants, third-party providers | Treat related third-party domains as **out of scope** unless explicitly authorized |

### Not allowed as "discovery"

- Active brute force, directory fuzzing, port scanning or vulnerability probing
  of a candidate before it is approved.
- Any action against third-party SaaS/CDN/mail providers found in DNS/SPF/TLS
  records unless the client explicitly included them.
- Purchasing data, contacting employees, credential stuffing, or using leaked
  secrets operationally.

## 2. Adapter contract

Backend interface `DiscoverySource` (Go):

```go
type DiscoverySource interface {
    Name() string                 // e.g. "crt.sh", "securitytrails", "wayback", "github-code"
    Family() string               // ct, passive_dns, scan_db, archive, code, routing, dns, search
    Active() bool                 // true only if traffic is sent to the target itself
    RequiresKey() bool
    Query(ctx context.Context, seed Seed, scope ProjectScope) ([]Candidate, error)
}
```

- **Global configuration, project-scoped results.** Provider API keys are
  deployment-level settings sealed with `db/secrets.go`, never engagement
  credentials and never returned to agents. Queries/caches/candidates are always
  written under the project id.
- **Deterministic candidate shape**: `kind` (`domain`, `ip`, `cidr`, `icp`,
  `keyword`), normalized `value`, `source`, `source_detail` (query/URL/record),
  `evidence` (small JSON: timestamps, record type, confidence hint), `confidence`.
- **Provider errors and rate limits**: a failing/rate-limited source returns its
  error and empty results; it must not fail the whole recon task. Backoff and
  per-provider budgets are enforced in the adapter.
- **Caching**: cache raw provider responses per project (short TTL), not globally
  across projects, to avoid leaking one engagement's query history to another.
- **No direct writes to scope or assets.** Adapters and recon agents only call
  `propose_scope_candidate` (or insert deduplicated pending rows). Approval is
  always a separate operator action.
- **Active sources** (e.g. AXFR against seed nameservers, approved in-scope DNS
  resolution/enrichment) are marked `Active()` and only run against already
  approved seed scope and within the RoE/window.

## 3. Candidate approval policy

| Situation | Default status | Notes |
| --- | --- | --- |
| Manual operator addition | `pending` unless added directly to scope through scope API | Operator is the decider |
| Discovered value matches a deny rule | `excluded` | Deny always wins; record reason |
| Discovered value already in scope/assets | `duplicate` | Link to existing record |
| `scope_policy = operator_approval` | `pending` | Any newly discovered domain/IP/CIDR waits for operator |
| `scope_policy = auto_subdomains` and value is a strict subdomain of an approved allow domain, no deny match | `approved` (audit as discovered/auto) | Seed/root domains and new IP ranges still need approval |
| Value is a third-party host (SaaS, CDN, mail provider, analytics) | `pending` with a warning | Must not be auto-approved; operator should usually reject |
| Value belongs to another project/client or unrelated party | `excluded`/reject | Never import across projects |

Approving a candidate writes a `project_scope` allow row (`origin='discovered'`)
and marks the candidate approved; asset materialization happens through the normal
project enrichment path with `project_source='discovered'`/`'scope'`. Rejected and
excluded rows stay for the report's scope decision log.

## 4. Recon task playbook

1. Load the project's approved allow/deny scope and RoE. Note window and rate limits.
2. Run the seed's own DNS records and configured passive sources; tag each lookup
   with source/family and timestamp.
3. Normalize results: lower-case domains, strip trailing dots/ports/paths, convert
   IPs/CIDRs to canonical form, drop values matching deny/duplicates.
4. Score confidence (see SKILL.md guide) and call `propose_scope_candidate` for
   each candidate with real provenance. Do not invent records; if a provider is
   not configured, say so as a coverage gap.
5. Summarize discovery in a fact: sources queried, counts, candidates pending,
   notable gaps/limitations (e.g. no passive DNS key, rate limit hit).
6. Stop. Do not actively test pending candidates. Only after operator approval
   should a testing task touch newly approved assets.
7. Re-run discovery later if testing finds new brand/domain hints; always append
   new candidates rather than overwriting old decisions.

## 5. Evidence and reporting notes

- Report scope decisions including **rejected** candidates (shows discipline and
  helps the client understand exclusions).
- Cite source provenance (provider + record URL/timestamp) for approved assets.
- Do not paste secrets found in code search/archives into reports; quote only
  enough to identify the exposure (redact the value) and recommend revocation.
- Discovery provider credentials are not project credentials; never print them.
- Reverse-shell session transcripts are evidence only when finalized and bound;
  note which findings used interactive sessions, their attribution (`token`/
  `sni` strong vs `dns_ip_time`/`operator_claim` confirmed), and any truncation
  or loss. Never include unredacted shell output with secrets.
