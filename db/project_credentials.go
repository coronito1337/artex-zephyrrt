package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ProjectCredential is a test account defined once per project. It is distinct
// from task_credentials: project accounts describe the engagement's shared
// test identities, while task credentials record what one task discovered or
// was given at creation. Passwords are encrypted at rest and masked by the API.
type ProjectCredential struct {
	ID        int64     `json:"id"`
	ProjectID int64     `json:"project_id"`
	Domain    string    `json:"domain"`
	Username  string    `json:"username"`
	Password  string    `json:"password"`
	Source    string    `json:"source"` // "user" | "agent" | "intake"
	Status    string    `json:"status"` // "pending" | "approved"
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ProjectCredentialInput is one upsert of a project account.
type ProjectCredentialInput struct {
	Domain   string
	Username string
	Password string
	Source   string
	Status   string
	Note     string
}

var ErrProjectCredentialInvalid = errors.New("credential domain and username are required")

func (in ProjectCredentialInput) normalize() (ProjectCredentialInput, error) {
	in.Domain = strings.TrimSpace(in.Domain)
	in.Username = strings.TrimSpace(in.Username)
	in.Password = strings.TrimSpace(in.Password)
	in.Note = strings.TrimSpace(in.Note)
	if in.Source != "agent" && in.Source != "intake" {
		in.Source = "user"
	}
	if in.Status != "pending" && in.Status != "approved" {
		if in.Source == "intake" {
			in.Status = "pending"
		} else {
			in.Status = "approved"
		}
	}
	if in.Domain == "" || in.Username == "" {
		return in, ErrProjectCredentialInvalid
	}
	if in.Password == "" && in.Source == "agent" {
		return in, errors.New("agent-recorded credentials need the password that was set")
	}
	return in, nil
}

func (d *DB) UpsertProjectCredential(ctx context.Context, projectID int64, in ProjectCredentialInput) (ProjectCredential, error) {
	if projectID <= 0 {
		return ProjectCredential{}, errors.New("project id is required")
	}
	in, err := in.normalize()
	if err != nil {
		return ProjectCredential{}, err
	}
	pass, err := sealSecret(colProjCredPass, in.Password)
	if err != nil {
		return ProjectCredential{}, err
	}
	var c ProjectCredential
	err = d.QueryRowContext(ctx, `
INSERT INTO project_credentials (project_id, domain, username, password, source, status, note)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (project_id, lower(btrim(domain)), lower(btrim(username))) DO UPDATE
SET password = CASE WHEN project_credentials.status = 'approved' THEN project_credentials.password ELSE EXCLUDED.password END,
    source   = CASE WHEN project_credentials.status = 'approved' THEN project_credentials.source   ELSE EXCLUDED.source   END,
    status   = CASE WHEN project_credentials.status = 'approved' THEN 'approved'                    ELSE EXCLUDED.status   END,
    note     = CASE WHEN EXCLUDED.note = '' THEN project_credentials.note ELSE EXCLUDED.note END,
    updated_at = now()
RETURNING id, project_id, domain, username, password, source, status, note, created_at, updated_at`,
		projectID, in.Domain, in.Username, pass, in.Source, in.Status, in.Note).
		Scan(&c.ID, &c.ProjectID, &c.Domain, &c.Username, &c.Password, &c.Source, &c.Status, &c.Note, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return ProjectCredential{}, err
	}
	// RETURNING carries the stored ciphertext, which is the old secret when an
	// approved row was left untouched by this upsert.
	if stored, derr := openSecret(colProjCredPass, c.Password); derr == nil {
		c.Password = stored
	}
	return c, nil
}

func (d *DB) ProjectCredentials(ctx context.Context, projectID int64) ([]ProjectCredential, error) {
	rows, err := d.QueryContext(ctx, `
SELECT id, project_id, domain, username, password, source, status, note, created_at, updated_at
FROM project_credentials WHERE project_id = $1 AND status = 'approved' ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanProjectCredentials(rows)
}

// ProjectCredentialProposals lists credentials extracted from intake documents
// that still need operator approval.
func (d *DB) ProjectCredentialProposals(ctx context.Context, projectID int64) ([]ProjectCredential, error) {
	rows, err := d.QueryContext(ctx, `
SELECT id, project_id, domain, username, password, source, status, note, created_at, updated_at
FROM project_credentials WHERE project_id = $1 AND status = 'pending' ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanProjectCredentials(rows)
}

func scanProjectCredentials(rows *sql.Rows) ([]ProjectCredential, error) {
	var out []ProjectCredential
	for rows.Next() {
		var c ProjectCredential
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Domain, &c.Username, &c.Password, &c.Source, &c.Status, &c.Note, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		pass, err := openSecret(colProjCredPass, c.Password)
		if err != nil {
			return nil, err
		}
		c.Password = pass
		out = append(out, c)
	}
	return out, rows.Err()
}

// ApproveProjectCredential promotes one pending proposal to a live project
// credential.
func (d *DB) ApproveProjectCredential(ctx context.Context, projectID, id int64) error {
	res, err := d.ExecContext(ctx, `UPDATE project_credentials SET status='approved', updated_at=now() WHERE id=$1 AND project_id=$2`, id, projectID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) DeleteProjectCredential(ctx context.Context, projectID, id int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM project_credentials WHERE id=$1 AND project_id=$2`, id, projectID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// TaskProjectCredentials returns the task's project accounts. Agent tools may
// use these as the engagement's shared test identities.
func (d *DB) TaskProjectCredentials(ctx context.Context, taskID int64) ([]ProjectCredential, error) {
	var projectID int64
	if err := d.QueryRowContext(ctx, `SELECT project_id FROM tasks WHERE id=$1`, taskID).Scan(&projectID); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return d.ProjectCredentials(ctx, projectID)
}

func (s *ExplorationStore) ProjectCredentials(taskID int64) ([]ProjectCredential, error) {
	return s.db.TaskProjectCredentials(context.Background(), taskID)
}
