package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// =====================================================================
// Legacy company-scope compatibility layer
//
// Companies no longer own scope. Project scope is the only live scope and the
// project is the isolation boundary. These methods exist so older call sites
// and tests that speak in terms of a "company scope" keep working: they read
// and write the scope of that company's default project (slug company-<id>).
//
// They are intentionally thin. New code must use the project scope API in
// projects.go; nothing in the agent or the UI should call this file.
// =====================================================================

// ScopeRule is the legacy company scope view, backed by a project's scope.
type ScopeRule struct {
	ID                 int64  `json:"id"`
	CompanyID          int64  `json:"company_id"`
	ProjectID          int64  `json:"project_id"`
	Kind               string `json:"kind"`
	Effect             string `json:"effect,omitempty"`
	Origin             string `json:"origin,omitempty"`
	Domain             string `json:"domain,omitempty"`
	Net                string `json:"net,omitempty"`
	Value              string `json:"value,omitempty"`
	Raw                string `json:"raw"`
	Reason             string `json:"reason,omitempty"`
	ApprovedByOperator bool   `json:"approved_by_operator"`
}

// CompanyWithScope is the legacy list shape: company plus its default project
// scope (an empty slice when the company has no default project yet).
type CompanyWithScope struct {
	Company
	Scope []ScopeRule `json:"scope"`
}

// companyScopeMutationLock is the legacy advisory lock key, still used by the
// compatibility path so older call sites keep their serialization.
const companyScopeMutationLock int64 = 7337741003

// lockCompanyScopeMutation takes the legacy scope-mutation advisory lock.
func lockCompanyScopeMutation(tx *sql.Tx) error {
	if tx == nil {
		return nil
	}
	_, err := tx.Exec(`SELECT pg_advisory_xact_lock($1)`, companyScopeMutationLock)
	return err
}

const (
	MaxCompanyScopeRawRunes   = MaxProjectScopeRawRunes
	MaxCompanyScopeValueRunes = MaxProjectScopeValueRunes
)

// CompanyScopeValidationError identifies a client-correctable legacy scope
// error. Project scope returns ProjectScopeValidationError; both are accepted.
type CompanyScopeValidationError struct{ Message string }

func (e *CompanyScopeValidationError) Error() string { return e.Message }

// ValidateCompanyScopeInputBounds is the legacy alias for project validation.
func ValidateCompanyScopeInputBounds(inputs []ScopeInput) error {
	if err := ValidateProjectScopeInputBounds(inputs); err != nil {
		return &CompanyScopeValidationError{Message: err.Error()}
	}
	return nil
}

// ensureCompanyExistsTx returns ErrCompanyNotFound when the company is absent.
func ensureCompanyExistsTx(q scopeQuerier, companyID int64) error {
	var one int
	err := q.QueryRow(`SELECT 1 FROM companies WHERE id = $1`, companyID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrCompanyNotFound
	}
	return err
}

// companyDefaultProject returns (creating on demand) the project that holds a
// company's legacy scope. Slug is deterministic so repeated calls converge.
func (s *CompanyStore) companyDefaultProject(companyID int64, create bool) (int64, error) {
	var pid int64
	slug := fmt.Sprintf("company-%d", companyID)
	err := s.db.QueryRow(`SELECT id FROM projects WHERE company_id=$1 AND slug=$2 ORDER BY id LIMIT 1`, companyID, slug).Scan(&pid)
	if err == nil {
		return pid, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if !create {
		return 0, nil
	}
	err = s.db.QueryRow(`
INSERT INTO projects(company_id, name, slug, description, engagement_mode, engagement_stage)
VALUES ($1, $2, $3, 'Holds the scope of a company created before scope moved to projects.', 'grey_box', 'testing')
ON CONFLICT DO NOTHING
RETURNING id`, companyID, fmt.Sprintf("Company %d scope", companyID), slug).Scan(&pid)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.db.QueryRow(`SELECT id FROM projects WHERE company_id=$1 AND slug=$2 ORDER BY id LIMIT 1`, companyID, slug).Scan(&pid)
	}
	return pid, err
}

// GetScope returns the legacy company scope as the default project's rules.
func (s *CompanyStore) GetScope(companyID int64) ([]ScopeRule, error) {
	pid, err := s.companyDefaultProject(companyID, false)
	if err != nil {
		return nil, err
	}
	if pid == 0 {
		return []ScopeRule{}, nil
	}
	rules, err := s.db.ListProjectScope(context.Background(), pid)
	if err != nil {
		return nil, err
	}
	out := make([]ScopeRule, 0, len(rules))
	for _, r := range rules {
		out = append(out, ScopeRule{
			ID: r.ID, CompanyID: companyID, ProjectID: pid, Kind: r.Kind,
			Effect: r.Effect, Origin: r.Origin,
			Domain: r.Domain, Net: r.Net, Value: r.Value, Raw: r.Raw,
			Reason: r.Reason, ApprovedByOperator: r.ApprovedByOperator,
		})
	}
	return out, nil
}

// insertLegacyScopeRules writes parsed rules into one project inside tx.
func insertLegacyScopeRules(tx *sql.Tx, projectID int64, rules []ParsedScope, reason string, approved bool) (added, skipped int, err error) {
	ctx := context.Background()
	for _, rule := range rules {
		var dom, nw, val any
		switch rule.Kind {
		case "domain":
			dom = rule.Domain
		case "ip", "cidr":
			nw = rule.Net
		case "icp", "keyword":
			val = rule.Value
		default:
			return added, skipped, fmt.Errorf("unsupported scope kind %q", rule.Kind)
		}
		origin := "discovered"
		if approved {
			origin = "operator"
		}
		res, err := tx.ExecContext(ctx, `
INSERT INTO project_scope(project_id, kind, effect, origin, domain, net, value, raw, reason, approved_by_operator)
VALUES ($1, $2, 'allow', $3, $4, $5::cidr, $6, $7, NULLIF($8,''), $9)
ON CONFLICT DO NOTHING`,
			projectID, rule.Kind, origin, dom, nw, val, rule.Raw, reason, approved)
		if err != nil {
			return added, skipped, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
			continue
		}
		// An operator write of an agent-discovered rule approves the existing row
		// and counts as an addition; an agent write never clears an approval.
		if approved {
			up, err := tx.ExecContext(ctx, `
UPDATE project_scope SET approved_by_operator = TRUE
WHERE project_id=$1 AND kind=$2 AND effect='allow'
  AND COALESCE(domain,'')=COALESCE($3,'') AND COALESCE(net::text,'')=COALESCE($4,'')
  AND COALESCE(value,'')=COALESCE($5,'') AND NOT approved_by_operator`,
				projectID, rule.Kind, dom, nw, val)
			if err != nil {
				return added, skipped, err
			}
			if n, _ := up.RowsAffected(); n > 0 {
				added++
				continue
			}
		}
		skipped++
	}
	return added, skipped, nil
}

// insertScopeRuleTx is the legacy single-rule insert. It writes into the
// company's default project, the compatibility home of company-era scope.
func insertScopeRuleTx(tx *sql.Tx, companyID int64, rule ParsedScope, reason string, approved bool) (bool, error) {
	var pid int64
	slug := fmt.Sprintf("company-%d", companyID)
	err := tx.QueryRow(`SELECT id FROM projects WHERE company_id=$1 AND slug=$2 ORDER BY id LIMIT 1`, companyID, slug).Scan(&pid)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRow(`
INSERT INTO projects(company_id, name, slug, description, engagement_mode, engagement_stage)
VALUES ($1, $2, $3, 'Holds the scope of a company created before scope moved to projects.', 'grey_box', 'testing')
ON CONFLICT DO NOTHING
RETURNING id`, companyID, fmt.Sprintf("Company %d scope", companyID), slug).Scan(&pid)
		if errors.Is(err, sql.ErrNoRows) {
			err = tx.QueryRow(`SELECT id FROM projects WHERE company_id=$1 AND slug=$2 ORDER BY id LIMIT 1`, companyID, slug).Scan(&pid)
		}
	}
	if err != nil {
		return false, err
	}
	added, _, err := insertLegacyScopeRules(tx, pid, []ParsedScope{rule}, reason, approved)
	return added > 0, err
}

// CreateCompanyWithScope creates a company and stores its initial scope in the
// company's default project.
func (s *CompanyStore) CreateCompanyWithScope(name, logo string, inputs []ScopeInput, reason string, approved bool) (
	id int64, added, skipped, invalid int, validationErrors []string, err error,
) {
	if err := ValidateProjectScopeInputBounds(inputs); err != nil {
		return 0, 0, 0, 0, nil, &CompanyScopeValidationError{Message: err.Error()}
	}
	rules, invalid, validationErrors := parseScopeInputs(inputs)
	if err := validateParsedScopeBounds(rules); err != nil {
		return 0, 0, 0, invalid, validationErrors, &CompanyScopeValidationError{Message: err.Error()}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, 0, invalid, validationErrors, err
	}
	defer tx.Rollback() //nolint:errcheck

	nkey := companyNKey(name)
	if nkey == "" {
		return 0, 0, 0, invalid, validationErrors, errors.New("company name is required")
	}
	var logoVal any
	if logo != "" {
		logoVal = logo
	}
	if err := tx.QueryRow(`
INSERT INTO companies(name, nkey, logo)
VALUES ($1, $2, $3)
ON CONFLICT (nkey) DO NOTHING
RETURNING id`, name, nkey, logoVal).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, 0, 0, invalid, validationErrors, ErrCompanyNameConflict
		}
		return 0, 0, 0, invalid, validationErrors, err
	}

	var pid int64
	if err := tx.QueryRow(`
INSERT INTO projects(company_id, name, slug, description, engagement_mode, engagement_stage)
VALUES ($1, $2, $3, 'Holds the scope of a company created before scope moved to projects.', 'grey_box', 'testing')
ON CONFLICT DO NOTHING
RETURNING id`, id, fmt.Sprintf("Company %d scope", id), fmt.Sprintf("company-%d", id)).Scan(&pid); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			if err := tx.QueryRow(`SELECT id FROM projects WHERE company_id=$1 AND slug=$2 ORDER BY id LIMIT 1`, id, fmt.Sprintf("company-%d", id)).Scan(&pid); err != nil {
				return 0, 0, 0, invalid, validationErrors, err
			}
		} else {
			return 0, 0, 0, invalid, validationErrors, err
		}
	}

	add, skip, err := insertLegacyScopeRules(tx, pid, rules, reason, approved)
	if err != nil {
		return 0, 0, 0, invalid, validationErrors, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, 0, invalid, validationErrors, err
	}
	return id, add, skip, invalid, validationErrors, nil
}

// AddScope parses and inserts lines into the company's default project scope.
func (s *CompanyStore) AddScope(companyID int64, lines []string, reason string, approved bool) (added, skipped, invalid int, errors []string) {
	inputs := make([]ScopeInput, 0, len(lines))
	for _, line := range lines {
		inputs = append(inputs, ScopeInput{Value: line})
	}
	return s.AddScopeInputs(companyID, inputs, reason, approved)
}

// AddScopeInputs inserts structured rules into the company's default project.
func (s *CompanyStore) AddScopeInputs(companyID int64, inputs []ScopeInput, reason string, approved bool) (added, skipped, invalid int, errors []string) {
	added, skipped, invalid, validationErrors, err := s.AddScopeInputsChecked(companyID, inputs, reason, approved)
	if err != nil {
		validationErrors = append(validationErrors, err.Error())
	}
	return added, skipped, invalid, validationErrors
}

// AddScopeInputsChecked separates validation from storage errors.
func (s *CompanyStore) AddScopeInputsChecked(companyID int64, inputs []ScopeInput, reason string, approved bool) (
	added, skipped, invalid int, validationErrors []string, err error,
) {
	if err := ValidateProjectScopeInputBounds(inputs); err != nil {
		return 0, 0, 0, nil, &CompanyScopeValidationError{Message: err.Error()}
	}
	rules, invalid, validationErrors := parseScopeInputs(inputs)
	if err := validateParsedScopeBounds(rules); err != nil {
		return 0, 0, invalid, validationErrors, &CompanyScopeValidationError{Message: err.Error()}
	}
	if err := ensureCompanyExistsTx(s.db, companyID); err != nil {
		return 0, 0, invalid, validationErrors, err
	}
	pid, err := s.companyDefaultProject(companyID, true)
	if err != nil {
		return 0, 0, invalid, validationErrors, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, invalid, validationErrors, err
	}
	defer tx.Rollback() //nolint:errcheck
	added, skipped, err = insertLegacyScopeRules(tx, pid, rules, reason, approved)
	if err != nil {
		return 0, 0, invalid, validationErrors, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, invalid, validationErrors, err
	}
	return added, skipped, invalid, validationErrors, nil
}

// UpdateScope replaces the company's default project scope.
func (s *CompanyStore) UpdateScope(companyID int64, lines []string, reason string, approved bool) (added, invalid int, errs []string) {
	inputs := make([]ScopeInput, 0, len(lines))
	for _, line := range lines {
		inputs = append(inputs, ScopeInput{Value: line})
	}
	return s.UpdateScopeInputs(companyID, inputs, reason, approved)
}

func (s *CompanyStore) UpdateScopeInputs(companyID int64, inputs []ScopeInput, reason string, approved bool) (added, invalid int, errs []string) {
	added, invalid, validationErrors, err := s.UpdateScopeInputsChecked(companyID, inputs, reason, approved)
	if err != nil {
		validationErrors = append(validationErrors, err.Error())
	}
	return added, invalid, validationErrors
}

// UpdateScopeInputsChecked replaces all rules while separating validation errors.
func (s *CompanyStore) UpdateScopeInputsChecked(companyID int64, inputs []ScopeInput, reason string, approved bool) (
	added, invalid int, validationErrors []string, err error,
) {
	if err := ValidateProjectScopeInputBounds(inputs); err != nil {
		return 0, 0, nil, &CompanyScopeValidationError{Message: err.Error()}
	}
	rules, invalid, errs := parseScopeInputs(inputs)
	if invalid > 0 {
		return 0, invalid, errs, &CompanyScopeValidationError{Message: fmt.Sprintf(
			"company scope contains %d invalid rules; the existing scope was not overwritten", invalid,
		)}
	}
	if err := validateParsedScopeBounds(rules); err != nil {
		return 0, invalid, errs, &CompanyScopeValidationError{Message: err.Error()}
	}
	if err := ensureCompanyExistsTx(s.db, companyID); err != nil {
		return 0, invalid, errs, err
	}
	pid, err := s.companyDefaultProject(companyID, true)
	if err != nil {
		return 0, invalid, errs, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, invalid, errs, err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec(`DELETE FROM project_scope WHERE project_id = $1`, pid); err != nil {
		return 0, invalid, errs, err
	}
	added, _, err = insertLegacyScopeRules(tx, pid, rules, reason, approved)
	if err != nil {
		return 0, invalid, errs, err
	}
	if err := tx.Commit(); err != nil {
		return 0, invalid, errs, err
	}
	return added, invalid, errs, nil
}

// DeleteCompanyWithAssets deletes a company and optionally the assets of its
// projects. Projects themselves survive (company_id becomes NULL).
func (s *CompanyStore) DeleteCompanyWithAssets(id int64, deleteAssets bool) (assetsDeleted int64, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck
	if deleteAssets {
		res, err := tx.Exec(`DELETE FROM assets WHERE project_id IN (SELECT id FROM projects WHERE company_id = $1)`, id)
		if err != nil {
			return 0, err
		}
		assetsDeleted, _ = res.RowsAffected()
	}
	res, err := tx.Exec(`DELETE FROM companies WHERE id = $1`, id)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, ErrCompanyNotFound
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return assetsDeleted, nil
}

// RecomputeAttribution is a no-op: project ownership is resolved live, so there
// is no stored company attribution to rebuild.
func (s *CompanyStore) RecomputeAttribution() error { return nil }

// MalformedIPAssetWarning reports assets whose ip field is not an address and
// therefore cannot match IP/CIDR scope rules.
func (s *CompanyStore) MalformedIPAssetWarning() (string, error) {
	rows, err := s.db.Query(`
SELECT id, ip, count(*) OVER () AS total
FROM assets
WHERE ip IS NOT NULL AND ip <> '' AND try_inet(ip) IS NULL
  AND type IN ('ip','subdomain','service','endpoint')
ORDER BY id
LIMIT $1`, 5)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var total int
	samples := make([]string, 0, 5)
	for rows.Next() {
		var id int64
		var ip string
		if err := rows.Scan(&id, &ip, &total); err != nil {
			return "", err
		}
		samples = append(samples, fmt.Sprintf("#%d %s", id, ip))
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if total == 0 {
		return "", nil
	}
	return malformedIPAssetWarningText(total, samples), nil
}

func malformedIPAssetWarningText(total int, samples []string) string {
	warning := fmt.Sprintf(
		"%d assets have an ip field that is not a valid IP; skipped for IP/CIDR scope matching (these assets will not be attributed to a company by subnet rules): %s",
		total, strings.Join(samples, ", "),
	)
	if total > len(samples) {
		warning += fmt.Sprintf(" and %d more", total-len(samples))
	}
	return warning
}

// ResolveCompany resolves a company by matching the live project scope of its
// projects. It exists only for legacy callers; asset ownership itself is no
// longer attributed by company scope.
func (s *CompanyStore) ResolveCompany(rootDomain, ipStr string) (*int64, error) {
	return s.ResolveCompanyWithICP(rootDomain, ipStr, "")
}

func (s *CompanyStore) ResolveCompanyWithICP(rootDomain, ipStr, icp string) (*int64, error) {
	domain := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(rootDomain)), ".")
	icpNorm := NormalizeICP(icp)
	var cid int64
	err := s.db.QueryRow(`
SELECT p.company_id
FROM project_scope ps
JOIN projects p ON p.id = ps.project_id
WHERE ps.effect = 'allow' AND ps.approved_by_operator AND p.company_id IS NOT NULL
  AND (
    ($1 <> '' AND ps.kind = 'domain' AND ($1 = ps.domain OR $1 LIKE '%.' || ps.domain))
    OR ($2 <> '' AND ps.kind IN ('ip','cidr') AND try_inet($2) <<= ps.net)
    OR ($3 <> '' AND ps.kind = 'icp' AND $3 = lower(ps.value))
  )
ORDER BY p.company_id, ps.id
LIMIT 1`, domain, ipStr, icpNorm).Scan(&cid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &cid, nil
}
