package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrScopeDenied  = errors.New("target is explicitly denied by project scope")
	ErrScopeUnknown = errors.New("target is not inside project scope")
	projectSlugRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	projectHostRE   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-_]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-_]{0,61}[a-z0-9])?)*$`)
)

// Client is metadata-only grouping for projects. It holds no scope, secrets,
// findings, or engagement data.
type Client struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	NKey      string    `json:"nkey"`
	Logo      string    `json:"logo,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Project is the engagement and isolation boundary.
type Project struct {
	ID            int64  `json:"id"`
	ClientID      *int64 `json:"client_id"`
	ClientName    string `json:"client_name,omitempty"`
	CompanyID     *int64 `json:"company_id"`
	CompanyName   string `json:"company_name,omitempty"`
	Name          string `json:"name"`
	Slug          string `json:"slug"`
	Description   string `json:"description"`
	Documentation string `json:"documentation"`
	Status        string `json:"status"`
	// Kind separates a pentest engagement from the internal project that backs
	// a bounty program. The pentest views list only kind=pentest.
	Kind             string          `json:"kind"`
	EngagementMode   string          `json:"engagement_mode"`
	EngagementStage  string          `json:"engagement_stage"`
	ScopePolicy      string          `json:"scope_policy"`
	RetentionDays    int             `json:"retention_days"`
	AuthorizationRef string          `json:"authorization_ref"`
	Roe              json.RawMessage `json:"roe"`
	WindowStart      *time.Time      `json:"window_start,omitempty"`
	WindowEnd        *time.Time      `json:"window_end,omitempty"`
	ScopeApprovedAt  *time.Time      `json:"scope_approved_at,omitempty"`
	ClosedAt         *time.Time      `json:"closed_at,omitempty"`
	Settings         json.RawMessage `json:"settings"`
	CreatedBy        *int64          `json:"created_by,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
	ArchivedAt       *time.Time      `json:"archived_at,omitempty"`
}

// ProjectScopeRule is one allow or deny rule in a project's scope inventory.
type ProjectScopeRule struct {
	ID                 int64     `json:"id"`
	ProjectID          int64     `json:"project_id"`
	Kind               string    `json:"kind"`
	Effect             string    `json:"effect"`
	Origin             string    `json:"origin"`
	Domain             string    `json:"domain,omitempty"`
	Net                string    `json:"net,omitempty"`
	Value              string    `json:"value,omitempty"`
	Raw                string    `json:"raw"`
	Reason             string    `json:"reason,omitempty"`
	ApprovedByOperator bool      `json:"approved_by_operator"`
	CreatedAt          time.Time `json:"created_at"`
}

// DiscoveryCandidate is a discovered fact proposed for operator scope approval.
type DiscoveryCandidate struct {
	ID           int64           `json:"id"`
	ProjectID    int64           `json:"project_id"`
	Kind         string          `json:"kind"`
	Value        string          `json:"value"`
	Source       string          `json:"source"`
	SourceDetail string          `json:"source_detail"`
	Evidence     json.RawMessage `json:"evidence"`
	Confidence   *int            `json:"confidence,omitempty"`
	Status       string          `json:"status"`
	DecisionNote string          `json:"decision_note"`
	DecidedAt    *time.Time      `json:"decided_at,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// ProjectAudit is one auditable project/system action. ProjectID is nil for
// system-level actions (skill refresh, quarantine).
type ProjectAudit struct {
	ID        int64           `json:"id"`
	ProjectID *int64          `json:"project_id,omitempty"`
	Actor     string          `json:"actor"`
	Action    string          `json:"action"`
	Target    string          `json:"target"`
	Detail    json.RawMessage `json:"detail"`
	CreatedAt time.Time       `json:"created_at"`
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || unicode.IsSpace(r) || r == '.':
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 62 {
		out = strings.Trim(out[:62], "-")
	}
	if out == "" {
		out = "project"
	}
	return out
}

// ValidProjectSlug reports whether s is an acceptable project/subdomain label.
func ValidProjectSlug(s string) bool { return projectSlugRE.MatchString(s) }

// ---------- clients ----------

func scanClient(scan func(...any) error) (*Client, error) {
	var c Client
	var logo sql.NullString
	if err := scan(&c.ID, &c.Name, &c.NKey, &logo, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	c.Logo = logo.String
	return &c, nil
}

const clientCols = `id, name, nkey, logo, created_at, updated_at`

func (d *DB) ListClients(ctx context.Context) ([]*Client, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+clientCols+` FROM clients ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Client{}
	for rows.Next() {
		c, err := scanClient(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *DB) GetClient(ctx context.Context, id int64) (*Client, error) {
	c, err := scanClient(d.QueryRowContext(ctx, `SELECT `+clientCols+` FROM clients WHERE id=$1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// CreateClient inserts a metadata-only client with a unique short key.
func (d *DB) CreateClient(ctx context.Context, name, logo string) (*Client, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("client name is required")
	}
	base := slugify(name)
	for i := 0; i < 50; i++ {
		nkey := base
		if i > 0 {
			nkey = fmt.Sprintf("%s-%d", base, i+1)
		}
		c, err := scanClient(d.QueryRowContext(ctx, `
INSERT INTO clients(name, nkey, logo) VALUES ($1, $2, NULLIF($3,''))
ON CONFLICT (nkey) DO NOTHING
RETURNING `+clientCols, name, nkey, logo).Scan)
		if err == nil {
			return c, nil
		}
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			continue
		}
		return nil, err
	}
	return nil, errors.New("could not allocate a unique client key")
}

func (d *DB) UpdateClient(ctx context.Context, id int64, name, logo string, setLogo bool) (*Client, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("client name is required")
	}
	q := `UPDATE clients SET name=$2, updated_at=now()`
	args := []any{id, name}
	if setLogo {
		q += `, logo=NULLIF($3,'')`
		args = append(args, logo)
	}
	q += ` WHERE id=$1 RETURNING ` + clientCols
	c, err := scanClient(d.QueryRowContext(ctx, q, args...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

func (d *DB) DeleteClient(ctx context.Context, id int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM clients WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- projects ----------

const projectCols = `p.id, p.client_id, COALESCE(c.name,''), p.company_id, COALESCE(co.name,''), p.name, p.slug, p.description, p.documentation, p.status,
 p.kind, p.engagement_mode, p.engagement_stage, p.scope_policy, p.retention_days, p.authorization_ref,
 p.roe::text, p.window_start, p.window_end, p.scope_approved_at, p.closed_at, p.settings::text,
 p.created_by, p.created_at, p.updated_at, p.archived_at`

func scanProject(scan func(...any) error) (*Project, error) {
	var p Project
	var clientID, companyID, createdBy sql.NullInt64
	var roe, settings string
	var ws, we, sa, ca, ar sql.NullTime
	if err := scan(&p.ID, &clientID, &p.ClientName, &companyID, &p.CompanyName, &p.Name, &p.Slug, &p.Description, &p.Documentation, &p.Status,
		&p.Kind, &p.EngagementMode, &p.EngagementStage, &p.ScopePolicy, &p.RetentionDays, &p.AuthorizationRef,
		&roe, &ws, &we, &sa, &ca, &settings, &createdBy, &p.CreatedAt, &p.UpdatedAt, &ar); err != nil {
		return nil, err
	}
	if clientID.Valid {
		p.ClientID = &clientID.Int64
	}
	if companyID.Valid {
		p.CompanyID = &companyID.Int64
	}
	if createdBy.Valid {
		p.CreatedBy = &createdBy.Int64
	}
	p.Roe = json.RawMessage(roe)
	if !json.Valid(p.Roe) || len(p.Roe) == 0 {
		p.Roe = json.RawMessage(`{}`)
	}
	p.Settings = json.RawMessage(settings)
	if !json.Valid(p.Settings) || len(p.Settings) == 0 {
		p.Settings = json.RawMessage(`{}`)
	}
	if ws.Valid {
		p.WindowStart = &ws.Time
	}
	if we.Valid {
		p.WindowEnd = &we.Time
	}
	if sa.Valid {
		p.ScopeApprovedAt = &sa.Time
	}
	if ca.Valid {
		p.ClosedAt = &ca.Time
	}
	if ar.Valid {
		p.ArchivedAt = &ar.Time
	}
	return &p, nil
}

const projectFrom = `FROM projects p LEFT JOIN clients c ON c.id = p.client_id LEFT JOIN companies co ON co.id = p.company_id`

// ListProjects returns all projects ordered by newest first.
func (d *DB) ListProjects(ctx context.Context) ([]*Project, error) {
	return d.ListProjectsByCompany(ctx, nil)
}

// ListProjectsByCompany returns pentest projects, optionally restricted to one
// company. A company owns many projects; each project is one pentest engagement.
func (d *DB) ListProjectsByCompany(ctx context.Context, companyID *int64) ([]*Project, error) {
	query := `SELECT ` + projectCols + ` ` + projectFrom + ` WHERE p.kind='pentest'`
	args := []any{}
	if companyID != nil && *companyID > 0 {
		query += ` AND p.company_id=$1`
		args = append(args, *companyID)
	}
	query += ` ORDER BY p.created_at DESC, p.id DESC`
	rows, err := d.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Project{}
	for rows.Next() {
		p, err := scanProject(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListNotificationProjects returns every project a notification channel may
// select, including the hidden project behind a Bounty program. The notify
// project filter must offer both kinds: a channel limited to pentest projects
// silently drops every Bounty finding.
func (d *DB) ListNotificationProjects(ctx context.Context) ([]*Project, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+projectCols+` `+projectFrom+`
WHERE p.kind IN ('pentest','bounty')
ORDER BY p.kind='bounty' DESC, p.created_at DESC, p.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Project{}
	for rows.Next() {
		p, err := scanProject(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetProject loads one project by id.
func (d *DB) GetProject(ctx context.Context, id int64) (*Project, error) {
	p, err := scanProject(d.QueryRowContext(ctx, `SELECT `+projectCols+` `+projectFrom+` WHERE p.id=$1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// CreateProject inserts a project; Slug is derived from Name when empty and a
// numeric suffix is appended if the name/slug collides for the same client.
func (d *DB) CreateProject(ctx context.Context, p *Project) (*Project, error) {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return nil, errors.New("project name is required")
	}
	base := strings.ToLower(strings.TrimSpace(p.Slug))
	if base == "" {
		base = slugify(p.Name)
	}
	if !projectSlugRE.MatchString(base) {
		return nil, errors.New("project slug must match [a-z0-9][a-z0-9-]{0,62}")
	}
	if p.EngagementMode == "" {
		p.EngagementMode = "grey_box"
	}
	if p.Kind == "" {
		p.Kind = "pentest"
	}
	if p.Kind != "pentest" && p.Kind != "bounty" {
		return nil, errors.New("project kind must be pentest or bounty")
	}
	if p.EngagementStage == "" {
		p.EngagementStage = "scoping"
	}
	if p.ScopePolicy == "" {
		p.ScopePolicy = "operator_approval"
	}
	if p.RetentionDays == 0 {
		p.RetentionDays = 7
	}
	if len(p.Roe) == 0 {
		p.Roe = json.RawMessage(`{}`)
	}
	if len(p.Settings) == 0 {
		p.Settings = json.RawMessage(`{}`)
	}
	var clientID any
	if p.ClientID != nil && *p.ClientID > 0 {
		clientID = *p.ClientID
	}
	var companyID any
	if p.CompanyID != nil && *p.CompanyID > 0 {
		companyID = *p.CompanyID
	}
	var createdBy any
	if p.CreatedBy != nil && *p.CreatedBy > 0 {
		createdBy = *p.CreatedBy
	}
	for i := 0; i < 50; i++ {
		slug := base
		if i > 0 {
			slug = fmt.Sprintf("%s-%d", base, i+1)
			if len(slug) > 63 {
				slug = strings.TrimRight(base[:55], "-") + fmt.Sprintf("-%d", i+1)
			}
		}
		var id int64
		err := d.QueryRowContext(ctx, `
INSERT INTO projects(client_id, company_id, name, slug, description, documentation, status, engagement_mode, engagement_stage,
    scope_policy, retention_days, authorization_ref, roe, window_start, window_end, settings, created_by, kind)
VALUES ($1, $2, $3, $4, $5, $6, 'active', $7, $8, $9, $10, $11, $12::jsonb, $13, $14, $15::jsonb, $16, $17)
RETURNING id`,
			clientID, companyID, p.Name, slug, p.Description, p.Documentation, p.EngagementMode, p.EngagementStage,
			p.ScopePolicy, p.RetentionDays, p.AuthorizationRef, string(p.Roe), p.WindowStart, p.WindowEnd,
			string(p.Settings), createdBy, p.Kind).Scan(&id)
		if err == nil {
			return d.GetProject(ctx, id)
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			continue
		}
		return nil, err
	}
	return nil, errors.New("could not allocate a unique project slug")
}

// UpdateProject saves the mutable configuration fields of a project.
func (d *DB) UpdateProject(ctx context.Context, p *Project) (*Project, error) {
	if len(p.Roe) == 0 || !json.Valid(p.Roe) {
		p.Roe = json.RawMessage(`{}`)
	}
	if len(p.Settings) == 0 || !json.Valid(p.Settings) {
		p.Settings = json.RawMessage(`{}`)
	}
	var clientID any
	if p.ClientID != nil && *p.ClientID > 0 {
		clientID = *p.ClientID
	}
	var companyID any
	if p.CompanyID != nil && *p.CompanyID > 0 {
		companyID = *p.CompanyID
	}
	res, err := d.ExecContext(ctx, `
UPDATE projects SET client_id=$2, company_id=$3, name=$4, slug=$5, description=$6, status=$7,
    engagement_mode=$8, engagement_stage=$9, scope_policy=$10, retention_days=$11,
    authorization_ref=$12, roe=$13::jsonb, window_start=$14, window_end=$15,
    scope_approved_at=$16, closed_at=$17, settings=$18::jsonb, archived_at=$19, documentation=$20, updated_at=now()
WHERE id=$1`,
		p.ID, clientID, companyID, p.Name, p.Slug, p.Description, p.Status, p.EngagementMode,
		p.EngagementStage, p.ScopePolicy, p.RetentionDays, p.AuthorizationRef, string(p.Roe),
		p.WindowStart, p.WindowEnd, p.ScopeApprovedAt, p.ClosedAt, string(p.Settings), p.ArchivedAt, p.Documentation)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return d.GetProject(ctx, p.ID)
}

// DeleteProject removes a project and its project-owned rows (cascades).
func (d *DB) DeleteProject(ctx context.Context, id int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM projects WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CountProjectTasks counts the task rows of a project. Tasks reference their
// project with ON DELETE RESTRICT, so a project can only be deleted after its
// tasks are deleted; the API uses this to say so instead of surfacing a
// foreign-key error.
func (d *DB) CountProjectTasks(ctx context.Context, projectID int64) (int, error) {
	var n int
	err := d.QueryRowContext(ctx, `SELECT count(*) FROM tasks WHERE project_id=$1`, projectID).Scan(&n)
	return n, err
}

// ---------- scope ----------

const scopeCols = `id, project_id, kind, effect, origin, COALESCE(domain,''), COALESCE(net::text,''),
 COALESCE(value,''), raw, COALESCE(reason,''), approved_by_operator, created_at`

func scanScopeRule(scan func(...any) error) (*ProjectScopeRule, error) {
	var r ProjectScopeRule
	err := scan(&r.ID, &r.ProjectID, &r.Kind, &r.Effect, &r.Origin, &r.Domain, &r.Net,
		&r.Value, &r.Raw, &r.Reason, &r.ApprovedByOperator, &r.CreatedAt)
	return &r, err
}

// ListProjectScope returns a project's allow and deny rules.
func (d *DB) ListProjectScope(ctx context.Context, projectID int64) ([]*ProjectScopeRule, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+scopeCols+` FROM project_scope WHERE project_id=$1 ORDER BY effect DESC, kind, COALESCE(domain, net::text, value), id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ProjectScopeRule{}
	for rows.Next() {
		r, err := scanScopeRule(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// normalizedScopeRule validates and canonicalizes a scope rule.
func normalizedScopeRule(r *ProjectScopeRule) error {
	r.Kind = strings.ToLower(strings.TrimSpace(r.Kind))
	r.Effect = strings.ToLower(strings.TrimSpace(r.Effect))
	if r.Effect == "" {
		r.Effect = "allow"
	}
	if r.Effect != "allow" && r.Effect != "deny" {
		return errors.New("scope effect must be allow or deny")
	}
	r.Origin = strings.ToLower(strings.TrimSpace(r.Origin))
	if r.Origin == "" {
		r.Origin = "operator"
	}
	if r.Origin != "operator" && r.Origin != "discovered" && r.Origin != "imported" {
		return fmt.Errorf("unsupported scope origin %q", r.Origin)
	}
	// An operator-authored rule is approved by definition; imported and
	// discovered rules carry whatever approval state the caller recorded.
	if r.Origin == "operator" {
		r.ApprovedByOperator = true
	}
	if r.Raw == "" {
		r.Raw = strings.TrimSpace(firstNonEmpty([]string{r.Domain, r.Net, r.Value}))
	}
	switch r.Kind {
	case "domain":
		raw := strings.TrimSpace(r.Raw)
		if raw == "" {
			raw = strings.TrimSpace(r.Domain)
		}
		d := strings.TrimSuffix(strings.ToLower(raw), ".")
		if d == "" || len(d) > 253 || strings.ContainsAny(d, " /\\:@") || !projectHostRE.MatchString(d) || !strings.Contains(d, ".") {
			return fmt.Errorf("invalid domain %q", raw)
		}
		r.Domain, r.Net, r.Value, r.Raw = d, "", "", raw
	case "ip", "cidr":
		raw := strings.TrimSpace(r.Raw)
		if raw == "" {
			raw = strings.TrimSpace(r.Net)
		}
		var prefix netip.Prefix
		if r.Kind == "ip" {
			ip, err := netip.ParseAddr(strings.TrimSpace(raw))
			if err != nil {
				return fmt.Errorf("invalid IP %q", raw)
			}
			bits := 128
			if ip.Is4() {
				bits = 32
			}
			prefix = netip.PrefixFrom(ip, bits)
		} else {
			p, err := netip.ParsePrefix(strings.TrimSpace(raw))
			if err != nil {
				if r.Kind == "cidr" {
					return fmt.Errorf("invalid CIDR %q", raw)
				}
				return fmt.Errorf("invalid IP/CIDR %q", raw)
			}
			prefix = p.Masked()
		}
		r.Domain, r.Net, r.Value, r.Raw = "", prefix.String(), "", raw
	case "url":
		raw := strings.TrimSpace(r.Raw)
		if raw == "" {
			raw = strings.TrimSpace(r.Value)
		}
		canon, err := normalizeScopeURL(raw)
		if err != nil {
			return err
		}
		r.Domain, r.Net, r.Value, r.Raw = "", "", canon, raw
	case "url_prefix":
		raw := strings.TrimSpace(r.Raw)
		if raw == "" {
			raw = strings.TrimSpace(r.Value)
		}
		canon, err := normalizeScopeURLPrefix(raw)
		if err != nil {
			return err
		}
		r.Domain, r.Net, r.Value, r.Raw = "", "", canon, raw
	case "icp", "keyword":
		v := strings.TrimSpace(r.Raw)
		if v == "" {
			v = strings.TrimSpace(r.Value)
		}
		if v == "" || len(v) > 256 {
			return fmt.Errorf("invalid %s value", r.Kind)
		}
		r.Domain, r.Net, r.Value, r.Raw = "", "", v, v
	default:
		return fmt.Errorf("unsupported scope kind %q", r.Kind)
	}
	return nil
}

// normalizeScopeURL canonicalizes an exact URL scope rule. Fragments and
// userinfo never enter scope; the default port is folded and the root slash is
// dropped so one URL has one key.
func normalizeScopeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("invalid URL %q", raw)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("invalid URL %q", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return "", fmt.Errorf("URL scope must be http or https, got %q", raw)
	}
	u.User = nil
	u.Fragment = ""
	u.RawFragment = ""
	return normalizeURL(u.String()), nil
}

// normalizeScopeURLPrefix canonicalizes a path-prefix rule: http(s), no user,
// fragment or query, and no trailing slash. A prefix needs a non-root path;
// use a domain rule for a whole host.
func normalizeScopeURLPrefix(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimSuffix(raw, "*")
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("invalid URL prefix %q", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return "", fmt.Errorf("URL prefix must be http or https, got %q", raw)
	}
	u.User = nil
	u.Fragment = ""
	u.RawFragment = ""
	u.RawQuery = ""
	u.Path = strings.TrimRight(u.Path, "/")
	if u.Path == "" {
		return "", fmt.Errorf("URL prefix %q needs a non-root path; use a domain rule instead", raw)
	}
	return normalizeURL(u.String()), nil
}

// urlPrefixCovers reports whether the canonical prefix covers the canonical
// exact URL or prefix, on a path-segment boundary (/v1 covers /v1/users, not
// /v10).
func urlPrefixCovers(prefix, candidate string) bool {
	p, err := url.Parse(prefix)
	if err != nil {
		return false
	}
	c, err := url.Parse(candidate)
	if err != nil {
		return false
	}
	if !strings.EqualFold(p.Scheme, c.Scheme) || !strings.EqualFold(p.Host, c.Host) {
		return false
	}
	pp := strings.TrimRight(p.Path, "/")
	cp := c.Path
	if pp == "" {
		return false
	}
	return cp == pp || strings.HasPrefix(cp, pp+"/")
}

func firstNonEmpty(vals []string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// AddProjectScopeRule inserts one rule (deduped by its unique index).
func (d *DB) AddProjectScopeRule(ctx context.Context, r *ProjectScopeRule) (*ProjectScopeRule, error) {
	if r.ProjectID <= 0 {
		return nil, errors.New("project id is required")
	}
	if err := normalizedScopeRule(r); err != nil {
		return nil, err
	}
	if covered, err := d.ProjectScopeMatchesDeny(ctx, r.ProjectID, r); err != nil {
		return nil, err
	} else if covered && r.Effect == "allow" {
		return nil, fmt.Errorf("deny rule already covers %s; deny always wins", r.Raw)
	}
	var dom, nw, val any
	if r.Domain != "" {
		dom = r.Domain
	}
	if r.Net != "" {
		nw = r.Net
	}
	if r.Value != "" {
		val = r.Value
	}
	_, err := d.ExecContext(ctx, `
INSERT INTO project_scope(project_id, kind, effect, origin, domain, net, value, raw, reason, approved_by_operator)
VALUES ($1, $2, $3, $4, $5, $6::cidr, $7, $8, NULLIF($9,''), $10)
ON CONFLICT DO NOTHING`,
		r.ProjectID, r.Kind, r.Effect, r.Origin, dom, nw, val, r.Raw, r.Reason, r.ApprovedByOperator)
	if err != nil {
		return nil, err
	}
	// Return the canonical stored row (existing or new).
	row := d.QueryRowContext(ctx, `SELECT `+scopeCols+` FROM project_scope
WHERE project_id=$1 AND kind=$2 AND effect=$3
  AND COALESCE(domain,'')=COALESCE($4,'') AND COALESCE(net::text,'')=COALESCE($5,'')
  AND COALESCE(value,'')=COALESCE($6,'')
ORDER BY id LIMIT 1`, r.ProjectID, r.Kind, r.Effect, dom, nw, val)
	got, err := scanScopeRule(row.Scan)
	if err == nil {
		return got, nil
	}
	return r, nil
}

// ProjectScopeMatchesDeny reports whether any deny rule in the project covers
// the same value as r (exact domain/net or a domain parent / containing CIDR).
func (d *DB) ProjectScopeMatchesDeny(ctx context.Context, projectID int64, r *ProjectScopeRule) (bool, error) {
	rules, err := d.ListProjectScope(ctx, projectID)
	if err != nil {
		return false, err
	}
	for _, existing := range rules {
		if existing.Effect != "deny" || !existing.ApprovedByOperator {
			continue
		}
		if scopeRuleCovers(existing, r) {
			return true, nil
		}
	}
	return false, nil
}

// scopeRuleCovers reports whether deny rule covers candidate rule/value.
func scopeRuleCovers(deny, cand *ProjectScopeRule) bool {
	switch {
	case deny.Kind == "domain" && cand.Kind == "domain":
		return cand.Domain == deny.Domain || strings.HasSuffix(cand.Domain, "."+deny.Domain)
	case (deny.Kind == "ip" || deny.Kind == "cidr") && (cand.Kind == "ip" || cand.Kind == "cidr"):
		dp, ok := parseScopePrefix(deny.Net)
		if !ok {
			return false
		}
		cp, ok := parseScopePrefix(firstNonEmpty([]string{cand.Net, cand.Raw}))
		if !ok || dp.Addr().Is4() != cp.Addr().Is4() {
			return false
		}
		return dp.Bits() <= cp.Bits() && prefixContainsPrefix(dp, cp)
	case (deny.Kind == "ip" || deny.Kind == "cidr") && cand.Kind == "domain":
		return false
	case deny.Kind == "url" && cand.Kind == "url":
		return deny.Value != "" && deny.Value == cand.Value
	case deny.Kind == "url_prefix" && (cand.Kind == "url" || cand.Kind == "url_prefix"):
		return urlPrefixCovers(deny.Value, cand.Value)
	case deny.Kind == "icp" || deny.Kind == "keyword":
		return cand.Value != "" && strings.EqualFold(cand.Value, deny.Value)
	}
	return false
}

func parseScopePrefix(s string) (netip.Prefix, bool) {
	s = strings.TrimSpace(s)
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Masked(), true
	}
	if a, err := netip.ParseAddr(s); err == nil {
		bits := 128
		if a.Is4() {
			bits = 32
		}
		return netip.PrefixFrom(a, bits), true
	}
	return netip.Prefix{}, false
}

func prefixLastAddr(p netip.Prefix) netip.Addr {
	m := p.Masked()
	b := m.Addr().AsSlice()
	hostBits := len(b)*8 - m.Bits()
	for i := len(b) - 1; i >= 0 && hostBits > 0; i-- {
		if hostBits >= 8 {
			b[i] = 0xff
			hostBits -= 8
		} else {
			b[i] |= byte((1 << hostBits) - 1)
			hostBits = 0
		}
	}
	a, _ := netip.AddrFromSlice(b)
	return a
}

func prefixContainsPrefix(outer, inner netip.Prefix) bool {
	return outer.Contains(inner.Masked().Addr()) && outer.Contains(prefixLastAddr(inner))
}

// ReplaceProjectScope replaces all scope rules for a project.
func (d *DB) ReplaceProjectScope(ctx context.Context, projectID int64, rules []*ProjectScopeRule) error {
	norm := make([]*ProjectScopeRule, 0, len(rules))
	for i := range rules {
		r := *rules[i]
		r.ProjectID = projectID
		if err := normalizedScopeRule(&r); err != nil {
			return err
		}
		norm = append(norm, &r)
	}
	return d.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM project_scope WHERE project_id=$1`, projectID); err != nil {
			return err
		}
		for _, r := range norm {
			var dom, nw, val any
			if r.Domain != "" {
				dom = r.Domain
			}
			if r.Net != "" {
				nw = r.Net
			}
			if r.Value != "" {
				val = r.Value
			}
			if _, err := tx.ExecContext(ctx, `
INSERT INTO project_scope(project_id, kind, effect, origin, domain, net, value, raw, reason, approved_by_operator)
VALUES ($1,$2,$3,$4,$5,$6::cidr,$7,$8,NULLIF($9,''),$10)
ON CONFLICT DO NOTHING`,
				projectID, r.Kind, r.Effect, r.Origin, dom, nw, val, r.Raw, r.Reason, r.ApprovedByOperator); err != nil {
				return err
			}
		}
		return nil
	})
}

func (d *DB) DeleteProjectScopeRule(ctx context.Context, projectID, ruleID int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM project_scope WHERE project_id=$1 AND id=$2`, projectID, ruleID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CheckProjectIP applies patched scope semantics to an IP: deny rules always
// win; otherwise the IP must be contained in an allow IP/CIDR rule.
func (d *DB) CheckProjectIP(ctx context.Context, projectID int64, ipStr string) error {
	ipStr = strings.TrimSpace(ipStr)
	if host, _, err := net.SplitHostPort(ipStr); err == nil {
		ipStr = host
	}
	ip, err := netip.ParseAddr(ipStr)
	if err != nil {
		return ErrScopeUnknown
	}
	rules, err := d.ListProjectScope(ctx, projectID)
	if err != nil {
		return err
	}
	allowed := false
	for _, r := range rules {
		if !r.ApprovedByOperator || (r.Kind != "ip" && r.Kind != "cidr") {
			continue
		}
		p, err := netip.ParsePrefix(r.Net)
		if err != nil {
			continue
		}
		if !p.Contains(ip) {
			continue
		}
		if r.Effect == "deny" {
			return ErrScopeDenied
		}
		if r.Effect == "allow" {
			allowed = true
		}
	}
	if !allowed {
		return ErrScopeUnknown
	}
	return nil
}

// CountProjectScope returns allow/deny rule counts.
func (d *DB) CountProjectScope(ctx context.Context, projectID int64) (allow, deny int, err error) {
	err = d.QueryRowContext(ctx, `SELECT
 COALESCE(COUNT(*) FILTER (WHERE effect='allow'),0),
 COALESCE(COUNT(*) FILTER (WHERE effect='deny'),0)
 FROM project_scope WHERE project_id=$1`, projectID).Scan(&allow, &deny)
	return
}

// ---------- discovery candidates ----------

const candidateCols = `id, project_id, kind, value, source, source_detail, evidence::text,
 confidence, status, decision_note, decided_at, created_at, updated_at`

func scanCandidate(scan func(...any) error) (*DiscoveryCandidate, error) {
	var c DiscoveryCandidate
	var evidence string
	var conf sql.NullInt64
	var decided sql.NullTime
	if err := scan(&c.ID, &c.ProjectID, &c.Kind, &c.Value, &c.Source, &c.SourceDetail, &evidence,
		&conf, &c.Status, &c.DecisionNote, &decided, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	if conf.Valid {
		v := int(conf.Int64)
		c.Confidence = &v
	}
	if decided.Valid {
		c.DecidedAt = &decided.Time
	}
	c.Evidence = json.RawMessage(evidence)
	if !json.Valid(c.Evidence) || len(c.Evidence) == 0 {
		c.Evidence = json.RawMessage(`{}`)
	}
	return &c, nil
}

func (d *DB) ListDiscoveryCandidates(ctx context.Context, projectID int64, status string) ([]*DiscoveryCandidate, error) {
	q := `SELECT ` + candidateCols + ` FROM project_discovery_candidates WHERE project_id=$1`
	args := []any{projectID}
	if status != "" && status != "all" {
		q += ` AND status=$2`
		args = append(args, status)
	}
	q += ` ORDER BY created_at DESC, id DESC`
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*DiscoveryCandidate{}
	for rows.Next() {
		c, err := scanCandidate(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *DB) GetDiscoveryCandidate(ctx context.Context, projectID, id int64) (*DiscoveryCandidate, error) {
	c, err := scanCandidate(d.QueryRowContext(ctx, `SELECT `+candidateCols+` FROM project_discovery_candidates WHERE project_id=$1 AND id=$2`, projectID, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// AddDiscoveryCandidate inserts or returns an existing candidate. Re-observing
// a candidate never reopens a decided one.
func (d *DB) AddDiscoveryCandidate(ctx context.Context, c *DiscoveryCandidate) (*DiscoveryCandidate, bool, error) {
	c.Kind = strings.ToLower(strings.TrimSpace(c.Kind))
	c.Value = strings.TrimSpace(c.Value)
	tmp := &ProjectScopeRule{Kind: c.Kind, Effect: "allow", Raw: c.Value, ProjectID: c.ProjectID}
	if err := normalizedScopeRule(tmp); err != nil {
		return nil, false, err
	}
	// Store the canonical value for the kind.
	c.Value = firstNonEmpty([]string{tmp.Domain, tmp.Net, tmp.Value, tmp.Raw})
	if c.Source == "" {
		c.Source = "manual"
	}
	if len(c.Evidence) == 0 || !json.Valid(c.Evidence) {
		c.Evidence = json.RawMessage(`{}`)
	}
	var conf any
	if c.Confidence != nil {
		conf = *c.Confidence
	}
	var id int64
	var inserted bool
	err := d.QueryRowContext(ctx, `
INSERT INTO project_discovery_candidates(project_id, kind, value, source, source_detail, evidence, confidence)
VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7)
ON CONFLICT (project_id, kind, value) DO UPDATE
  SET source_detail = CASE WHEN project_discovery_candidates.status='pending' THEN EXCLUDED.source_detail ELSE project_discovery_candidates.source_detail END,
      evidence = CASE WHEN project_discovery_candidates.status='pending' THEN EXCLUDED.evidence ELSE project_discovery_candidates.evidence END,
      confidence = CASE WHEN project_discovery_candidates.status='pending' THEN COALESCE(EXCLUDED.confidence, project_discovery_candidates.confidence) ELSE project_discovery_candidates.confidence END,
      updated_at = now()
RETURNING id, (xmax = 0)`,
		c.ProjectID, c.Kind, c.Value, c.Source, c.SourceDetail, string(c.Evidence), conf).Scan(&id, &inserted)
	if err != nil {
		return nil, false, err
	}
	got, err := d.GetDiscoveryCandidate(ctx, c.ProjectID, id)
	return got, inserted, err
}

// DecideDiscoveryCandidate approves (adds allow scope + marks approved) or
// rejects a pending candidate. Deny rules always win over approval.
func (d *DB) DecideDiscoveryCandidate(ctx context.Context, projectID, id int64, approve bool, note string) (*DiscoveryCandidate, error) {
	err := d.withTx(ctx, func(tx *sql.Tx) error {
		var kind, value, status string
		err := tx.QueryRowContext(ctx, `SELECT kind, value, status FROM project_discovery_candidates WHERE project_id=$1 AND id=$2 FOR UPDATE`, projectID, id).Scan(&kind, &value, &status)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "pending" {
			return fmt.Errorf("candidate already %s", status)
		}
		if !approve {
			if _, err := tx.ExecContext(ctx, `UPDATE project_discovery_candidates SET status='rejected', decision_note=$3, decided_at=now(), updated_at=now() WHERE project_id=$1 AND id=$2`, projectID, id, note); err != nil {
				return err
			}
			return nil
		}
		rule := &ProjectScopeRule{ProjectID: projectID, Kind: kind, Effect: "allow", Origin: "discovered", Raw: value, Reason: "discovery candidate approved", ApprovedByOperator: true}
		if err := normalizedScopeRule(rule); err != nil {
			return err
		}
		// Deny always wins: refuse the approval when a deny rule covers it.
		rows, err := tx.QueryContext(ctx, `SELECT id, project_id, kind, effect, origin, COALESCE(domain,''), COALESCE(net::text,''), COALESCE(value,''), raw, COALESCE(reason,''), approved_by_operator, created_at FROM project_scope WHERE project_id=$1 AND effect='deny'`, projectID)
		if err != nil {
			return err
		}
		var denies []*ProjectScopeRule
		for rows.Next() {
			r, err := scanScopeRule(rows.Scan)
			if err != nil {
				rows.Close()
				return err
			}
			denies = append(denies, r)
		}
		rows.Close()
		for _, deny := range denies {
			if scopeRuleCovers(deny, rule) {
				return ErrScopeDenied
			}
		}
		var dom, nw, val any
		if rule.Domain != "" {
			dom = rule.Domain
		}
		if rule.Net != "" {
			nw = rule.Net
		}
		if rule.Value != "" {
			val = rule.Value
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO project_scope(project_id, kind, effect, origin, domain, net, value, raw, reason, approved_by_operator)
VALUES ($1,$2,'allow','discovered',$3,$4::cidr,$5,$6,$7,true)
ON CONFLICT DO NOTHING`, projectID, rule.Kind, dom, nw, val, rule.Raw, "discovery candidate approved: "+note); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE project_discovery_candidates SET status='approved', decision_note=$3, decided_at=now(), updated_at=now() WHERE project_id=$1 AND id=$2`, projectID, id, note); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return d.GetDiscoveryCandidate(ctx, projectID, id)
}

// ---------- audit ----------

// AddProjectAudit writes an audit row. projectID may be nil for system actions.
func (d *DB) AddProjectAudit(ctx context.Context, projectID *int64, actor, action, target string, detail any) error {
	if actor == "" {
		actor = "operator"
	}
	raw := []byte(`{}`)
	if detail != nil {
		if b, err := json.Marshal(detail); err == nil && json.Valid(b) {
			raw = b
		}
	}
	_, err := d.ExecContext(ctx, `INSERT INTO project_audit(project_id, actor, action, target, detail) VALUES ($1,$2,$3,$4,$5::jsonb)`,
		projectID, actor, action, target, string(raw))
	return err
}

func (d *DB) ListProjectAudit(ctx context.Context, projectID int64, limit int) ([]*ProjectAudit, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := d.QueryContext(ctx, `SELECT id, project_id, actor, action, target, detail::text, created_at
FROM project_audit WHERE project_id=$1 ORDER BY created_at DESC, id DESC LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ProjectAudit{}
	for rows.Next() {
		var a ProjectAudit
		var pid sql.NullInt64
		var detail string
		if err := rows.Scan(&a.ID, &pid, &a.Actor, &a.Action, &a.Target, &detail, &a.CreatedAt); err != nil {
			return nil, err
		}
		if pid.Valid {
			a.ProjectID = &pid.Int64
		}
		a.Detail = json.RawMessage(detail)
		if !json.Valid(a.Detail) {
			a.Detail = json.RawMessage(`{}`)
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

// ListProjectTasks returns tasks attached to a project.
// TaskProjectID returns the project that owns a task. A task without a project
// returns ErrNotFound-like context so callers can surface "attach a project".
func (d *DB) TaskProjectID(ctx context.Context, taskID int64) (int64, error) {
	var pid sql.NullInt64
	err := d.QueryRowContext(ctx, `SELECT project_id FROM tasks WHERE id=$1 AND deleted_at IS NULL`, taskID).Scan(&pid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if !pid.Valid {
		return 0, errors.New("task is not attached to a project")
	}
	return pid.Int64, nil
}

func (d *DB) ListProjectTasks(ctx context.Context, projectID int64) ([]map[string]any, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, name, description, status, COALESCE(stage,'testing'), created_at
FROM tasks WHERE project_id=$1 AND deleted_at IS NULL ORDER BY created_at DESC LIMIT 200`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var name, desc, status, stage string
		var created time.Time
		if err := rows.Scan(&id, &name, &desc, &status, &stage, &created); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "name": name, "description": desc, "status": status, "stage": stage, "created_at": created})
	}
	return out, rows.Err()
}

// ProjectReportData aggregates counts for the project-level report.
type ProjectReportData struct {
	Project        *Project
	ScopeAllow     int
	ScopeDeny      int
	Candidates     map[string]int
	Tasks          []map[string]any
	Findings       []map[string]any
	Interactions   int
	ShellSessions  int
	PinnedEvidence int
	Audit          []*ProjectAudit
}

// ProjectReport aggregates project facts without mixing in another project.
func (d *DB) ProjectReport(ctx context.Context, projectID int64) (*ProjectReportData, error) {
	p, err := d.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	rd := &ProjectReportData{Project: p, Candidates: map[string]int{}}
	rd.ScopeAllow, rd.ScopeDeny, err = d.CountProjectScope(ctx, projectID)
	if err != nil {
		return nil, err
	}
	rows, err := d.QueryContext(ctx, `SELECT status, count(*) FROM project_discovery_candidates WHERE project_id=$1 GROUP BY status`, projectID)
	if err == nil {
		for rows.Next() {
			var status string
			var n int
			if rows.Scan(&status, &n) == nil {
				rd.Candidates[status] = n
			}
		}
		rows.Close()
	}
	rd.Tasks, _ = d.ListProjectTasks(ctx, projectID)
	frows, ferr := d.QueryContext(ctx, `SELECT f.id, COALESCE(f.vulnclass,''), COALESCE(f.severity,''), COALESCE(f.status,''), COALESCE(f.task_id,0)
FROM findings f JOIN tasks t ON t.id=f.task_id WHERE t.project_id=$1 ORDER BY f.id DESC LIMIT 500`, projectID)
	if ferr == nil {
		defer frows.Close()
		for frows.Next() {
			var id, taskID int64
			var vc, sev, status string
			if frows.Scan(&id, &vc, &sev, &status, &taskID) == nil {
				rd.Findings = append(rd.Findings, map[string]any{"id": id, "vulnclass": vc, "severity": sev, "status": status, "task_id": taskID})
			}
		}
	}
	_ = d.QueryRowContext(ctx, `SELECT count(*) FROM oob_interactions WHERE project_id=$1`, projectID).Scan(&rd.Interactions)
	_ = d.QueryRowContext(ctx, `SELECT count(*) FROM oob_shell_sessions WHERE project_id=$1`, projectID).Scan(&rd.ShellSessions)
	_ = d.QueryRowContext(ctx, `SELECT count(DISTINCT b.finding_id) FROM finding_oob_bindings b
JOIN oob_interactions i ON i.id=b.interaction_id WHERE i.project_id=$1`, projectID).Scan(&rd.PinnedEvidence)
	rd.Audit, _ = d.ListProjectAudit(ctx, projectID, 50)
	return rd, nil
}
