package db

import (
	"database/sql"
	"errors"
	"strings"
)

// =====================================================================
// Company entity layer
//
// Companies are a grouping/filter only. They own no scope, assets, tasks or
// credentials: those belong to projects, the isolation boundary. A company
// delete merely clears projects.company_id (ON DELETE SET NULL).
// =====================================================================

// Company is a row in the companies table. ProjectCount and AssetCount are
// derived through projects when listing companies.
type Company struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	NKey         string  `json:"nkey"`
	Logo         *string `json:"logo,omitempty"`
	CreatedAt    string  `json:"created_at"`
	UpdatedAt    string  `json:"updated_at"`
	ProjectCount int     `json:"project_count,omitempty"`
	AssetCount   int     `json:"asset_count,omitempty"`
}

// CompanyStore operates on the companies table.
type CompanyStore struct{ db *DB }

var (
	ErrCompanyNameConflict = errors.New("company name already exists")
	ErrCompanyNotFound     = errors.New("company not found")
)

// Companies returns the company store.
func (d *DB) Companies() *CompanyStore { return &CompanyStore{db: d} }

// companyNKey normalises a company name: lowercase + trim + collapse whitespace.
func companyNKey(name string) string {
	return strings.Join(strings.Fields(strings.ToLower(name)), " ")
}

// UpsertCompany creates or updates a company by name. Returns the id and whether
// a new row was created.
func (s *CompanyStore) UpsertCompany(name, logo string) (id int64, created bool, err error) {
	nkey := companyNKey(name)
	if nkey == "" {
		return 0, false, errors.New("company name is required")
	}
	var logoVal any
	if logo != "" {
		logoVal = logo
	}
	err = s.db.QueryRow(`
INSERT INTO companies(name, nkey, logo)
VALUES ($1, $2, $3)
ON CONFLICT (nkey) DO UPDATE SET
    name = EXCLUDED.name,
    logo = COALESCE(EXCLUDED.logo, companies.logo),
    updated_at = now()
RETURNING id, (xmax = 0)`, name, nkey, logoVal).Scan(&id, &created)
	return
}

// CreateCompany inserts a company without updating an existing row.
func (s *CompanyStore) CreateCompany(name, logo string) (int64, error) {
	nkey := companyNKey(name)
	if nkey == "" {
		return 0, errors.New("company name is required")
	}
	var logoVal any
	if logo != "" {
		logoVal = logo
	}
	var id int64
	err := s.db.QueryRow(`
INSERT INTO companies(name, nkey, logo)
VALUES ($1, $2, $3)
ON CONFLICT (nkey) DO NOTHING
RETURNING id`, name, nkey, logoVal).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrCompanyNameConflict
	}
	return id, err
}

// GetCompany returns one company by id (nil if not found).
func (s *CompanyStore) GetCompany(id int64) (*Company, error) {
	c := &Company{}
	err := s.db.QueryRow(`
SELECT id, name, nkey, logo, created_at::text, updated_at::text
FROM companies WHERE id = $1`, id).Scan(
		&c.ID, &c.Name, &c.NKey, &c.Logo, &c.CreatedAt, &c.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return c, err
}

// GetCompanyByName returns one company by normalized name (nil if not found).
func (s *CompanyStore) GetCompanyByName(name string) (*Company, error) {
	nkey := companyNKey(name)
	c := &Company{}
	err := s.db.QueryRow(`
SELECT id, name, nkey, logo, created_at::text, updated_at::text
FROM companies WHERE nkey = $1`, nkey).Scan(
		&c.ID, &c.Name, &c.NKey, &c.Logo, &c.CreatedAt, &c.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return c, err
}

// UpsertByName creates the company if it doesn't exist, then returns its id.
func (s *CompanyStore) UpsertByName(name string) (int64, error) {
	id, _, err := s.UpsertCompany(name, "")
	return id, err
}

// DeleteCompany deletes a company. Its projects are kept and become ungrouped
// (projects.company_id ON DELETE SET NULL); no project scope/assets are touched.
func (s *CompanyStore) DeleteCompany(id int64) error {
	res, err := s.db.Exec(`DELETE FROM companies WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrCompanyNotFound
	}
	return nil
}

// ListCompanies returns all companies ordered by name with derived project and
// asset counts. Counts come through projects only. Scope is the legacy view of
// each company's default project and is kept for older API clients; new UI
// reads project scope directly.
func (s *CompanyStore) ListCompanies() ([]*CompanyWithScope, error) {
	rows, err := s.db.Query(`
SELECT c.id, c.name, c.nkey, c.logo, c.created_at::text, c.updated_at::text,
       (SELECT count(*) FROM projects p WHERE p.company_id = c.id) AS project_count,
       (SELECT count(*) FROM assets a JOIN projects p ON p.id = a.project_id WHERE p.company_id = c.id) AS asset_count
FROM companies c
ORDER BY c.name, c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []*CompanyWithScope{}
	for rows.Next() {
		c := &CompanyWithScope{}
		if err := rows.Scan(&c.ID, &c.Name, &c.NKey, &c.Logo,
			&c.CreatedAt, &c.UpdatedAt, &c.ProjectCount, &c.AssetCount); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, c := range out {
		scope, err := s.GetScope(c.ID)
		if err != nil {
			return nil, err
		}
		c.Scope = scope
	}
	return out, nil
}
