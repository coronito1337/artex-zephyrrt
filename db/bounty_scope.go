package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// BountyScopeEntry is one normalized platform scope line. Kind is the internal
// network/path kind; AssetType and the fields after Normalized are kept for the
// operator and the report.
type BountyScopeEntry struct {
	ID                 int64           `json:"id"`
	VersionID          int64           `json:"version_id"`
	Kind               string          `json:"kind"`
	Effect             string          `json:"effect"`
	AssetType          string          `json:"asset_type"`
	Value              string          `json:"value"`
	Normalized         json.RawMessage `json:"normalized"`
	EligibleBounty     bool            `json:"eligible_bounty"`
	EligibleSubmission bool            `json:"eligible_submission"`
	MaxSeverity        string          `json:"max_severity"`
	Instruction        string          `json:"instruction"`
	RewardGroup        string          `json:"reward_group"`
	TargetGroup        string          `json:"target_group"`
	Notes              string          `json:"notes"`
}

// BountyScopeVersion is an immutable snapshot of a program scope + policy.
type BountyScopeVersion struct {
	ID         int64               `json:"id"`
	ProgramID  int64               `json:"program_id"`
	Source     string              `json:"source"`
	Status     string              `json:"status"`
	RawSHA256  string              `json:"raw_sha256"`
	PolicyText string              `json:"policy_text"`
	PolicyHash string              `json:"policy_hash"`
	Raw        json.RawMessage     `json:"raw"`
	FetchedAt  time.Time           `json:"fetched_at"`
	ApprovedBy *int64              `json:"approved_by,omitempty"`
	ApprovedAt *time.Time          `json:"approved_at,omitempty"`
	CreatedAt  time.Time           `json:"created_at"`
	Entries    []*BountyScopeEntry `json:"entries,omitempty"`
}

// BountyScopeDiff is the operator-facing difference between the current
// approved scope and a pending version.
type BountyScopeDiff struct {
	Added         []*BountyScopeEntry `json:"added"`
	Removed       []*BountyScopeEntry `json:"removed"`
	Changed       []*BountyScopeEntry `json:"changed"`
	PolicyChanged bool                `json:"policy_changed"`
}

const bountyVersionCols = `id, program_id, source, status, raw_sha256, policy_text, policy_hash, raw::text,
 fetched_at, approved_by, approved_at, created_at`

func scanBountyVersion(scan func(...any) error) (*BountyScopeVersion, error) {
	var v BountyScopeVersion
	var raw string
	var approvedBy sql.NullInt64
	var approvedAt sql.NullTime
	if err := scan(&v.ID, &v.ProgramID, &v.Source, &v.Status, &v.RawSHA256, &v.PolicyText, &v.PolicyHash, &raw,
		&v.FetchedAt, &approvedBy, &approvedAt, &v.CreatedAt); err != nil {
		return nil, err
	}
	v.Raw = json.RawMessage(raw)
	if len(v.Raw) == 0 || !json.Valid(v.Raw) {
		v.Raw = json.RawMessage(`{}`)
	}
	if approvedBy.Valid {
		v.ApprovedBy = &approvedBy.Int64
	}
	if approvedAt.Valid {
		v.ApprovedAt = &approvedAt.Time
	}
	return &v, nil
}

// CreateBountyScopeVersion stores one pending snapshot and its entries.
func (d *DB) CreateBountyScopeVersion(ctx context.Context, v *BountyScopeVersion, entries []*BountyScopeEntry) (*BountyScopeVersion, error) {
	if v.ProgramID <= 0 {
		return nil, errors.New("program is required")
	}
	if v.Source == "" {
		v.Source = "api"
	}
	if v.Source != "api" && v.Source != "manual" {
		return nil, errors.New("source must be api or manual")
	}
	if v.Status == "" {
		v.Status = "pending"
	}
	if v.Raw == nil || !json.Valid(v.Raw) {
		v.Raw = json.RawMessage(`{}`)
	}
	if v.RawSHA256 == "" {
		sum := sha256.Sum256([]byte(v.Raw))
		v.RawSHA256 = hex.EncodeToString(sum[:])
	}
	if v.PolicyHash == "" {
		sum := sha256.Sum256([]byte(v.PolicyText))
		v.PolicyHash = hex.EncodeToString(sum[:])
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var id int64
	if err := tx.QueryRowContext(ctx, `
INSERT INTO bounty_scope_versions(program_id, source, status, raw_sha256, policy_text, policy_hash, raw)
VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb) RETURNING id`,
		v.ProgramID, v.Source, v.Status, v.RawSHA256, v.PolicyText, v.PolicyHash, string(v.Raw)).Scan(&id); err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e == nil {
			continue
		}
		if e.Kind == "" {
			e.Kind = "other"
		}
		if e.Effect != "deny" {
			e.Effect = "allow"
		}
		norm := e.Normalized
		if len(norm) == 0 || !json.Valid(norm) {
			norm = json.RawMessage(`{}`)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO bounty_scope_entries(version_id, kind, effect, asset_type, value, normalized,
    eligible_bounty, eligible_submission, max_severity, instruction, reward_group, target_group, notes)
VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9,$10,$11,$12,$13)`,
			id, e.Kind, e.Effect, e.AssetType, e.Value, string(norm), e.EligibleBounty,
			e.EligibleSubmission, e.MaxSeverity, e.Instruction, e.RewardGroup, e.TargetGroup, e.Notes); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.GetBountyScopeVersion(ctx, id)
}

func (d *DB) GetBountyScopeVersion(ctx context.Context, id int64) (*BountyScopeVersion, error) {
	v, err := scanBountyVersion(d.QueryRowContext(ctx, `SELECT `+bountyVersionCols+` FROM bounty_scope_versions WHERE id=$1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	v.Entries, err = d.listBountyScopeEntries(ctx, id)
	return v, err
}

func (d *DB) ListBountyScopeVersions(ctx context.Context, programID int64, limit int) ([]*BountyScopeVersion, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := d.QueryContext(ctx, `SELECT `+bountyVersionCols+` FROM bounty_scope_versions
WHERE program_id=$1 ORDER BY id DESC LIMIT $2`, programID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*BountyScopeVersion{}
	for rows.Next() {
		v, err := scanBountyVersion(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// LatestApprovedBountyScope returns the current enforced snapshot, if any.
func (d *DB) LatestApprovedBountyScope(ctx context.Context, programID int64) (*BountyScopeVersion, error) {
	v, err := scanBountyVersion(d.QueryRowContext(ctx, `SELECT `+bountyVersionCols+` FROM bounty_scope_versions
WHERE program_id=$1 AND status='approved' ORDER BY id DESC LIMIT 1`, programID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	v.Entries, err = d.listBountyScopeEntries(ctx, v.ID)
	return v, err
}

func (d *DB) listBountyScopeEntries(ctx context.Context, versionID int64) ([]*BountyScopeEntry, error) {
	rows, err := d.QueryContext(ctx, `
SELECT id, version_id, kind, effect, asset_type, value, normalized::text, eligible_bounty,
       eligible_submission, max_severity, instruction, reward_group, target_group, notes
FROM bounty_scope_entries WHERE version_id=$1 ORDER BY effect DESC, kind, value`, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*BountyScopeEntry{}
	for rows.Next() {
		var e BountyScopeEntry
		var norm string
		if err := rows.Scan(&e.ID, &e.VersionID, &e.Kind, &e.Effect, &e.AssetType, &e.Value, &norm,
			&e.EligibleBounty, &e.EligibleSubmission, &e.MaxSeverity, &e.Instruction, &e.RewardGroup,
			&e.TargetGroup, &e.Notes); err != nil {
			return nil, err
		}
		e.Normalized = json.RawMessage(norm)
		if len(e.Normalized) == 0 || !json.Valid(e.Normalized) {
			e.Normalized = json.RawMessage(`{}`)
		}
		out = append(out, &e)
	}
	return out, rows.Err()
}

// ApproveBountyScopeVersion makes v the enforced scope. It replaces only the
// rules imported by this program; operator rules are preserved. Deny wins over
// an allow on the same domain/CIDR (project_scope's unique key is effect-blind).
func (d *DB) ApproveBountyScopeVersion(ctx context.Context, versionID, userID int64) (*BountyScopeVersion, error) {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var programID, projectID int64
	var status string
	if err := tx.QueryRowContext(ctx, `
SELECT v.program_id, p.project_id, v.status
FROM bounty_scope_versions v JOIN bounty_programs p ON p.id=v.program_id
WHERE v.id=$1 FOR UPDATE`, versionID).Scan(&programID, &projectID, &status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if status == "approved" {
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return d.GetBountyScopeVersion(ctx, versionID)
	}
	if status != "pending" {
		return nil, errors.New("only a pending scope version can be approved")
	}

	entries, err := d.listBountyScopeEntries(ctx, versionID)
	if err != nil {
		return nil, err
	}

	// Supersede the previous approved snapshot, then remove only the rules this
	// program imported before. Operator and discovered rules are untouched.
	if _, err := tx.ExecContext(ctx, `UPDATE bounty_scope_versions SET status='superseded'
WHERE program_id=$1 AND status='approved' AND id<>$2`, programID, versionID); err != nil {
		return nil, err
	}
	reason := fmt.Sprintf("bounty:%d:%d", programID, versionID)
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_scope
WHERE project_id=$1 AND origin='imported' AND reason LIKE 'bounty:%'`, projectID); err != nil {
		return nil, err
	}

	// Load the operator/other deny rules so an imported allow never duplicates
	// an existing deny (the unique domain/net key does not include effect).
	var denies []*ProjectScopeRule
	rows, err := tx.QueryContext(ctx, `SELECT `+scopeCols+` FROM project_scope
WHERE project_id=$1 AND effect='deny'`, projectID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		r, err := scanScopeRule(rows.Scan)
		if err != nil {
			rows.Close()
			return nil, err
		}
		denies = append(denies, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	insertRule := func(r *ProjectScopeRule) error {
		var dom, net, val any
		if r.Domain != "" {
			dom = r.Domain
		}
		if r.Net != "" {
			net = r.Net
		}
		if r.Value != "" {
			val = r.Value
		}
		// A deny must win even when an operator allow already holds the same
		// domain/net key (the unique key is effect-blind). Turn that row into the
		// imported deny instead of letting ON CONFLICT keep the allow.
		if r.Effect == "deny" && (r.Kind == "domain" || r.Kind == "ip" || r.Kind == "cidr") {
			var keySQL string
			var keyArg any
			switch r.Kind {
			case "domain":
				keySQL, keyArg = "domain=$3", r.Domain
			default:
				keySQL, keyArg = "net=$3::cidr", r.Net
			}
			res, err := tx.ExecContext(ctx, `
UPDATE project_scope SET effect='deny', origin='imported', raw=$4, reason=$5, approved_by_operator=true
WHERE project_id=$1 AND kind=$2 AND effect='allow' AND `+keySQL,
				projectID, r.Kind, keyArg, r.Raw, reason)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				return nil
			}
		}
		_, err := tx.ExecContext(ctx, `
INSERT INTO project_scope(project_id, kind, effect, origin, domain, net, value, raw, reason, approved_by_operator)
VALUES ($1,$2,$3,'imported',$4,$5::cidr,$6,$7,$8,true)
ON CONFLICT DO NOTHING`,
			projectID, r.Kind, r.Effect, dom, net, val, r.Raw, reason)
		return err
	}

	// Insert explicit denies first, then allows not covered by a deny.
	for _, e := range entries {
		if e.Effect != "deny" {
			continue
		}
		r, ok := bountyEntryRule(projectID, e)
		if !ok {
			continue
		}
		r.Reason = reason
		if err := insertRule(r); err != nil {
			return nil, err
		}
		denies = append(denies, r)
	}
	for _, e := range entries {
		if e.Effect != "allow" {
			continue
		}
		r, ok := bountyEntryRule(projectID, e)
		if !ok {
			continue
		}
		covered := false
		for _, deny := range denies {
			if deny.ApprovedByOperator && scopeRuleCovers(deny, r) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		r.Reason = reason
		if err := insertRule(r); err != nil {
			return nil, err
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE bounty_scope_versions
SET status='approved', approved_by=$2, approved_at=now() WHERE id=$1`, versionID, userID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE bounty_programs SET updated_at=now() WHERE id=$1`, programID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.GetBountyScopeVersion(ctx, versionID)
}

// bountyEntryRule maps a normalized scope entry to a project_scope rule.
// Mobile/source/hardware/other entries are informational and return ok=false.
func bountyEntryRule(projectID int64, e *BountyScopeEntry) (*ProjectScopeRule, bool) {
	r := &ProjectScopeRule{ProjectID: projectID, Effect: e.Effect, Origin: "imported", ApprovedByOperator: true}
	switch e.Kind {
	case "domain":
		host := strings.ToLower(strings.TrimSpace(e.Value))
		host = strings.TrimPrefix(host, "*.")
		host = strings.TrimPrefix(host, ".")
		host = strings.TrimSuffix(host, ".")
		if host == "" {
			return nil, false
		}
		r.Kind = "domain"
		r.Domain = host
		r.Raw = e.Value
	case "url", "url_prefix":
		canon, err := normalizeScopeURL(e.Value)
		if err != nil {
			return nil, false
		}
		u, _ := url.Parse(canon)
		if e.Kind == "url_prefix" || (u != nil && u.Path != "" && u.Path != "/" && u.RawQuery == "") {
			prefix, err := normalizeScopeURLPrefix(canon)
			if err != nil {
				if e.Kind == "url_prefix" {
					return nil, false
				}
			} else {
				r.Kind = "url_prefix"
				r.Value = prefix
				r.Raw = e.Value
				break
			}
		}
		r.Kind = "url"
		r.Value = canon
		r.Raw = e.Value
	case "ip", "cidr":
		kind, net, ok := normalizeBountyNet(e.Kind, e.Value)
		if !ok {
			return nil, false
		}
		r.Kind = kind
		r.Net = net
		r.Raw = e.Value
	default:
		return nil, false
	}
	return r, true
}

func normalizeBountyNet(kind, raw string) (string, string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", false
	}
	if kind == "ip" {
		r, err := ParseScopeLine(raw)
		if err != nil || r.Kind != "ip" {
			return "", "", false
		}
		return "ip", r.Net, true
	}
	r, err := ParseScopeLine(raw)
	if err != nil || (r.Kind != "cidr" && r.Kind != "ip") {
		return "", "", false
	}
	if r.Kind == "ip" {
		return "ip", r.Net, true
	}
	return "cidr", r.Net, true
}

func (d *DB) RejectBountyScopeVersion(ctx context.Context, versionID int64) error {
	res, err := d.ExecContext(ctx, `UPDATE bounty_scope_versions SET status='rejected'
WHERE id=$1 AND status='pending'`, versionID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("only a pending scope version can be rejected")
	}
	return nil
}

// BountyScopeDiff compares the latest approved version with versionID.
func (d *DB) BountyScopeDiff(ctx context.Context, versionID int64) (*BountyScopeDiff, error) {
	v, err := d.GetBountyScopeVersion(ctx, versionID)
	if err != nil {
		return nil, err
	}
	cur, err := d.LatestApprovedBountyScope(ctx, v.ProgramID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	diff := &BountyScopeDiff{Added: []*BountyScopeEntry{}, Removed: []*BountyScopeEntry{}, Changed: []*BountyScopeEntry{}}
	if cur == nil {
		diff.Added = v.Entries
		diff.PolicyChanged = v.PolicyText != ""
		return diff, nil
	}
	key := func(e *BountyScopeEntry) string {
		return e.Effect + "|" + e.Kind + "|" + strings.ToLower(strings.TrimSpace(e.Value))
	}
	old := map[string]*BountyScopeEntry{}
	for _, e := range cur.Entries {
		old[key(e)] = e
	}
	seen := map[string]bool{}
	for _, e := range v.Entries {
		k := key(e)
		seen[k] = true
		prev, ok := old[k]
		if !ok {
			diff.Added = append(diff.Added, e)
			continue
		}
		if prev.AssetType != e.AssetType || prev.MaxSeverity != e.MaxSeverity ||
			prev.Instruction != e.Instruction || prev.EligibleBounty != e.EligibleBounty ||
			prev.EligibleSubmission != e.EligibleSubmission || prev.RewardGroup != e.RewardGroup {
			diff.Changed = append(diff.Changed, e)
		}
	}
	for _, e := range cur.Entries {
		if !seen[key(e)] {
			diff.Removed = append(diff.Removed, e)
		}
	}
	diff.PolicyChanged = cur.PolicyHash != v.PolicyHash
	return diff, nil
}
