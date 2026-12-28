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

// Mailbox is one OAuth-connected Gmail or Outlook account. The tokens are not
// in this struct: they are sealed in secure_blobs under TokenRef.
type Mailbox struct {
	ID                int64      `json:"id"`
	OwnerUserID       int64      `json:"owner_user_id"`
	Workspace         string     `json:"workspace"`
	Provider          string     `json:"provider"`
	ProviderAccountID string     `json:"-"`
	EmailAddress      string     `json:"email_address"`
	Label             string     `json:"label"`
	TokenRef          string     `json:"-"`
	Scopes            []string   `json:"scopes"`
	Capabilities      []string   `json:"capabilities"`
	Status            string     `json:"status"`
	LastError         string     `json:"last_error"`
	LastVerifiedAt    *time.Time `json:"last_verified_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// MailboxAccess is a mailbox plus the grant that makes it available to a task
// or conversation.
type MailboxAccess struct {
	Mailbox
	AllowSend bool `json:"allow_send"`
}

// MailboxGrant is the input for replacing a project/task/conversation mailbox
// selection.
type MailboxGrant struct {
	MailboxID int64 `json:"mailbox_id"`
	AllowSend bool  `json:"allow_send"`
}

// MailOutbox is an agent-requested send waiting for operator approval.
type MailOutbox struct {
	ID                int64      `json:"id"`
	MailboxID         int64      `json:"mailbox_id"`
	OwnerUserID       int64      `json:"owner_user_id"`
	TaskID            *int64     `json:"task_id,omitempty"`
	ConversationID    *int64     `json:"conversation_id,omitempty"`
	RequestedBy       string     `json:"requested_by"`
	To                []string   `json:"to"`
	CC                []string   `json:"cc"`
	BCC               []string   `json:"bcc"`
	Subject           string     `json:"subject"`
	Body              string     `json:"body"`
	Status            string     `json:"status"`
	Error             string     `json:"error"`
	ProviderMessageID string     `json:"provider_message_id"`
	CreatedAt         time.Time  `json:"created_at"`
	DecidedAt         *time.Time `json:"decided_at,omitempty"`
	SentAt            *time.Time `json:"sent_at,omitempty"`
	MailboxEmail      string     `json:"mailbox_email,omitempty"`
	MailboxProvider   string     `json:"mailbox_provider,omitempty"`
}

const mailboxCols = `id, owner_user_id, workspace, provider, provider_account_id, email_address,
 label, token_ref, COALESCE(array_to_json(scopes)::text,'[]'), COALESCE(array_to_json(capabilities)::text,'[]'),
 status, last_error, last_verified_at, created_at, updated_at`

func scanMailbox(scan func(...any) error) (*Mailbox, error) {
	var m Mailbox
	var scopes, caps string
	var last sql.NullTime
	if err := scan(&m.ID, &m.OwnerUserID, &m.Workspace, &m.Provider, &m.ProviderAccountID, &m.EmailAddress,
		&m.Label, &m.TokenRef, &scopes, &caps, &m.Status, &m.LastError, &last, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(scopes), &m.Scopes)
	_ = json.Unmarshal([]byte(caps), &m.Capabilities)
	if last.Valid {
		m.LastVerifiedAt = &last.Time
	}
	return &m, nil
}

func validMailboxWorkspace(workspace string) bool {
	return workspace == "pentest" || workspace == "bounty"
}

func validMailboxProvider(provider string) bool {
	return provider == "gmail" || provider == "outlook"
}

func normalizeStringList(items []string) []string {
	out := make([]string, 0, len(items))
	seen := map[string]bool{}
	for _, raw := range items {
		v := strings.TrimSpace(raw)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// UpsertMailbox creates or reconnects one mailbox. It returns the previous token
// ref so the caller can delete the replaced sealed blob after the transaction.
func (d *DB) UpsertMailbox(ctx context.Context, ownerUserID int64, workspace, provider, providerAccountID, email, label, tokenRef string, scopes, capabilities []string) (*Mailbox, string, error) {
	workspace = strings.ToLower(strings.TrimSpace(workspace))
	provider = strings.ToLower(strings.TrimSpace(provider))
	providerAccountID = strings.TrimSpace(providerAccountID)
	email = strings.TrimSpace(email)
	label = strings.TrimSpace(label)
	if ownerUserID <= 0 {
		return nil, "", errors.New("owner user is required")
	}
	if !validMailboxWorkspace(workspace) {
		return nil, "", errors.New("workspace must be pentest or bounty")
	}
	if !validMailboxProvider(provider) {
		return nil, "", errors.New("provider must be gmail or outlook")
	}
	if providerAccountID == "" || email == "" {
		return nil, "", errors.New("provider account and email are required")
	}
	if strings.TrimSpace(tokenRef) == "" {
		return nil, "", errors.New("token reference is required")
	}
	scopes = normalizeStringList(scopes)
	capabilities = normalizeStringList(capabilities)
	if label == "" {
		label = email
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = tx.Rollback() }()
	var oldRef string
	err = tx.QueryRowContext(ctx, `SELECT token_ref FROM mailboxes
WHERE owner_user_id=$1 AND workspace=$2 AND provider=$3 AND provider_account_id=$4 FOR UPDATE`,
		ownerUserID, workspace, provider, providerAccountID).Scan(&oldRef)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, "", err
	}
	scopesJSON, _ := json.Marshal(scopes)
	capsJSON, _ := json.Marshal(capabilities)
	row := tx.QueryRowContext(ctx, `
INSERT INTO mailboxes(owner_user_id, workspace, provider, provider_account_id, email_address, label, token_ref,
    scopes, capabilities, status, last_error, last_verified_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,
    ARRAY(SELECT jsonb_array_elements_text($8::jsonb)),
    ARRAY(SELECT jsonb_array_elements_text($9::jsonb)),
    'connected','',now())
ON CONFLICT (owner_user_id, workspace, provider, provider_account_id)
DO UPDATE SET email_address=EXCLUDED.email_address, label=EXCLUDED.label, token_ref=EXCLUDED.token_ref,
    scopes=EXCLUDED.scopes, capabilities=EXCLUDED.capabilities, status='connected', last_error='',
    last_verified_at=now(), updated_at=now()
RETURNING `+mailboxCols,
		ownerUserID, workspace, provider, providerAccountID, email, label, tokenRef, string(scopesJSON), string(capsJSON))
	m, err := scanMailbox(row.Scan)
	if err != nil {
		return nil, "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, "", err
	}
	if oldRef == tokenRef {
		oldRef = ""
	}
	return m, oldRef, nil
}

// UpdateMailboxTokens stores a refreshed token bundle and refreshes capability
// metadata without changing grants.
func (d *DB) UpdateMailboxTokens(ctx context.Context, id int64, tokenRef string, scopes, capabilities []string, status, lastError string) error {
	if id <= 0 {
		return errors.New("mailbox id is required")
	}
	if status != "connected" && status != "needs_reauth" {
		return errors.New("invalid mailbox status")
	}
	if status == "connected" {
		lastError = ""
	}
	scopesJSON, _ := json.Marshal(normalizeStringList(scopes))
	capsJSON, _ := json.Marshal(normalizeStringList(capabilities))
	res, err := d.ExecContext(ctx, `
UPDATE mailboxes SET token_ref=CASE WHEN $2='' THEN token_ref ELSE $2 END,
    scopes=ARRAY(SELECT jsonb_array_elements_text($3::jsonb)),
    capabilities=ARRAY(SELECT jsonb_array_elements_text($4::jsonb)),
    status=$5, last_error=$6,
    last_verified_at=CASE WHEN $5='connected' THEN now() ELSE last_verified_at END,
    updated_at=now()
WHERE id=$1`, id, strings.TrimSpace(tokenRef), string(scopesJSON), string(capsJSON), status, strings.TrimSpace(lastError))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) SetMailboxStatus(ctx context.Context, id int64, status, lastError string) error {
	if status != "connected" && status != "needs_reauth" {
		return errors.New("invalid mailbox status")
	}
	res, err := d.ExecContext(ctx, `UPDATE mailboxes SET status=$2, last_error=$3, updated_at=now() WHERE id=$1`,
		id, status, strings.TrimSpace(lastError))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) ListMailboxes(ctx context.Context, ownerUserID int64, workspace string) ([]*Mailbox, error) {
	query := `SELECT ` + mailboxCols + ` FROM mailboxes WHERE owner_user_id=$1`
	args := []any{ownerUserID}
	if workspace != "" {
		if !validMailboxWorkspace(workspace) {
			return nil, errors.New("workspace must be pentest or bounty")
		}
		query += ` AND workspace=$2`
		args = append(args, workspace)
	}
	query += ` ORDER BY provider, lower(email_address), id`
	rows, err := d.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Mailbox{}
	for rows.Next() {
		m, err := scanMailbox(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (d *DB) GetMailbox(ctx context.Context, id int64) (*Mailbox, error) {
	m, err := scanMailbox(d.QueryRowContext(ctx, `SELECT `+mailboxCols+` FROM mailboxes WHERE id=$1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return m, err
}

func (d *DB) MailboxForUser(ctx context.Context, id, ownerUserID int64) (*Mailbox, error) {
	m, err := d.GetMailbox(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.OwnerUserID != ownerUserID {
		return nil, ErrNotFound
	}
	return m, nil
}

func (d *DB) DeleteMailbox(ctx context.Context, id, ownerUserID int64) error {
	var ref string
	err := d.QueryRowContext(ctx, `DELETE FROM mailboxes WHERE id=$1 AND owner_user_id=$2 RETURNING token_ref`, id, ownerUserID).Scan(&ref)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	_ = d.DeleteBlob(ctx, ref)
	return nil
}

// --- grants ---

const mailboxAccessSelect = `SELECT m.id, m.owner_user_id, m.workspace, m.provider, m.provider_account_id,
 m.email_address, m.label, m.token_ref, COALESCE(array_to_json(m.scopes)::text,'[]'),
 COALESCE(array_to_json(m.capabilities)::text,'[]'), m.status, m.last_error, m.last_verified_at,
 m.created_at, m.updated_at, g.allow_send`

func scanMailboxAccess(scan func(...any) error) (*MailboxAccess, error) {
	var a MailboxAccess
	var scopes, caps string
	var last sql.NullTime
	if err := scan(&a.ID, &a.OwnerUserID, &a.Workspace, &a.Provider, &a.ProviderAccountID,
		&a.EmailAddress, &a.Label, &a.TokenRef, &scopes, &caps, &a.Status, &a.LastError, &last,
		&a.CreatedAt, &a.UpdatedAt, &a.AllowSend); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(scopes), &a.Scopes)
	_ = json.Unmarshal([]byte(caps), &a.Capabilities)
	if last.Valid {
		a.LastVerifiedAt = &last.Time
	}
	return &a, nil
}

func (d *DB) ListProjectMailboxes(ctx context.Context, projectID int64) ([]*MailboxAccess, error) {
	rows, err := d.QueryContext(ctx, mailboxAccessSelect+`
FROM project_mailboxes g JOIN mailboxes m ON m.id=g.mailbox_id
WHERE g.project_id=$1 ORDER BY m.provider, lower(m.email_address)`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*MailboxAccess{}
	for rows.Next() {
		a, err := scanMailboxAccess(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (d *DB) SetProjectMailboxes(ctx context.Context, projectID, ownerUserID int64, grants []MailboxGrant) error {
	return d.replaceMailboxGrants(ctx, "project_mailboxes", "project_id", projectID, ownerUserID, grants)
}

func (d *DB) ListTaskMailboxes(ctx context.Context, taskID int64) ([]*MailboxAccess, error) {
	rows, err := d.QueryContext(ctx, mailboxAccessSelect+`
FROM task_mailboxes g JOIN mailboxes m ON m.id=g.mailbox_id
WHERE g.task_id=$1 ORDER BY m.provider, lower(m.email_address)`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*MailboxAccess{}
	for rows.Next() {
		a, err := scanMailboxAccess(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (d *DB) SetTaskMailboxes(ctx context.Context, taskID, ownerUserID int64, grants []MailboxGrant) error {
	return d.replaceMailboxGrants(ctx, "task_mailboxes", "task_id", taskID, ownerUserID, grants)
}

func (d *DB) ListConversationMailboxes(ctx context.Context, convID int64) ([]*MailboxAccess, error) {
	rows, err := d.QueryContext(ctx, mailboxAccessSelect+`
FROM conversation_mailboxes g JOIN mailboxes m ON m.id=g.mailbox_id
WHERE g.conversation_id=$1 ORDER BY m.provider, lower(m.email_address)`, convID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*MailboxAccess{}
	for rows.Next() {
		a, err := scanMailboxAccess(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (d *DB) SetConversationMailboxes(ctx context.Context, convID, ownerUserID int64, grants []MailboxGrant) error {
	return d.replaceMailboxGrants(ctx, "conversation_mailboxes", "conversation_id", convID, ownerUserID, grants)
}

// replaceMailboxGrants replaces the explicit selection for one scope. Mailbox
// ids that are not owned by ownerUserID are omitted rather than trusted.
func (d *DB) replaceMailboxGrants(ctx context.Context, table, column string, scopeID, ownerUserID int64, grants []MailboxGrant) error {
	if scopeID <= 0 || ownerUserID <= 0 {
		return errors.New("scope and owner are required")
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+column+`=$1`, scopeID); err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, g := range grants {
		if g.MailboxID <= 0 || seen[g.MailboxID] {
			continue
		}
		seen[g.MailboxID] = true
		if _, err := tx.ExecContext(ctx, `
INSERT INTO `+table+`(`+column+`, mailbox_id, owner_user_id, allow_send)
SELECT $1, id, owner_user_id, $2 FROM mailboxes WHERE id=$3 AND owner_user_id=$4`,
			scopeID, g.AllowSend, g.MailboxID, ownerUserID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// EffectiveTaskMailboxes returns the task's explicit selection, or its project
// defaults when no explicit task rows exist.
func (d *DB) EffectiveTaskMailboxes(ctx context.Context, taskID int64) ([]*MailboxAccess, error) {
	rows, err := d.ListTaskMailboxes(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		return rows, nil
	}
	var projectID sql.NullInt64
	if err := d.QueryRowContext(ctx, `SELECT project_id FROM tasks WHERE id=$1 AND deleted_at IS NULL`, taskID).Scan(&projectID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if !projectID.Valid || projectID.Int64 <= 0 {
		return []*MailboxAccess{}, nil
	}
	return d.ListProjectMailboxes(ctx, projectID.Int64)
}

// EffectiveConversationMailboxes returns the chat's explicit selection, or the
// defaults of its project when none is set.
func (d *DB) EffectiveConversationMailboxes(ctx context.Context, convID int64) ([]*MailboxAccess, error) {
	rows, err := d.ListConversationMailboxes(ctx, convID)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		return rows, nil
	}
	var projectID sql.NullInt64
	if err := d.QueryRowContext(ctx, `SELECT project_id FROM conversations WHERE id=$1`, convID).Scan(&projectID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if !projectID.Valid || projectID.Int64 <= 0 {
		return []*MailboxAccess{}, nil
	}
	return d.ListProjectMailboxes(ctx, projectID.Int64)
}

// --- outbox ---

const mailOutboxCols = `o.id, o.mailbox_id, o.owner_user_id, o.task_id, o.conversation_id, o.requested_by,
 COALESCE(o.to_addrs::text,'[]'), COALESCE(o.cc_addrs::text,'[]'),
 COALESCE(o.bcc_addrs::text,'[]'), o.subject, o.body, o.status, o.error,
 o.provider_message_id, o.created_at, o.decided_at, o.sent_at, m.email_address, m.provider`

func scanMailOutbox(scan func(...any) error) (*MailOutbox, error) {
	var o MailOutbox
	var taskID, convID sql.NullInt64
	var to, cc, bcc string
	var decided, sent sql.NullTime
	if err := scan(&o.ID, &o.MailboxID, &o.OwnerUserID, &taskID, &convID, &o.RequestedBy,
		&to, &cc, &bcc, &o.Subject, &o.Body, &o.Status, &o.Error, &o.ProviderMessageID,
		&o.CreatedAt, &decided, &sent, &o.MailboxEmail, &o.MailboxProvider); err != nil {
		return nil, err
	}
	if taskID.Valid {
		o.TaskID = &taskID.Int64
	}
	if convID.Valid {
		o.ConversationID = &convID.Int64
	}
	if decided.Valid {
		o.DecidedAt = &decided.Time
	}
	if sent.Valid {
		o.SentAt = &sent.Time
	}
	_ = json.Unmarshal([]byte(to), &o.To)
	_ = json.Unmarshal([]byte(cc), &o.CC)
	_ = json.Unmarshal([]byte(bcc), &o.BCC)
	return &o, nil
}

func validEmailList(in []string) []string {
	out := make([]string, 0, len(in))
	for _, raw := range in {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func (d *DB) CreateMailOutbox(ctx context.Context, mailboxID, ownerUserID int64, taskID, convID *int64, requestedBy string, to, cc, bcc []string, subject, body string) (*MailOutbox, error) {
	to = validEmailList(to)
	cc = validEmailList(cc)
	bcc = validEmailList(bcc)
	if len(to) == 0 {
		return nil, errors.New("at least one recipient is required")
	}
	toJSON, _ := json.Marshal(to)
	ccJSON, _ := json.Marshal(cc)
	bccJSON, _ := json.Marshal(bcc)
	row := d.QueryRowContext(ctx, `
WITH ins AS (
  INSERT INTO mail_outbox(mailbox_id, owner_user_id, task_id, conversation_id, requested_by,
      to_addrs, cc_addrs, bcc_addrs, subject, body)
  SELECT $1,$2,$3,$4,$5,$6::jsonb,$7::jsonb,$8::jsonb,$9,$10
  WHERE EXISTS (SELECT 1 FROM mailboxes WHERE id=$1 AND owner_user_id=$2)
  RETURNING *
)
SELECT o.id, o.mailbox_id, o.owner_user_id, o.task_id, o.conversation_id, o.requested_by,
 COALESCE(o.to_addrs::text,'[]'), COALESCE(o.cc_addrs::text,'[]'),
 COALESCE(o.bcc_addrs::text,'[]'), o.subject, o.body, o.status, o.error,
 o.provider_message_id, o.created_at, o.decided_at, o.sent_at, m.email_address, m.provider
FROM ins o JOIN mailboxes m ON m.id=o.mailbox_id`, mailboxID, ownerUserID, taskID, convID, strings.TrimSpace(requestedBy),
		string(toJSON), string(ccJSON), string(bccJSON), strings.TrimSpace(subject), body)
	o, err := scanMailOutbox(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return o, err
}

func (d *DB) ListMailOutbox(ctx context.Context, ownerUserID int64, workspace, status string) ([]*MailOutbox, error) {
	query := `SELECT ` + mailOutboxCols + ` FROM mail_outbox o JOIN mailboxes m ON m.id=o.mailbox_id
WHERE o.owner_user_id=$1`
	args := []any{ownerUserID}
	if workspace != "" {
		query += ` AND m.workspace=$2`
		args = append(args, workspace)
	}
	if status != "" {
		query += fmt.Sprintf(` AND o.status=$%d`, len(args)+1)
		args = append(args, status)
	}
	query += ` ORDER BY o.created_at DESC, o.id DESC LIMIT 200`
	rows, err := d.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*MailOutbox{}
	for rows.Next() {
		o, err := scanMailOutbox(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (d *DB) GetMailOutbox(ctx context.Context, id, ownerUserID int64) (*MailOutbox, error) {
	row := d.QueryRowContext(ctx, `SELECT `+mailOutboxCols+` FROM mail_outbox o JOIN mailboxes m ON m.id=o.mailbox_id
WHERE o.id=$1 AND o.owner_user_id=$2`, id, ownerUserID)
	o, err := scanMailOutbox(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return o, err
}

// ClaimMailOutbox moves a pending row to approved atomically, so two operators
// cannot approve and send the same message twice.
func (d *DB) ClaimMailOutbox(ctx context.Context, id, ownerUserID int64) (*MailOutbox, error) {
	res, err := d.ExecContext(ctx, `UPDATE mail_outbox SET status='approved', decided_at=now()
WHERE id=$1 AND owner_user_id=$2 AND status='pending'`, id, ownerUserID)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, ErrNotFound
	}
	return d.GetMailOutbox(ctx, id, ownerUserID)
}

func (d *DB) DenyMailOutbox(ctx context.Context, id, ownerUserID int64) error {
	res, err := d.ExecContext(ctx, `UPDATE mail_outbox SET status='denied', decided_at=now()
WHERE id=$1 AND owner_user_id=$2 AND status='pending'`, id, ownerUserID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) CompleteMailOutbox(ctx context.Context, id int64, providerMessageID string, sendErr error) error {
	if sendErr != nil {
		_, err := d.ExecContext(ctx, `UPDATE mail_outbox SET status='failed', error=$2 WHERE id=$1`, id, sendErr.Error())
		return err
	}
	_, err := d.ExecContext(ctx, `UPDATE mail_outbox SET status='sent', error='', provider_message_id=$2, sent_at=now() WHERE id=$1`, id, providerMessageID)
	return err
}
