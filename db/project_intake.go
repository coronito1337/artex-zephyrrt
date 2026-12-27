package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ProjectIntakeRun is one folder-to-task translation run.
type ProjectIntakeRun struct {
	ID         int64           `json:"id"`
	ProjectID  int64           `json:"project_id"`
	TaskID     *int64          `json:"task_id,omitempty"`
	Status     string          `json:"status"`
	Error      string          `json:"error,omitempty"`
	Model      string          `json:"model,omitempty"`
	FileCount  int             `json:"file_count"`
	TotalBytes int64           `json:"total_bytes"`
	Draft      json.RawMessage `json:"draft"`
	CreatedAt  time.Time       `json:"created_at"`
	StartedAt  *time.Time      `json:"started_at,omitempty"`
	FinishedAt *time.Time      `json:"finished_at,omitempty"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

// ProjectIntakeFile is one uploaded file of an intake run.
type ProjectIntakeFile struct {
	ID         int64     `json:"id"`
	RunID      int64     `json:"run_id"`
	RelPath    string    `json:"rel_path"`
	StoredPath string    `json:"-"`
	Size       int64     `json:"size"`
	SHA256     string    `json:"sha256,omitempty"`
	MIME       string    `json:"mime,omitempty"`
	Status     string    `json:"status"`
	TextChars  int       `json:"text_chars"`
	Error      string    `json:"error,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

const intakeRunCols = `id, project_id, task_id, status, error, model, file_count, total_bytes, draft::text, created_at, started_at, finished_at, updated_at`

func scanIntakeRun(scan func(...any) error) (*ProjectIntakeRun, error) {
	var r ProjectIntakeRun
	var taskID sql.NullInt64
	var draft string
	var started, finished sql.NullTime
	if err := scan(&r.ID, &r.ProjectID, &taskID, &r.Status, &r.Error, &r.Model,
		&r.FileCount, &r.TotalBytes, &draft, &r.CreatedAt, &started, &finished, &r.UpdatedAt); err != nil {
		return nil, err
	}
	if taskID.Valid {
		r.TaskID = &taskID.Int64
	}
	if started.Valid {
		r.StartedAt = &started.Time
	}
	if finished.Valid {
		r.FinishedAt = &finished.Time
	}
	r.Draft = json.RawMessage(draft)
	if len(r.Draft) == 0 || !json.Valid(r.Draft) {
		r.Draft = json.RawMessage(`{}`)
	}
	return &r, nil
}

// CreateProjectIntakeRun starts one intake run. A project may have only one
// uploading/queued/extracting/translating run at a time; the paused task is
// only created once the draft is ready, so a failed intake never leaves a task
// behind.
func (d *DB) CreateProjectIntakeRun(ctx context.Context, projectID int64) (*ProjectIntakeRun, error) {
	var id int64
	err := d.QueryRowContext(ctx, `
INSERT INTO project_intake_runs(project_id, status)
VALUES ($1, 'uploading')
RETURNING id`, projectID).Scan(&id)
	if err != nil {
		return nil, err
	}
	return d.GetProjectIntakeRun(ctx, projectID, id)
}

func (d *DB) GetProjectIntakeRun(ctx context.Context, projectID, runID int64) (*ProjectIntakeRun, error) {
	r, err := scanIntakeRun(d.QueryRowContext(ctx, `SELECT `+intakeRunCols+` FROM project_intake_runs WHERE id=$1 AND project_id=$2`, runID, projectID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// LatestProjectIntakeRun returns the newest run of a project, or nil.
func (d *DB) LatestProjectIntakeRun(ctx context.Context, projectID int64) (*ProjectIntakeRun, error) {
	r, err := scanIntakeRun(d.QueryRowContext(ctx, `SELECT `+intakeRunCols+` FROM project_intake_runs WHERE project_id=$1 ORDER BY id DESC LIMIT 1`, projectID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

func (d *DB) ListProjectIntakeFiles(ctx context.Context, runID int64) ([]ProjectIntakeFile, error) {
	rows, err := d.QueryContext(ctx, `
SELECT id, run_id, rel_path, stored_path, size, sha256, mime, status, text_chars, error, created_at
FROM project_intake_files WHERE run_id=$1 ORDER BY id`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProjectIntakeFile{}
	for rows.Next() {
		var f ProjectIntakeFile
		if err := rows.Scan(&f.ID, &f.RunID, &f.RelPath, &f.StoredPath, &f.Size, &f.SHA256, &f.MIME,
			&f.Status, &f.TextChars, &f.Error, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (d *DB) AddProjectIntakeFile(ctx context.Context, runID int64, relPath, storedPath string, size int64, sha256, mime string) (*ProjectIntakeFile, error) {
	var id int64
	err := d.QueryRowContext(ctx, `
INSERT INTO project_intake_files(run_id, rel_path, stored_path, size, sha256, mime, status)
VALUES ($1,$2,$3,$4,$5,$6,'stored')
ON CONFLICT (run_id, rel_path) DO UPDATE
SET stored_path = EXCLUDED.stored_path,
    size = EXCLUDED.size,
    sha256 = EXCLUDED.sha256,
    mime = EXCLUDED.mime,
    status = 'stored',
    text_chars = 0,
    error = ''
RETURNING id`, runID, relPath, storedPath, size, sha256, mime).Scan(&id)
	if err != nil {
		return nil, err
	}
	var f ProjectIntakeFile
	err = d.QueryRowContext(ctx, `
SELECT id, run_id, rel_path, stored_path, size, sha256, mime, status, text_chars, error, created_at
FROM project_intake_files WHERE id=$1`, id).Scan(&f.ID, &f.RunID, &f.RelPath, &f.StoredPath, &f.Size,
		&f.SHA256, &f.MIME, &f.Status, &f.TextChars, &f.Error, &f.CreatedAt)
	return &f, err
}

func (d *DB) UpdateProjectIntakeFile(ctx context.Context, id int64, status string, textChars int, errText string) error {
	_, err := d.ExecContext(ctx, `UPDATE project_intake_files SET status=$2, text_chars=$3, error=$4 WHERE id=$1`, id, status, textChars, errText)
	return err
}

func (d *DB) SetProjectIntakeStatus(ctx context.Context, runID int64, status, errText string) error {
	_, err := d.ExecContext(ctx, `
UPDATE project_intake_runs SET status=$2, error=$3, updated_at=now(),
    started_at=CASE WHEN $2 IN ('extracting','translating') AND started_at IS NULL THEN now() ELSE started_at END,
    finished_at=CASE WHEN $2 IN ('ready','failed','cancelled') THEN now() ELSE finished_at END
WHERE id=$1`, runID, status, errText)
	return err
}

// DeleteProjectIntakeRun removes an unfinished run and its file rows. A ready
// run is kept: its draft is the audit trail of the generated task.
func (d *DB) DeleteProjectIntakeRun(ctx context.Context, projectID, runID int64) error {
	_, err := d.ExecContext(ctx, `
DELETE FROM project_intake_runs
WHERE id=$1 AND project_id=$2 AND status IN ('uploading','queued','extracting','translating','failed','cancelled')`, runID, projectID)
	return err
}

// ClearProjectIntakeTask detaches a discarded task from an intake run so a
// retry can generate a fresh paused task.
func (d *DB) ClearProjectIntakeTask(ctx context.Context, runID int64) error {
	_, err := d.ExecContext(ctx, `UPDATE project_intake_runs SET task_id=NULL, updated_at=now() WHERE id=$1`, runID)
	return err
}

// SetProjectIntakeReady records the generated paused task and the draft in one
// update, so a run can never be "ready" without its task link.
func (d *DB) SetProjectIntakeReady(ctx context.Context, runID, taskID int64, draft json.RawMessage) error {
	if len(draft) == 0 || !json.Valid(draft) {
		draft = json.RawMessage(`{}`)
	}
	res, err := d.ExecContext(ctx, `
UPDATE project_intake_runs
SET task_id=$2, draft=$3::jsonb, status='ready', error='', model='', updated_at=now(), finished_at=now()
WHERE id=$1`, runID, taskID, string(draft))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("intake run %d not found", runID)
	}
	return nil
}
