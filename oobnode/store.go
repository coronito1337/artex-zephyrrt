package oobnode

import (
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	MaxTranscriptBytes = 16 << 20
	transcriptOutRec   = byte(1)
	transcriptInRec    = byte(2)
)

// Event is one normalized callback observed on a public listener.
type Event struct {
	ID           int64             `json:"-"`
	IDStr        string            `json:"id"`
	Protocol     string            `json:"protocol"`
	ObservedAt   time.Time         `json:"observed_at"`
	RemoteAddr   string            `json:"remote_addr,omitempty"`
	RemotePort   int               `json:"remote_port,omitempty"`
	Host         string            `json:"host,omitempty"`
	Token        string            `json:"token,omitempty"`
	ServerName   string            `json:"server_name,omitempty"`
	QueryName    string            `json:"query_name,omitempty"`
	QType        string            `json:"qtype,omitempty"`
	Method       string            `json:"method,omitempty"`
	Path         string            `json:"path,omitempty"`
	StatusCode   int               `json:"status_code,omitempty"`
	MailFrom     string            `json:"mail_from,omitempty"`
	RcptTo       []string          `json:"rcpt_to,omitempty"`
	Headers      map[string]string `json:"headers,omitempty"`
	Body         []byte            `json:"-"`
	BodyB64      string            `json:"body_b64,omitempty"`
	BodySize     int               `json:"body_size,omitempty"`
	Summary      string            `json:"summary,omitempty"`
	ListenerPort int               `json:"listener_port,omitempty"`
	Transport    string            `json:"transport,omitempty"`
}

// Session is the node-side metadata of one interactive callback session.
type Session struct {
	ID               string     `json:"id"`
	Token            string     `json:"token,omitempty"`
	SNIToken         string     `json:"sni_token,omitempty"`
	Attribution      string     `json:"attribution"`
	ListenerPort     int        `json:"listener_port"`
	Transport        string     `json:"transport"`
	Mode             string     `json:"mode,omitempty"`
	RemoteAddr       string     `json:"remote_addr,omitempty"`
	RemotePort       int        `json:"remote_port,omitempty"`
	ClientHint       string     `json:"client_hint,omitempty"`
	State            string     `json:"state"`
	StartedAt        time.Time  `json:"started_at"`
	LastActivityAt   time.Time  `json:"last_activity_at"`
	EndedAt          *time.Time `json:"ended_at,omitempty"`
	BytesIn          int64      `json:"bytes_in"`
	BytesOut         int64      `json:"bytes_out"`
	TranscriptState  string     `json:"transcript_state"`
	TranscriptSHA256 string     `json:"transcript_sha256,omitempty"`
	TranscriptSize   int64      `json:"transcript_size"`
	RecordedInput    bool       `json:"recorded_input"`
	RecordInput      bool       `json:"record_input"`
	MaxSessions      int        `json:"max_sessions,omitempty"`
	IdleTimeoutS     int        `json:"idle_timeout_s,omitempty"`
	UpdatedSeq       int64      `json:"updated_seq,omitempty"`
}

// Store is the node's durable SQLite spool + encrypted transcript files.
type Store struct {
	db       *sql.DB
	dir      string
	sealer   *sealer
	mu       sync.Mutex
	uploadMu sync.Mutex
}

// OpenStore opens (or creates) the node spool under dataDir. Sessions that were
// live before a restart are marked lost and their transcripts finalized.
func OpenStore(dataDir string, key []byte) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dataDir, "transcripts"), 0o700); err != nil {
		return nil, err
	}
	sealer, err := newSealer(key)
	if err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.ToSlash(filepath.Join(dataDir, "node.db")) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, dir: dataDir, sealer: sealer}
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS events (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 protocol TEXT NOT NULL,
 observed_at TEXT NOT NULL,
 remote_addr TEXT NOT NULL DEFAULT '',
 remote_port INTEGER NOT NULL DEFAULT 0,
 host TEXT NOT NULL DEFAULT '',
 token TEXT NOT NULL DEFAULT '',
 server_name TEXT NOT NULL DEFAULT '',
 query_name TEXT NOT NULL DEFAULT '',
 qtype TEXT NOT NULL DEFAULT '',
 method TEXT NOT NULL DEFAULT '',
 path TEXT NOT NULL DEFAULT '',
 status_code INTEGER NOT NULL DEFAULT 0,
 mail_from TEXT NOT NULL DEFAULT '',
 rcpt_to TEXT NOT NULL DEFAULT '',
 headers TEXT NOT NULL DEFAULT '',
 body BLOB,
 body_size INTEGER NOT NULL DEFAULT 0,
 summary TEXT NOT NULL DEFAULT '',
 listener_port INTEGER NOT NULL DEFAULT 0,
 transport TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_events_observed ON events(observed_at);
CREATE TABLE IF NOT EXISTS sessions (
 id TEXT PRIMARY KEY,
 token TEXT NOT NULL DEFAULT '',
 sni_token TEXT NOT NULL DEFAULT '',
 attribution TEXT NOT NULL DEFAULT 'unattributed',
 listener_port INTEGER NOT NULL DEFAULT 0,
 transport TEXT NOT NULL DEFAULT 'tcp',
 mode TEXT NOT NULL DEFAULT '',
 remote_addr TEXT NOT NULL DEFAULT '',
 remote_port INTEGER NOT NULL DEFAULT 0,
 client_hint TEXT NOT NULL DEFAULT '',
 state TEXT NOT NULL DEFAULT 'live',
 started_at TEXT NOT NULL,
 last_activity_at TEXT NOT NULL,
 ended_at TEXT,
 bytes_in INTEGER NOT NULL DEFAULT 0,
 bytes_out INTEGER NOT NULL DEFAULT 0,
 transcript_state TEXT NOT NULL DEFAULT 'pending',
 transcript_sha256 TEXT NOT NULL DEFAULT '',
 transcript_size INTEGER NOT NULL DEFAULT 0,
 recorded_input INTEGER NOT NULL DEFAULT 0,
 record_input INTEGER NOT NULL DEFAULT 0,
 max_sessions INTEGER NOT NULL DEFAULT 16,
 idle_timeout_s INTEGER NOT NULL DEFAULT 900,
 updated_seq INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_sessions_seq ON sessions(updated_seq);
CREATE TABLE IF NOT EXISTS listeners (
 port INTEGER NOT NULL,
 transport TEXT NOT NULL,
 mode TEXT NOT NULL DEFAULT 'auto',
 tls INTEGER NOT NULL DEFAULT 0,
 enabled INTEGER NOT NULL DEFAULT 1,
 interactive INTEGER NOT NULL DEFAULT 0,
 record_input INTEGER NOT NULL DEFAULT 0,
 max_sessions INTEGER NOT NULL DEFAULT 16,
 idle_timeout_s INTEGER NOT NULL DEFAULT 900,
 PRIMARY KEY (port, transport)
);
`); err != nil {
		db.Close()
		return nil, err
	}
	rows, err := db.Query(`SELECT id FROM sessions WHERE state IN ('live','detached')`)
	_ = rows
	if err == nil {
		var ids []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			now := time.Now().UTC()
			state, sha, size := s.finalizeTranscript(id)
			_, _ = db.Exec(`UPDATE sessions SET state='lost', ended_at=$2, transcript_state=$3, transcript_sha256=$4,
 transcript_size=$5, updated_seq=(SELECT COALESCE(MAX(updated_seq),0)+1 FROM sessions) WHERE id=$1`, id, now.Format(time.RFC3339Nano), state, sha, size)
		}
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) nextSeqLocked() (int64, error) {
	var max sql.NullInt64
	if err := s.db.QueryRow(`SELECT MAX(updated_seq) FROM sessions`).Scan(&max); err != nil {
		return 0, err
	}
	return max.Int64 + 1, nil
}

// MaxSessionSeq returns the highest updated_seq in the sessions table, or 0
// when it holds no rows. The panel polls sessions with "updated_seq > cursor",
// and nextSeqLocked derives the next value from MAX(updated_seq)+1, so this
// value shrinks whenever the spool database is rebuilt. A panel that persisted
// a cursor from the larger, older sequence space then asks for rows past the
// end and would silently never see another session: MaxSessionSeq lets it
// notice that its cursor drifts ahead of the node and resync from zero.
func (s *Store) MaxSessionSeq() (int64, error) {
	var max sql.NullInt64
	err := s.db.QueryRow(`SELECT MAX(updated_seq) FROM sessions`).Scan(&max)
	return max.Int64, err
}

// MaxEventID returns the highest event id, or 0 when the events table is
// empty. events.id is INTEGER PRIMARY KEY AUTOINCREMENT, so the sequence also
// restarts after a spool rebuild, and the same cursor drift applies.
func (s *Store) MaxEventID() (int64, error) {
	var max sql.NullInt64
	err := s.db.QueryRow(`SELECT MAX(id) FROM events`).Scan(&max)
	return max.Int64, err
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func encodeHeaders(h map[string]string) string {
	if len(h) == 0 {
		return ""
	}
	b, _ := json.Marshal(h)
	return string(b)
}

// AddEvent seals the event body and appends it to the spool.
func (s *Store) AddEvent(ev *Event) (int64, error) {
	if ev.ObservedAt.IsZero() {
		ev.ObservedAt = nowUTC()
	}
	var sealed []byte
	if len(ev.Body) > 0 {
		var err error
		sealed, err = s.sealer.seal(ev.Body)
		if err != nil {
			return 0, err
		}
	}
	rcpt := ""
	if len(ev.RcptTo) > 0 {
		b, _ := json.Marshal(ev.RcptTo)
		rcpt = string(b)
	}
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()
	res, err := s.db.Exec(`INSERT INTO events(protocol, observed_at, remote_addr, remote_port, host, token, server_name,
 query_name, qtype, method, path, status_code, mail_from, rcpt_to, headers, body, body_size, summary, listener_port, transport)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		ev.Protocol, ev.ObservedAt.UTC().Format(time.RFC3339Nano), ev.RemoteAddr, ev.RemotePort, ev.Host, ev.Token,
		ev.ServerName, ev.QueryName, ev.QType, ev.Method, ev.Path, ev.StatusCode, ev.MailFrom, rcpt,
		encodeHeaders(ev.Headers), sealed, len(ev.Body), ev.Summary, ev.ListenerPort, ev.Transport)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListEvents returns events after cursor (id order) up to limit.
func (s *Store) ListEvents(cursor int64, limit int) ([]Event, int64, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT id, protocol, observed_at, remote_addr, remote_port, host, token, server_name,
 query_name, qtype, method, path, status_code, mail_from, rcpt_to, headers, body, body_size, summary, listener_port, transport
FROM events WHERE id > ? ORDER BY id LIMIT ?`, cursor, limit)
	if err != nil {
		return nil, cursor, err
	}
	defer rows.Close()
	out := []Event{}
	next := cursor
	for rows.Next() {
		var ev Event
		var obs, rcpt, headers string
		var body []byte
		if err := rows.Scan(&ev.ID, &ev.Protocol, &obs, &ev.RemoteAddr, &ev.RemotePort, &ev.Host, &ev.Token,
			&ev.ServerName, &ev.QueryName, &ev.QType, &ev.Method, &ev.Path, &ev.StatusCode, &ev.MailFrom,
			&rcpt, &headers, &body, &ev.BodySize, &ev.Summary, &ev.ListenerPort, &ev.Transport); err != nil {
			return nil, cursor, err
		}
		ev.IDStr = strconv.FormatInt(ev.ID, 10)
		ev.ObservedAt = parseTime(obs)
		if rcpt != "" {
			_ = json.Unmarshal([]byte(rcpt), &ev.RcptTo)
		}
		if headers != "" {
			_ = json.Unmarshal([]byte(headers), &ev.Headers)
		}
		if len(body) > 0 {
			if plain, err := s.sealer.open(body); err == nil {
				ev.Body = plain
			}
		}
		out = append(out, ev)
		if ev.ID > next {
			next = ev.ID
		}
	}
	return out, next, rows.Err()
}

// CreateSession inserts a new live session and assigns its update sequence.
func (s *Store) CreateSession(meta *Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	seq, err := s.nextSeqLocked()
	if err != nil {
		return err
	}
	meta.UpdatedSeq = seq
	if meta.State == "" {
		meta.State = "live"
	}
	if meta.TranscriptState == "" {
		meta.TranscriptState = "pending"
	}
	meta.RecordedInput = meta.RecordInput
	_, err = s.db.Exec(`INSERT INTO sessions(id, token, sni_token, attribution, listener_port, transport, mode,
 remote_addr, remote_port, client_hint, state, started_at, last_activity_at, bytes_in, bytes_out,
 transcript_state, recorded_input, record_input, max_sessions, idle_timeout_s, updated_seq)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		meta.ID, meta.Token, meta.SNIToken, meta.Attribution, meta.ListenerPort, meta.Transport, meta.Mode,
		meta.RemoteAddr, meta.RemotePort, meta.ClientHint, meta.State, meta.StartedAt.UTC().Format(time.RFC3339Nano),
		meta.LastActivityAt.UTC().Format(time.RFC3339Nano), meta.BytesIn, meta.BytesOut, meta.TranscriptState,
		boolInt(meta.RecordedInput), boolInt(meta.RecordInput), meta.MaxSessions, meta.IdleTimeoutS, seq)
	return err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SaveSession persists mutable session metadata and bumps updated_seq.
func (s *Store) SaveSession(meta *Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	seq, err := s.nextSeqLocked()
	if err != nil {
		return err
	}
	meta.UpdatedSeq = seq
	var ended any
	if meta.EndedAt != nil {
		ended = meta.EndedAt.UTC().Format(time.RFC3339Nano)
	}
	meta.RecordedInput = meta.RecordInput
	_, err = s.db.Exec(`UPDATE sessions SET token=?, sni_token=?, attribution=?, listener_port=?, transport=?, mode=?,
 remote_addr=?, remote_port=?, client_hint=?, state=?, last_activity_at=?, ended_at=?, bytes_in=?, bytes_out=?,
 transcript_state=?, transcript_sha256=?, transcript_size=?, recorded_input=?, record_input=?, updated_seq=?
 WHERE id=?`, meta.Token, meta.SNIToken, meta.Attribution, meta.ListenerPort, meta.Transport, meta.Mode,
		meta.RemoteAddr, meta.RemotePort, meta.ClientHint, meta.State, meta.LastActivityAt.UTC().Format(time.RFC3339Nano),
		ended, meta.BytesIn, meta.BytesOut, meta.TranscriptState, meta.TranscriptSHA256, meta.TranscriptSize,
		boolInt(meta.RecordedInput), boolInt(meta.RecordInput), seq, meta.ID)
	return err
}

func scanSessionRow(sc interface{ Scan(...any) error }) (*Session, error) {
	var m Session
	var started, last string
	var ended sql.NullString
	var recIn, recInput int
	if err := sc.Scan(&m.ID, &m.Token, &m.SNIToken, &m.Attribution, &m.ListenerPort, &m.Transport, &m.Mode,
		&m.RemoteAddr, &m.RemotePort, &m.ClientHint, &m.State, &started, &last, &ended, &m.BytesIn, &m.BytesOut,
		&m.TranscriptState, &m.TranscriptSHA256, &m.TranscriptSize, &recIn, &recInput, &m.MaxSessions,
		&m.IdleTimeoutS, &m.UpdatedSeq); err != nil {
		return nil, err
	}
	m.StartedAt = parseTime(started)
	m.LastActivityAt = parseTime(last)
	if ended.Valid && ended.String != "" {
		t := parseTime(ended.String)
		m.EndedAt = &t
	}
	m.RecordedInput = recInput != 0
	m.RecordInput = recIn != 0
	return &m, nil
}

const sessionSelect = `SELECT id, token, sni_token, attribution, listener_port, transport, mode, remote_addr,
 remote_port, client_hint, state, started_at, last_activity_at, ended_at, bytes_in, bytes_out, transcript_state,
 transcript_sha256, transcript_size, recorded_input, record_input, max_sessions, idle_timeout_s, updated_seq FROM sessions`

// GetSession loads one session by id.
func (s *Store) GetSession(id string) (*Session, error) {
	m, err := scanSessionRow(s.db.QueryRow(sessionSelect+` WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, os.ErrNotExist
	}
	return m, err
}

// ListSessionsAfter returns sessions changed after cursor (by updated_seq).
func (s *Store) ListSessionsAfter(cursor int64, limit int) ([]Session, int64, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.Query(sessionSelect+` WHERE updated_seq > ? ORDER BY updated_seq LIMIT ?`, cursor, limit)
	if err != nil {
		return nil, cursor, err
	}
	defer rows.Close()
	out := []Session{}
	next := cursor
	for rows.Next() {
		m, err := scanSessionRow(rows)
		if err != nil {
			return nil, cursor, err
		}
		out = append(out, *m)
		if m.UpdatedSeq > next {
			next = m.UpdatedSeq
		}
	}
	return out, next, rows.Err()
}

// TranscriptPath returns the sealed transcript file path for a session.
func (s *Store) TranscriptPath(id string) string {
	return filepath.Join(s.dir, "transcripts", id+".bin")
}

// appendTranscript seals one record and appends it to the session transcript.
// Once the transcript reaches MaxTranscriptBytes an in-band truncation marker
// is written once (transcript_state becomes "truncated") and later output is
// dropped from the transcript while the live ring buffer keeps working.
func (s *Store) appendTranscript(id string, kind byte, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	f, err := os.OpenFile(s.TranscriptPath(id), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size() >= MaxTranscriptBytes {
		return nil
	}
	sealed, err := s.sealer.seal(data)
	if err != nil {
		return err
	}
	hdr := make([]byte, 5)
	hdr[0] = kind
	binary.BigEndian.PutUint32(hdr[1:], uint32(len(sealed)))
	if fi, err := f.Stat(); err == nil && fi.Size()+int64(len(hdr)+len(sealed)) > MaxTranscriptBytes {
		marker, _ := s.sealer.seal([]byte("\n[artex-oob: transcript truncated]\n"))
		hdr[0] = 3
		binary.BigEndian.PutUint32(hdr[1:], uint32(len(marker)))
		_, _ = f.Write(hdr)
		_, _ = f.Write(marker)
		return nil
	}
	if _, err := f.Write(hdr); err != nil {
		return err
	}
	_, err = f.Write(sealed)
	return err
}

// readTranscript decrypts all records and returns plaintext plus total size.
func (s *Store) readTranscript(id string) ([]byte, error) {
	f, err := os.Open(s.TranscriptPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []byte
	hdr := make([]byte, 5)
	for {
		if _, err := io.ReadFull(f, hdr); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			return nil, err
		}
		n := binary.BigEndian.Uint32(hdr[1:])
		if n > 32<<20 {
			break
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(f, buf); err != nil {
			break
		}
		plain, err := s.sealer.open(buf)
		if err != nil {
			continue
		}
		out = append(out, plain...)
	}
	return out, nil
}

// ReadTranscript returns the decrypted transcript of a session.
func (s *Store) ReadTranscript(id string) ([]byte, error) {
	return s.readTranscript(id)
}

// TranscriptStateOf computes sha/size/state for a session transcript without
// modifying metadata.
func (s *Store) TranscriptStateOf(id string) (state, sha string, size int64) {
	return s.finalizeTranscript(id)
}

func (s *Store) finalizeTranscript(id string) (state, sha string, size int64) {
	data, err := s.readTranscript(id)
	if err != nil || len(data) == 0 {
		if err != nil {
			return "purged", "", 0
		}
		if _, serr := os.Stat(s.TranscriptPath(id)); serr != nil {
			return "purged", "", 0
		}
		sum := sha256.Sum256(nil)
		return "available", hex.EncodeToString(sum[:]), 0
	}
	sum := sha256.Sum256(data)
	state = "available"
	if strings.Contains(string(data), "[artex-oob: transcript truncated") {
		state = "truncated"
	}
	return state, hex.EncodeToString(sum[:]), int64(len(data))
}

// FinalizeSession computes transcript metadata and marks an ended session.
func (s *Store) FinalizeSession(meta *Session) {
	state, sha, size := s.finalizeTranscript(meta.ID)
	meta.TranscriptState = state
	meta.TranscriptSHA256 = sha
	meta.TranscriptSize = size
	_ = s.SaveSession(meta)
}

// SaveListenerConfig persists the desired listener configurations.
func (s *Store) SaveListenerConfig(cfgs []ListenerConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM listeners`); err != nil {
		return err
	}
	for _, c := range cfgs {
		if _, err := tx.Exec(`INSERT INTO listeners(port, transport, mode, tls, enabled, interactive, record_input, max_sessions, idle_timeout_s)
VALUES (?,?,?,?,?,?,?,?,?)`, c.Port, c.Transport, c.Mode, boolInt(c.TLS), boolInt(c.Enabled), boolInt(c.Interactive),
			boolInt(c.RecordInput), c.MaxSessions, c.IdleTimeoutS); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// LoadListenerConfig loads saved listener configurations.
func (s *Store) LoadListenerConfig() ([]ListenerConfig, error) {
	rows, err := s.db.Query(`SELECT port, transport, mode, tls, enabled, interactive, record_input, max_sessions, idle_timeout_s FROM listeners ORDER BY port, transport`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ListenerConfig
	for rows.Next() {
		var c ListenerConfig
		var tlsv, en, inter, rec int
		if err := rows.Scan(&c.Port, &c.Transport, &c.Mode, &tlsv, &en, &inter, &rec, &c.MaxSessions, &c.IdleTimeoutS); err != nil {
			return nil, err
		}
		c.TLS, c.Enabled, c.Interactive, c.RecordInput = tlsv != 0, en != 0, inter != 0, rec != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// Counts returns event and live-session counts for health output.
func (s *Store) Counts() (events, live int) {
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&events)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE state IN ('live','detached')`).Scan(&live)
	return
}

// MarshalEventJSON returns a copy of ev ready for the admin API (body base64).
func MarshalEventJSON(ev Event) Event {
	if len(ev.Body) > 0 {
		ev.BodyB64 = encodeB64(ev.Body)
	}
	ev.Body = nil
	return ev
}

func encodeB64(b []byte) string {
	const enc = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	out := make([]byte, 0, (len(b)+2)/3*4)
	for i := 0; i < len(b); i += 3 {
		var v uint32
		rem := len(b) - i
		v = uint32(b[i]) << 16
		if rem > 1 {
			v |= uint32(b[i+1]) << 8
		}
		if rem > 2 {
			v |= uint32(b[i+2])
		}
		out = append(out, enc[(v>>18)&63], enc[(v>>12)&63])
		if rem > 1 {
			out = append(out, enc[(v>>6)&63])
		} else {
			out = append(out, '=')
		}
		if rem > 2 {
			out = append(out, enc[v&63])
		} else {
			out = append(out, '=')
		}
	}
	return string(out)
}

var _ = fmt.Sprintf
