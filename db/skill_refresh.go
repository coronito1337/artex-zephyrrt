package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	skillSourceAuthCol = secretColumn{table: "skill_refresh_sources", col: "auth_sealed"}
	ErrRefreshConflict = errors.New("proposal state changed")
)

// SkillRefreshSource is one operator-configured public feed.
type SkillRefreshSource struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	Kind          string     `json:"kind"`
	URL           string     `json:"url"`
	Enabled       bool       `json:"enabled"`
	Trust         string     `json:"trust"`
	AutoApply     bool       `json:"auto_apply"`
	PollIntervalS int        `json:"poll_interval_s"`
	TargetSkills  []string   `json:"target_skills"`
	AuthSealed    string     `json:"-"`
	HasAuth       bool       `json:"has_auth"`
	ETag          string     `json:"etag,omitempty"`
	LastModified  string     `json:"last_modified,omitempty"`
	LastPolledAt  *time.Time `json:"last_polled_at,omitempty"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
	NextPollAt    *time.Time `json:"next_poll_at,omitempty"`
	LastError     string     `json:"last_error"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// SkillRefreshSourceInput is the mutable source configuration.
type SkillRefreshSourceInput struct {
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	URL           string   `json:"url"`
	Enabled       bool     `json:"enabled"`
	Trust         string   `json:"trust"`
	AutoApply     bool     `json:"auto_apply"`
	PollIntervalS int      `json:"poll_interval_s"`
	TargetSkills  []string `json:"target_skills"`
}

// SkillRefreshSourceItem is one normalized item fetched from a source.
type SkillRefreshSourceItem struct {
	ID            int64      `json:"id"`
	SourceID      int64      `json:"source_id"`
	ExternalID    string     `json:"external_id,omitempty"`
	CanonicalURL  string     `json:"canonical_url"`
	Title         string     `json:"title"`
	Publisher     string     `json:"publisher,omitempty"`
	Summary       string     `json:"summary,omitempty"`
	ContentSHA256 string     `json:"content_sha256"`
	ContentBytes  int        `json:"content_bytes"`
	PublishedAt   *time.Time `json:"published_at,omitempty"`
	FetchedAt     time.Time  `json:"fetched_at"`
	License       string     `json:"license,omitempty"`
	BodyRef       string     `json:"-"`
	HasBody       bool       `json:"has_body"`
	ExpiresAt     time.Time  `json:"expires_at"`
	Status        string     `json:"status"`
	Attempts      int        `json:"attempts"`
}

// SkillRefreshRun records one poll/draft run.
type SkillRefreshRun struct {
	ID                   int64           `json:"id"`
	Trigger              string          `json:"trigger"`
	TriggeredBy          *int64          `json:"triggered_by,omitempty"`
	Status               string          `json:"status"`
	StartedAt            time.Time       `json:"started_at"`
	FinishedAt           *time.Time      `json:"finished_at,omitempty"`
	SourcesPolled        int             `json:"sources_polled"`
	ItemsNew             int             `json:"items_new"`
	ItemsSelected        int             `json:"items_selected"`
	ProposalsCreated     int             `json:"proposals_created"`
	ProposalsAutoApplied int             `json:"proposals_auto_applied"`
	ModelCalls           int             `json:"model_calls"`
	InputTokens          int64           `json:"input_tokens"`
	OutputTokens         int64           `json:"output_tokens"`
	Error                string          `json:"error"`
	SettingsSnapshot     json.RawMessage `json:"settings_snapshot"`
}

// SkillRefreshProposal is a pending/applied change to one skill's managed block.
type SkillRefreshProposal struct {
	ID              int64                        `json:"id"`
	RunID           *int64                       `json:"run_id,omitempty"`
	SkillName       string                       `json:"skill_name"`
	BaseRevision    int                          `json:"base_revision"`
	BaseSHA256      string                       `json:"base_sha256"`
	Payload         string                       `json:"payload"`
	BlockSHA256     string                       `json:"block_sha256"`
	Diff            string                       `json:"diff"`
	Summary         string                       `json:"summary"`
	Rationale       string                       `json:"rationale"`
	Risk            string                       `json:"risk"`
	Status          string                       `json:"status"`
	AutoApplied     bool                         `json:"auto_applied"`
	DecidedBy       *int64                       `json:"decided_by,omitempty"`
	DecidedAt       *time.Time                   `json:"decided_at,omitempty"`
	DecisionNote    string                       `json:"decision_note"`
	AppliedRevision *int                         `json:"applied_revision,omitempty"`
	CreatedAt       time.Time                    `json:"created_at"`
	UpdatedAt       time.Time                    `json:"updated_at"`
	Sources         []SkillRefreshProposalSource `json:"sources,omitempty"`
}

// SkillRefreshProposalSource is a citation bound to a proposal.
type SkillRefreshProposalSource struct {
	ProposalID      int64      `json:"proposal_id,omitempty"`
	RefKey          string     `json:"ref_key"`
	CanonicalURL    string     `json:"canonical_url"`
	Title           string     `json:"title"`
	Publisher       string     `json:"publisher,omitempty"`
	PublishedAt     *time.Time `json:"published_at,omitempty"`
	ContentSHA256   string     `json:"content_sha256"`
	EvidenceExcerpt string     `json:"evidence_excerpt,omitempty"`
	ItemID          *int64     `json:"item_id,omitempty"`
}

// SkillRevision is an immutable snapshot of a skill's SKILL.md.
type SkillRevision struct {
	ID            int64     `json:"id"`
	SkillName     string    `json:"skill_name"`
	Revision      int       `json:"revision"`
	ContentSHA256 string    `json:"content_sha256"`
	SnapshotRef   string    `json:"-"`
	SizeBytes     int       `json:"size_bytes"`
	Source        string    `json:"source"`
	ProposalID    *int64    `json:"proposal_id,omitempty"`
	AppliedBy     *int64    `json:"applied_by,omitempty"`
	AppliedAt     time.Time `json:"applied_at"`
	Note          string    `json:"note"`
}

const skillSourceCols = `id, name, kind, url, enabled, trust, auto_apply, poll_interval_s,
 COALESCE(array_to_string(target_skills, E'\x1f'),''), COALESCE(auth_sealed,''), etag, last_modified,
 last_polled_at, last_success_at, next_poll_at, last_error, created_at, updated_at`

func scanSkillSource(scan func(...any) error) (*SkillRefreshSource, error) {
	var s SkillRefreshSource
	var targets string
	var lp, ls, np sql.NullTime
	if err := scan(&s.ID, &s.Name, &s.Kind, &s.URL, &s.Enabled, &s.Trust, &s.AutoApply, &s.PollIntervalS,
		&targets, &s.AuthSealed, &s.ETag, &s.LastModified, &lp, &ls,
		&np, &s.LastError, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return nil, err
	}
	if lp.Valid {
		s.LastPolledAt = &lp.Time
	}
	if ls.Valid {
		s.LastSuccessAt = &ls.Time
	}
	if np.Valid {
		s.NextPollAt = &np.Time
	}
	if targets != "" {
		s.TargetSkills = strings.Split(targets, "\x1f")
	} else {
		s.TargetSkills = []string{}
	}
	s.HasAuth = s.AuthSealed != ""
	return &s, nil
}

func normalizeSkillSourceInput(in *SkillRefreshSourceInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.URL = strings.TrimSpace(in.URL)
	in.Kind = strings.ToLower(strings.TrimSpace(in.Kind))
	in.Trust = strings.ToLower(strings.TrimSpace(in.Trust))
	if in.Trust == "" {
		in.Trust = "community"
	}
	switch in.Kind {
	case "rss", "atom", "json_api", "html_page", "attack", "owasp":
	default:
		return errors.New("kind must be rss, atom, json_api, html_page, attack or owasp")
	}
	switch in.Trust {
	case "official", "vendor", "research", "community":
	default:
		return errors.New("trust must be official, vendor, research or community")
	}
	if in.Name == "" || len(in.Name) > 160 {
		return errors.New("source name is required (max 160 chars)")
	}
	if !strings.HasPrefix(in.URL, "http://") && !strings.HasPrefix(in.URL, "https://") {
		return errors.New("source url must be http(s)")
	}
	if in.PollIntervalS == 0 {
		in.PollIntervalS = 86400
	}
	if in.PollIntervalS < 3600 {
		in.PollIntervalS = 3600
	}
	if in.PollIntervalS > 2592000 {
		in.PollIntervalS = 2592000
	}
	return nil
}

func (d *DB) ListSkillRefreshSources(ctx context.Context) ([]*SkillRefreshSource, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+skillSourceCols+` FROM skill_refresh_sources ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*SkillRefreshSource{}
	for rows.Next() {
		s, err := scanSkillSource(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (d *DB) GetSkillRefreshSource(ctx context.Context, id int64) (*SkillRefreshSource, error) {
	s, err := scanSkillSource(d.QueryRowContext(ctx, `SELECT `+skillSourceCols+` FROM skill_refresh_sources WHERE id=$1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return s, err
}

// CreateSkillRefreshSource inserts a new source. auth is an optional
// Authorization header value (sealed at rest, never returned by APIs).
func (d *DB) CreateSkillRefreshSource(ctx context.Context, in SkillRefreshSourceInput, auth string) (*SkillRefreshSource, error) {
	if err := normalizeSkillSourceInput(&in); err != nil {
		return nil, err
	}
	sealed, err := sealSecret(skillSourceAuthCol, strings.TrimSpace(auth))
	if err != nil && strings.TrimSpace(auth) != "" {
		return nil, err
	}
	var id int64
	err = d.QueryRowContext(ctx, `
INSERT INTO skill_refresh_sources(name, kind, url, enabled, trust, auto_apply, poll_interval_s, target_skills, auth_sealed, next_poll_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,
 CASE WHEN $8='' THEN '{}'::text[] ELSE string_to_array($8, E'\x1f') END,
 NULLIF($9,''), CASE WHEN $4 THEN now() ELSE NULL END)
RETURNING id`, in.Name, in.Kind, in.URL, in.Enabled, in.Trust, in.AutoApply, in.PollIntervalS,
		strings.Join(in.TargetSkills, "\x1f"), sealed).Scan(&id)
	if err != nil {
		var pgErr interface{ SQLState() string }
		if errors.As(err, &pgErr) && pgErr.SQLState() == "23505" {
			return nil, errors.New("a source with this URL already exists")
		}
		return nil, err
	}
	return d.GetSkillRefreshSource(ctx, id)
}

// UpdateSkillRefreshSource updates a source; auth == nil keeps stored auth.
func (d *DB) UpdateSkillRefreshSource(ctx context.Context, id int64, in SkillRefreshSourceInput, auth *string) (*SkillRefreshSource, error) {
	if err := normalizeSkillSourceInput(&in); err != nil {
		return nil, err
	}
	var sealedArg any
	if auth != nil {
		sealed, err := sealSecret(skillSourceAuthCol, strings.TrimSpace(*auth))
		if err != nil {
			return nil, err
		}
		sealedArg = sealed
	}
	res, err := d.ExecContext(ctx, `
UPDATE skill_refresh_sources SET name=$2, kind=$3, url=$4, enabled=$5, trust=$6, auto_apply=$7,
 poll_interval_s=$8,
 target_skills=CASE WHEN $9='' THEN '{}'::text[] ELSE string_to_array($9, E'\x1f') END,
 auth_sealed=CASE WHEN $10::text IS NULL THEN auth_sealed ELSE NULLIF($10,'') END,
 next_poll_at=CASE WHEN $5 AND (next_poll_at IS NULL) THEN now() WHEN $5 THEN next_poll_at ELSE NULL END,
 updated_at=now() WHERE id=$1`,
		id, in.Name, in.Kind, in.URL, in.Enabled, in.Trust, in.AutoApply, in.PollIntervalS,
		strings.Join(in.TargetSkills, "\x1f"), sealedArg)
	if err != nil {
		var pgErr interface{ SQLState() string }
		if errors.As(err, &pgErr) && pgErr.SQLState() == "23505" {
			return nil, errors.New("a source with this URL already exists")
		}
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return d.GetSkillRefreshSource(ctx, id)
}

func (d *DB) DeleteSkillRefreshSource(ctx context.Context, id int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM skill_refresh_sources WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SkillRefreshSourceAuth returns the decrypted Authorization header value.
func (d *DB) SkillRefreshSourceAuth(ctx context.Context, id int64) (string, error) {
	var sealed sql.NullString
	err := d.QueryRowContext(ctx, `SELECT auth_sealed FROM skill_refresh_sources WHERE id=$1`, id).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if !sealed.Valid || sealed.String == "" {
		return "", nil
	}
	return openSecret(skillSourceAuthCol, sealed.String)
}

// RecordSourcePoll updates poll timestamps/error and advances next_poll_at.
func (d *DB) RecordSourcePoll(ctx context.Context, id int64, etag, lastModified string, nextPoll time.Time, pollErr string, success bool) error {
	_, err := d.ExecContext(ctx, `UPDATE skill_refresh_sources SET
 etag=CASE WHEN $2<>'' THEN $2 ELSE etag END,
 last_modified=CASE WHEN $3<>'' THEN $3 ELSE last_modified END,
 last_polled_at=now(),
 last_success_at=CASE WHEN $6 THEN now() ELSE last_success_at END,
 next_poll_at=$4,
 last_error=$5,
 updated_at=now() WHERE id=$1`, id, etag, lastModified, nextPoll, pollErr, success)
	return err
}

// DueSkillRefreshSources returns enabled sources whose next poll is due.
func (d *DB) DueSkillRefreshSources(ctx context.Context) ([]*SkillRefreshSource, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+skillSourceCols+` FROM skill_refresh_sources
WHERE enabled AND (next_poll_at IS NULL OR next_poll_at <= now()) ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*SkillRefreshSource{}
	for rows.Next() {
		s, err := scanSkillSource(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ---------- source items ----------

const sourceItemCols = `id, source_id, external_id, canonical_url, title, publisher, summary,
 content_sha256, content_bytes, published_at, fetched_at, license, COALESCE(body_ref,''), expires_at, status, attempts`

func scanSourceItem(scan func(...any) error) (*SkillRefreshSourceItem, error) {
	var it SkillRefreshSourceItem
	var bodyRef string
	var pub sql.NullTime
	if err := scan(&it.ID, &it.SourceID, &it.ExternalID, &it.CanonicalURL, &it.Title, &it.Publisher,
		&it.Summary, &it.ContentSHA256, &it.ContentBytes, &pub, &it.FetchedAt, &it.License,
		&bodyRef, &it.ExpiresAt, &it.Status, &it.Attempts); err != nil {
		return nil, err
	}
	if pub.Valid {
		it.PublishedAt = &pub.Time
	}
	it.BodyRef = bodyRef
	it.HasBody = bodyRef != ""
	return &it, nil
}

// AddSkillRefreshItem stores a fetched item and its sealed body. Duplicate
// content per source is ignored. The body is always stored (capped by callers).
func (d *DB) AddSkillRefreshItem(ctx context.Context, it *SkillRefreshSourceItem, body []byte, ttlDays int) (*SkillRefreshSourceItem, bool, error) {
	if ttlDays <= 0 {
		ttlDays = 30
	}
	if it.FetchedAt.IsZero() {
		it.FetchedAt = time.Now().UTC()
	}
	sum := sha256.Sum256(body)
	if it.ContentSHA256 == "" {
		it.ContentSHA256 = hex.EncodeToString(sum[:])
	}
	ref := ""
	if len(body) > 0 {
		ref = fmt.Sprintf("skill/src/%d/%s", it.SourceID, it.ContentSHA256)
		if _, _, err := d.PutBlob(ctx, ref, "skill_source_item", body); err != nil {
			return nil, false, err
		}
	}
	expires := it.FetchedAt.AddDate(0, 0, ttlDays)
	var id int64
	err := d.QueryRowContext(ctx, `
INSERT INTO skill_refresh_source_items(source_id, external_id, canonical_url, title, publisher, summary,
 content_sha256, content_bytes, published_at, fetched_at, license, body_ref, expires_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NULLIF($12,''),$13)
ON CONFLICT (source_id, content_sha256) DO NOTHING RETURNING id`,
		it.SourceID, it.ExternalID, it.CanonicalURL, it.Title, it.Publisher, it.Summary,
		it.ContentSHA256, len(body), it.PublishedAt, it.FetchedAt, it.License, ref, expires).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		var existingID int64
		if err := d.QueryRowContext(ctx, `SELECT id FROM skill_refresh_source_items WHERE source_id=$1 AND content_sha256=$2`, it.SourceID, it.ContentSHA256).Scan(&existingID); err != nil {
			return nil, false, err
		}
		got, err := d.GetSkillRefreshItem(ctx, existingID)
		return got, false, err
	}
	if err != nil {
		return nil, false, err
	}
	got, err := d.GetSkillRefreshItem(ctx, id)
	return got, true, err
}

func (d *DB) GetSkillRefreshItem(ctx context.Context, id int64) (*SkillRefreshSourceItem, error) {
	it, err := scanSourceItem(d.QueryRowContext(ctx, `SELECT `+sourceItemCols+` FROM skill_refresh_source_items WHERE id=$1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return it, err
}

func (d *DB) ListSkillRefreshItems(ctx context.Context, status string, limit int) ([]*SkillRefreshSourceItem, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT ` + sourceItemCols + ` FROM skill_refresh_source_items WHERE expires_at > now()`
	args := []any{}
	if status != "" && status != "all" {
		q += ` AND status=$1`
		args = append(args, status)
		q += ` ORDER BY fetched_at DESC, id DESC LIMIT $2`
		args = append(args, limit)
	} else {
		q += ` ORDER BY fetched_at DESC, id DESC LIMIT $1`
		args = append(args, limit)
	}
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*SkillRefreshSourceItem{}
	for rows.Next() {
		it, err := scanSourceItem(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// MarkSkillRefreshItems updates statuses for a set of item ids.
func (d *DB) MarkSkillRefreshItems(ctx context.Context, ids []int64, status string) error {
	if len(ids) == 0 {
		return nil
	}
	ph := make([]string, len(ids))
	args := []any{status}
	for i, id := range ids {
		ph[i] = fmt.Sprintf("$%d", i+2)
		args = append(args, id)
	}
	_, err := d.ExecContext(ctx, `UPDATE skill_refresh_source_items SET status=$1, attempts=attempts+1 WHERE id IN (`+strings.Join(ph, ",")+`)`, args...)
	return err
}

// SkillRefreshItemBody returns a decrypted item body.
func (d *DB) SkillRefreshItemBody(ctx context.Context, it *SkillRefreshSourceItem) ([]byte, error) {
	if it.BodyRef == "" {
		return nil, nil
	}
	return d.GetBlob(ctx, it.BodyRef)
}

// ---------- runs ----------

func (d *DB) CreateSkillRefreshRun(ctx context.Context, trigger string, userID *int64, settings json.RawMessage) (int64, error) {
	if trigger != "schedule" && trigger != "manual" {
		trigger = "manual"
	}
	if len(settings) == 0 || !json.Valid(settings) {
		settings = json.RawMessage(`{}`)
	}
	var id int64
	err := d.QueryRowContext(ctx, `INSERT INTO skill_refresh_runs(trigger, triggered_by, settings_snapshot) VALUES ($1,$2,$3::jsonb) RETURNING id`,
		trigger, userID, string(settings)).Scan(&id)
	return id, err
}

// FinishSkillRefreshRun records final run counters.
func (d *DB) FinishSkillRefreshRun(ctx context.Context, r *SkillRefreshRun) error {
	if r.Status == "" || r.Status == "running" {
		r.Status = "succeeded"
	}
	_, err := d.ExecContext(ctx, `UPDATE skill_refresh_runs SET status=$2, finished_at=now(),
 sources_polled=$3, items_new=$4, items_selected=$5, proposals_created=$6, proposals_auto_applied=$7,
 model_calls=$8, input_tokens=$9, output_tokens=$10, error=$11 WHERE id=$1`,
		r.ID, r.Status, r.SourcesPolled, r.ItemsNew, r.ItemsSelected, r.ProposalsCreated,
		r.ProposalsAutoApplied, r.ModelCalls, r.InputTokens, r.OutputTokens, r.Error)
	return err
}

const runCols = `id, trigger, triggered_by, status, started_at, finished_at, sources_polled, items_new,
 items_selected, proposals_created, proposals_auto_applied, model_calls, input_tokens, output_tokens, error, settings_snapshot::text`

func scanRun(scan func(...any) error) (*SkillRefreshRun, error) {
	var r SkillRefreshRun
	var snap string
	var by sql.NullInt64
	var fin sql.NullTime
	if err := scan(&r.ID, &r.Trigger, &by, &r.Status, &r.StartedAt, &fin,
		&r.SourcesPolled, &r.ItemsNew, &r.ItemsSelected, &r.ProposalsCreated, &r.ProposalsAutoApplied,
		&r.ModelCalls, &r.InputTokens, &r.OutputTokens, &r.Error, &snap); err != nil {
		return nil, err
	}
	if by.Valid {
		r.TriggeredBy = &by.Int64
	}
	if fin.Valid {
		r.FinishedAt = &fin.Time
	}
	r.SettingsSnapshot = json.RawMessage(snap)
	if !json.Valid(r.SettingsSnapshot) {
		r.SettingsSnapshot = json.RawMessage(`{}`)
	}
	return &r, nil
}

func (d *DB) ListSkillRefreshRuns(ctx context.Context, limit int) ([]*SkillRefreshRun, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := d.QueryContext(ctx, `SELECT `+runCols+` FROM skill_refresh_runs ORDER BY started_at DESC, id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*SkillRefreshRun{}
	for rows.Next() {
		r, err := scanRun(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (d *DB) GetSkillRefreshRun(ctx context.Context, id int64) (*SkillRefreshRun, error) {
	r, err := scanRun(d.QueryRowContext(ctx, `SELECT `+runCols+` FROM skill_refresh_runs WHERE id=$1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// ---------- proposals ----------

const proposalCols = `id, run_id, skill_name, base_revision, base_sha256, payload, block_sha256, diff, summary,
 rationale, risk, status, auto_applied, decided_by, decided_at, decision_note, applied_revision, created_at, updated_at`

func scanProposal(scan func(...any) error) (*SkillRefreshProposal, error) {
	var p SkillRefreshProposal
	var runID, decidedBy sql.NullInt64
	var decidedAt sql.NullTime
	var applied sql.NullInt64
	if err := scan(&p.ID, &runID, &p.SkillName, &p.BaseRevision, &p.BaseSHA256, &p.Payload,
		&p.BlockSHA256, &p.Diff, &p.Summary, &p.Rationale, &p.Risk, &p.Status, &p.AutoApplied,
		&decidedBy, &decidedAt, &p.DecisionNote, &applied, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	if runID.Valid {
		p.RunID = &runID.Int64
	}
	if decidedBy.Valid {
		p.DecidedBy = &decidedBy.Int64
	}
	if decidedAt.Valid {
		p.DecidedAt = &decidedAt.Time
	}
	if applied.Valid {
		v := int(applied.Int64)
		p.AppliedRevision = &v
	}
	return &p, nil
}

// CreateSkillRefreshProposal stages a proposal. If the same block was already
// proposed for this skill it returns that existing proposal and created=false.
// A newer proposal supersedes any older pending proposal for the same skill.
func (d *DB) CreateSkillRefreshProposal(ctx context.Context, p *SkillRefreshProposal, sources []SkillRefreshProposalSource) (*SkillRefreshProposal, bool, error) {
	if p.Risk == "" {
		p.Risk = "low"
	}
	var out *SkillRefreshProposal
	created := false
	err := d.withTx(ctx, func(tx *sql.Tx) error {
		var existingID int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM skill_refresh_proposals
 WHERE skill_name=$1 AND block_sha256=$2 AND status IN ('pending','applying','applied','rejected')
 ORDER BY id DESC LIMIT 1`, p.SkillName, p.BlockSHA256).Scan(&existingID)
		if err == nil {
			out, err = getProposalTx(ctx, tx, existingID)
			return err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE skill_refresh_proposals SET status='superseded', updated_at=now()
 WHERE skill_name=$1 AND status='pending'`, p.SkillName); err != nil {
			return err
		}
		var id int64
		err = tx.QueryRowContext(ctx, `
INSERT INTO skill_refresh_proposals(run_id, skill_name, base_revision, base_sha256, payload, block_sha256, diff,
 summary, rationale, risk)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
			p.RunID, p.SkillName, p.BaseRevision, p.BaseSHA256, p.Payload, p.BlockSHA256, p.Diff,
			p.Summary, p.Rationale, p.Risk).Scan(&id)
		if err != nil {
			return err
		}
		for i := range sources {
			s := &sources[i]
			_, err := tx.ExecContext(ctx, `
INSERT INTO skill_refresh_proposal_sources(proposal_id, ref_key, canonical_url, title, publisher, published_at,
 content_sha256, evidence_excerpt, item_id)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, s.RefKey, s.CanonicalURL, s.Title, s.Publisher,
				s.PublishedAt, s.ContentSHA256, s.EvidenceExcerpt, s.ItemID)
			if err != nil {
				return err
			}
		}
		out, err = getProposalTx(ctx, tx, id)
		created = true
		return err
	})
	if err != nil {
		return nil, false, err
	}
	if out != nil && len(sources) > 0 && out.Sources == nil {
		out.Sources, _ = d.SkillRefreshProposalSources(ctx, out.ID)
	}
	return out, created, err
}

func getProposalTx(ctx context.Context, tx *sql.Tx, id int64) (*SkillRefreshProposal, error) {
	p, err := scanProposal(tx.QueryRowContext(ctx, `SELECT `+proposalCols+` FROM skill_refresh_proposals WHERE id=$1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT proposal_id, ref_key, canonical_url, title, publisher, published_at,
 content_sha256, evidence_excerpt, item_id FROM skill_refresh_proposal_sources WHERE proposal_id=$1 ORDER BY ref_key`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	p.Sources = []SkillRefreshProposalSource{}
	for rows.Next() {
		var s SkillRefreshProposalSource
		if err := rows.Scan(&s.ProposalID, &s.RefKey, &s.CanonicalURL, &s.Title, &s.Publisher,
			&s.PublishedAt, &s.ContentSHA256, &s.EvidenceExcerpt, &s.ItemID); err != nil {
			return nil, err
		}
		p.Sources = append(p.Sources, s)
	}
	return p, rows.Err()
}

// GetSkillRefreshProposal loads a proposal with its citations.
func (d *DB) GetSkillRefreshProposal(ctx context.Context, id int64) (*SkillRefreshProposal, error) {
	var out *SkillRefreshProposal
	err := d.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = getProposalTx(ctx, tx, id)
		return err
	})
	return out, err
}

// ListSkillRefreshProposals lists proposals, optionally filtered by status/skill.
func (d *DB) ListSkillRefreshProposals(ctx context.Context, status, skill string, limit int) ([]*SkillRefreshProposal, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := `SELECT ` + proposalCols + ` FROM skill_refresh_proposals WHERE 1=1`
	args := []any{}
	n := 1
	if status != "" && status != "all" {
		q += fmt.Sprintf(` AND status=$%d`, n)
		args = append(args, status)
		n++
	}
	if skill != "" {
		q += fmt.Sprintf(` AND skill_name=$%d`, n)
		args = append(args, skill)
		n++
	}
	q += fmt.Sprintf(` ORDER BY created_at DESC, id DESC LIMIT $%d`, n)
	args = append(args, limit)
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*SkillRefreshProposal{}
	for rows.Next() {
		p, err := scanProposal(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SkillRefreshProposalSources loads citations for a proposal.
func (d *DB) SkillRefreshProposalSources(ctx context.Context, proposalID int64) ([]SkillRefreshProposalSource, error) {
	rows, err := d.QueryContext(ctx, `SELECT proposal_id, ref_key, canonical_url, title, publisher, published_at,
 content_sha256, evidence_excerpt, item_id FROM skill_refresh_proposal_sources WHERE proposal_id=$1 ORDER BY ref_key`, proposalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SkillRefreshProposalSource{}
	for rows.Next() {
		var s SkillRefreshProposalSource
		if err := rows.Scan(&s.ProposalID, &s.RefKey, &s.CanonicalURL, &s.Title, &s.Publisher,
			&s.PublishedAt, &s.ContentSHA256, &s.EvidenceExcerpt, &s.ItemID); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ClaimSkillRefreshProposal atomically moves a pending proposal to applying and
// returns its latest row. A proposal not in pending is ErrRefreshConflict.
func (d *DB) ClaimSkillRefreshProposal(ctx context.Context, id int64) (*SkillRefreshProposal, error) {
	res, err := d.ExecContext(ctx, `UPDATE skill_refresh_proposals SET status='applying', updated_at=now()
 WHERE id=$1 AND status='pending'`, id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrRefreshConflict
	}
	return d.GetSkillRefreshProposal(ctx, id)
}

// SetSkillRefreshProposalStatus updates a proposal's state (with optional decision metadata).
func (d *DB) SetSkillRefreshProposalStatus(ctx context.Context, id int64, from, to string, decidedBy *int64, note string, appliedRevision *int, autoApplied bool) error {
	q := `UPDATE skill_refresh_proposals SET status=$3, updated_at=now()`
	args := []any{id, from, to}
	n := 4
	if decidedBy != nil {
		q += fmt.Sprintf(`, decided_by=$%d, decided_at=now()`, n)
		args = append(args, *decidedBy)
		n++
	} else {
		q += `, decided_at=COALESCE(decided_at, now())`
	}
	if note != "" {
		q += fmt.Sprintf(`, decision_note=$%d`, n)
		args = append(args, note)
		n++
	}
	if appliedRevision != nil {
		q += fmt.Sprintf(`, applied_revision=$%d`, n)
		args = append(args, *appliedRevision)
		n++
	}
	if autoApplied {
		q += `, auto_applied=true`
	}
	q += ` WHERE id=$1`
	if from != "" {
		q += ` AND status=$2`
	} else {
		q += ` AND $2::text IS NOT NULL`
	}
	res, err := d.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrRefreshConflict
	}
	return nil
}

// MarkSkillProposalsStale marks pending proposals for a skill stale after an
// operator edit of SKILL.md.
func (d *DB) MarkSkillProposalsStale(ctx context.Context, skill, note string) error {
	_, err := d.ExecContext(ctx, `UPDATE skill_refresh_proposals SET status='stale', decision_note=$2, decided_at=COALESCE(decided_at, now()), updated_at=now()
 WHERE skill_name=$1 AND status='pending'`, skill, note)
	return err
}

// SupersedePendingProposals marks older pending proposals for one skill as
// superseded before staging a new one.
func (d *DB) SupersedePendingProposals(ctx context.Context, skill string, exceptID int64) error {
	_, err := d.ExecContext(ctx, `UPDATE skill_refresh_proposals SET status='superseded', updated_at=now()
 WHERE skill_name=$1 AND status='pending' AND id<>$2`, skill, exceptID)
	return err
}

// ---------- revisions ----------

const revisionCols = `id, skill_name, revision, content_sha256, snapshot_ref, size_bytes, source,
 proposal_id, applied_by, applied_at, note`

func scanRevision(scan func(...any) error) (*SkillRevision, error) {
	var r SkillRevision
	var prop, by sql.NullInt64
	if err := scan(&r.ID, &r.SkillName, &r.Revision, &r.ContentSHA256, &r.SnapshotRef, &r.SizeBytes,
		&r.Source, &prop, &by, &r.AppliedAt, &r.Note); err != nil {
		return nil, err
	}
	if prop.Valid {
		r.ProposalID = &prop.Int64
	}
	if by.Valid {
		r.AppliedBy = &by.Int64
	}
	return &r, nil
}

// RecordSkillRevision stores an immutable snapshot of content and increments the
// skill's revision number atomically (serialized per skill with an advisory lock).
func (d *DB) RecordSkillRevision(ctx context.Context, skill string, content []byte, source string, proposalID, appliedBy *int64, note string) (*SkillRevision, error) {
	if source == "" {
		source = "baseline"
	}
	sum := sha256.Sum256(content)
	sha := hex.EncodeToString(sum[:])
	var out *SkillRevision
	err := d.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "artex-skill-rev:"+skill); err != nil {
			return err
		}
		var next int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(revision),0)+1 FROM skill_revisions WHERE skill_name=$1`, skill).Scan(&next); err != nil {
			return err
		}
		ref := fmt.Sprintf("skill/rev/%s/%d", skill, next)
		sealed, err := sealBlob(content)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO secure_blobs(ref, kind, data, size_bytes, sha256) VALUES ($1,'skill_revision',$2,$3,$4)
ON CONFLICT (ref) DO UPDATE SET data=EXCLUDED.data, size_bytes=EXCLUDED.size_bytes, sha256=EXCLUDED.sha256, created_at=now()`,
			ref, sealed, len(content), sha); err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRowContext(ctx, `
INSERT INTO skill_revisions(skill_name, revision, content_sha256, snapshot_ref, size_bytes, source, proposal_id, applied_by, note)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
			skill, next, sha, ref, len(content), source, proposalID, appliedBy, note).Scan(&id); err != nil {
			return err
		}
		r, err := scanRevision(tx.QueryRowContext(ctx, `SELECT `+revisionCols+` FROM skill_revisions WHERE id=$1`, id).Scan)
		if err != nil {
			return err
		}
		out = r
		return nil
	})
	return out, err
}

// LatestSkillRevision returns the newest recorded revision of a skill, or nil.
func (d *DB) LatestSkillRevision(ctx context.Context, skill string) (*SkillRevision, error) {
	r, err := scanRevision(d.QueryRowContext(ctx, `SELECT `+revisionCols+` FROM skill_revisions WHERE skill_name=$1 ORDER BY revision DESC LIMIT 1`, skill).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

func (d *DB) ListSkillRevisions(ctx context.Context, skill string) ([]*SkillRevision, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+revisionCols+` FROM skill_revisions WHERE skill_name=$1 ORDER BY revision DESC LIMIT 100`, skill)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*SkillRevision{}
	for rows.Next() {
		r, err := scanRevision(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (d *DB) GetSkillRevision(ctx context.Context, skill string, revision int) (*SkillRevision, error) {
	r, err := scanRevision(d.QueryRowContext(ctx, `SELECT `+revisionCols+` FROM skill_revisions WHERE skill_name=$1 AND revision=$2`, skill, revision).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// SkillRevisionContent decrypts the snapshot of a revision.
func (d *DB) SkillRevisionContent(ctx context.Context, r *SkillRevision) ([]byte, error) {
	return d.GetBlob(ctx, r.SnapshotRef)
}

// PruneSkillRefresh removes expired source items/bodies and old runs. It keeps
// proposals, citations and revisions as audit history.
func (d *DB) PruneSkillRefresh(ctx context.Context) (int, error) {
	qrows, err := d.QueryContext(ctx, `SELECT id, COALESCE(body_ref,'') FROM skill_refresh_source_items WHERE expires_at <= now() LIMIT 500`)
	if err != nil {
		return 0, err
	}
	type row struct {
		id  int64
		ref string
	}
	var rows []row
	for qrows.Next() {
		var r row
		if qrows.Scan(&r.id, &r.ref) == nil {
			rows = append(rows, r)
		}
	}
	qrows.Close()
	n := 0
	for _, r := range rows {
		err := d.withTx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `UPDATE skill_refresh_source_items SET body_ref=NULL, status='expired' WHERE id=$1`, r.id); err != nil {
				return err
			}
			if r.ref != "" {
				return deleteBlobTx(ctx, tx, r.ref)
			}
			return nil
		})
		if err == nil {
			n++
		}
	}
	// Keep the last 400 runs.
	_, _ = d.ExecContext(ctx, `DELETE FROM skill_refresh_runs WHERE id NOT IN (SELECT id FROM skill_refresh_runs ORDER BY started_at DESC LIMIT 400)`)
	return n, nil
}
