package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// BountyReport is the platform-facing report for one finding. The finding keeps
// the engine evidence and its pentest report; this row carries the submission
// status, platform ids and payout link.
type BountyReport struct {
	ID               int64           `json:"id"`
	ProgramID        int64           `json:"program_id"`
	FindingID        *int64          `json:"finding_id,omitempty"`
	TaskID           *int64          `json:"task_id,omitempty"`
	Status           string          `json:"status"`
	Title            string          `json:"title"`
	Severity         string          `json:"severity"`
	CVSSVector       string          `json:"cvss_vector"`
	CVSSScore        *float64        `json:"cvss_score,omitempty"`
	CWE              string          `json:"cwe"`
	Asset            string          `json:"asset"`
	BodyMD           string          `json:"body_md"`
	ImpactMD         string          `json:"impact_md"`
	PlatformFields   json.RawMessage `json:"platform_fields"`
	PlatformReportID string          `json:"platform_report_id"`
	PlatformURL      string          `json:"platform_url"`
	SubmittedAt      *time.Time      `json:"submitted_at,omitempty"`
	TriagedAt        *time.Time      `json:"triaged_at,omitempty"`
	ResolvedAt       *time.Time      `json:"resolved_at,omitempty"`
	DuplicateOf      string          `json:"duplicate_of"`
	Notes            string          `json:"notes"`
	CreatedBy        *int64          `json:"created_by,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
	Payouts          []*BountyPayout `json:"payouts,omitempty"`
}

type BountyPayout struct {
	ID        int64      `json:"id"`
	ReportID  int64      `json:"report_id"`
	Amount    float64    `json:"amount"`
	Bonus     float64    `json:"bonus"`
	Currency  string     `json:"currency"`
	AwardedAt *time.Time `json:"awarded_at,omitempty"`
	Source    string     `json:"source"`
	CreatedAt time.Time  `json:"created_at"`
}

const bountyReportCols = `id, program_id, finding_id, task_id, status, title, severity, cvss_vector, cvss_score,
 cwe, asset, body_md, impact_md, platform_fields::text, platform_report_id, platform_url, submitted_at,
 triaged_at, resolved_at, duplicate_of, notes, created_by, created_at, updated_at`

func scanBountyReport(scan func(...any) error) (*BountyReport, error) {
	var r BountyReport
	var findingID, taskID, createdBy sql.NullInt64
	var score sql.NullFloat64
	var fields string
	var submitted, triaged, resolved sql.NullTime
	if err := scan(&r.ID, &r.ProgramID, &findingID, &taskID, &r.Status, &r.Title, &r.Severity, &r.CVSSVector,
		&score, &r.CWE, &r.Asset, &r.BodyMD, &r.ImpactMD, &fields, &r.PlatformReportID, &r.PlatformURL,
		&submitted, &triaged, &resolved, &r.DuplicateOf, &r.Notes, &createdBy, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return nil, err
	}
	if findingID.Valid {
		r.FindingID = &findingID.Int64
	}
	if taskID.Valid {
		r.TaskID = &taskID.Int64
	}
	if createdBy.Valid {
		r.CreatedBy = &createdBy.Int64
	}
	if score.Valid {
		r.CVSSScore = &score.Float64
	}
	if submitted.Valid {
		r.SubmittedAt = &submitted.Time
	}
	if triaged.Valid {
		r.TriagedAt = &triaged.Time
	}
	if resolved.Valid {
		r.ResolvedAt = &resolved.Time
	}
	r.PlatformFields = json.RawMessage(fields)
	if len(r.PlatformFields) == 0 || !json.Valid(r.PlatformFields) {
		r.PlatformFields = json.RawMessage(`{}`)
	}
	return &r, nil
}

func (d *DB) ListBountyReports(ctx context.Context, programID int64) ([]*BountyReport, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+bountyReportCols+` FROM bounty_reports
WHERE program_id=$1 ORDER BY updated_at DESC, id DESC`, programID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*BountyReport{}
	for rows.Next() {
		r, err := scanBountyReport(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (d *DB) GetBountyReport(ctx context.Context, id int64) (*BountyReport, error) {
	r, err := scanBountyReport(d.QueryRowContext(ctx, `SELECT `+bountyReportCols+` FROM bounty_reports WHERE id=$1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Payouts, err = d.ListBountyPayouts(ctx, id)
	return r, err
}

// CreateBountyReportFromFinding seeds a draft from the finding and its report.
// The finding must belong to a task in the program's project.
func (d *DB) CreateBountyReportFromFinding(ctx context.Context, programID, findingID, userID int64) (*BountyReport, error) {
	var projectID int64
	if err := d.QueryRowContext(ctx, `SELECT project_id FROM bounty_programs WHERE id=$1`, programID).Scan(&projectID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var taskID int64
	var name, vulnclass, severity, report, summary string
	var assetIDs string
	err := d.QueryRowContext(ctx, `
SELECT f.task_id, COALESCE(f.name,''), COALESCE(f.vulnclass,''), COALESCE(f.severity,''), COALESCE(f.report,''),
       COALESCE(f.summary,''), COALESCE(f.asset_ids,'[]'::jsonb)::text
FROM findings f JOIN tasks t ON t.id=f.task_id
WHERE f.id=$1 AND t.project_id=$2`, findingID, projectID).Scan(&taskID, &name, &vulnclass, &severity, &report, &summary, &assetIDs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("finding is not in this program")
	}
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(name)
	if title == "" {
		title = strings.TrimSpace(vulnclass)
	}
	if title == "" {
		title = "Finding #" + fmt.Sprint(findingID)
	}
	body := report
	if strings.TrimSpace(body) == "" {
		body = summary
	}
	fields, _ := json.Marshal(map[string]any{
		"finding_name": name,
		"vulnclass":    vulnclass,
		"asset_ids":    json.RawMessage(assetIDs),
	})
	row := d.QueryRowContext(ctx, `
INSERT INTO bounty_reports(program_id, finding_id, task_id, status, title, severity, cwe, body_md, impact_md, platform_fields, created_by)
VALUES ($1,$2,$3,'draft',$4,$5,$6,$7,$8,$9::jsonb,$10)
ON CONFLICT (finding_id) WHERE finding_id IS NOT NULL DO NOTHING
RETURNING id`, programID, findingID, taskID, title, severity, vulnclass, body, summary, string(fields), userID)
	var id int64
	if err := row.Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// Existing report for this finding: return it.
			if err := d.QueryRowContext(ctx, `SELECT id FROM bounty_reports WHERE finding_id=$1`, findingID).Scan(&id); err == nil {
				return d.GetBountyReport(ctx, id)
			}
		}
		return nil, err
	}
	return d.GetBountyReport(ctx, id)
}

func (d *DB) UpdateBountyReport(ctx context.Context, r *BountyReport) (*BountyReport, error) {
	if r.ID <= 0 {
		return nil, errors.New("report id is required")
	}
	if r.Status == "" {
		r.Status = "draft"
	}
	if !validBountyReportStatus(r.Status) {
		return nil, errors.New("invalid report status")
	}
	if r.PlatformFields == nil || !json.Valid(r.PlatformFields) {
		r.PlatformFields = json.RawMessage(`{}`)
	}
	var score any
	if r.CVSSScore != nil {
		score = *r.CVSSScore
	}
	res, err := d.ExecContext(ctx, `
UPDATE bounty_reports SET status=$2, title=$3, severity=$4, cvss_vector=$5, cvss_score=$6,
    cwe=$7, asset=$8, body_md=$9, impact_md=$10, platform_fields=$11::jsonb, platform_report_id=$12,
    platform_url=$13, duplicate_of=$14, notes=$15, updated_at=now()
WHERE id=$1`,
		r.ID, r.Status, r.Title, r.Severity, r.CVSSVector, score, r.CWE, r.Asset, r.BodyMD, r.ImpactMD,
		string(r.PlatformFields), r.PlatformReportID, r.PlatformURL, r.DuplicateOf, r.Notes)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return d.GetBountyReport(ctx, r.ID)
}

// MarkBountyReportSubmitted records a successful platform submission.
func (d *DB) MarkBountyReportSubmitted(ctx context.Context, id int64, platformID, platformURL, status string) error {
	if status == "" {
		status = "submitted"
	}
	_, err := d.ExecContext(ctx, `UPDATE bounty_reports SET status=$2, platform_report_id=$3,
platform_url=$4, submitted_at=now(), updated_at=now() WHERE id=$1`, id, status, platformID, platformURL)
	return err
}

func (d *DB) DeleteBountyReport(ctx context.Context, id int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM bounty_reports WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func validBountyReportStatus(s string) bool {
	switch s {
	case "draft", "ready", "submitted", "triaged", "needs_info", "duplicate", "informative", "resolved", "paid", "closed":
		return true
	}
	return false
}

func (d *DB) ListBountyPayouts(ctx context.Context, reportID int64) ([]*BountyPayout, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, report_id, amount::float8, bonus::float8, currency, awarded_at, source, created_at
FROM bounty_payouts WHERE report_id=$1 ORDER BY id`, reportID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*BountyPayout{}
	for rows.Next() {
		var p BountyPayout
		var awarded sql.NullTime
		if err := rows.Scan(&p.ID, &p.ReportID, &p.Amount, &p.Bonus, &p.Currency, &awarded, &p.Source, &p.CreatedAt); err != nil {
			return nil, err
		}
		if awarded.Valid {
			p.AwardedAt = &awarded.Time
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

func (d *DB) AddBountyPayout(ctx context.Context, p *BountyPayout) (*BountyPayout, error) {
	if p.ReportID <= 0 {
		return nil, errors.New("report id is required")
	}
	if p.Currency == "" {
		p.Currency = "USD"
	}
	if p.Source == "" {
		p.Source = "manual"
	}
	if p.Source != "manual" && p.Source != "api" {
		return nil, errors.New("payout source must be manual or api")
	}
	var awarded any
	if p.AwardedAt != nil {
		awarded = *p.AwardedAt
	}
	err := d.QueryRowContext(ctx, `INSERT INTO bounty_payouts(report_id, amount, bonus, currency, awarded_at, source)
VALUES ($1,$2,$3,$4,$5,$6) RETURNING id, created_at`,
		p.ReportID, p.Amount, p.Bonus, p.Currency, awarded, p.Source).Scan(&p.ID, &p.CreatedAt)
	return p, err
}

func (d *DB) DeleteBountyPayout(ctx context.Context, reportID, payoutID int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM bounty_payouts WHERE id=$1 AND report_id=$2`, payoutID, reportID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
