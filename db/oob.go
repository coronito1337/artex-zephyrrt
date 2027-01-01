package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrPinnedEvidence = errors.New("evidence is pinned to a finding; unbind first")
	ErrLiveSession    = errors.New("session is still live; terminate it first")
	oobNodeTokenCol   = secretColumn{table: "oob_nodes", col: "auth_sealed"}
	oobNodeNgrokCol   = secretColumn{table: "oob_nodes", col: "ngrok_authtoken_sealed"}
	oobProbeTokenCol  = secretColumn{table: "oob_probes", col: "token_sealed"}
)

// OOBNode is one registered OOB node (built-in artex_node or Interactsh-compatible).
type OOBNode struct {
	ID            int64           `json:"id"`
	Name          string          `json:"name"`
	Kind          string          `json:"kind"`
	APIURL        string          `json:"api_url"`
	BaseDomain    string          `json:"base_domain"`
	AuthSealed    string          `json:"-"`
	HasAuth       bool            `json:"has_auth"`
	Capabilities  json.RawMessage `json:"capabilities"`
	Status        string          `json:"status"`
	SyncCursor    string          `json:"sync_cursor"`
	SessionCursor string          `json:"session_cursor"`
	IsDefault     bool            `json:"is_default"`
	Managed       bool            `json:"managed"`
	Transport     json.RawMessage `json:"transport"`
	HasNgrokAuth  bool            `json:"has_ngrok_auth"`
	LastPollAt    *time.Time      `json:"last_poll_at,omitempty"`
	LastSeenAt    *time.Time      `json:"last_seen_at,omitempty"`
	LastError     string          `json:"last_error"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

// OOBListener is one node listener configuration and its reported status.
type OOBListener struct {
	ID           int64     `json:"id"`
	NodeID       int64     `json:"node_id"`
	Port         int       `json:"port"`
	Transport    string    `json:"transport"`
	Mode         string    `json:"mode"`
	TLS          bool      `json:"tls"`
	Enabled      bool      `json:"enabled"`
	Interactive  bool      `json:"interactive"`
	RecordInput  bool      `json:"record_input"`
	MaxSessions  int       `json:"max_sessions"`
	IdleTimeoutS int       `json:"idle_timeout_s"`
	Status       string    `json:"status"`
	StatusDetail string    `json:"status_detail"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// OOBEndpoint is a project-scoped zone under a node's base OOB domain.
type OOBEndpoint struct {
	ID         int64           `json:"id"`
	ProjectID  int64           `json:"project_id"`
	NodeID     int64           `json:"node_id"`
	NodeName   string          `json:"node_name,omitempty"`
	BaseDomain string          `json:"base_domain,omitempty"`
	Name       string          `json:"name"`
	Subdomain  string          `json:"subdomain"`
	Domain     string          `json:"domain"`
	Status     string          `json:"status"`
	Settings   json.RawMessage `json:"settings"`
	CreatedBy  *int64          `json:"created_by,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	VerifiedAt *time.Time      `json:"verified_at,omitempty"`
}

// OOBProbe is one allocated callback token bound to a project/endpoint/task.
type OOBProbe struct {
	ID                string          `json:"id"`
	ProjectID         int64           `json:"project_id"`
	EndpointID        int64           `json:"endpoint_id"`
	TaskID            *int64          `json:"task_id,omitempty"`
	IntentID          *int64          `json:"intent_id,omitempty"`
	Label             string          `json:"label"`
	PayloadClass      string          `json:"payload_class"`
	Target            string          `json:"target"`
	Param             string          `json:"param"`
	Note              string          `json:"note"`
	CallbackDomain    string          `json:"callback_domain"`
	CallbackServices  json.RawMessage `json:"callback_services"`
	OriginExchangeID  string          `json:"origin_exchange_id,omitempty"`
	OriginHost        string          `json:"origin_host,omitempty"`
	OriginMethod      string          `json:"origin_method,omitempty"`
	OriginAmbiguous   bool            `json:"origin_ambiguous"`
	Status            string          `json:"status"`
	ExpiresAt         *time.Time      `json:"expires_at,omitempty"`
	CreatedAt         time.Time       `json:"created_at"`
	LastInteractionAt *time.Time      `json:"last_interaction_at,omitempty"`
	Token             string          `json:"token,omitempty"`
}

// OOBInteraction is one normalized callback or finalized shell session.
type OOBInteraction struct {
	ID              int64           `json:"id"`
	ProjectID       int64           `json:"project_id"`
	ProbeID         string          `json:"probe_id"`
	ProbeLabel      string          `json:"probe_label,omitempty"`
	EndpointID      int64           `json:"endpoint_id"`
	NodeID          int64           `json:"node_id"`
	NodeEventID     string          `json:"node_event_id"`
	InteractionKind string          `json:"interaction_kind"`
	Protocol        string          `json:"protocol"`
	Attribution     string          `json:"attribution"`
	ObservedAt      time.Time       `json:"observed_at"`
	ReceivedAt      time.Time       `json:"received_at"`
	RemoteAddr      string          `json:"remote_addr,omitempty"`
	RemotePseudonym string          `json:"remote_pseudonym,omitempty"`
	RemotePort      int             `json:"remote_port,omitempty"`
	ServerName      string          `json:"server_name,omitempty"`
	QueryName       string          `json:"query_name,omitempty"`
	QType           string          `json:"qtype,omitempty"`
	Method          string          `json:"method,omitempty"`
	Path            string          `json:"path,omitempty"`
	StatusCode      int             `json:"status_code,omitempty"`
	MailFrom        string          `json:"mail_from,omitempty"`
	RcptTo          []string        `json:"rcpt_to,omitempty"`
	Headers         json.RawMessage `json:"headers"`
	BodySHA256      string          `json:"body_sha256,omitempty"`
	BodySize        int             `json:"body_size"`
	BodyRef         string          `json:"body_ref,omitempty"`
	Summary         string          `json:"summary"`
	ExpiresAt       time.Time       `json:"expires_at"`
	Pinned          bool            `json:"pinned"`
	PinnedBy        []int64         `json:"pinned_by,omitempty"`
}

// OOBShellSession is the metadata of one reverse-shell / interactive callback.
type OOBShellSession struct {
	ID               string     `json:"id"`
	NodeID           int64      `json:"node_id"`
	ProjectID        *int64     `json:"project_id,omitempty"`
	ProbeID          string     `json:"probe_id,omitempty"`
	TaskID           *int64     `json:"task_id,omitempty"`
	EndpointID       *int64     `json:"endpoint_id,omitempty"`
	ListenerID       *int64     `json:"listener_id,omitempty"`
	ListenerPort     int        `json:"listener_port"`
	Transport        string     `json:"transport"`
	InteractionID    *int64     `json:"interaction_id,omitempty"`
	Attribution      string     `json:"attribution"`
	AttributionNote  string     `json:"attribution_note,omitempty"`
	State            string     `json:"state"`
	RemoteAddr       string     `json:"remote_addr,omitempty"`
	RemotePseudonym  string     `json:"remote_pseudonym,omitempty"`
	RemotePort       int        `json:"remote_port,omitempty"`
	ClientHint       string     `json:"client_hint,omitempty"`
	StartedAt        time.Time  `json:"started_at"`
	LastActivityAt   time.Time  `json:"last_activity_at"`
	EndedAt          *time.Time `json:"ended_at,omitempty"`
	BytesIn          int64      `json:"bytes_in"`
	BytesOut         int64      `json:"bytes_out"`
	TranscriptState  string     `json:"transcript_state"`
	TranscriptSHA256 string     `json:"transcript_sha256,omitempty"`
	TranscriptRef    string     `json:"transcript_ref,omitempty"`
	TranscriptSize   int64      `json:"transcript_size"`
	RecordedInput    bool       `json:"recorded_input"`
	ExpiresAt        time.Time  `json:"expires_at"`
	Pinned           bool       `json:"pinned"`
	PinnedBy         []int64    `json:"pinned_by,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// ShellSessionSync is the resolved node metadata written by the panel poller.
type ShellSessionSync struct {
	ID              string
	NodeID          int64
	ProjectID       *int64
	ProbeID         string
	TaskID          *int64
	EndpointID      *int64
	Attribution     string
	AttributionNote string
	ListenerPort    int
	Transport       string
	State           string
	RemoteAddr      string
	RemotePseudonym string
	RemotePort      int
	ClientHint      string
	StartedAt       time.Time
	LastActivityAt  time.Time
	EndedAt         *time.Time
	BytesIn         int64
	BytesOut        int64
	TranscriptState string
	RecordedInput   bool
	RetentionDays   int
}

// IngestInteractionParams is one resolved callback ready to persist.
type IngestInteractionParams struct {
	ProjectID       int64
	ProbeID         string
	TaskID          *int64
	EndpointID      int64
	NodeID          int64
	NodeEventID     string
	InteractionKind string
	Protocol        string
	Attribution     string
	ObservedAt      time.Time
	RemoteAddr      string
	RemotePseudonym string
	RemotePort      int
	ServerName      string
	QueryName       string
	QType           string
	Method          string
	Path            string
	StatusCode      int
	MailFrom        string
	RcptTo          []string
	Headers         json.RawMessage
	BodyRef         string
	BodySHA256      string
	BodySize        int
	Summary         string
	DedupeKey       string
	RetentionDays   int
}

// ---------- nodes ----------

const oobNodeCols = `id, name, kind, api_url, base_domain, COALESCE(auth_sealed,''), capabilities::text,
 status, sync_cursor, session_cursor, is_default, managed, transport::text,
 COALESCE(ngrok_authtoken_sealed,''), last_poll_at, last_seen_at, last_error, created_at, updated_at`

func scanOOBNode(scan func(...any) error) (*OOBNode, error) {
	var n OOBNode
	var caps, transport, ngrokSealed string
	var lp, ls sql.NullTime
	if err := scan(&n.ID, &n.Name, &n.Kind, &n.APIURL, &n.BaseDomain, &n.AuthSealed, &caps,
		&n.Status, &n.SyncCursor, &n.SessionCursor, &n.IsDefault, &n.Managed, &transport,
		&ngrokSealed, &lp, &ls, &n.LastError, &n.CreatedAt, &n.UpdatedAt); err != nil {
		return nil, err
	}
	n.HasAuth = n.AuthSealed != ""
	n.HasNgrokAuth = ngrokSealed != ""
	n.Capabilities = json.RawMessage(caps)
	if !json.Valid(n.Capabilities) || len(n.Capabilities) == 0 {
		n.Capabilities = json.RawMessage(`{}`)
	}
	n.Transport = json.RawMessage(transport)
	if !json.Valid(n.Transport) || len(n.Transport) == 0 {
		n.Transport = json.RawMessage(`{}`)
	}
	if lp.Valid {
		n.LastPollAt = &lp.Time
	}
	if ls.Valid {
		n.LastSeenAt = &ls.Time
	}
	return &n, nil
}

func (d *DB) ListOOBNodes(ctx context.Context) ([]*OOBNode, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+oobNodeCols+` FROM oob_nodes ORDER BY is_default DESC, name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*OOBNode{}
	for rows.Next() {
		n, err := scanOOBNode(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (d *DB) GetOOBNode(ctx context.Context, id int64) (*OOBNode, error) {
	n, err := scanOOBNode(d.QueryRowContext(ctx, `SELECT `+oobNodeCols+` FROM oob_nodes WHERE id=$1`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return n, err
}

// OOBNodeToken returns the decrypted admin bearer token for a node.
func (d *DB) OOBNodeToken(ctx context.Context, id int64) (string, error) {
	var sealed sql.NullString
	err := d.QueryRowContext(ctx, `SELECT auth_sealed FROM oob_nodes WHERE id=$1`, id).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if !sealed.Valid || sealed.String == "" {
		return "", nil
	}
	return openSecret(oobNodeTokenCol, sealed.String)
}

// SetOOBNodeToken stores (or clears, with an empty token) the sealed admin
// bearer token for a node. The panel generates one for a managed node so the
// local artex-oob admin API has a credential without an operator action.
func (d *DB) SetOOBNodeToken(ctx context.Context, id int64, token string) error {
	if token == "" {
		_, err := d.ExecContext(ctx, `UPDATE oob_nodes SET auth_sealed=NULL, updated_at=now() WHERE id=$1`, id)
		return err
	}
	sealed, err := sealSecret(oobNodeTokenCol, token)
	if err != nil {
		return err
	}
	_, err = d.ExecContext(ctx, `UPDATE oob_nodes SET auth_sealed=$2, updated_at=now() WHERE id=$1`, id, sealed)
	return err
}

// OOBNodeNgrokToken returns the decrypted ngrok authtoken for a node, or "".
func (d *DB) OOBNodeNgrokToken(ctx context.Context, id int64) (string, error) {
	var sealed sql.NullString
	err := d.QueryRowContext(ctx, `SELECT ngrok_authtoken_sealed FROM oob_nodes WHERE id=$1`, id).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if !sealed.Valid || sealed.String == "" {
		return "", nil
	}
	return openSecret(oobNodeNgrokCol, sealed.String)
}

// SetOOBNodeNgrokToken stores (or clears, with an empty token) the sealed
// ngrok authtoken on a node.
func (d *DB) SetOOBNodeNgrokToken(ctx context.Context, id int64, token string) error {
	if token == "" {
		_, err := d.ExecContext(ctx, `UPDATE oob_nodes SET ngrok_authtoken_sealed=NULL, updated_at=now() WHERE id=$1`, id)
		return err
	}
	sealed, err := sealSecret(oobNodeNgrokCol, token)
	if err != nil {
		return err
	}
	_, err = d.ExecContext(ctx, `UPDATE oob_nodes SET ngrok_authtoken_sealed=$2, updated_at=now() WHERE id=$1`, id, sealed)
	return err
}

// CreateOOBNode inserts a node; token is sealed at rest.
func (d *DB) CreateOOBNode(ctx context.Context, n *OOBNode, token string) (*OOBNode, error) {
	n.Name = strings.TrimSpace(n.Name)
	n.APIURL = strings.TrimRight(strings.TrimSpace(n.APIURL), "/")
	n.BaseDomain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(n.BaseDomain)), ".")
	if n.Name == "" || n.APIURL == "" || n.BaseDomain == "" {
		return nil, errors.New("node name, api_url and base_domain are required")
	}
	if n.Kind == "" {
		n.Kind = "artex_node"
	}
	if n.Kind != "artex_node" && n.Kind != "interactsh" && n.Kind != "ngrok" {
		return nil, errors.New("node kind must be artex_node, interactsh or ngrok")
	}
	if len(n.Capabilities) == 0 || !json.Valid(n.Capabilities) {
		n.Capabilities = json.RawMessage(`{}`)
	}
	if len(n.Transport) == 0 || !json.Valid(n.Transport) {
		n.Transport = json.RawMessage(`{}`)
	}
	sealed, err := sealSecret(oobNodeTokenCol, token)
	if err != nil {
		return nil, err
	}
	var id int64
	err = d.withTx(ctx, func(tx *sql.Tx) error {
		if n.IsDefault {
			if _, err := tx.ExecContext(ctx, `UPDATE oob_nodes SET is_default=false WHERE is_default`); err != nil {
				return err
			}
		}
		return tx.QueryRowContext(ctx, `
INSERT INTO oob_nodes(name, kind, api_url, base_domain, auth_sealed, capabilities, is_default, managed, transport)
VALUES ($1,$2,$3,$4,NULLIF($5,''),$6::jsonb,$7,$8,$9::jsonb) RETURNING id`,
			n.Name, n.Kind, n.APIURL, n.BaseDomain, sealed, string(n.Capabilities), n.IsDefault, n.Managed, string(n.Transport)).Scan(&id)
	})
	if err != nil {
		return nil, err
	}
	return d.GetOOBNode(ctx, id)
}

// UpdateOOBNode updates mutable fields. token == nil keeps the stored token; a
// pointer (even empty string) replaces/clears it.
func (d *DB) UpdateOOBNode(ctx context.Context, n *OOBNode, token *string) (*OOBNode, error) {
	n.APIURL = strings.TrimRight(strings.TrimSpace(n.APIURL), "/")
	n.BaseDomain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(n.BaseDomain)), ".")
	if n.Name == "" || n.APIURL == "" || n.BaseDomain == "" {
		return nil, errors.New("node name, api_url and base_domain are required")
	}
	err := d.withTx(ctx, func(tx *sql.Tx) error {
		if n.IsDefault {
			if _, err := tx.ExecContext(ctx, `UPDATE oob_nodes SET is_default=false WHERE is_default AND id<>$1`, n.ID); err != nil {
				return err
			}
		}
		transport := string(n.Transport)
		if transport == "" || !json.Valid(n.Transport) {
			transport = `{}`
		}
		if token == nil {
			_, err := tx.ExecContext(ctx, `UPDATE oob_nodes SET name=$2, kind=$3, api_url=$4, base_domain=$5, is_default=$6, managed=$7, transport=$8::jsonb, updated_at=now() WHERE id=$1`,
				n.ID, n.Name, n.Kind, n.APIURL, n.BaseDomain, n.IsDefault, n.Managed, transport)
			return err
		}
		sealed, err := sealSecret(oobNodeTokenCol, *token)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE oob_nodes SET name=$2, kind=$3, api_url=$4, base_domain=$5, is_default=$6, auth_sealed=NULLIF($7,''), managed=$8, transport=$9::jsonb, updated_at=now() WHERE id=$1`,
			n.ID, n.Name, n.Kind, n.APIURL, n.BaseDomain, n.IsDefault, sealed, n.Managed, transport)
		return err
	})
	if err != nil {
		return nil, err
	}
	return d.GetOOBNode(ctx, n.ID)
}

func (d *DB) DeleteOOBNode(ctx context.Context, id int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM oob_nodes WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetOOBNodeHealth records a poll result and advances cursors atomically.
// Empty cursor arguments keep the stored cursor.
func (d *DB) SetOOBNodeHealth(ctx context.Context, id int64, status, syncCursor, sessionCursor, lastErr string) error {
	seen := status == "online" || status == "degraded"
	_, err := d.ExecContext(ctx, `UPDATE oob_nodes SET status=$2,
 sync_cursor=CASE WHEN $3<>'' THEN $3 ELSE sync_cursor END,
 session_cursor=CASE WHEN $4<>'' THEN $4 ELSE session_cursor END,
 last_error=$5,
 last_poll_at=now(),
 last_seen_at=CASE WHEN $6 THEN now() ELSE last_seen_at END,
 updated_at=now() WHERE id=$1`, id, status, syncCursor, sessionCursor, lastErr, seen)
	return err
}

func (d *DB) SetOOBNodeCapabilities(ctx context.Context, id int64, caps json.RawMessage) error {
	_, err := d.ExecContext(ctx, `UPDATE oob_nodes SET capabilities=$2::jsonb, updated_at=now() WHERE id=$1`, id, string(caps))
	return err
}

// SetOOBNodeTransport replaces the stored transport for a node.
func (d *DB) SetOOBNodeTransport(ctx context.Context, id int64, transport json.RawMessage) error {
	_, err := d.ExecContext(ctx, `UPDATE oob_nodes SET transport=$2::jsonb, updated_at=now() WHERE id=$1`, id, string(transport))
	return err
}

// SetOOBNodeAPIURL points a node's admin client at a new endpoint, used when a
// managed node is moved to a different loopback port block.
func (d *DB) SetOOBNodeAPIURL(ctx context.Context, id int64, apiURL string) error {
	_, err := d.ExecContext(ctx, `UPDATE oob_nodes SET api_url=$2, updated_at=now() WHERE id=$1`, id, apiURL)
	return err
}

// ---------- listeners ----------

const listenerCols = `id, node_id, port, transport, mode, tls, enabled, interactive, record_input,
 max_sessions, idle_timeout_s, status, status_detail, created_at, updated_at`

func scanListener(scan func(...any) error) (*OOBListener, error) {
	var l OOBListener
	err := scan(&l.ID, &l.NodeID, &l.Port, &l.Transport, &l.Mode, &l.TLS, &l.Enabled, &l.Interactive,
		&l.RecordInput, &l.MaxSessions, &l.IdleTimeoutS, &l.Status, &l.StatusDetail, &l.CreatedAt, &l.UpdatedAt)
	return &l, err
}

func (d *DB) ListOOBListeners(ctx context.Context, nodeID int64) ([]*OOBListener, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+listenerCols+` FROM oob_node_listeners WHERE node_id=$1 ORDER BY port, transport`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*OOBListener{}
	for rows.Next() {
		l, err := scanListener(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ReplaceOOBListeners replaces a node's desired listener set with the statuses
// returned by the node. It preserves the listener id of unchanged ports so live
// sessions keep their listener reference.
func (d *DB) ReplaceOOBListeners(ctx context.Context, nodeID int64, ls []*OOBListener) error {
	return d.withTx(ctx, func(tx *sql.Tx) error {
		seen := map[string]bool{}
		for _, l := range ls {
			key := fmt.Sprintf("%d/%s", l.Port, l.Transport)
			seen[key] = true
			if l.Status == "" {
				l.Status = "pending"
			}
			if l.MaxSessions == 0 {
				l.MaxSessions = 16
			}
			if l.IdleTimeoutS == 0 {
				l.IdleTimeoutS = 900
			}
			var id int64
			err := tx.QueryRowContext(ctx, `
INSERT INTO oob_node_listeners(node_id, port, transport, mode, tls, enabled, interactive, record_input,
 max_sessions, idle_timeout_s, status, status_detail)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
ON CONFLICT (node_id, port, transport) DO UPDATE SET
 mode=EXCLUDED.mode, tls=EXCLUDED.tls, enabled=EXCLUDED.enabled, interactive=EXCLUDED.interactive,
 record_input=EXCLUDED.record_input, max_sessions=EXCLUDED.max_sessions, idle_timeout_s=EXCLUDED.idle_timeout_s,
 status=EXCLUDED.status, status_detail=EXCLUDED.status_detail, updated_at=now()
RETURNING id`, nodeID, l.Port, l.Transport, l.Mode, l.TLS, l.Enabled, l.Interactive, l.RecordInput,
				l.MaxSessions, l.IdleTimeoutS, l.Status, l.StatusDetail).Scan(&id)
			if err != nil {
				return err
			}
			l.ID = id
			l.NodeID = nodeID
		}
		rows, err := tx.QueryContext(ctx, `SELECT id, port, transport FROM oob_node_listeners WHERE node_id=$1`, nodeID)
		if err != nil {
			return err
		}
		var remove []int64
		for rows.Next() {
			var id int64
			var port int
			var transport string
			if rows.Scan(&id, &port, &transport) == nil && !seen[fmt.Sprintf("%d/%s", port, transport)] {
				remove = append(remove, id)
			}
		}
		rows.Close()
		for _, id := range remove {
			if _, err := tx.ExecContext(ctx, `DELETE FROM oob_node_listeners WHERE id=$1`, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---------- endpoints ----------

const endpointCols = `e.id, e.project_id, e.node_id, COALESCE(n.name,''), COALESCE(n.base_domain,''), e.name, e.subdomain,
 e.domain, e.status, e.settings::text, e.created_by, e.created_at, e.verified_at`

func scanEndpoint(scan func(...any) error) (*OOBEndpoint, error) {
	var e OOBEndpoint
	var settings string
	var cb sql.NullInt64
	var va sql.NullTime
	if err := scan(&e.ID, &e.ProjectID, &e.NodeID, &e.NodeName, &e.BaseDomain, &e.Name, &e.Subdomain,
		&e.Domain, &e.Status, &settings, &cb, &e.CreatedAt, &va); err != nil {
		return nil, err
	}
	e.Settings = json.RawMessage(settings)
	if !json.Valid(e.Settings) || len(e.Settings) == 0 {
		e.Settings = json.RawMessage(`{}`)
	}
	if cb.Valid {
		e.CreatedBy = &cb.Int64
	}
	if va.Valid {
		e.VerifiedAt = &va.Time
	}
	return &e, nil
}

func (d *DB) ListOOBEndpoints(ctx context.Context, projectID int64) ([]*OOBEndpoint, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+endpointCols+` FROM oob_endpoints e LEFT JOIN oob_nodes n ON n.id=e.node_id
 WHERE e.project_id=$1 ORDER BY e.id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*OOBEndpoint{}
	for rows.Next() {
		e, err := scanEndpoint(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (d *DB) GetOOBEndpoint(ctx context.Context, projectID, id int64) (*OOBEndpoint, error) {
	e, err := scanEndpoint(d.QueryRowContext(ctx, `SELECT `+endpointCols+` FROM oob_endpoints e LEFT JOIN oob_nodes n ON n.id=e.node_id
 WHERE e.project_id=$1 AND e.id=$2`, projectID, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return e, err
}

// CreateOOBEndpoint creates a project zone under node.base_domain. Subdomain
// defaults to the project slug; it must be a single DNS-safe label.
func (d *DB) CreateOOBEndpoint(ctx context.Context, projectID, nodeID int64, name, subdomain string, createdBy *int64) (*OOBEndpoint, error) {
	node, err := d.GetOOBNode(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	proj, err := d.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	subdomain = strings.ToLower(strings.TrimSpace(subdomain))
	if subdomain == "" {
		subdomain = proj.Slug
	}
	if !projectSlugRE.MatchString(subdomain) || strings.Contains(subdomain, ".") {
		return nil, errors.New("subdomain must be a single DNS-safe label ([a-z0-9-])")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = subdomain
	}
	domain := subdomain + "." + strings.TrimSuffix(strings.ToLower(node.BaseDomain), ".")
	var cb any
	if createdBy != nil && *createdBy > 0 {
		cb = *createdBy
	}
	var id int64
	err = d.QueryRowContext(ctx, `
INSERT INTO oob_endpoints(project_id, node_id, name, subdomain, domain, status, created_by)
VALUES ($1,$2,$3,$4,$5,'active',$6) RETURNING id`, projectID, nodeID, name, subdomain, domain, cb).Scan(&id)
	if err != nil {
		var pgErr interface{ SQLState() string }
		if errors.As(err, &pgErr) && pgErr.SQLState() == "23505" {
			return nil, errors.New("this project/node/subdomain already has an endpoint")
		}
		return nil, err
	}
	return d.GetOOBEndpoint(ctx, projectID, id)
}

func (d *DB) SetOOBEndpointStatus(ctx context.Context, projectID, id int64, status string) error {
	if status != "active" && status != "disabled" && status != "pending" {
		return errors.New("invalid endpoint status")
	}
	res, err := d.ExecContext(ctx, `UPDATE oob_endpoints SET status=$3, verified_at=CASE WHEN $3='active' THEN COALESCE(verified_at, now()) ELSE verified_at END WHERE project_id=$1 AND id=$2`, projectID, id, status)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) DeleteOOBEndpoint(ctx context.Context, projectID, id int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM oob_endpoints WHERE project_id=$1 AND id=$2`, projectID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- probes ----------

const probeCols = `id::text, project_id, endpoint_id, task_id, intent_id, label, payload_class, target, param, note,
 callback_domain, callback_services::text, COALESCE(origin_exchange_id,''), COALESCE(origin_host,''),
 COALESCE(origin_method,''), origin_ambiguous, status, expires_at, created_at, last_interaction_at`

func scanProbe(scan func(...any) error) (*OOBProbe, error) {
	var p OOBProbe
	var services string
	var task, intent sql.NullInt64
	var exp, last sql.NullTime
	if err := scan(&p.ID, &p.ProjectID, &p.EndpointID, &task, &intent, &p.Label, &p.PayloadClass, &p.Target,
		&p.Param, &p.Note, &p.CallbackDomain, &services, &p.OriginExchangeID, &p.OriginHost, &p.OriginMethod,
		&p.OriginAmbiguous, &p.Status, &exp, &p.CreatedAt, &last); err != nil {
		return nil, err
	}
	if task.Valid {
		p.TaskID = &task.Int64
	}
	if intent.Valid {
		p.IntentID = &intent.Int64
	}
	if exp.Valid {
		p.ExpiresAt = &exp.Time
	}
	if last.Valid {
		p.LastInteractionAt = &last.Time
	}
	p.CallbackServices = json.RawMessage(services)
	if !json.Valid(p.CallbackServices) || len(p.CallbackServices) == 0 {
		p.CallbackServices = json.RawMessage(`[]`)
	}
	return &p, nil
}

func hashProbeToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// CreateProbe persists a probe with its token stored sealed and its hash for lookup.
func (d *DB) CreateProbe(ctx context.Context, p *OOBProbe, token string) (*OOBProbe, error) {
	if strings.TrimSpace(p.ID) == "" || token == "" {
		return nil, errors.New("probe id and token are required")
	}
	if len(p.CallbackServices) == 0 {
		p.CallbackServices = json.RawMessage(`[]`)
	}
	var task, intent any
	if p.TaskID != nil {
		task = *p.TaskID
	}
	if p.IntentID != nil {
		intent = *p.IntentID
	}
	sealed, err := sealSecret(oobProbeTokenCol, token)
	if err != nil {
		return nil, err
	}
	_, err = d.ExecContext(ctx, `
INSERT INTO oob_probes(id, project_id, endpoint_id, task_id, intent_id, label, payload_class, target, param, note,
 token_hash, token_sealed, callback_domain, callback_services, expires_at)
VALUES ($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::jsonb,$15)`,
		p.ID, p.ProjectID, p.EndpointID, task, intent, p.Label, p.PayloadClass, p.Target, p.Param, p.Note,
		hashProbeToken(token), sealed, p.CallbackDomain, string(p.CallbackServices), p.ExpiresAt)
	if err != nil {
		return nil, err
	}
	got, err := d.GetProbeByID(ctx, p.ProjectID, p.ID)
	if err == nil {
		got.Token = token
	}
	return got, err
}

func (d *DB) GetProbeByID(ctx context.Context, projectID int64, id string) (*OOBProbe, error) {
	p, err := scanProbe(d.QueryRowContext(ctx, `SELECT `+probeCols+` FROM oob_probes WHERE project_id=$1 AND id=$2::uuid`, projectID, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (d *DB) GetProbeByIDAny(ctx context.Context, id string) (*OOBProbe, error) {
	p, err := scanProbe(d.QueryRowContext(ctx, `SELECT `+probeCols+` FROM oob_probes WHERE id=$1::uuid`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// GetProbeByToken returns the probe for a raw token, if any.
func (d *DB) GetProbeByToken(ctx context.Context, token string) (*OOBProbe, error) {
	p, err := scanProbe(d.QueryRowContext(ctx, `SELECT `+probeCols+` FROM oob_probes WHERE token_hash=$1`, hashProbeToken(token)).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (d *DB) ListProbes(ctx context.Context, projectID int64) ([]*OOBProbe, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+probeCols+` FROM oob_probes WHERE project_id=$1 ORDER BY created_at DESC LIMIT 500`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*OOBProbe{}
	for rows.Next() {
		p, err := scanProbe(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetActiveTaskProbe returns the newest active probe of the given payload class
// bound to one task inside a project, or ErrNotFound.
func (d *DB) GetActiveTaskProbe(ctx context.Context, projectID, taskID int64, payloadClass string) (*OOBProbe, error) {
	q := `SELECT ` + probeCols + ` FROM oob_probes WHERE project_id=$1 AND task_id=$2 AND status='active'`
	args := []any{projectID, taskID}
	if payloadClass != "" {
		q += ` AND payload_class=$3`
		args = append(args, payloadClass)
	}
	q += ` ORDER BY created_at DESC LIMIT 1`
	p, err := scanProbe(d.QueryRowContext(ctx, q, args...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

func (d *DB) CloseProbe(ctx context.Context, projectID int64, id string) error {
	res, err := d.ExecContext(ctx, `UPDATE oob_probes SET status='closed' WHERE project_id=$1 AND id=$2::uuid AND status='active'`, projectID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists bool
		_ = d.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM oob_probes WHERE project_id=$1 AND id=$2::uuid)`, projectID, id).Scan(&exists)
		if !exists {
			return ErrNotFound
		}
	}
	return nil
}

// ---------- interactions ----------

const interactionCols = `i.id, i.project_id, i.probe_id::text, COALESCE(p.label,''), i.endpoint_id, i.node_id, i.node_event_id,
 i.interaction_kind, i.protocol, i.attribution, i.observed_at, i.received_at,
 COALESCE(host(i.remote_addr),''), COALESCE(i.remote_pseudonym,''), COALESCE(i.remote_port,0),
 COALESCE(i.server_name,''), COALESCE(i.query_name,''), COALESCE(i.qtype,''), COALESCE(i.method,''),
 COALESCE(i.path,''), COALESCE(i.status_code,0), COALESCE(i.mail_from,''),
 COALESCE(array_to_string(i.rcpt_to, E'\n'),''), i.headers::text,
 COALESCE(encode(i.body_sha256,'hex'),''), COALESCE(i.body_size,0), COALESCE(i.body_ref,''),
 i.summary, i.expires_at,
 EXISTS(SELECT 1 FROM finding_oob_bindings b WHERE b.interaction_id=i.id)`

func scanInteraction(scan func(...any) error) (*OOBInteraction, error) {
	var x OOBInteraction
	var rcpt, headers string
	if err := scan(&x.ID, &x.ProjectID, &x.ProbeID, &x.ProbeLabel, &x.EndpointID, &x.NodeID, &x.NodeEventID,
		&x.InteractionKind, &x.Protocol, &x.Attribution, &x.ObservedAt, &x.ReceivedAt,
		&x.RemoteAddr, &x.RemotePseudonym, &x.RemotePort, &x.ServerName, &x.QueryName, &x.QType,
		&x.Method, &x.Path, &x.StatusCode, &x.MailFrom, &rcpt, &headers, &x.BodySHA256, &x.BodySize,
		&x.BodyRef, &x.Summary, &x.ExpiresAt, &x.Pinned); err != nil {
		return nil, err
	}
	if rcpt != "" {
		x.RcptTo = strings.Split(rcpt, "\n")
	}
	x.Headers = json.RawMessage(headers)
	if !json.Valid(x.Headers) || len(x.Headers) == 0 {
		x.Headers = json.RawMessage(`{}`)
	}
	return &x, nil
}

func interactionWhere(projectID int64, limit int, probeID, protocol, kind string) (string, []any) {
	q := `SELECT ` + interactionCols + ` FROM oob_interactions i LEFT JOIN oob_probes p ON p.id=i.probe_id WHERE i.project_id=$1`
	args := []any{projectID}
	n := 2
	if probeID != "" {
		q += fmt.Sprintf(` AND i.probe_id=$%d::uuid`, n)
		args = append(args, probeID)
		n++
	}
	if protocol != "" {
		q += fmt.Sprintf(` AND i.protocol=$%d`, n)
		args = append(args, protocol)
		n++
	}
	if kind != "" {
		q += fmt.Sprintf(` AND i.interaction_kind=$%d`, n)
		args = append(args, kind)
		n++
	}
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	q += fmt.Sprintf(` ORDER BY i.observed_at DESC, i.id DESC LIMIT $%d`, n)
	args = append(args, limit)
	return q, args
}

func (d *DB) ListInteractions(ctx context.Context, projectID int64, limit int, probeID, protocol, kind string) ([]*OOBInteraction, error) {
	q, args := interactionWhere(projectID, limit, probeID, protocol, kind)
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*OOBInteraction{}
	for rows.Next() {
		x, err := scanInteraction(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (d *DB) GetInteraction(ctx context.Context, projectID, id int64) (*OOBInteraction, error) {
	q := `SELECT ` + interactionCols + ` FROM oob_interactions i LEFT JOIN oob_probes p ON p.id=i.probe_id WHERE i.project_id=$1 AND i.id=$2`
	x, err := scanInteraction(d.QueryRowContext(ctx, q, projectID, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	by, err := d.interactionPinnedBy(ctx, id)
	if err == nil {
		x.PinnedBy = by
	}
	return x, nil
}

func (d *DB) interactionPinnedBy(ctx context.Context, interactionID int64) ([]int64, error) {
	rows, err := d.QueryContext(ctx, `SELECT finding_id FROM finding_oob_bindings WHERE interaction_id=$1 ORDER BY finding_id`, interactionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// IngestOOBInteraction is idempotent on (node_id, node_event_id). Body bytes are
// stored as a sealed blob with ref BodyRef before this call.
func (d *DB) IngestOOBInteraction(ctx context.Context, in IngestInteractionParams) (*OOBInteraction, bool, error) {
	if in.ObservedAt.IsZero() {
		in.ObservedAt = time.Now().UTC()
	}
	if in.RetentionDays <= 0 {
		in.RetentionDays = 7
	}
	if in.InteractionKind == "" {
		in.InteractionKind = "callback"
	}
	if in.Attribution == "" {
		in.Attribution = "token"
	}
	if len(in.Headers) == 0 || !json.Valid(in.Headers) {
		in.Headers = json.RawMessage(`{}`)
	}
	expires := in.ObservedAt.AddDate(0, 0, in.RetentionDays)
	var id int64
	var created bool
	err := d.withTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
INSERT INTO oob_interactions(project_id, probe_id, endpoint_id, node_id, node_event_id, interaction_kind, protocol,
 attribution, observed_at, remote_addr, remote_pseudonym, remote_port, server_name, query_name, qtype,
 method, path, status_code, mail_from, rcpt_to, headers, body_sha256, body_size, body_ref, summary,
 dedupe_key, expires_at)
VALUES ($1,$2::uuid,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')::inet,NULLIF($11,''),NULLIF($12,0),NULLIF($13,''),
 NULLIF($14,''),NULLIF($15,''),NULLIF($16,''),NULLIF($17,''),NULLIF($18,0),NULLIF($19,''),
 CASE WHEN $20='' THEN NULL ELSE string_to_array($20, E'\n') END, $21::jsonb,
 CASE WHEN $22='' THEN NULL ELSE decode($22,'hex') END, NULLIF($23,0), NULLIF($24,''), $25, NULLIF($26,''), $27)
ON CONFLICT (node_id, node_event_id) DO NOTHING
RETURNING id`,
			in.ProjectID, in.ProbeID, in.EndpointID, in.NodeID, in.NodeEventID, in.InteractionKind, in.Protocol,
			in.Attribution, in.ObservedAt, in.RemoteAddr, in.RemotePseudonym, in.RemotePort, in.ServerName,
			in.QueryName, in.QType, in.Method, in.Path, in.StatusCode, in.MailFrom, strings.Join(in.RcptTo, "\n"),
			string(in.Headers), in.BodySHA256, in.BodySize, in.BodyRef, in.Summary, in.DedupeKey, expires).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			// Already ingested: return the existing row without side effects.
			if err := tx.QueryRowContext(ctx, `SELECT id FROM oob_interactions WHERE node_id=$1 AND node_event_id=$2`, in.NodeID, in.NodeEventID).Scan(&id); err != nil {
				return err
			}
			return nil
		}
		if err != nil {
			return err
		}
		created = true
		if _, err := tx.ExecContext(ctx, `UPDATE oob_probes SET last_interaction_at=GREATEST(COALESCE(last_interaction_at, $2), $2) WHERE id=$1::uuid`, in.ProbeID, in.ObservedAt); err != nil {
			return err
		}
		if in.TaskID != nil && *in.TaskID > 0 && in.InteractionKind == "callback" {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO oob_outbox(interaction_id, project_id, task_id, state)
VALUES ($1,$2,$3,'pending') ON CONFLICT (interaction_id) DO NOTHING`, id, in.ProjectID, *in.TaskID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	x, err := d.GetInteraction(ctx, in.ProjectID, id)
	return x, created, err
}

// BindFindingOOB pins an interaction to a finding in the same project. It bumps
// findings.evidence_version so stale reports are flagged.
func (d *DB) BindFindingOOB(ctx context.Context, projectID, findingID int64, interactionID int64, role, note string) error {
	if role == "" {
		role = "proof"
	}
	if role != "proof" && role != "control" {
		return errors.New("role must be proof or control")
	}
	return d.withTx(ctx, func(tx *sql.Tx) error {
		var ok bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM findings f JOIN tasks t ON t.id=f.task_id WHERE f.id=$1 AND t.project_id=$2)`, findingID, projectID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		var kind string
		if err := tx.QueryRowContext(ctx, `SELECT interaction_kind FROM oob_interactions WHERE id=$1 AND project_id=$2 FOR SHARE`, interactionID, projectID).Scan(&kind); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if kind == "shell_session" {
			var state, ts string
			err := tx.QueryRowContext(ctx, `SELECT state, transcript_state FROM oob_shell_sessions WHERE interaction_id=$1`, interactionID).Scan(&state, &ts)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err == nil && (state == "live" || state == "detached" || (ts != "available" && ts != "truncated")) {
				return errors.New("shell session must be closed and its transcript available before binding")
			}
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO finding_oob_bindings(finding_id, interaction_id, role, note)
VALUES ($1,$2,$3,$4)
ON CONFLICT (finding_id, interaction_id, role) DO UPDATE SET note=EXCLUDED.note`, findingID, interactionID, role, note); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE findings SET evidence_version=evidence_version+1 WHERE id=$1`, findingID)
		return err
	})
}

// UnbindFindingOOB removes one finding/interaction binding and bumps the
// finding evidence version so stale reports are flagged.
func (d *DB) UnbindFindingOOB(ctx context.Context, projectID, findingID, interactionID int64) error {
	return d.withTx(ctx, func(tx *sql.Tx) error {
		var ok bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM findings f JOIN tasks t ON t.id=f.task_id WHERE f.id=$1 AND t.project_id=$2)`, findingID, projectID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM finding_oob_bindings WHERE finding_id=$1 AND interaction_id=$2`, findingID, interactionID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		_, err = tx.ExecContext(ctx, `UPDATE findings SET evidence_version=evidence_version+1 WHERE id=$1`, findingID)
		return err
	})
}

// DeleteInteraction removes one interaction (and linked unbound session/blob).
// A pinned interaction is refused unless unbind is true, in which case the
// bindings are removed and the finding evidence version is bumped.
func (d *DB) DeleteInteraction(ctx context.Context, projectID, id int64, unbind bool) error {
	return d.withTx(ctx, func(tx *sql.Tx) error {
		var kind string
		var bodyRef, transcriptRef sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT interaction_kind, body_ref FROM oob_interactions WHERE id=$1 AND project_id=$2 FOR UPDATE`, id, projectID).Scan(&kind, &bodyRef)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var pinned []int64
		rows, err := tx.QueryContext(ctx, `SELECT finding_id FROM finding_oob_bindings WHERE interaction_id=$1 FOR UPDATE`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var fid int64
			if rows.Scan(&fid) == nil {
				pinned = append(pinned, fid)
			}
		}
		rows.Close()
		if len(pinned) > 0 && !unbind {
			return ErrPinnedEvidence
		}
		if len(pinned) > 0 {
			if _, err := tx.ExecContext(ctx, `DELETE FROM finding_oob_bindings WHERE interaction_id=$1`, id); err != nil {
				return err
			}
			for _, fid := range pinned {
				if _, err := tx.ExecContext(ctx, `UPDATE findings SET evidence_version=evidence_version+1 WHERE id=$1`, fid); err != nil {
					return err
				}
			}
		}
		_ = tx.QueryRowContext(ctx, `SELECT transcript_ref FROM oob_shell_sessions WHERE interaction_id=$1`, id).Scan(&transcriptRef)
		if _, err := tx.ExecContext(ctx, `DELETE FROM oob_interactions WHERE id=$1`, id); err != nil {
			return err
		}
		_ = deleteBlobTx(ctx, tx, bodyRef.String)
		if transcriptRef.Valid && transcriptRef.String != bodyRef.String {
			_ = deleteBlobTx(ctx, tx, transcriptRef.String)
		}
		return nil
	})
}

// PurgeInteractions deletes expired or filtered unpinned interactions. Pinned
// interactions are skipped and counted; live sessions are never affected
// because shell-session interactions only exist after finalization.
func (d *DB) PurgeInteractions(ctx context.Context, projectID int64, probeID, protocol string, olderThanDays int, all, expiredOnly bool) (deleted, pinnedSkipped, blobs int, err error) {
	q := `SELECT i.id, i.body_ref, s.transcript_ref, i.interaction_kind, i.expires_at,
 EXISTS(SELECT 1 FROM finding_oob_bindings b WHERE b.interaction_id=i.id)
 FROM oob_interactions i LEFT JOIN oob_shell_sessions s ON s.interaction_id=i.id WHERE i.project_id=$1`
	args := []any{projectID}
	n := 2
	if probeID != "" {
		q += fmt.Sprintf(` AND i.probe_id=$%d::uuid`, n)
		args = append(args, probeID)
		n++
	}
	if protocol != "" {
		q += fmt.Sprintf(` AND i.protocol=$%d`, n)
		args = append(args, protocol)
		n++
	}
	if expiredOnly {
		q += ` AND i.expires_at <= now()`
	} else if olderThanDays > 0 {
		q += fmt.Sprintf(` AND i.observed_at < now() - make_interval(days => $%d)`, n)
		args = append(args, olderThanDays)
		n++
	}
	type row struct {
		id                     int64
		bodyRef, transcriptRef sql.NullString
		kind                   string
		expires                time.Time
		pinned                 bool
	}
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return 0, 0, 0, err
	}
	var targets []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.bodyRef, &r.transcriptRef, &r.kind, &r.expires, &r.pinned); err != nil {
			rows.Close()
			return 0, 0, 0, err
		}
		targets = append(targets, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, 0, err
	}
	for _, r := range targets {
		if r.pinned {
			pinnedSkipped++
			continue
		}
		err := d.withTx(ctx, func(tx *sql.Tx) error {
			var live int
			_ = tx.QueryRowContext(ctx, `SELECT count(*) FROM oob_shell_sessions WHERE interaction_id=$1 AND state IN ('live','detached')`, r.id).Scan(&live)
			if live > 0 {
				return ErrLiveSession
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM oob_interactions WHERE id=$1`, r.id); err != nil {
				return err
			}
			if r.bodyRef.Valid {
				if err := deleteBlobTx(ctx, tx, r.bodyRef.String); err == nil {
					blobs++
				}
			}
			if r.transcriptRef.Valid && r.transcriptRef.String != r.bodyRef.String {
				if err := deleteBlobTx(ctx, tx, r.transcriptRef.String); err == nil {
					blobs++
				}
			}
			return nil
		})
		if err != nil {
			if errors.Is(err, ErrLiveSession) {
				continue
			}
			return deleted, pinnedSkipped, blobs, err
		}
		deleted++
	}
	_ = all
	return deleted, pinnedSkipped, blobs, nil
}

// ---------- shell sessions ----------

const sessionCols = `s.id::text, s.node_id, s.project_id, COALESCE(s.probe_id::text,''), s.task_id, s.endpoint_id,
 s.listener_id, s.listener_port, s.transport, s.interaction_id, s.attribution, s.attribution_note, s.state,
 COALESCE(host(s.remote_addr),''), COALESCE(s.remote_pseudonym,''), COALESCE(s.remote_port,0), s.client_hint,
 s.started_at, s.last_activity_at, s.ended_at, s.bytes_in, s.bytes_out, s.transcript_state,
 COALESCE(encode(s.transcript_sha256,'hex'),''), COALESCE(s.transcript_ref,''), COALESCE(s.transcript_size,0),
 s.recorded_input, s.expires_at,
 (s.interaction_id IS NOT NULL AND EXISTS(SELECT 1 FROM finding_oob_bindings b WHERE b.interaction_id=s.interaction_id)),
 s.created_at, s.updated_at`

// scanShell scans one row selected with sessionCols (31 columns).
func scanShell(scan func(...any) error) (*OOBShellSession, error) {
	var s OOBShellSession
	var pid, tid, eid, lid, iid sql.NullInt64
	var ea sql.NullTime
	if err := scan(&s.ID, &s.NodeID, &pid, &s.ProbeID, &tid, &eid, &lid, &s.ListenerPort, &s.Transport,
		&iid, &s.Attribution, &s.AttributionNote, &s.State, &s.RemoteAddr, &s.RemotePseudonym, &s.RemotePort,
		&s.ClientHint, &s.StartedAt, &s.LastActivityAt, &ea, &s.BytesIn, &s.BytesOut, &s.TranscriptState,
		&s.TranscriptSHA256, &s.TranscriptRef, &s.TranscriptSize, &s.RecordedInput, &s.ExpiresAt, &s.Pinned,
		&s.CreatedAt, &s.UpdatedAt); err != nil {
		return nil, err
	}
	if pid.Valid {
		s.ProjectID = &pid.Int64
	}
	if tid.Valid {
		s.TaskID = &tid.Int64
	}
	if eid.Valid {
		s.EndpointID = &eid.Int64
	}
	if lid.Valid {
		s.ListenerID = &lid.Int64
	}
	if iid.Valid {
		s.InteractionID = &iid.Int64
	}
	if ea.Valid {
		s.EndedAt = &ea.Time
	}
	return &s, nil
}

// UpsertShellSession mirrors node session metadata. Once a session is attributed
// (project_id set), later updates can never move it to another project.
func (d *DB) UpsertShellSession(ctx context.Context, in ShellSessionSync) (*OOBShellSession, error) {
	if in.ID == "" {
		return nil, errors.New("session id is required")
	}
	if in.Transport == "" {
		in.Transport = "tcp"
	}
	if in.State == "" {
		in.State = "live"
	}
	if in.TranscriptState == "" {
		in.TranscriptState = "pending"
	}
	if in.Attribution == "" {
		in.Attribution = "unattributed"
	}
	live := in.State == "live" || in.State == "detached"
	retDays := in.RetentionDays
	if retDays <= 0 {
		retDays = 7
	}
	if in.ProjectID == nil {
		retDays = 7
	}
	expires := in.StartedAt.AddDate(0, 0, 30)
	if !live {
		end := in.StartedAt
		if in.EndedAt != nil {
			end = *in.EndedAt
		}
		expires = end.AddDate(0, 0, retDays)
	}
	var proj, task, ep any
	if in.ProjectID != nil {
		proj = *in.ProjectID
	}
	if in.TaskID != nil {
		task = *in.TaskID
	}
	if in.EndpointID != nil {
		ep = *in.EndpointID
	}
	_, err := d.ExecContext(ctx, `
INSERT INTO oob_shell_sessions(id, node_id, project_id, probe_id, task_id, endpoint_id, listener_port, transport,
 attribution, attribution_note, state, remote_addr, remote_pseudonym, remote_port, client_hint,
 started_at, last_activity_at, ended_at, bytes_in, bytes_out, transcript_state, recorded_input, expires_at)
VALUES ($1::uuid,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8,$9,$10,$11,NULLIF($12,'')::inet,NULLIF($13,''),NULLIF($14,0),
 $15,$16,$17,$18,$19,$20,$21,$22,$23)
ON CONFLICT (id) DO UPDATE SET
 state=EXCLUDED.state,
 remote_addr=COALESCE(EXCLUDED.remote_addr, oob_shell_sessions.remote_addr),
 remote_pseudonym=COALESCE(EXCLUDED.remote_pseudonym, oob_shell_sessions.remote_pseudonym),
 remote_port=COALESCE(EXCLUDED.remote_port, oob_shell_sessions.remote_port),
 client_hint=CASE WHEN EXCLUDED.client_hint<>'' THEN EXCLUDED.client_hint ELSE oob_shell_sessions.client_hint END,
 last_activity_at=GREATEST(oob_shell_sessions.last_activity_at, EXCLUDED.last_activity_at),
 ended_at=COALESCE(EXCLUDED.ended_at, oob_shell_sessions.ended_at),
 bytes_in=GREATEST(oob_shell_sessions.bytes_in, EXCLUDED.bytes_in),
 bytes_out=GREATEST(oob_shell_sessions.bytes_out, EXCLUDED.bytes_out),
 recorded_input=EXCLUDED.recorded_input,
 listener_port=CASE WHEN oob_shell_sessions.project_id IS NULL AND oob_shell_sessions.attribution='unattributed' THEN EXCLUDED.listener_port ELSE oob_shell_sessions.listener_port END,
 project_id=CASE WHEN oob_shell_sessions.project_id IS NULL AND oob_shell_sessions.attribution='unattributed' THEN EXCLUDED.project_id ELSE oob_shell_sessions.project_id END,
 probe_id=CASE WHEN oob_shell_sessions.project_id IS NULL AND oob_shell_sessions.attribution='unattributed' THEN EXCLUDED.probe_id ELSE oob_shell_sessions.probe_id END,
 task_id=CASE WHEN oob_shell_sessions.project_id IS NULL AND oob_shell_sessions.attribution='unattributed' THEN EXCLUDED.task_id ELSE oob_shell_sessions.task_id END,
 endpoint_id=CASE WHEN oob_shell_sessions.project_id IS NULL AND oob_shell_sessions.attribution='unattributed' THEN EXCLUDED.endpoint_id ELSE oob_shell_sessions.endpoint_id END,
 attribution=CASE WHEN oob_shell_sessions.project_id IS NULL AND oob_shell_sessions.attribution='unattributed' THEN EXCLUDED.attribution ELSE oob_shell_sessions.attribution END,
 attribution_note=CASE WHEN oob_shell_sessions.project_id IS NULL AND oob_shell_sessions.attribution='unattributed' THEN EXCLUDED.attribution_note ELSE oob_shell_sessions.attribution_note END,
 expires_at=CASE WHEN EXCLUDED.state NOT IN ('live','detached') THEN EXCLUDED.expires_at ELSE oob_shell_sessions.expires_at END,
 updated_at=now()`,
		in.ID, in.NodeID, proj, in.ProbeID, task, ep, in.ListenerPort, in.Transport,
		in.Attribution, in.AttributionNote, in.State, in.RemoteAddr, in.RemotePseudonym, in.RemotePort,
		in.ClientHint, in.StartedAt, in.LastActivityAt, in.EndedAt, in.BytesIn, in.BytesOut,
		in.TranscriptState, in.RecordedInput, expires)
	if err != nil {
		return nil, err
	}
	return d.GetShellSessionAny(ctx, in.ID)
}

func (d *DB) GetShellSessionAny(ctx context.Context, id string) (*OOBShellSession, error) {
	q := `SELECT ` + sessionCols + ` FROM oob_shell_sessions s WHERE s.id=$1::uuid`
	s, err := scanShell(d.QueryRowContext(ctx, q, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	by, _ := d.sessionPinnedBy(ctx, s.InteractionID)
	s.PinnedBy = by
	return s, nil
}

func (d *DB) sessionPinnedBy(ctx context.Context, interactionID *int64) ([]int64, error) {
	if interactionID == nil {
		return nil, nil
	}
	return d.interactionPinnedBy(ctx, *interactionID)
}

func (d *DB) GetShellSession(ctx context.Context, projectID int64, id string) (*OOBShellSession, error) {
	q := `SELECT ` + sessionCols + ` FROM oob_shell_sessions s WHERE s.id=$1::uuid AND s.project_id=$2`
	s, err := scanShell(d.QueryRowContext(ctx, q, id, projectID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.PinnedBy, _ = d.sessionPinnedBy(ctx, s.InteractionID)
	return s, nil
}

func (d *DB) ListShellSessions(ctx context.Context, projectID int64, limit int) ([]*OOBShellSession, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	q := `SELECT ` + sessionCols + ` FROM oob_shell_sessions s WHERE s.project_id=$1 ORDER BY s.started_at DESC LIMIT $2`
	rows, err := d.QueryContext(ctx, q, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*OOBShellSession{}
	for rows.Next() {
		s, err := scanShell(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListShellSessionsByTask lists the reverse-shell sessions attributed to one
// task inside a project. The task_id is always derived server-side from the
// project-scoped probe, so a task can only ever see its own sessions.
func (d *DB) ListShellSessionsByTask(ctx context.Context, projectID, taskID int64, limit int) ([]*OOBShellSession, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	q := `SELECT ` + sessionCols + ` FROM oob_shell_sessions s WHERE s.project_id=$1 AND s.task_id=$2 ORDER BY s.started_at DESC LIMIT $3`
	rows, err := d.QueryContext(ctx, q, projectID, taskID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*OOBShellSession{}
	for rows.Next() {
		s, err := scanShell(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListQuarantineSessions lists unattributed sessions (project_id IS NULL). These
// are only exposed through the system-scoped quarantine routes.
func (d *DB) ListQuarantineSessions(ctx context.Context) ([]*OOBShellSession, error) {
	q := `SELECT ` + sessionCols + ` FROM oob_shell_sessions s WHERE s.project_id IS NULL ORDER BY s.started_at DESC LIMIT 500`
	rows, err := d.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*OOBShellSession{}
	for rows.Next() {
		s, err := scanShell(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// StoreShellTranscript records a sealed transcript reference on a session.
func (d *DB) StoreShellTranscript(ctx context.Context, sessionID, state, sha, ref string, size int64, retentionDays int) error {
	if retentionDays <= 0 {
		retentionDays = 7
	}
	_, err := d.ExecContext(ctx, `UPDATE oob_shell_sessions SET transcript_state=$2,
 transcript_sha256=CASE WHEN $3='' THEN transcript_sha256 ELSE decode($3,'hex') END,
 transcript_ref=NULLIF($4,''), transcript_size=$5,
 expires_at=CASE WHEN state NOT IN ('live','detached') THEN COALESCE(ended_at, started_at) + make_interval(days => $6) ELSE expires_at END,
 updated_at=now() WHERE id=$1::uuid`, sessionID, state, sha, ref, size, retentionDays)
	return err
}

// FinalizeShellSession links a shell session to its finalized interaction.
func (d *DB) FinalizeShellSession(ctx context.Context, sessionID string, interactionID int64, state, sha, ref string, size int64, retentionDays int) error {
	if retentionDays <= 0 {
		retentionDays = 7
	}
	_, err := d.ExecContext(ctx, `UPDATE oob_shell_sessions SET interaction_id=$2, transcript_state=$3,
 transcript_sha256=CASE WHEN $4='' THEN transcript_sha256 ELSE decode($4,'hex') END,
 transcript_ref=NULLIF($5,''), transcript_size=$6,
 expires_at=COALESCE(ended_at, started_at) + make_interval(days => $7), updated_at=now() WHERE id=$1::uuid`,
		sessionID, interactionID, state, sha, ref, size, retentionDays)
	return err
}

// ClaimQuarantineSession attaches an unattributed session to a project/probe.
func (d *DB) ClaimQuarantineSession(ctx context.Context, sessionID string, projectID int64, probeID string, endpointID, taskID int64, note string) (*OOBShellSession, error) {
	if strings.TrimSpace(note) == "" {
		return nil, errors.New("a claim note is required")
	}
	err := d.withTx(ctx, func(tx *sql.Tx) error {
		var piden sql.NullInt64
		var attr string
		err := tx.QueryRowContext(ctx, `SELECT project_id, attribution FROM oob_shell_sessions WHERE id=$1::uuid FOR UPDATE`, sessionID).Scan(&piden, &attr)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if piden.Valid {
			return errors.New("session is already attributed to a project")
		}
		if attr != "unattributed" {
			return errors.New("session is not quarantined")
		}
		var pProj, pEp int64
		var pStatus string
		var pExpired sql.NullTime
		err = tx.QueryRowContext(ctx, `SELECT project_id, endpoint_id, status, expires_at FROM oob_probes WHERE id=$1::uuid`, probeID).Scan(&pProj, &pEp, &pStatus, &pExpired)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("probe not found")
		}
		if err != nil {
			return err
		}
		if pProj != projectID || (endpointID != 0 && pEp != endpointID) {
			return errors.New("probe does not belong to this project/endpoint")
		}
		var taskArg any
		if taskID > 0 {
			taskArg = taskID
		}
		_, err = tx.ExecContext(ctx, `UPDATE oob_shell_sessions SET project_id=$2, probe_id=$3::uuid, endpoint_id=$4, task_id=$5,
 attribution='operator_claim', attribution_note=$6, updated_at=now() WHERE id=$1::uuid`, sessionID, projectID, probeID, pEp, taskArg, note)
		return err
	})
	if err != nil {
		return nil, err
	}
	return d.GetShellSession(ctx, projectID, sessionID)
}

// DeleteShellSession removes a closed, unpinned session and its transcript blob.
// A live session is refused with ErrLiveSession; a pinned one requires unbind.
func (d *DB) DeleteShellSession(ctx context.Context, projectID int64, id string, unbind bool) error {
	return d.withTx(ctx, func(tx *sql.Tx) error {
		var state string
		var interaction sql.NullInt64
		var ref sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT state, interaction_id, transcript_ref FROM oob_shell_sessions WHERE id=$1::uuid AND project_id=$2 FOR UPDATE`, id, projectID).Scan(&state, &interaction, &ref)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if state == "live" || state == "detached" {
			return ErrLiveSession
		}
		var pinned []int64
		if interaction.Valid {
			rows, err := tx.QueryContext(ctx, `SELECT finding_id FROM finding_oob_bindings WHERE interaction_id=$1 FOR UPDATE`, interaction.Int64)
			if err != nil {
				return err
			}
			for rows.Next() {
				var fid int64
				if rows.Scan(&fid) == nil {
					pinned = append(pinned, fid)
				}
			}
			rows.Close()
		}
		if len(pinned) > 0 && !unbind {
			return ErrPinnedEvidence
		}
		if len(pinned) > 0 {
			if _, err := tx.ExecContext(ctx, `DELETE FROM finding_oob_bindings WHERE interaction_id=$1`, interaction.Int64); err != nil {
				return err
			}
			for _, fid := range pinned {
				if _, err := tx.ExecContext(ctx, `UPDATE findings SET evidence_version=evidence_version+1 WHERE id=$1`, fid); err != nil {
					return err
				}
			}
		}
		if interaction.Valid {
			// Cascades the session row and any interaction body/outbox rows.
			if _, err := tx.ExecContext(ctx, `DELETE FROM oob_interactions WHERE id=$1`, interaction.Int64); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM oob_shell_sessions WHERE id=$1::uuid AND project_id=$2`, id, projectID); err != nil {
			return err
		}
		if ref.Valid {
			_ = deleteBlobTx(ctx, tx, ref.String)
		}
		return nil
	})
}

// PurgeQuarantine removes unattributed sessions (by id or all).
func (d *DB) PurgeQuarantineSessions(ctx context.Context, id string) (int, error) {
	type target struct {
		id   string
		ref  sql.NullString
		live bool
	}
	q := `SELECT id::text, transcript_ref, state IN ('live','detached') FROM oob_shell_sessions WHERE project_id IS NULL`
	args := []any{}
	if id != "" {
		q += ` AND id=$1::uuid`
		args = append(args, id)
	}
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	var targets []target
	for rows.Next() {
		var t target
		if rows.Scan(&t.id, &t.ref, &t.live) == nil {
			targets = append(targets, t)
		}
	}
	rows.Close()
	deleted := 0
	for _, t := range targets {
		if t.live {
			continue
		}
		err := d.withTx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `DELETE FROM oob_shell_sessions WHERE id=$1::uuid AND project_id IS NULL`, t.id); err != nil {
				return err
			}
			if t.ref.Valid {
				return deleteBlobTx(ctx, tx, t.ref.String)
			}
			return nil
		})
		if err == nil {
			deleted++
		}
	}
	return deleted, nil
}

// PurgeSessions deletes closed unpinned project sessions matching filters.
func (d *DB) PurgeSessions(ctx context.Context, projectID int64, olderThanDays int, state string) (deleted, skipped, blobs int, err error) {
	q := `SELECT s.id::text, s.state, s.transcript_ref, s.interaction_id,
 (s.interaction_id IS NOT NULL AND EXISTS(SELECT 1 FROM finding_oob_bindings b WHERE b.interaction_id=s.interaction_id))
 FROM oob_shell_sessions s WHERE s.project_id=$1`
	args := []any{projectID}
	n := 2
	if olderThanDays > 0 {
		q += fmt.Sprintf(` AND s.started_at < now() - make_interval(days => $%d)`, n)
		args = append(args, olderThanDays)
		n++
	}
	if state != "" {
		q += fmt.Sprintf(` AND s.state=$%d`, n)
		args = append(args, state)
		n++
	}
	q += ` AND s.state NOT IN ('live','detached')`
	rows, err := d.QueryContext(ctx, q, args...)
	if err != nil {
		return 0, 0, 0, err
	}
	type target struct {
		id          string
		state       string
		ref         sql.NullString
		interaction sql.NullInt64
		pinned      bool
	}
	var targets []target
	for rows.Next() {
		var t target
		if rows.Scan(&t.id, &t.state, &t.ref, &t.interaction, &t.pinned) == nil {
			targets = append(targets, t)
		}
	}
	rows.Close()
	for _, t := range targets {
		if t.pinned {
			skipped++
			continue
		}
		err := d.withTx(ctx, func(tx *sql.Tx) error {
			if t.interaction.Valid {
				var bodyRef sql.NullString
				_ = tx.QueryRowContext(ctx, `SELECT body_ref FROM oob_interactions WHERE id=$1`, t.interaction.Int64).Scan(&bodyRef)
				if _, err := tx.ExecContext(ctx, `DELETE FROM oob_interactions WHERE id=$1`, t.interaction.Int64); err != nil {
					return err
				}
				if bodyRef.Valid {
					_ = deleteBlobTx(ctx, tx, bodyRef.String)
					blobs++
				}
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM oob_shell_sessions WHERE id=$1::uuid`, t.id); err != nil {
				return err
			}
			if t.ref.Valid {
				_ = deleteBlobTx(ctx, tx, t.ref.String)
				blobs++
			}
			return nil
		})
		if err == nil {
			deleted++
		}
	}
	return deleted, skipped, blobs, err
}

// PruneOOB applies per-project retention to OOB interactions and shell sessions,
// never touching pinned evidence, live sessions, or mixing project data.
func (d *DB) PruneOOB(ctx context.Context) (interactions, sessions, blobs int, err error) {
	projects, err := d.ListProjects(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	for _, p := range projects {
		// Interactions first: deleting one cascades its unbound session.
		type rowT struct {
			id    int64
			body  sql.NullString
			ref   sql.NullString
			inter string
		}
		rows, qerr := d.QueryContext(ctx, `
SELECT i.id, i.body_ref, s.transcript_ref FROM oob_interactions i
LEFT JOIN oob_shell_sessions s ON s.interaction_id=i.id
WHERE i.project_id=$1 AND i.expires_at <= now()
  AND NOT EXISTS(SELECT 1 FROM finding_oob_bindings b WHERE b.interaction_id=i.id)
  AND COALESCE(s.state,'') NOT IN ('live','detached')
ORDER BY i.id LIMIT 500`, p.ID)
		if qerr != nil {
			return interactions, sessions, blobs, qerr
		}
		var targets []rowT
		for rows.Next() {
			var t rowT
			if rows.Scan(&t.id, &t.body, &t.ref) == nil {
				targets = append(targets, t)
			}
		}
		rows.Close()
		for _, t := range targets {
			err := d.withTx(ctx, func(tx *sql.Tx) error {
				if _, err := tx.ExecContext(ctx, `DELETE FROM oob_interactions WHERE id=$1 AND project_id=$2`, t.id, p.ID); err != nil {
					return err
				}
				if t.body.Valid {
					if err := deleteBlobTx(ctx, tx, t.body.String); err == nil {
						blobs++
					}
				}
				if t.ref.Valid && t.ref.String != t.body.String {
					if err := deleteBlobTx(ctx, tx, t.ref.String); err == nil {
						blobs++
					}
				}
				return nil
			})
			if err == nil {
				interactions++
			}
		}
		// Expired sessions with no interaction (e.g. claimed after close, or pending finalize).
		srows, qerr := d.QueryContext(ctx, `
SELECT id::text, transcript_ref FROM oob_shell_sessions s
WHERE s.project_id=$1 AND s.state NOT IN ('live','detached') AND s.expires_at <= now()
  AND (s.interaction_id IS NULL OR NOT EXISTS(SELECT 1 FROM finding_oob_bindings b WHERE b.interaction_id=s.interaction_id))
LIMIT 500`, p.ID)
		if qerr != nil {
			return interactions, sessions, blobs, qerr
		}
		type sT struct {
			id  string
			ref sql.NullString
		}
		var sts []sT
		for srows.Next() {
			var t sT
			if srows.Scan(&t.id, &t.ref) == nil {
				sts = append(sts, t)
			}
		}
		srows.Close()
		for _, t := range sts {
			err := d.withTx(ctx, func(tx *sql.Tx) error {
				if _, err := tx.ExecContext(ctx, `DELETE FROM oob_shell_sessions WHERE id=$1::uuid AND project_id=$2`, t.id, p.ID); err != nil {
					return err
				}
				if t.ref.Valid {
					return deleteBlobTx(ctx, tx, t.ref.String)
				}
				return nil
			})
			if err == nil {
				sessions++
			}
		}
	}
	// Quarantine sessions expire 7 days after node ingest.
	qrows, qerr := d.QueryContext(ctx, `SELECT id::text, transcript_ref FROM oob_shell_sessions WHERE project_id IS NULL AND state NOT IN ('live','detached') AND expires_at <= now() LIMIT 500`)
	if qerr == nil {
		type qt struct {
			id  string
			ref sql.NullString
		}
		var qs []qt
		for qrows.Next() {
			var t qt
			if qrows.Scan(&t.id, &t.ref) == nil {
				qs = append(qs, t)
			}
		}
		qrows.Close()
		for _, t := range qs {
			err := d.withTx(ctx, func(tx *sql.Tx) error {
				if _, err := tx.ExecContext(ctx, `DELETE FROM oob_shell_sessions WHERE id=$1::uuid AND project_id IS NULL`, t.id); err != nil {
					return err
				}
				if t.ref.Valid {
					return deleteBlobTx(ctx, tx, t.ref.String)
				}
				return nil
			})
			if err == nil {
				sessions++
			}
		}
	}
	return interactions, sessions, blobs, nil
}

// ListOOBSessionProbes resolves the active endpoint/probe metadata needed by a
// session attach gate without crossing project boundaries.
func (d *DB) LiveProjectSessionsForProbe(ctx context.Context, projectID int64, probeID string) ([]*OOBShellSession, error) {
	q := `SELECT ` + sessionCols + ` FROM oob_shell_sessions s
WHERE s.project_id=$1 AND s.probe_id=$2::uuid AND s.state IN ('live','detached') ORDER BY s.started_at DESC`
	rows, err := d.QueryContext(ctx, q, projectID, probeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*OOBShellSession{}
	for rows.Next() {
		s, err := scanShell(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ActiveEndpointForDomain finds the endpoint matching host by longest suffix.
func (d *DB) ActiveEndpointForDomain(ctx context.Context, host string) (*OOBEndpoint, error) {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" {
		return nil, ErrNotFound
	}
	e, err := scanEndpoint(d.QueryRowContext(ctx, `SELECT `+endpointCols+` FROM oob_endpoints e LEFT JOIN oob_nodes n ON n.id=e.node_id
WHERE e.status='active' AND ($1 = e.domain OR right($1, length(e.domain)+1) = '.' || e.domain)
ORDER BY length(e.domain) DESC LIMIT 1`, host).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return e, err
}

// SessionCounts returns live/detached/quarantine counts for system node views.
func (d *DB) SessionCounts(ctx context.Context) (live, quarantine int, err error) {
	err = d.QueryRowContext(ctx, `SELECT
 COALESCE(COUNT(*) FILTER (WHERE project_id IS NOT NULL AND state IN ('live','detached')),0),
 COALESCE(COUNT(*) FILTER (WHERE project_id IS NULL),0)
 FROM oob_shell_sessions`).Scan(&live, &quarantine)
	return
}
