package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// BountyAccount is a per-user HackerOne or Bugcrowd API login. The token is not
// in this struct: it is sealed in secure_blobs under TokenRef (db/blobs.go).
type BountyAccount struct {
	ID          int64     `json:"id"`
	OwnerUserID int64     `json:"owner_user_id"`
	Platform    string    `json:"platform"`
	Region      string    `json:"region"`
	Label       string    `json:"label"`
	Username    string    `json:"username"`
	TokenHint   string    `json:"token_hint"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

const bountyAccountCols = `id, owner_user_id, platform, region, label, username, token_hint, created_at, updated_at`

func scanBountyAccount(scan func(...any) error) (*BountyAccount, error) {
	var a BountyAccount
	if err := scan(&a.ID, &a.OwnerUserID, &a.Platform, &a.Region, &a.Label, &a.Username, &a.TokenHint, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return nil, err
	}
	return &a, nil
}

// CreateBountyAccount inserts one platform login. tokenRef must name an already
// sealed blob; the caller deletes it if this insert fails.
func (d *DB) CreateBountyAccount(ctx context.Context, ownerUserID int64, platform, region, label, username, tokenRef, tokenHint string) (*BountyAccount, error) {
	platform = strings.ToLower(strings.TrimSpace(platform))
	region = strings.ToLower(strings.TrimSpace(region))
	if ownerUserID <= 0 {
		return nil, errors.New("owner user is required")
	}
	if platform != "hackerone" && platform != "bugcrowd" {
		return nil, errors.New("platform must be hackerone or bugcrowd")
	}
	if platform == "hackerone" {
		region = ""
	}
	if region != "" && region != "us" && region != "eu" {
		return nil, errors.New("region must be us or eu for Bugcrowd")
	}
	if strings.TrimSpace(label) == "" {
		label = platform
		if region != "" {
			label += "-" + region
		}
	}
	if strings.TrimSpace(tokenRef) == "" {
		return nil, errors.New("token reference is required")
	}
	row := d.QueryRowContext(ctx, `
INSERT INTO bounty_accounts(owner_user_id, platform, region, label, username, token_ref, token_hint)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (owner_user_id, platform, region, lower(btrim(label)))
DO UPDATE SET username=EXCLUDED.username, token_ref=EXCLUDED.token_ref,
    token_hint=EXCLUDED.token_hint, updated_at=now()
RETURNING `+bountyAccountCols,
		ownerUserID, platform, region, strings.TrimSpace(label), strings.TrimSpace(username), tokenRef, tokenHint)
	return scanBountyAccount(row.Scan)
}

func (d *DB) ListBountyAccounts(ctx context.Context, ownerUserID int64) ([]*BountyAccount, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+bountyAccountCols+` FROM bounty_accounts WHERE owner_user_id=$1 ORDER BY platform, region, label`, ownerUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*BountyAccount{}
	for rows.Next() {
		a, err := scanBountyAccount(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetBountyAccount returns an account regardless of owner. Callers that expose
// it must check OwnerUserID against the request principal.
func (d *DB) GetBountyAccount(ctx context.Context, id int64) (*BountyAccount, error) {
	a, err := scanBountyAccount(d.QueryRowContext(ctx, `SELECT `+bountyAccountCols+` FROM bounty_accounts WHERE id=$1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

// BountyAccountToken returns the sealed token of an account.
func (d *DB) BountyAccountToken(ctx context.Context, id int64) (string, error) {
	var ref string
	err := d.QueryRowContext(ctx, `SELECT token_ref FROM bounty_accounts WHERE id=$1`, id).Scan(&ref)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	raw, err := d.GetBlob(ctx, ref)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// DeleteBountyAccount removes the account and its sealed token. Programs that
// referenced it keep running but lose automatic sync until another account is set.
func (d *DB) DeleteBountyAccount(ctx context.Context, id, ownerUserID int64) error {
	var ref string
	err := d.QueryRowContext(ctx, `DELETE FROM bounty_accounts WHERE id=$1 AND owner_user_id=$2 RETURNING token_ref`, id, ownerUserID).Scan(&ref)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	_ = d.DeleteBlob(ctx, ref)
	return nil
}

// BountyProgram is a platform program backed by one internal project.
type BountyProgram struct {
	ID            int64           `json:"id"`
	ProjectID     int64           `json:"project_id"`
	ProjectName   string          `json:"project_name"`
	Platform      string          `json:"platform"`
	Region        string          `json:"region"`
	Handle        string          `json:"handle"`
	Name          string          `json:"name"`
	URL           string          `json:"url"`
	PolicyURL     string          `json:"policy_url"`
	Status        string          `json:"status"`
	SyncEnabled   bool            `json:"sync_enabled"`
	AccountID     *int64          `json:"account_id,omitempty"`
	Policy        json.RawMessage `json:"policy"`
	PolicyText    string          `json:"policy_text"`
	Rewards       json.RawMessage `json:"rewards"`
	LastSyncedAt  *time.Time      `json:"last_synced_at,omitempty"`
	LastSyncError string          `json:"last_sync_error"`
	CreatedBy     *int64          `json:"created_by,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

const bountyProgramCols = `p.id, p.project_id, COALESCE(pr.name,''), p.platform, p.region, p.handle, p.name, p.url, p.policy_url,
 p.status, p.sync_enabled, p.account_id, p.policy::text, p.policy_text, p.rewards::text,
 p.last_synced_at, p.last_sync_error, p.created_by, p.created_at, p.updated_at`

func scanBountyProgram(scan func(...any) error) (*BountyProgram, error) {
	var p BountyProgram
	var policy, rewards string
	var accountID, createdBy sql.NullInt64
	var last sql.NullTime
	if err := scan(&p.ID, &p.ProjectID, &p.ProjectName, &p.Platform, &p.Region, &p.Handle, &p.Name, &p.URL, &p.PolicyURL,
		&p.Status, &p.SyncEnabled, &accountID, &policy, &p.PolicyText, &rewards,
		&last, &p.LastSyncError, &createdBy, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	if accountID.Valid {
		p.AccountID = &accountID.Int64
	}
	if createdBy.Valid {
		p.CreatedBy = &createdBy.Int64
	}
	if last.Valid {
		p.LastSyncedAt = &last.Time
	}
	p.Policy = json.RawMessage(policy)
	if len(p.Policy) == 0 || !json.Valid(p.Policy) {
		p.Policy = json.RawMessage(`{}`)
	}
	p.Rewards = json.RawMessage(rewards)
	if len(p.Rewards) == 0 || !json.Valid(p.Rewards) {
		p.Rewards = json.RawMessage(`{}`)
	}
	return &p, nil
}

const bountyProgramFrom = `FROM bounty_programs p JOIN projects pr ON pr.id=p.project_id`

// CreateBountyProgram creates the hidden project and the program. A handle or
// project name collision removes the project again.
func (d *DB) CreateBountyProgram(ctx context.Context, p *BountyProgram) (*BountyProgram, error) {
	p.Platform = strings.ToLower(strings.TrimSpace(p.Platform))
	p.Region = strings.ToLower(strings.TrimSpace(p.Region))
	if p.Platform != "hackerone" && p.Platform != "bugcrowd" {
		return nil, errors.New("platform must be hackerone or bugcrowd")
	}
	if p.Platform == "hackerone" {
		p.Region = ""
	}
	if p.Region != "" && p.Region != "us" && p.Region != "eu" {
		return nil, errors.New("region must be us or eu for Bugcrowd")
	}
	p.Handle = strings.TrimSpace(p.Handle)
	p.Name = strings.TrimSpace(p.Name)
	if p.Handle == "" || p.Name == "" {
		return nil, errors.New("handle and name are required")
	}
	if p.Status == "" {
		p.Status = "active"
	}
	if p.Status != "active" && p.Status != "paused" && p.Status != "archived" {
		return nil, errors.New("status must be active, paused or archived")
	}
	project, err := d.CreateProject(ctx, &Project{
		Name:            p.Name,
		Description:     "Bug bounty program " + p.Handle + " (" + p.Platform + ")",
		Kind:            "bounty",
		EngagementMode:  "black_box",
		EngagementStage: "testing",
		ScopePolicy:     "operator_approval",
		RetentionDays:   7,
		CreatedBy:       p.CreatedBy,
	})
	if err != nil {
		return nil, err
	}
	var accountID any
	if p.AccountID != nil && *p.AccountID > 0 {
		accountID = *p.AccountID
	}
	row := d.QueryRowContext(ctx, `
INSERT INTO bounty_programs(project_id, platform, region, handle, name, url, policy_url, status,
    sync_enabled, account_id, policy, policy_text, rewards, created_by)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12,$13::jsonb,$14)
RETURNING id`,
		project.ID, p.Platform, p.Region, p.Handle, p.Name, p.URL, p.PolicyURL, p.Status,
		p.SyncEnabled, accountID, string(p.Policy), p.PolicyText, string(p.Rewards), p.CreatedBy)
	var id int64
	if err := row.Scan(&id); err != nil {
		_ = d.DeleteProject(ctx, project.ID)
		return nil, err
	}
	return d.GetBountyProgram(ctx, id)
}

func (d *DB) ListBountyPrograms(ctx context.Context) ([]*BountyProgram, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+bountyProgramCols+` `+bountyProgramFrom+` ORDER BY p.updated_at DESC, p.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*BountyProgram{}
	for rows.Next() {
		p, err := scanBountyProgram(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListBountyProgramsByUser returns the programs owned by one user. Bounty
// programs are personal because their sync account is a personal API token.
func (d *DB) ListBountyProgramsByUser(ctx context.Context, userID int64) ([]*BountyProgram, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+bountyProgramCols+` `+bountyProgramFrom+`
WHERE p.created_by=$1 ORDER BY p.updated_at DESC, p.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*BountyProgram{}
	for rows.Next() {
		p, err := scanBountyProgram(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) GetBountyProgram(ctx context.Context, id int64) (*BountyProgram, error) {
	p, err := scanBountyProgram(d.QueryRowContext(ctx, `SELECT `+bountyProgramCols+` `+bountyProgramFrom+` WHERE p.id=$1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (d *DB) GetBountyProgramByProject(ctx context.Context, projectID int64) (*BountyProgram, error) {
	p, err := scanBountyProgram(d.QueryRowContext(ctx, `SELECT `+bountyProgramCols+` `+bountyProgramFrom+` WHERE p.project_id=$1`, projectID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// UpdateBountyProgram updates the display metadata and policy, not the project.
func (d *DB) UpdateBountyProgram(ctx context.Context, p *BountyProgram) (*BountyProgram, error) {
	if p.Status != "active" && p.Status != "paused" && p.Status != "archived" {
		return nil, errors.New("status must be active, paused or archived")
	}
	var accountID any
	if p.AccountID != nil && *p.AccountID > 0 {
		accountID = *p.AccountID
	}
	res, err := d.ExecContext(ctx, `
UPDATE bounty_programs SET name=$2, url=$3, policy_url=$4, status=$5, sync_enabled=$6,
    account_id=$7, policy=$8::jsonb, policy_text=$9, rewards=$10::jsonb, updated_at=now()
WHERE id=$1`,
		p.ID, p.Name, p.URL, p.PolicyURL, p.Status, p.SyncEnabled, accountID,
		string(p.Policy), p.PolicyText, string(p.Rewards))
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return d.GetBountyProgram(ctx, p.ID)
}

func (d *DB) DeleteBountyProgram(ctx context.Context, id int64) error {
	var projectID int64
	if err := d.QueryRowContext(ctx, `SELECT project_id FROM bounty_programs WHERE id=$1`, id).Scan(&projectID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	// Programs cascade from the project. Deleting the project also deletes its
	// scope, assets, tasks, findings and costs; tasks reference the project with
	// RESTRICT, so a program with runs refuses deletion.
	return d.DeleteProject(ctx, projectID)
}

// BountyProgramTaskIDs lists the tasks (hunt runs) of a bounty program's hidden
// project, oldest first. The caller deletes them before the program itself
// because tasks reference the project with ON DELETE RESTRICT.
func (d *DB) BountyProgramTaskIDs(ctx context.Context, projectID int64) ([]int64, error) {
	rows, err := d.QueryContext(ctx, `SELECT id FROM tasks WHERE project_id=$1 ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// BountyProgramsForSync returns programs whose owner opted into daily sync and
// whose last successful sync is older than the cutoff.
func (d *DB) BountyProgramsForSync(ctx context.Context, olderThan time.Time) ([]*BountyProgram, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+bountyProgramCols+` `+bountyProgramFrom+`
WHERE p.sync_enabled AND p.status='active' AND p.account_id IS NOT NULL
  AND (p.last_synced_at IS NULL OR p.last_synced_at < $1)
ORDER BY p.id`, olderThan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*BountyProgram{}
	for rows.Next() {
		p, err := scanBountyProgram(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) MarkBountySync(ctx context.Context, programID int64, errText string, at time.Time) error {
	_, err := d.ExecContext(ctx, `UPDATE bounty_programs SET last_synced_at=$2, last_sync_error=$3, updated_at=now() WHERE id=$1`,
		programID, at, errText)
	return err
}

// BountyProgramStats is the small dashboard block of one program.
type BountyProgramStats struct {
	AllowEntries int     `json:"allow_entries"`
	DenyEntries  int     `json:"deny_entries"`
	PendingScope int     `json:"pending_scope"`
	ReportsOpen  int     `json:"reports_open"`
	ReportsTotal int     `json:"reports_total"`
	AwardedUSD   float64 `json:"awarded_usd"`
	CostUSD      float64 `json:"cost_usd"`
}

func (d *DB) BountyProgramStats(ctx context.Context, programID int64) (*BountyProgramStats, error) {
	var s BountyProgramStats
	err := d.QueryRowContext(ctx, `
SELECT
  (SELECT count(*) FROM bounty_scope_entries e JOIN bounty_scope_versions v ON v.id=e.version_id
     WHERE v.program_id=$1 AND v.status='approved' AND e.effect='allow'),
  (SELECT count(*) FROM bounty_scope_entries e JOIN bounty_scope_versions v ON v.id=e.version_id
     WHERE v.program_id=$1 AND v.status='approved' AND e.effect='deny'),
  (SELECT count(*) FROM bounty_scope_versions WHERE program_id=$1 AND status='pending'),
  (SELECT count(*) FROM bounty_reports WHERE program_id=$1 AND status IN ('draft','ready','submitted','triaged','needs_info')),
  (SELECT count(*) FROM bounty_reports WHERE program_id=$1),
  COALESCE((SELECT sum(pa.amount+pa.bonus) FROM bounty_payouts pa JOIN bounty_reports r ON r.id=pa.report_id
     WHERE r.program_id=$1), 0)::float8`, programID).Scan(&s.AllowEntries, &s.DenyEntries, &s.PendingScope, &s.ReportsOpen, &s.ReportsTotal, &s.AwardedUSD)
	if err != nil {
		return &s, err
	}
	if err := d.QueryRowContext(ctx, costedUsageCTE+`
SELECT COALESCE(SUM(cost_usd), 0)::float8 FROM costed
WHERE project_id = (SELECT project_id FROM bounty_programs WHERE id=$2)`, 0, programID).Scan(&s.CostUSD); err != nil {
		return &s, err
	}
	return &s, nil
}
