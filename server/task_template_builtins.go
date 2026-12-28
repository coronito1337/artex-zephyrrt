package server

import "github.com/Autumn-27/artex/db"

// builtinTaskTemplates are the shipped assessment presets. They are not stored
// in task_templates: keeping them here means an update ships new guidance on
// every install without a migration, and a custom template may reuse one of
// their names without a uniqueness conflict.
//
// The {{target}} token is intentionally unresolved here. The task form asks for
// the authorized target or scope and substitutes it before applying the
// template, so the resulting goal still passes the server's target gate.
var builtinTaskTemplates = []taskTemplateView{
	{
		UID:         "builtin:external-perimeter",
		Key:         "external-perimeter",
		Builtin:     true,
		Name:        "External perimeter",
		Description: externalPerimeterTemplateDescription,
		Goal:        externalPerimeterTemplateGoal,
	},
	{
		UID:         "builtin:internal-perimeter",
		Key:         "internal-perimeter",
		Builtin:     true,
		Name:        "Internal perimeter",
		Description: internalPerimeterTemplateDescription,
		Goal:        internalPerimeterTemplateGoal,
	},
	{
		UID:         "builtin:web-application",
		Key:         "web-application",
		Builtin:     true,
		Name:        "Web applications",
		Description: webApplicationTemplateDescription,
		Goal:        webApplicationTemplateGoal,
	},
	{
		UID:         "builtin:api",
		Key:         "api",
		Builtin:     true,
		Name:        "API",
		Description: apiTemplateDescription,
		Goal:        apiTemplateGoal,
	},
	{
		UID:         "builtin:web-api",
		Key:         "web-api",
		Builtin:     true,
		Name:        "Web + API",
		Description: webAPITemplateDescription,
		Goal:        webAPITemplateGoal,
	},
	{
		UID:         "builtin:infrastructure",
		Key:         "infrastructure",
		Builtin:     true,
		Name:        "Infrastructure",
		Description: infrastructureTemplateDescription,
		Goal:        infrastructureTemplateGoal,
	},
}

func init() {
	for i := range builtinTaskTemplates {
		builtinTaskTemplates[i].InterceptRules = []db.TaskInterceptRuleInput{}
	}
}

func builtinTaskTemplateByUID(uid string) *taskTemplateView {
	for i := range builtinTaskTemplates {
		if builtinTaskTemplates[i].UID == uid {
			return &builtinTaskTemplates[i]
		}
	}
	return nil
}

const externalPerimeterTemplateDescription = `Authorized external perimeter assessment of {{target}}. Test only the assets explicitly listed in the project and task scope and approved rules of engagement; do not touch third-party, shared, or out-of-scope systems.

Starting point: unauthenticated access from the internet unless the operator provides credentials or an approved vantage point.

Focus areas:
- Discover in-scope domains, subdomains, hosts, IPs, cloud/storage endpoints, and forgotten or shadow assets.
- Identify exposed services, administration portals, remote access, file transfer, and other internet-facing entry points.
- Review DNS, mail, TLS, certificates, HTTP metadata, and public documentation for exposure and trust issues.
- Test discovered web and API entry points for authentication, authorization, configuration, and injection weaknesses.
- Trace exploitable paths far enough to establish real impact, not just a scanner signature.

Constraints: prefer low-impact, read-only validation. Do not perform denial-of-service, destructive changes, persistence, brute force, or access to real user data unless the operator explicitly authorizes it. Record reproducible evidence for every conclusion and stop to request approval when an action needs it.`

const externalPerimeterTemplateGoal = `Produce an evidence-backed external perimeter assessment of {{target}}. Map the reachable in-scope internet-facing assets and services, identify the exposed attack surface, and confirm which weaknesses are genuinely exploitable with reproducible proofs and impact. Cover asset discovery, exposed services and remote access, web/API entry points, DNS/mail/TLS, and cloud or storage exposure. Record areas tested without a confirmed issue and any blocked or untested areas instead of manufacturing findings. Deliver prioritized, remediation-ready findings with affected assets and clear evidence.`

const internalPerimeterTemplateDescription = `Authorized internal perimeter assessment of {{target}}. The operator must provide the approved internal vantage point, reachable network ranges, routes, and any test accounts; everything else is out of scope. Do not attempt to widen the starting position, pivot through unapproved networks, or use real employee or customer accounts.

Focus areas:
- Discover reachable in-scope hosts, services, internal applications, APIs, databases, file shares, and management planes.
- Review segmentation, firewall and ACL boundaries, name resolution, trust relationships, and exposed administrative interfaces.
- Assess identity infrastructure and protocols such as Active Directory, LDAP, Kerberos, SMB, and single sign-on where they are in scope.
- Identify weak authentication, excessive privileges, credential exposure, insecure delegation, and misconfiguration.
- Validate controlled lateral-movement and privilege-escalation paths far enough to establish what an internal foothold can reach.

Constraints: prefer low-impact validation and reversible proof. Do not perform denial-of-service, destructive changes, persistence, or bulk access to sensitive data unless the operator explicitly authorizes it. Use the approval flow for actions that need authorization and retain reproducible evidence for every conclusion.`

const internalPerimeterTemplateGoal = `Deliver an evidence-backed internal perimeter assessment of {{target}} from the approved internal position. Determine which in-scope systems and services are reachable, where segmentation or identity boundaries fail, and which weaknesses are exploitable. Confirm privilege escalation, lateral movement, and sensitive-access paths with controlled, reproducible evidence and explain the practical impact. Cover reachable hosts and services, management planes, identity infrastructure, internal applications and APIs, and trust relationships. Record tested areas with no confirmed issue and any blocked or untested areas. Return prioritized, remediation-ready findings.`

const webApplicationTemplateDescription = `Authorized web application assessment of {{target}}. Test only the application, its directly associated hosts, and the test accounts placed in scope by the operator. Do not test unrelated subdomains, third-party integrations, or real customer accounts.

Focus areas:
- Authentication, registration, recovery, MFA, session management, token handling, logout, and account lifecycle.
- Authorization at the page, action, object, role, tenant, and workflow level.
- Input handling across query parameters, forms, JSON, headers, cookies, file uploads, imports, and rich-text or template features.
- Injection, server-side request forgery, path traversal, unsafe deserialization, and client-side or DOM weaknesses.
- Business logic, race conditions, replay, price or quota manipulation, approval bypass, and multi-step workflow abuse.
- Sensitive data exposure, caching, CORS, security headers, and information leaks in errors, assets, or APIs used by the frontend.

Constraints: use the supplied accounts and roles, avoid destructive payloads and denial of service, and do not access real user data. Confirm each reported issue with a reproducible request/response or browser sequence and explain the security impact.`

const webApplicationTemplateGoal = `Produce an evidence-backed web application assessment of {{target}}. Determine which browser-facing weaknesses are exploitable across anonymous, authenticated, and privileged roles, and confirm account takeover, unauthorized data access, privilege changes, or other meaningful impact with reproducible evidence. Cover authentication and session handling, access control, input and file handling, business logic, client-side behavior, and sensitive data exposure. Test the same-origin APIs used by the application where they are part of the web surface. Record areas tested without a confirmed issue and any blocked or untested areas. Deliver prioritized, remediation-ready findings with clear reproduction steps.`

const apiTemplateDescription = `Authorized API assessment of {{target}}. Test only the API endpoints, versions, documentation, and test accounts placed in scope by the operator. Do not test unrelated services, third-party providers, or production customer data.

Starting point: use the supplied API documentation, specifications, client code, and credentials. If documentation is missing, map the API conservatively from the in-scope surface.

Focus areas:
- Authentication mechanisms, token and key lifecycle, session handling, signature validation, and credential exposure.
- Object-level and function-level authorization across users, roles, tenants, organizations, and administrative operations.
- Mass assignment, parameter pollution, injection, SSRF, unsafe file or URL handling, deserialization, and parser differences.
- Business logic, replay, race conditions, quota and rate-limit bypass, enumeration, and bulk data access.
- Error handling, debug output, versioning, deprecated endpoints, GraphQL introspection and resolver authorization, and WebSocket or callback surfaces where present.

Constraints: respect published rate limits and avoid high-volume fuzzing, denial of service, destructive mutations, or access to real user data. Validate with minimal requests and retain complete request/response evidence for every finding.`

const apiTemplateGoal = `Produce an evidence-backed API assessment of {{target}}. Map the in-scope API surface and determine which authentication, authorization, input-handling, and business-logic weaknesses are exploitable. Confirm cross-user, cross-role, or cross-tenant access, privilege changes, data exposure, and other meaningful impact with reproducible requests and responses. Cover documented and discovered endpoints, token handling, object- and function-level authorization, injection and parser issues, rate-limit or workflow abuse, and sensitive error output. Record areas tested without a confirmed issue and any blocked or untested areas. Deliver prioritized, remediation-ready findings with exact reproduction details.`

const webAPITemplateDescription = `Authorized combined web and API assessment of {{target}}. Test the browser application, its backing APIs, and the accounts placed in scope by the operator as one product. Do not duplicate broad discovery work or test unrelated hosts, third-party services, or real customer data.

Focus areas:
- Map the web routes, API endpoints, authentication flows, session or token exchange, and trust boundaries between the browser and backend.
- Review authorization consistently at the UI, API, object, role, tenant, and background-job layers, looking for gaps where one layer trusts another.
- Test input handling and business logic across both layers, including requests assembled by the frontend, direct API calls, file handling, imports, webhooks, and asynchronous processing.
- Trace cross-layer chains such as client-side secret or token exposure leading to API access, CSRF or session weaknesses enabling API mutations, upload or SSRF reaching internal services, and UI-only enforcement bypassed by direct requests.
- Check caching, CORS, security headers, error handling, and sensitive data exposure across the full request path.

Constraints: use the supplied accounts and roles, prefer low-impact validation, and avoid denial of service, destructive changes, or access to real user data. Confirm each finding with reproducible cross-layer evidence and explain the end-to-end impact.`

const webAPITemplateGoal = `Produce an evidence-backed combined web and API assessment of {{target}}. Determine which weaknesses are exploitable across the browser application and its backing APIs, and confirm end-to-end impact such as account takeover, unauthorized data access, privilege changes, or backend compromise. Cover shared authentication and session flows, UI and API authorization, input handling, business logic, cross-layer trust assumptions, and client-to-server attack chains. Avoid duplicate low-value findings and focus on paths that cross a layer boundary. Record areas tested without a confirmed issue and any blocked or untested areas. Deliver prioritized, remediation-ready findings with reproducible evidence for each layer of the chain.`

const infrastructureTemplateDescription = `Authorized infrastructure assessment of {{target}}. This covers the in-scope servers, operating systems, network appliances, containers and orchestrators, cloud services, storage, and management or CI/CD planes. It is not an open-ended internet footprint scan. The operator must supply the approved access method, accounts, and asset boundaries; do not test anything outside them.

Focus areas:
- Inventory in-scope systems, versions, exposed services, management interfaces, and deployment or orchestration components.
- Identify missing patches, end-of-life software, unsafe defaults, weak TLS or authentication, permissive network exposure, and insecure service configuration.
- Review cloud and container controls, identity and IAM boundaries, secrets and key material, storage permissions, metadata services, and CI/CD trust paths.
- Assess privilege boundaries between operators, services, workloads, and tenants, and trace exploitable paths to sensitive systems or data.
- Validate findings with read-only or low-impact checks; do not change configuration, deploy workloads, or cause outages.

Constraints: avoid denial of service, destructive changes, persistence, credential theft from real users, and production data access. Require explicit authorization before any state-changing validation. Preserve command output, configuration evidence, and affected asset details for every conclusion.`

const infrastructureTemplateGoal = `Produce an evidence-backed infrastructure assessment of {{target}}. Determine which in-scope hosts, platforms, services, and management planes are exposed or misconfigured and which weaknesses are genuinely exploitable. Confirm patch, configuration, identity, secret, container, cloud, storage, and trust-boundary issues with reproducible evidence and explain the resulting privilege or data impact. Cover inventory and exposure, authentication and management interfaces, patch and configuration posture, cloud and container controls, secrets and key material, and privilege paths. Do not change state or disrupt services while validating. Record areas tested without a confirmed issue and any blocked or untested areas. Deliver prioritized, remediation-ready findings with affected assets and clear evidence.`
