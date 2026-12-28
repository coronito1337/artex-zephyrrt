package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// =====================================================================
// Unified assets table
// =====================================================================
//
// Assets belong to exactly one project. The project is the isolation
// boundary: every uniqueness rule is scoped by project_id, so the same IP,
// URL or host may exist independently in two projects (even under the same
// company). A company is only a grouping/filter derived through
// assets.project_id -> projects.company_id.

// Asset is a row in the assets table.
type Asset struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	ProjectID *int64 `json:"project_id,omitempty"`
	// CompanyID is derived through the owning project when a query joins it.
	// It is never stored on the asset row.
	CompanyID  *int64  `json:"company_id,omitempty"`
	TaskIDs    []int64 `json:"task_ids"`
	Domain     string  `json:"domain,omitempty"`
	RootDomain string  `json:"root_domain,omitempty"`
	IP         string  `json:"ip,omitempty"`
	CSegment   string  `json:"c_segment,omitempty"`
	Port       *int    `json:"port,omitempty"`
	ICP        string  `json:"icp,omitempty"`
	// ip fields
	BoundDomains []string         `json:"bound_domains,omitempty"`
	OpenPorts    []map[string]any `json:"open_ports,omitempty"`
	// subdomain fields
	RecordType  string   `json:"record_type,omitempty"`
	RecordValue []string `json:"record_value,omitempty"`
	// app fields
	BundleID       string `json:"bundle_id,omitempty"`
	AppName        string `json:"app_name,omitempty"`
	Category       string `json:"category,omitempty"`
	AppDescription string `json:"app_description,omitempty"`
	AppICP         string `json:"app_icp,omitempty"`
	// service fields
	URL           string           `json:"url,omitempty"`
	ServiceType   string           `json:"service_type,omitempty"`
	ServiceName   string           `json:"service_name,omitempty"`
	FaviconMMH3   string           `json:"favicon_mmh3,omitempty"`
	StatusCode    *int             `json:"status_code,omitempty"`
	ContentLength *int64           `json:"content_length,omitempty"`
	PageTitle     string           `json:"page_title,omitempty"`
	Technologies  []string         `json:"technologies,omitempty"`
	Auth          []map[string]any `json:"auth,omitempty"`
	// endpoint fields
	Method string           `json:"method,omitempty"`
	Params []map[string]any `json:"params,omitempty"`
	// meta
	Extra             map[string]any `json:"extra,omitempty"`
	LastSeen          string         `json:"last_seen"`
	TaskSource        string         `json:"task_source,omitempty"`
	TaskSourceSummary string         `json:"task_source_summary,omitempty"`
	TaskSourceNodeID  *int64         `json:"task_source_node_id,omitempty"`
}

// AuthItem is one entry in the auth array.
type AuthItem struct {
	Type        string `json:"type,omitempty"`
	Username    string `json:"username,omitempty"`
	Password    string `json:"password,omitempty"`
	Token       string `json:"token,omitempty"`
	Description string `json:"description,omitempty"`
}

// ParamItem is one entry in the params array.
type ParamItem struct {
	Location string `json:"location"`
	Name     string `json:"name"`
	Value    string `json:"value,omitempty"`
	Type     string `json:"type,omitempty"`
}

// PortService is one entry in open_ports: {"port":22,"service":"ssh"}.
type PortService struct {
	Port    int    `json:"port"`
	Service string `json:"service,omitempty"`
}

// ErrAssetProjectRequired marks an asset write that cannot be bound to a
// project: no explicit project, no origin project and no task with a project.
var ErrAssetProjectRequired = errors.New("asset project is required")

// LegacyImportProjectSlug names the fallback project used for legacy rows and
// for writes that predate project ownership. The 0055 migration creates the
// same slug so upgraded installations resolve the same row.
const LegacyImportProjectSlug = "legacy-import"

// AssetStore operates on the assets table.
type AssetStore struct {
	db *DB
	tx *sql.Tx
}

// Assets returns the asset store.
func (d *DB) Assets() *AssetStore {
	return &AssetStore{db: d}
}

// WithTx returns a store that writes on tx and does not commit it.
func (s *AssetStore) WithTx(tx *sql.Tx) *AssetStore {
	if s == nil {
		return nil
	}
	cp := *s
	cp.tx = tx
	return &cp
}

// ProposeTaskScopeCandidate records a discovered domain/IP/CIDR/ICP/keyword as
// a pending discovery candidate for the task's project. Agents cannot write
// project scope directly; an operator must approve the candidate before it
// becomes a live allow rule.
func (s *AssetStore) ProposeTaskScopeCandidate(ctx context.Context, taskID int64, kind, value, source, detail string, evidence json.RawMessage) (*DiscoveryCandidate, bool, error) {
	if s == nil || s.db == nil {
		return nil, false, ErrAssetProjectRequired
	}
	if taskID <= 0 {
		return nil, false, errors.New("task_id is required")
	}
	pid, err := s.db.TaskProjectID(ctx, taskID)
	if err != nil {
		return nil, false, err
	}
	if pid <= 0 {
		return nil, false, ErrAssetProjectRequired
	}
	return s.db.AddDiscoveryCandidate(ctx, &DiscoveryCandidate{
		ProjectID:    pid,
		Kind:         kind,
		Value:        value,
		Source:       source,
		SourceDetail: detail,
		Evidence:     evidence,
	})
}

// Companies returns the company store. Companies are a grouping/filter layer
// only; kept so existing tool wiring can still list and filter by company.
func (s *AssetStore) Companies() *CompanyStore {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Companies()
}

// withAssetTx serializes a write and its nested side effects in one
// transaction. Project ownership is fixed for the lifetime of a row, so no
// cross-row scope lock is needed: concurrent upserts resolve through their
// per-project unique indexes.
func (s *AssetStore) withAssetTx(fn func(*AssetStore) (int64, error)) (int64, error) {
	if s.tx != nil {
		return fn(s)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck
	scoped := &AssetStore{db: s.db, tx: tx}
	id, err := fn(scoped)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

// ensureLegacyProject returns (creating on demand) the fallback project that
// owns legacy rows and writes that carry no project or task ownership.
func ensureLegacyProject(q scopeQuerier) (int64, error) {
	var pid int64
	err := q.QueryRow(`SELECT id FROM projects WHERE slug = $1 ORDER BY id LIMIT 1`, LegacyImportProjectSlug).Scan(&pid)
	if err == nil {
		return pid, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	err = q.QueryRow(`
INSERT INTO projects(name, slug, description, engagement_mode, engagement_stage)
VALUES ('Legacy import', $1, 'Fallback project for assets and tasks that predate project ownership.', 'grey_box', 'testing')
ON CONFLICT DO NOTHING
RETURNING id`, LegacyImportProjectSlug).Scan(&pid)
	if errors.Is(err, sql.ErrNoRows) {
		err = q.QueryRow(`SELECT id FROM projects WHERE slug = $1 ORDER BY id LIMIT 1`, LegacyImportProjectSlug).Scan(&pid)
	}
	return pid, err
}

// resolveProject determines the project that owns an asset write. Priority:
// explicit project, captured origin project (async enrichment), the writing
// task's project, then the legacy fallback project.
func (s *AssetStore) resolveProject(projectID, taskID int64, origin *int64) (int64, error) {
	if projectID > 0 {
		return projectID, nil
	}
	if origin != nil && *origin > 0 {
		return *origin, nil
	}
	q := s.scopeQuerier()
	if taskID > 0 {
		var pid sql.NullInt64
		err := q.QueryRow(`SELECT project_id FROM tasks WHERE id = $1 AND deleted_at IS NULL`, taskID).Scan(&pid)
		if err == nil && pid.Valid && pid.Int64 > 0 {
			return pid.Int64, nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	return ensureLegacyProject(q)
}

// =====================================================================
// Helpers
// =====================================================================

func taskIDArray(taskID int64) string {
	if taskID > 0 {
		return fmt.Sprintf("{%d}", taskID)
	}
	return "{}"
}

// calcCSegment computes the /24 (IPv4) or /48 (IPv6) network for an IP string.
func calcCSegment(ipStr string) string {
	if ipStr == "" {
		return ""
	}
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		// IPv4 /24, from the address itself: an IPv4-mapped IPv6 spelling
		// (::ffff:10.1.2.3) has no dotted quad of its own to split.
		return fmt.Sprintf("%d.%d.%d.0/24", v4[0], v4[1], v4[2])
	}
	// IPv6 /48
	_, ipnet, err := net.ParseCIDR(ipStr + "/48")
	if err != nil {
		return ""
	}
	return ipnet.String()
}

// normalizeURL lowercases scheme and host, drops userinfo (credentials must
// never reach assets.url), strips an explicit default port (:80 for http,
// :443 for https), and strips trailing slash from bare roots.
func normalizeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return stripURLUserinfo(raw)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	if u.Hostname() != "" {
		if port := u.Port(); (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
			u.Host = strings.TrimSuffix(u.Host, ":"+port)
		} else if port == "" && strings.HasSuffix(u.Host, ":") {
			u.Host = strings.TrimSuffix(u.Host, ":")
		}
	}
	u.User = nil
	s := u.String()
	if strings.HasSuffix(s, "/") && u.Path == "/" && u.RawQuery == "" && u.Fragment == "" {
		s = strings.TrimSuffix(s, "/")
	}
	return s
}

// explicitDefaultPortURL returns the legacy explicit-default-port spelling
// (:80 for http, :443 for https) for a canonical portless URL, or "" if the
// URL is not http/https, has no host, or already carries a port.
func explicitDefaultPortURL(normURL string) string {
	u, err := url.Parse(normURL)
	if err != nil || u.Hostname() == "" || u.Port() != "" {
		return ""
	}
	var defPort string
	switch u.Scheme {
	case "http":
		defPort = "80"
	case "https":
		defPort = "443"
	default:
		return ""
	}
	u.Host = strings.TrimSuffix(u.Host, ":") + ":" + defPort
	return u.String()
}

// rekeyLegacyDefaultPortAsset updates a legacy explicit-default-port row in
// place to normURL when no canonical row exists yet in the same project,
// preserving its asset ID and dependent references across upgrade. A concurrent
// insert racing on the same canonical key rolls back only the savepoint and
// lets ON CONFLICT run.
func rekeyLegacyDefaultPortAsset(tx *sql.Tx, projectID int64, assetType, normURL, method string) error {
	legacyURL := explicitDefaultPortURL(normURL)
	if legacyURL == "" || legacyURL == normURL {
		return nil
	}
	if _, err := tx.Exec(`SAVEPOINT rekey_legacy_default_port`); err != nil {
		return err
	}
	var err error
	switch assetType {
	case "service":
		_, err = tx.Exec(`
UPDATE assets
SET url = $1
WHERE type = 'service' AND service_type = 'http' AND url = $2 AND project_id = $3
  AND NOT EXISTS (SELECT 1 FROM assets WHERE type = 'service' AND service_type = 'http' AND url = $1 AND project_id = $3)`,
			normURL, legacyURL, projectID)
	case "endpoint":
		_, err = tx.Exec(`
UPDATE assets
SET url = $1
WHERE type = 'endpoint' AND url = $2 AND method = $3 AND project_id = $4
  AND NOT EXISTS (SELECT 1 FROM assets WHERE type = 'endpoint' AND url = $1 AND method = $3 AND project_id = $4)`,
			normURL, legacyURL, method, projectID)
	}
	if err != nil {
		_, _ = tx.Exec(`ROLLBACK TO SAVEPOINT rekey_legacy_default_port`)
		_, _ = tx.Exec(`RELEASE SAVEPOINT rekey_legacy_default_port`)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil
		}
		return err
	}
	_, err = tx.Exec(`RELEASE SAVEPOINT rekey_legacy_default_port`)
	return err
}

// stripURLUserinfo removes scheme://userinfo@ when url.Parse cannot. The
// userinfo is the span before the last @ that still sits in the authority.
func stripURLUserinfo(raw string) string {
	i := strings.Index(raw, "://")
	if i < 0 {
		return raw
	}
	rest := raw[i+3:]
	authEnd := len(rest)
	if j := strings.IndexAny(rest, "/?#"); j >= 0 {
		authEnd = j
	}
	at := strings.LastIndex(rest[:authEnd], "@")
	if at < 0 {
		return raw
	}
	return raw[:i+3] + rest[at+1:]
}

// parseURL extracts domain, port, service_name from a URL.
func parseURL(raw string) (domain string, port int, serviceName string) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", 0, ""
	}
	domain = strings.ToLower(u.Hostname())
	port = defaultPort(strings.ToLower(u.Scheme), u.Port())
	switch strings.ToLower(u.Scheme) {
	case "https":
		serviceName = "HTTPS"
	case "http":
		serviceName = "HTTP"
	default:
		serviceName = strings.ToUpper(u.Scheme)
	}
	return
}

func marshalJSONBArray(items []map[string]any) (string, error) {
	if len(items) == 0 {
		return "{}", nil
	}
	parts := make([]string, len(items))
	for i, m := range items {
		b, err := json.Marshal(m)
		if err != nil {
			return "", err
		}
		// PostgreSQL array literal for jsonb[]: each element must be
		// double-quoted with internal backslashes and double-quotes escaped.
		s := strings.ReplaceAll(string(b), `\`, `\\`)
		s = strings.ReplaceAll(s, `"`, `\"`)
		parts[i] = `"` + s + `"`
	}
	return "{" + strings.Join(parts, ",") + "}", nil
}

func marshalStringArray(items []string) string {
	if len(items) == 0 {
		return "{}"
	}
	escaped := make([]string, len(items))
	for i, s := range items {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, `"`, `\"`)
		escaped[i] = `"` + s + `"`
	}
	return "{" + strings.Join(escaped, ",") + "}"
}

func marshalPortServices(ps []PortService) (string, error) {
	items := make([]map[string]any, len(ps))
	for i, p := range ps {
		items[i] = map[string]any{"port": p.Port, "service": p.Service}
	}
	return marshalJSONBArray(items)
}

// nullableInt returns nil for 0 so the column stores NULL.
func nullableInt(v int) interface{} {
	if v == 0 {
		return nil
	}
	return v
}

// =====================================================================
// UpsertRootDomain
// =====================================================================

// UpsertRootDomainReq is the input for UpsertRootDomain.
type UpsertRootDomainReq struct {
	Domain    string
	ICP       string
	TaskID    int64
	ProjectID int64
}

// UpsertRootDomain idempotently inserts or merges a root domain asset.
func (s *AssetStore) UpsertRootDomain(req UpsertRootDomainReq) (int64, error) {
	domain := DomainKey(req.Domain)
	if domain == "" {
		return 0, fmt.Errorf("domain is required")
	}
	if s.tx == nil {
		return s.withAssetTx(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertRootDomain(req)
		})
	}
	projectID, err := s.resolveProject(req.ProjectID, req.TaskID, nil)
	if err != nil {
		return 0, err
	}

	taskIDs := taskIDArray(req.TaskID)

	var id int64
	err = s.tx.QueryRow(`
INSERT INTO assets(type, domain, root_domain, icp, project_id, task_ids)
VALUES ('root_domain', $1, $1, $2, $3, $4::bigint[])
ON CONFLICT (project_id, domain) WHERE type = 'root_domain' DO UPDATE SET
    icp        = COALESCE(EXCLUDED.icp, assets.icp),
    task_ids   = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    extra      = assets.extra || EXCLUDED.extra,
    last_seen  = now()
RETURNING id`, domain, nullIfEmpty(req.ICP), projectID, taskIDs).Scan(&id)
	return id, err
}

// ErrAssetIPInvalid marks a non-address value in an asset's ip field. Both
// insert_assets and the asset API report it per item with the item index, so one
// bad entry never costs the rest of the batch.
var ErrAssetIPInvalid = errors.New("invalid asset ip")

// canonicalAssetIP returns a valid address in the one form assets.ip stores:
// an IPv4-mapped IPv6 address as its IPv4 address, IPv6 in lower case and
// compressed. assets.ip is unique as text per project, so two spellings of one
// address would be two assets. "" and invalid values are returned unchanged
// (callers validate first).
func canonicalAssetIP(value string) string {
	if ip := net.ParseIP(value); ip != nil {
		return ip.String()
	}
	return value
}

// ValidateAssetIP keeps hostnames out of assets.ip.
func ValidateAssetIP(value string) error {
	if value == "" || net.ParseIP(value) != nil {
		return nil
	}
	return fmt.Errorf(
		"%w: ip must be an IPv4/IPv6 address, got %q. If this is a hostname, use type=subdomain and fill the domain field instead; "+
			"if you really need to register the address, resolve its A/AAAA records first, then fill ip with the resolved address",
		ErrAssetIPInvalid, value)
}

// =====================================================================
// UpsertIP
// =====================================================================

// UpsertIPReq is the input for UpsertIP.
type UpsertIPReq struct {
	IP           string
	BoundDomains []string
	OpenPorts    []PortService
	TaskID       int64
	ProjectID    int64
	// ObservationOnly marks an asynchronous enrichment write: it records
	// observations without resetting payloads that a synchronous write set.
	ObservationOnly bool
	// OriginProjectID is the project captured when the asynchronous observation
	// was queued. It keeps a delayed write bound to its original project even if
	// the task was later reassigned.
	OriginProjectID *int64
	// OriginCompanyID is accepted from legacy callers and ignored: companies no
	// longer own assets. Use OriginProjectID.
	OriginCompanyID *int64
}

// AssetProjectID returns the owning project of one asset row, or nil when the
// row has no project (legacy rows before 0055).
func (s *AssetStore) AssetProjectID(ctx context.Context, id int64) (*int64, error) {
	var pid sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT project_id FROM assets WHERE id=$1`, id).Scan(&pid); err != nil {
		return nil, err
	}
	if !pid.Valid {
		return nil, nil
	}
	v := pid.Int64
	return &v, nil
}

// AssetCompanyID returns the company that groups one asset's project, or nil.
// Kept for callers that still need company context; it is derived through the
// project and never stored on the asset.
func (s *AssetStore) AssetCompanyID(ctx context.Context, id int64) (*int64, error) {
	var cid sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `
SELECT p.company_id FROM assets a JOIN projects p ON p.id = a.project_id WHERE a.id=$1`, id).Scan(&cid); err != nil {
		return nil, err
	}
	if !cid.Valid {
		return nil, nil
	}
	v := cid.Int64
	return &v, nil
}

// UpsertIP idempotently inserts or merges an IP asset.
func (s *AssetStore) UpsertIP(req UpsertIPReq) (int64, error) {
	if req.IP == "" {
		return 0, fmt.Errorf("ip is required")
	}
	if err := ValidateAssetIP(req.IP); err != nil {
		return 0, err
	}
	req.IP = canonicalAssetIP(req.IP)
	if s.tx == nil {
		return s.withAssetTx(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertIP(req)
		})
	}
	cseg := calcCSegment(req.IP)
	projectID, err := s.resolveProject(req.ProjectID, req.TaskID, req.OriginProjectID)
	if err != nil {
		return 0, err
	}

	taskIDs := taskIDArray(req.TaskID)

	boundDomains := marshalStringArray(req.BoundDomains)
	openPortsJSON, err := marshalPortServices(req.OpenPorts)
	if err != nil {
		return 0, err
	}

	var id int64
	err = s.tx.QueryRow(`
INSERT INTO assets(type, ip, c_segment, bound_domains, open_ports, project_id, task_ids)
VALUES ('ip', $1, $2::cidr, $3::text[], $4::jsonb[], $5, $6::bigint[])
ON CONFLICT (project_id, ip) WHERE type = 'ip' DO UPDATE SET
    bound_domains = (SELECT ARRAY(SELECT DISTINCT unnest(assets.bound_domains || EXCLUDED.bound_domains))),
    open_ports    = (
        SELECT ARRAY(
            SELECT DISTINCT ON ((elem->>'port')::int) elem
            FROM unnest(assets.open_ports || EXCLUDED.open_ports) AS elem
            ORDER BY (elem->>'port')::int,
                     CASE WHEN elem->>'service' IS NOT NULL AND elem->>'service' <> '' THEN 0 ELSE 1 END
        )
    ),
    c_segment  = COALESCE(assets.c_segment, EXCLUDED.c_segment),
    task_ids   = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    last_seen  = now()
RETURNING id`, req.IP, nullIfEmpty(cseg), boundDomains, openPortsJSON, projectID, taskIDs).Scan(&id)
	return id, err
}

// AppendIPPort appends a {port, service} entry to an existing IP asset's
// open_ports. When projectIDs is supplied the update is scoped to that project.
func (s *AssetStore) AppendIPPort(ipStr string, port int, serviceName string, projectIDs ...int64) error {
	if ipStr == "" || port == 0 {
		return nil
	}
	entry, _ := json.Marshal(map[string]any{"port": port, "service": serviceName})
	scope := ""
	args := []any{string(entry), ipStr}
	if len(projectIDs) > 0 && projectIDs[0] > 0 {
		args = append(args, projectIDs[0])
		scope = fmt.Sprintf(" AND project_id = $%d", len(args))
	}
	_, err := s.db.Exec(`
UPDATE assets SET
    open_ports = (
        SELECT ARRAY(
            SELECT DISTINCT ON ((elem->>'port')::int) elem
            FROM unnest(open_ports || ARRAY[$1::jsonb]) AS elem
            ORDER BY (elem->>'port')::int,
                     CASE WHEN elem->>'service' IS NOT NULL AND elem->>'service' <> '' THEN 0 ELSE 1 END
        )
    ),
    last_seen = now()
WHERE type = 'ip' AND ip = $2`+scope, args...)
	return err
}

// AppendIPBoundDomain appends a domain to an existing IP asset's
// bound_domains. When projectIDs is supplied the update is scoped to it.
func (s *AssetStore) AppendIPBoundDomain(ipStr, domain string, projectIDs ...int64) error {
	if ipStr == "" || domain == "" {
		return nil
	}
	scope := ""
	args := []any{domain, ipStr}
	if len(projectIDs) > 0 && projectIDs[0] > 0 {
		args = append(args, projectIDs[0])
		scope = fmt.Sprintf(" AND project_id = $%d", len(args))
	}
	_, err := s.db.Exec(`
UPDATE assets SET
    bound_domains = (SELECT ARRAY(SELECT DISTINCT unnest(bound_domains || ARRAY[$1::text]))),
    last_seen = now()
WHERE type = 'ip' AND ip = $2`+scope, args...)
	return err
}

// =====================================================================
// UpsertSubdomain
// =====================================================================

// UpsertSubdomainReq is the input for UpsertSubdomain.
type UpsertSubdomainReq struct {
	Domain      string
	RecordType  string
	RecordValue []string
	ICP         string
	TaskID      int64
	ProjectID   int64
	// ObservationOnly marks an asynchronous enrichment write.
	ObservationOnly bool
	// OriginProjectID preserves the project captured when the observation was
	// queued.
	OriginProjectID *int64
	// OriginCompanyID is accepted from legacy callers and ignored: companies no
	// longer own assets. Use OriginProjectID.
	OriginCompanyID *int64
}

// UpsertSubdomain idempotently inserts or merges a subdomain asset and triggers
// side effects: root_domain upsert + IP bound_domains update.
func (s *AssetStore) UpsertSubdomain(req UpsertSubdomainReq) (id int64, err error) {
	domain := DomainKey(req.Domain)
	if domain == "" {
		return 0, fmt.Errorf("domain is required")
	}
	if s.tx == nil {
		return s.withAssetTx(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertSubdomain(req)
		})
	}

	rootDomain, _ := RootDomain(domain)
	if rootDomain == "" {
		rootDomain = domain
	}

	// Extract the first valid A/AAAA address before attribution.
	var ipStr string
	if req.RecordType == "A" || req.RecordType == "AAAA" {
		for _, rv := range req.RecordValue {
			for part := range strings.SplitSeq(rv, ",") {
				candidate := strings.TrimSpace(part)
				if candidate == "" || net.ParseIP(candidate) == nil {
					continue
				}
				if ipStr == "" {
					ipStr = candidate
				}
			}
		}
	}

	projectID, err := s.resolveProject(req.ProjectID, req.TaskID, req.OriginProjectID)
	if err != nil {
		return 0, err
	}

	if !req.ObservationOnly {
		// side effect 1: ensure root domain exists
		_, _ = s.UpsertRootDomain(UpsertRootDomainReq{
			Domain:    rootDomain,
			TaskID:    req.TaskID,
			ProjectID: projectID,
		})

		// side effect 2: if A/AAAA record, upsert each IP + bind domain.
		if req.RecordType == "A" || req.RecordType == "AAAA" {
			for _, rv := range req.RecordValue {
				for part := range strings.SplitSeq(rv, ",") {
					candidate := strings.TrimSpace(part)
					if candidate == "" || net.ParseIP(candidate) == nil {
						continue
					}
					_, _ = s.UpsertIP(UpsertIPReq{
						IP:           candidate,
						BoundDomains: []string{domain},
						TaskID:       req.TaskID,
						ProjectID:    projectID,
					})
				}
			}
		}
	}

	cseg := calcCSegment(ipStr)

	taskIDs := taskIDArray(req.TaskID)

	recordType := req.RecordType
	recordValueArr := marshalStringArray(req.RecordValue)

	var subID int64
	err = s.tx.QueryRow(`
INSERT INTO assets(type, domain, root_domain, record_type, record_value, ip, c_segment, icp, project_id, task_ids)
VALUES ('subdomain', $1, $2, $3, $4::text[], $5, $6::cidr, $7, $8, $9::bigint[])
ON CONFLICT (project_id, domain, COALESCE(record_type,'')) WHERE type = 'subdomain' DO UPDATE SET
    ip           = COALESCE(EXCLUDED.ip, assets.ip),
    c_segment    = COALESCE(EXCLUDED.c_segment, assets.c_segment),
    icp          = COALESCE(EXCLUDED.icp, assets.icp),
    task_ids     = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    record_value = (SELECT ARRAY(SELECT DISTINCT unnest(assets.record_value || EXCLUDED.record_value))),
    extra        = assets.extra || EXCLUDED.extra,
    last_seen    = now()
RETURNING id`, domain, rootDomain, recordType, recordValueArr, nullIfEmpty(ipStr), nullIfEmpty(cseg), nullIfEmpty(req.ICP), projectID, taskIDs).Scan(&subID)
	return subID, err
}

// =====================================================================
// UpsertApp
// =====================================================================

// UpsertAppReq is the input for UpsertApp.
type UpsertAppReq struct {
	Name        string
	BundleID    string
	Category    string
	Description string
	ICP         string
	TaskID      int64
	ProjectID   int64
	// CompanyID is accepted from legacy callers and ignored; ownership follows
	// the task's project.
	CompanyID *int64
}

// UpsertApp idempotently inserts or merges an app asset.
func (s *AssetStore) UpsertApp(req UpsertAppReq) (int64, error) {
	if req.Name == "" {
		return 0, fmt.Errorf("app name is required")
	}
	if s.tx == nil {
		return s.withAssetTx(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertApp(req)
		})
	}
	projectID, err := s.resolveProject(req.ProjectID, req.TaskID, nil)
	if err != nil {
		return 0, err
	}

	taskIDs := taskIDArray(req.TaskID)

	var id int64
	if req.BundleID != "" {
		err = s.tx.QueryRow(`
INSERT INTO assets(type, bundle_id, app_name, category, app_description, app_icp, project_id, task_ids)
VALUES ('app', $1, $2, $3, $4, $5, $6, $7::bigint[])
ON CONFLICT (project_id, bundle_id) WHERE type = 'app' AND bundle_id IS NOT NULL DO UPDATE SET
    app_name        = COALESCE(EXCLUDED.app_name, assets.app_name),
    category        = COALESCE(EXCLUDED.category, assets.category),
    app_description = COALESCE(EXCLUDED.app_description, assets.app_description),
    app_icp         = COALESCE(EXCLUDED.app_icp, assets.app_icp),
    task_ids        = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    last_seen       = now()
RETURNING id`, nullIfEmpty(req.BundleID), req.Name, nullIfEmpty(req.Category), nullIfEmpty(req.Description), nullIfEmpty(req.ICP), projectID, taskIDs).Scan(&id)
	} else {
		err = s.tx.QueryRow(`
INSERT INTO assets(type, bundle_id, app_name, category, app_description, app_icp, project_id, task_ids)
VALUES ('app', NULL, $1, $2, $3, $4, $5, $6::bigint[])
ON CONFLICT (project_id, app_name) WHERE type = 'app' AND bundle_id IS NULL DO UPDATE SET
    category        = COALESCE(EXCLUDED.category, assets.category),
    app_description = COALESCE(EXCLUDED.app_description, assets.app_description),
    app_icp         = COALESCE(EXCLUDED.app_icp, assets.app_icp),
    task_ids        = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    last_seen       = now()
RETURNING id`, req.Name, nullIfEmpty(req.Category), nullIfEmpty(req.Description), nullIfEmpty(req.ICP), projectID, taskIDs).Scan(&id)
	}
	return id, err
}

// =====================================================================
// UpsertHTTPService
// =====================================================================

// UpsertHTTPServiceReq is the input for UpsertHTTPService.
type UpsertHTTPServiceReq struct {
	URL           string
	Technologies  []string
	StatusCode    *int
	ContentLength *int64
	PageTitle     string
	FaviconMMH3   string
	Auth          []map[string]any
	IP            string // optional, from async DNS
	TaskID        int64
	ProjectID     int64
	// ObservationOnly marks an asynchronous enrichment probe.
	ObservationOnly bool
	// OriginProjectID keeps a delayed result bound to its original project.
	OriginProjectID *int64
	// OriginCompanyID is accepted from legacy callers and ignored: companies no
	// longer own assets. Use OriginProjectID.
	OriginCompanyID *int64
}

// UpsertHTTPService inserts or merges an HTTP service asset. Domain, port,
// service_name, and root_domain are auto-extracted from URL.
func (s *AssetStore) UpsertHTTPService(req UpsertHTTPServiceReq) (int64, error) {
	if req.URL == "" {
		return 0, fmt.Errorf("url is required")
	}
	if err := ValidateAssetIP(req.IP); err != nil {
		return 0, err
	}
	req.IP = canonicalAssetIP(req.IP)
	if s.tx == nil {
		return s.withAssetTx(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertHTTPService(req)
		})
	}
	projectID, err := s.resolveProject(req.ProjectID, req.TaskID, req.OriginProjectID)
	if err != nil {
		return 0, err
	}
	normURL := normalizeURL(req.URL)
	if err := rekeyLegacyDefaultPortAsset(s.tx, projectID, "service", normURL, ""); err != nil {
		return 0, err
	}
	domain, port, serviceName := parseURL(normURL)
	rootDomain, _ := RootDomain(domain)
	if rootDomain == "" {
		rootDomain = domain
	}

	cseg := calcCSegment(req.IP)

	taskIDs := taskIDArray(req.TaskID)

	techsArr := marshalStringArray(req.Technologies)
	authJSON, err := marshalJSONBArray(req.Auth)
	if err != nil {
		return 0, err
	}

	var id int64
	err = s.tx.QueryRow(`
INSERT INTO assets(
    type, url, service_type, service_name, domain, ip, port, root_domain,
    c_segment, favicon_mmh3, technologies, status_code, content_length, page_title,
    auth, project_id, task_ids
)
VALUES (
    'service', $1, 'http', $2, $3, $4, $5, $6,
    $7::cidr, $8, $9::text[], $10, $11, $12,
    $13::jsonb[], $14, $15::bigint[]
)
ON CONFLICT (project_id, url) WHERE type = 'service' AND service_type = 'http' DO UPDATE SET
    status_code    = COALESCE(EXCLUDED.status_code, assets.status_code),
    content_length = COALESCE(EXCLUDED.content_length, assets.content_length),
    page_title     = COALESCE(EXCLUDED.page_title, assets.page_title),
    favicon_mmh3   = COALESCE(EXCLUDED.favicon_mmh3, assets.favicon_mmh3),
    ip             = COALESCE(assets.ip, EXCLUDED.ip),
    c_segment      = COALESCE(assets.c_segment, EXCLUDED.c_segment),
    technologies   = (SELECT ARRAY(SELECT DISTINCT unnest(assets.technologies || EXCLUDED.technologies))),
    auth           = (
        SELECT ARRAY(
            SELECT DISTINCT ON (elem::text) elem
            FROM unnest(assets.auth || EXCLUDED.auth) AS elem
        )
    ),
    task_ids       = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    last_seen      = now()
RETURNING id`, normURL, serviceName, nullIfEmpty(domain), nullIfEmpty(req.IP), nullableInt(port), rootDomain,
		nullIfEmpty(cseg), nullIfEmpty(req.FaviconMMH3), techsArr, req.StatusCode, req.ContentLength, nullIfEmpty(req.PageTitle),
		authJSON, projectID, taskIDs).Scan(&id)
	if err != nil {
		return 0, err
	}

	if req.ObservationOnly {
		return id, nil
	}
	// side effects: register root_domain + subdomain as their own assets too
	s.linkHostAssets(domain, rootDomain, req.TaskID, projectID)
	if req.IP != "" {
		var boundDomains []string
		if domain != "" {
			boundDomains = []string{domain}
		}
		var openPorts []PortService
		if port > 0 {
			openPorts = []PortService{{Port: port, Service: serviceName}}
		}
		_, _ = s.UpsertIP(UpsertIPReq{
			IP:           req.IP,
			BoundDomains: boundDomains,
			OpenPorts:    openPorts,
			TaskID:       req.TaskID,
			ProjectID:    projectID,
		})
	}
	return id, nil
}

// =====================================================================
// UpsertOtherService
// =====================================================================

// UpsertOtherServiceReq is the input for UpsertOtherService.
type UpsertOtherServiceReq struct {
	Domain      string // domain or ip required
	IP          string
	Port        int
	ServiceName string
	Auth        []map[string]any
	TaskID      int64
	ProjectID   int64
}

// UpsertOtherService inserts or merges a non-HTTP service asset.
func (s *AssetStore) UpsertOtherService(req UpsertOtherServiceReq) (int64, error) {
	if req.Domain == "" && req.IP == "" {
		return 0, fmt.Errorf("domain or ip is required")
	}
	if err := ValidateAssetIP(req.IP); err != nil {
		return 0, err
	}
	req.IP = canonicalAssetIP(req.IP)
	if req.Port == 0 {
		return 0, fmt.Errorf("port is required")
	}
	if req.ServiceName == "" {
		return 0, fmt.Errorf("service_name is required")
	}
	if s.tx == nil {
		return s.withAssetTx(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertOtherService(req)
		})
	}
	// normalize service_name (lowercase) so the dedup key doesn't split
	// "SSH" and "ssh" into separate rows.
	serviceName := strings.ToLower(strings.TrimSpace(req.ServiceName))

	domain := DomainKey(req.Domain)
	var rootDomain string
	if domain != "" {
		rootDomain, _ = RootDomain(domain)
		if rootDomain == "" {
			rootDomain = domain
		}
	}

	cseg := calcCSegment(req.IP)
	projectID, err := s.resolveProject(req.ProjectID, req.TaskID, nil)
	if err != nil {
		return 0, err
	}

	taskIDs := taskIDArray(req.TaskID)

	authJSON, err := marshalJSONBArray(req.Auth)
	if err != nil {
		return 0, err
	}

	var id int64
	err = s.tx.QueryRow(`
INSERT INTO assets(
    type, service_type, service_name, domain, ip, port, root_domain,
    c_segment, auth, project_id, task_ids
)
VALUES ('service', 'other', $1, $2, $3, $4, $5, $6::cidr, $7::jsonb[], $8, $9::bigint[])
ON CONFLICT (project_id, COALESCE(domain,''), COALESCE(ip,''), port, service_name) WHERE type = 'service' AND service_type = 'other' DO UPDATE SET
    domain     = COALESCE(EXCLUDED.domain, assets.domain),
    ip         = COALESCE(EXCLUDED.ip, assets.ip),
    c_segment  = COALESCE(EXCLUDED.c_segment, assets.c_segment),
    auth       = (
        SELECT ARRAY(
            SELECT DISTINCT ON (elem::text) elem
            FROM unnest(assets.auth || EXCLUDED.auth) AS elem
        )
    ),
    task_ids   = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    last_seen  = now()
RETURNING id`,
		serviceName, nullIfEmpty(domain), nullIfEmpty(req.IP), req.Port, nullIfEmpty(rootDomain),
		nullIfEmpty(cseg), authJSON, projectID, taskIDs,
	).Scan(&id)
	if err != nil {
		return 0, err
	}

	// side effects
	if req.IP != "" && req.Port > 0 {
		var boundDomains []string
		if domain != "" {
			boundDomains = []string{domain}
		}
		_, _ = s.UpsertIP(UpsertIPReq{
			IP:           req.IP,
			BoundDomains: boundDomains,
			OpenPorts:    []PortService{{Port: req.Port, Service: serviceName}},
			TaskID:       req.TaskID,
			ProjectID:    projectID,
		})
	}
	s.linkHostAssets(domain, rootDomain, req.TaskID, projectID)
	return id, nil
}

// linkHostAssets ensures a service/endpoint's host is also registered as its own
// root_domain and (when it's a real subdomain, not the apex or an IP) subdomain
// asset. An IP address is neither: it belongs to the ip assets. Best-effort.
func (s *AssetStore) linkHostAssets(domain, rootDomain string, taskID, projectID int64) {
	// RootDomain returns an IP literal unchanged, so rootDomain can be an address.
	if rootDomain != "" && net.ParseIP(rootDomain) == nil {
		_, _ = s.UpsertRootDomain(UpsertRootDomainReq{Domain: rootDomain, TaskID: taskID, ProjectID: projectID})
	}
	if domain != "" && domain != rootDomain && net.ParseIP(domain) == nil {
		_, _ = s.UpsertSubdomain(UpsertSubdomainReq{Domain: domain, TaskID: taskID, ProjectID: projectID})
	}
}

// =====================================================================
// UpsertEndpoint
// =====================================================================

// UpsertEndpointReq is the input for UpsertEndpoint.
type UpsertEndpointReq struct {
	URL       string
	Method    string
	Params    []map[string]any
	IP        string // optional
	TaskID    int64
	ProjectID int64
}

// UpsertEndpoint inserts or merges an endpoint asset. Domain, port, root_domain
// are auto-extracted from the URL.
func (s *AssetStore) UpsertEndpoint(req UpsertEndpointReq) (int64, error) {
	if req.URL == "" {
		return 0, fmt.Errorf("url is required")
	}
	if req.Method == "" {
		return 0, fmt.Errorf("method is required")
	}
	if err := ValidateAssetIP(req.IP); err != nil {
		return 0, err
	}
	req.IP = canonicalAssetIP(req.IP)
	if s.tx == nil {
		return s.withAssetTx(func(scoped *AssetStore) (int64, error) {
			return scoped.UpsertEndpoint(req)
		})
	}
	method := strings.ToUpper(req.Method)
	normURL := normalizeURL(req.URL)
	projectID, err := s.resolveProject(req.ProjectID, req.TaskID, nil)
	if err != nil {
		return 0, err
	}
	if err := rekeyLegacyDefaultPortAsset(s.tx, projectID, "endpoint", normURL, method); err != nil {
		return 0, err
	}
	domain, port, _ := parseURL(normURL)
	rootDomain, _ := RootDomain(domain)
	if rootDomain == "" {
		rootDomain = domain
	}

	cseg := calcCSegment(req.IP)

	taskIDs := taskIDArray(req.TaskID)

	paramsJSON, err := marshalJSONBArray(req.Params)
	if err != nil {
		return 0, err
	}

	var id int64
	err = s.tx.QueryRow(`
INSERT INTO assets(
    type, url, method, domain, ip, port, root_domain,
    params, project_id, task_ids, c_segment
)
VALUES ('endpoint', $1, $2, $3, $4, $5, $6, $7::jsonb[], $8, $9::bigint[], $10::cidr)
ON CONFLICT (project_id, url, method) WHERE type = 'endpoint' DO UPDATE SET
    params     = (
            SELECT ARRAY(
                SELECT DISTINCT ON ((elem->>'location'), (elem->>'name')) elem
                FROM unnest(assets.params || EXCLUDED.params) AS elem
                ORDER BY (elem->>'location'), (elem->>'name'), elem::text DESC
            )
        ),
    ip         = COALESCE(EXCLUDED.ip, assets.ip),
    c_segment  = COALESCE(EXCLUDED.c_segment, assets.c_segment),
    task_ids   = (SELECT ARRAY(SELECT DISTINCT unnest(assets.task_ids || EXCLUDED.task_ids))),
    last_seen  = now()
RETURNING id`,
		normURL, method, nullIfEmpty(domain), nullIfEmpty(req.IP), nullableInt(port), nullIfEmpty(rootDomain),
		paramsJSON, projectID, taskIDs, nullIfEmpty(cseg),
	).Scan(&id)
	if err != nil {
		return 0, err
	}
	// side effects: register its host as root_domain + subdomain(+IP).
	s.linkHostAssets(domain, rootDomain, req.TaskID, projectID)
	if req.IP != "" {
		_, _ = s.UpsertIP(UpsertIPReq{IP: req.IP, TaskID: req.TaskID, ProjectID: projectID})
	}
	return id, nil
}

// =====================================================================
// Query helpers
// =====================================================================

// QueryByType returns assets rows of a given type, newest first.
func (s *AssetStore) QueryByType(typ string, limit, offset int) ([]*Asset, error) {
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.Query(assetSelectCols+`
WHERE type = $1
ORDER BY last_seen DESC, id DESC
LIMIT $2 OFFSET $3`, typ, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

// CountByType returns the total number of assets of a type (for server-side pagination).
func (s *AssetStore) CountByType(typ string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM assets WHERE type = $1`, typ).Scan(&n)
	return n, err
}

// QueryByProject returns assets owned by one project, optionally filtered by
// type. limit <= 0 means no limit.
func (s *AssetStore) QueryByProject(projectID int64, typ string, limit, offset int) ([]*Asset, error) {
	q := assetSelectCols + ` WHERE project_id = $1`
	args := []any{projectID}
	q += typeClause(&args, typ)
	q += pageClause(&args, limit, offset)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

// CountByProject counts assets in one project.
func (s *AssetStore) CountByProject(projectID int64, typ string) (int, error) {
	q := `SELECT count(*) FROM assets WHERE project_id = $1`
	args := []any{projectID}
	q += typeClause(&args, typ)
	var n int
	err := s.db.QueryRow(q, args...).Scan(&n)
	return n, err
}

// QueryByCompany returns assets of every project grouped under a company.
// Company is only a filter; each asset keeps its own project ownership.
func (s *AssetStore) QueryByCompany(companyID int64, typ string, limit, offset int) ([]*Asset, error) {
	q := assetSelectCols + ` WHERE project_id IN (SELECT id FROM projects WHERE company_id = $1)`
	args := []any{companyID}
	q += typeClause(&args, typ)
	q += pageClause(&args, limit, offset)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

func (s *AssetStore) CountByCompany(companyID int64, typ string) (int, error) {
	q := `SELECT count(*) FROM assets WHERE project_id IN (SELECT id FROM projects WHERE company_id = $1)`
	args := []any{companyID}
	q += typeClause(&args, typ)
	var n int
	err := s.db.QueryRow(q, args...).Scan(&n)
	return n, err
}

func typeClause(args *[]any, typ string) string {
	if typ == "" {
		return ""
	}
	*args = append(*args, typ)
	return fmt.Sprintf(` AND type = $%d`, len(*args))
}

func pageClause(args *[]any, limit, offset int) string {
	q := ` ORDER BY last_seen DESC, id DESC`
	if limit > 0 {
		*args = append(*args, limit)
		q += fmt.Sprintf(` LIMIT $%d`, len(*args))
	}
	if offset > 0 {
		*args = append(*args, offset)
		q += fmt.Sprintf(` OFFSET $%d`, len(*args))
	}
	return q
}

// QueryByTask returns assets rows that have a given task_id in task_ids.
func (s *AssetStore) QueryByTask(taskID int64, typ string, limit, offset int) ([]*Asset, error) {
	q := assetSelectCols + ` WHERE $1 = ANY(task_ids)`
	args := []any{taskID}
	q += typeClause(&args, typ)
	q += pageClause(&args, limit, offset)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	assets, err := scanAssets(rows)
	if err != nil {
		return nil, err
	}
	if err := s.hydrateTaskAssetSources(taskID, assets); err != nil {
		return nil, err
	}
	return assets, nil
}

func (s *AssetStore) CountByTask(taskID int64, typ string) (int, error) {
	q := `SELECT count(*) FROM assets WHERE $1 = ANY(task_ids)`
	args := []any{taskID}
	q += typeClause(&args, typ)
	var n int
	err := s.db.QueryRow(q, args...).Scan(&n)
	return n, err
}

func (s *AssetStore) CountsByTypeForTask(taskID int64) (map[string]int, error) {
	rows, err := s.db.Query(`SELECT type, COUNT(*) FROM assets WHERE $1 = ANY(task_ids) GROUP BY type`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTypeCounts(rows)
}

// DeleteByTaskID removes assets owned only by taskID and detaches taskID from
// assets shared with other tasks. Full task deletion uses the coordinated
// transaction in DeleteTaskCascadePrepared; this method remains for callers
// that explicitly manage only asset associations.
func (s *AssetStore) DeleteByTaskID(taskID int64) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM assets WHERE task_ids = ARRAY[$1]::bigint[]`, taskID)
	if err != nil {
		return 0, err
	}
	deleted, _ := res.RowsAffected()
	if _, err := s.db.Exec(`UPDATE assets SET task_ids = array_remove(task_ids, $1) WHERE $1 = ANY(task_ids)`, taskID); err != nil {
		return deleted, err
	}
	return deleted, nil
}

// HostsByTask returns the exact HTTP host candidates attached to a task's
// assets. Domain/IP columns cover root domains, subdomains and non-HTTP
// services; URL covers HTTP services and endpoints.
func (s *AssetStore) HostsByTask(taskID int64) ([]string, error) {
	return s.queryHosts(`
SELECT COALESCE(domain,''), COALESCE(ip,''), COALESCE(url,'')
FROM assets WHERE $1 = ANY(task_ids)`, taskID)
}

func (s *AssetStore) queryHosts(query string, args ...any) ([]string, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hosts := make(map[string]struct{})
	add := func(host string) {
		host = strings.TrimSpace(strings.ToLower(host))
		if host != "" {
			hosts[host] = struct{}{}
		}
	}
	for rows.Next() {
		var domain, ip, rawURL string
		if err := rows.Scan(&domain, &ip, &rawURL); err != nil {
			return nil, err
		}
		add(domain)
		add(ip)
		if u, err := url.Parse(rawURL); err == nil {
			add(u.Hostname())
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(hosts))
	for host := range hosts {
		out = append(out, host)
	}
	sort.Strings(out)
	return out, nil
}

// HostsForTaskDeletion returns hosts that belong to the task being deleted and
// are not referenced by any other live task. Current-task candidates include
// both task_ids ownership and exploration anchors so legacy seeded assets (which
// were anchor-only) are covered. Protection is host-wide: if another live task
// references any asset for a candidate host, that host's global traffic remains.
func (s *AssetStore) HostsForTaskDeletion(taskID, explorationID int64) ([]string, error) {
	return hostsForTaskDeletion(s.db, taskID, explorationID)
}

type rowsQuerier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// hostsForTaskDeletion is shared by the read-only AssetStore API and the task
// deletion transaction. Coordinated traffic deletion must call it through the
// transaction path so asset/anchor writes stay locked until the task delete is
// committed.
func hostsForTaskDeletion(q rowsQuerier, taskID, explorationID int64) ([]string, error) {
	rows, err := q.Query(`
WITH current_assets AS (
  SELECT id FROM assets WHERE $1 = ANY(task_ids)
  UNION
  SELECT ea.asset_id
  FROM exploration_anchors ea
  JOIN exploration_nodes n ON n.id=ea.node_id
  WHERE n.exploration_id=$2
),
other_assets AS (
  SELECT DISTINCT a.id
  FROM assets a
  WHERE EXISTS (
    SELECT 1 FROM tasks t
    WHERE t.id<>$1 AND t.deleted_at IS NULL AND t.id=ANY(a.task_ids)
  ) OR EXISTS (
    SELECT 1
    FROM exploration_anchors ea
    JOIN exploration_nodes n ON n.id=ea.node_id
    JOIN tasks t ON t.exploration_id=n.exploration_id
    WHERE ea.asset_id=a.id AND t.id<>$1 AND t.deleted_at IS NULL
  )
)
SELECT COALESCE(a.domain,''), COALESCE(a.ip,''), COALESCE(a.url,''), true
FROM assets a JOIN current_assets c ON c.id=a.id
UNION ALL
SELECT COALESCE(a.domain,''), COALESCE(a.ip,''), COALESCE(a.url,''), false
FROM assets a JOIN other_assets o ON o.id=a.id`, taskID, explorationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	candidates := make(map[string]struct{})
	protected := make(map[string]struct{})
	add := func(dst map[string]struct{}, raw string) {
		raw = strings.TrimSpace(strings.ToLower(raw))
		if raw != "" {
			dst[raw] = struct{}{}
		}
	}
	for rows.Next() {
		var domain, ip, rawURL string
		var candidate bool
		if err := rows.Scan(&domain, &ip, &rawURL, &candidate); err != nil {
			return nil, err
		}
		dst := protected
		if candidate {
			dst = candidates
		}
		add(dst, domain)
		add(dst, ip)
		if u, err := url.Parse(rawURL); err == nil {
			add(dst, u.Hostname())
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(candidates))
	for host := range candidates {
		if _, shared := protected[host]; !shared {
			out = append(out, host)
		}
	}
	sort.Strings(out)
	return out, nil
}

const assetSelectCols = `SELECT id, type, project_id,
       (SELECT p.company_id FROM projects p WHERE p.id = assets.project_id),
       array_to_json(task_ids)::text,
       COALESCE(domain,''), COALESCE(root_domain,''), COALESCE(ip,''),
       COALESCE(c_segment::text,''), port,
       COALESCE(icp,''), array_to_json(bound_domains)::text, array_to_json(open_ports)::text, COALESCE(record_type,''),
       array_to_json(record_value)::text, COALESCE(bundle_id,''), COALESCE(app_name,''),
       COALESCE(category,''), COALESCE(app_description,''), COALESCE(app_icp,''),
       COALESCE(url,''), COALESCE(service_type,''), COALESCE(service_name,''),
       COALESCE(favicon_mmh3,''), status_code, content_length,
       COALESCE(page_title,''), array_to_json(technologies)::text, array_to_json(auth)::text,
       COALESCE(method,''), array_to_json(params)::text, extra, last_seen::text
FROM assets`

// GetByIDs returns assets with the given ids (order preserved by last_seen).
func (s *AssetStore) GetByIDs(ids []int64) ([]*Asset, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	sql := assetSelectCols + " WHERE id IN (" + strings.Join(placeholders, ",") + ") ORDER BY last_seen DESC"
	rows, err := s.db.Query(sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

// DeleteByCompanyID hard-deletes every asset of every project grouped under a
// company. Returns rows deleted. The projects themselves are kept.
func (s *AssetStore) DeleteByCompanyID(companyID int64) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM assets WHERE project_id IN (SELECT id FROM projects WHERE company_id = $1)`, companyID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteByProjectID hard-deletes every asset owned by one project.
func (s *AssetStore) DeleteByProjectID(projectID int64) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM assets WHERE project_id = $1`, projectID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteByHost hard-deletes every asset whose host exactly matches the given
// value in the selected project(s): root_domain / subdomain / service /
// endpoint (they carry the host in domain or root_domain) plus an ip asset and
// its services/endpoints (ip column). Passing no project scopes to none; keep
// the project argument in new code so one project's host deletion never touches
// another project with the same host.
func (s *AssetStore) DeleteByHost(host string, projectIDs ...int64) (map[string]int64, error) {
	h := DomainKey(host)
	if h == "" {
		return nil, fmt.Errorf("host is required")
	}
	where := `WHERE (domain = $1 OR root_domain = $1 OR ip = $1)`
	args := []any{h}
	if len(projectIDs) > 0 && projectIDs[0] > 0 {
		args = append(args, projectIDs[0])
		where += ` AND project_id = $2`
	}
	rows, err := s.db.Query(`
DELETE FROM assets `+where+`
RETURNING type`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int64{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		counts[t]++
	}
	return counts, rows.Err()
}

// DeleteByIDs hard-deletes assets by their IDs. Returns the number of rows deleted.
func (s *AssetStore) DeleteByIDs(ids []int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	res, err := s.db.Exec("DELETE FROM assets WHERE id IN ("+strings.Join(placeholders, ",")+")", args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// CountsByType returns asset counts per type.
func (s *AssetStore) CountsByType() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT type, COUNT(*) FROM assets GROUP BY type`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTypeCounts(rows)
}

func scanTypeCounts(rows *sql.Rows) (map[string]int, error) {
	out := map[string]int{}
	for rows.Next() {
		var typ string
		var cnt int
		if err := rows.Scan(&typ, &cnt); err != nil {
			return nil, err
		}
		out[typ] = cnt
	}
	return out, rows.Err()
}

// scanAssets scans the wide SELECT that covers all type columns.
func scanAssets(rows *sql.Rows) ([]*Asset, error) {
	var out []*Asset
	for rows.Next() {
		a := &Asset{}
		var taskIDsRaw, boundDomainsRaw, openPortsRaw, recordValueRaw, techsRaw, authRaw, paramsRaw, extraRaw []byte
		var port, statusCode sql.NullInt64
		var contentLength sql.NullInt64
		var projectID, companyID sql.NullInt64
		if err := rows.Scan(
			&a.ID, &a.Type, &projectID, &companyID, &taskIDsRaw,
			&a.Domain, &a.RootDomain, &a.IP, &a.CSegment, &port,
			&a.ICP, &boundDomainsRaw, &openPortsRaw, &a.RecordType,
			&recordValueRaw, &a.BundleID, &a.AppName,
			&a.Category, &a.AppDescription, &a.AppICP,
			&a.URL, &a.ServiceType, &a.ServiceName,
			&a.FaviconMMH3, &statusCode, &contentLength,
			&a.PageTitle, &techsRaw, &authRaw,
			&a.Method, &paramsRaw, &extraRaw, &a.LastSeen,
		); err != nil {
			return nil, err
		}
		if projectID.Valid {
			pid := projectID.Int64
			a.ProjectID = &pid
		}
		if companyID.Valid {
			cid := companyID.Int64
			a.CompanyID = &cid
		}
		if port.Valid {
			p := int(port.Int64)
			a.Port = &p
		}
		if statusCode.Valid {
			sc := int(statusCode.Int64)
			a.StatusCode = &sc
		}
		if contentLength.Valid {
			cl := contentLength.Int64
			a.ContentLength = &cl
		}
		// parse arrays
		unmarshalIfPresent(taskIDsRaw, &a.TaskIDs)
		unmarshalIfPresent(boundDomainsRaw, &a.BoundDomains)
		unmarshalIfPresent(openPortsRaw, &a.OpenPorts)
		unmarshalIfPresent(recordValueRaw, &a.RecordValue)
		unmarshalIfPresent(techsRaw, &a.Technologies)
		unmarshalIfPresent(authRaw, &a.Auth)
		unmarshalIfPresent(paramsRaw, &a.Params)
		unmarshalIfPresent(extraRaw, &a.Extra)
		out = append(out, a)
	}
	return out, rows.Err()
}

func unmarshalIfPresent(raw []byte, dst any) {
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, dst)
	}
}
