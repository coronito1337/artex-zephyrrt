package oobnode

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var adminUpgrader = websocket.Upgrader{
	ReadBufferSize:  16 << 10,
	WriteBufferSize: 16 << 10,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// AdminHandler returns the authenticated node admin API.
func (n *Node) AdminHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", n.adminHealth)
	mux.HandleFunc("GET /v1/listeners", n.adminListListeners)
	mux.HandleFunc("PUT /v1/listeners", n.adminPutListeners)
	mux.HandleFunc("POST /v1/listeners", n.adminPutListeners)
	mux.HandleFunc("GET /v1/events", n.adminEvents)
	mux.HandleFunc("GET /v1/interactions", n.adminEvents)
	mux.HandleFunc("GET /v1/sessions", n.adminSessions)
	mux.HandleFunc("GET /v1/sessions/{id}", n.adminSession)
	mux.HandleFunc("GET /v1/sessions/{id}/transcript", n.adminTranscript)
	mux.HandleFunc("POST /v1/sessions/{id}/terminate", n.adminTerminate)
	mux.HandleFunc("POST /v1/sessions/terminate", n.adminTerminateBulk)
	mux.HandleFunc("GET /v1/sessions/{id}/stream", n.adminStream)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !n.authorized(r) {
			writeJSONErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func (n *Node) authorized(r *http.Request) bool {
	h := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(h, prefix) {
		return false
	}
	got := strings.TrimSpace(strings.TrimPrefix(h, prefix))
	want := n.cfg.Token
	if len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

func (n *Node) adminHealth(w http.ResponseWriter, r *http.Request) {
	events, live := n.store.Counts()
	listenHost := strings.TrimSpace(n.cfg.ListenHost)
	if listenHost == "" {
		listenHost = "0.0.0.0"
	}
	publicHost := strings.TrimSpace(n.cfg.PublicHost)
	if publicHost == "" {
		publicHost = "127.0.0.1"
	}
	health := map[string]any{
		"status":              "ok",
		"version":             n.cfg.Version,
		"base_domain":         n.cfg.BaseDomain,
		"public_host":         publicHost,
		"uptime_seconds":      int(time.Since(n.startedAt).Seconds()),
		"listeners":           n.Listeners(),
		"events":              events,
		"live_sessions":       live,
		"terminated_total":    n.terminated.Load(),
		"refused_connections": n.refused.Load(),
		"capabilities": map[string]any{
			"protocols":         []string{"dns", "http", "https", "smtp", "smtps", "ldap", "ldaps", "tls", "raw_tcp", "raw_udp"},
			"interactive":       true,
			"transcript_sha256": true,
			"listen_host":       listenHost,
			"public_host":       publicHost,
		},
	}
	writeJSON(w, 200, health)
}

func (n *Node) adminListListeners(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"listeners": n.Listeners()})
}

func (n *Node) adminPutListeners(w http.ResponseWriter, r *http.Request) {
	var cfgs []ListenerConfig
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err := json.Unmarshal(body, &cfgs); err != nil {
		var wrap struct {
			Listeners []ListenerConfig `json:"listeners"`
		}
		if err2 := json.Unmarshal(body, &wrap); err2 != nil {
			writeJSONErr(w, 400, "expected a JSON array of listeners: "+err.Error())
			return
		}
		cfgs = wrap.Listeners
	}
	out := n.SetListeners(cfgs)
	_ = n.store.SaveListenerConfig(out)
	writeJSON(w, 200, map[string]any{"listeners": out})
}

func parseCursorLimit(r *http.Request) (int64, int) {
	cursor, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("cursor")), 10, 64)
	limit := 200
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 500 {
		limit = v
	}
	return cursor, limit
}

func (n *Node) adminEvents(w http.ResponseWriter, r *http.Request) {
	cursor, limit := parseCursorLimit(r)
	events, next, err := n.store.ListEvents(cursor, limit)
	if err != nil {
		writeJSONErr(w, 500, err.Error())
		return
	}
	out := make([]Event, 0, len(events))
	for _, ev := range events {
		out = append(out, MarshalEventJSON(ev))
	}
	nextCursor := strconv.FormatInt(next, 10)
	if cursor == 0 && len(events) == 0 {
		nextCursor = ""
	}
	// max_id mirrors max_seq on the sessions endpoint: the high-water mark a
	// caller needs to detect a cursor that outlived the event sequence.
	maxID, _ := n.store.MaxEventID()
	writeJSON(w, 200, map[string]any{"events": out, "next_cursor": nextCursor, "max_id": maxID})
}

func (n *Node) adminSessions(w http.ResponseWriter, r *http.Request) {
	cursor, limit := parseCursorLimit(r)
	sessions, next, err := n.store.ListSessionsAfter(cursor, limit)
	if err != nil {
		writeJSONErr(w, 500, err.Error())
		return
	}
	// max_seq is the node's high-water mark. ListSessionsAfter echoes the
	// requested cursor back as next when no row matches, so a caller cannot
	// tell "nothing new" from "my cursor is past the end" without it.
	maxSeq, _ := n.store.MaxSessionSeq()
	writeJSON(w, 200, map[string]any{"sessions": sessions, "next_cursor": strconv.FormatInt(next, 10), "max_seq": maxSeq})
}

func (n *Node) adminSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	m, err := n.store.GetSession(id)
	if err != nil {
		writeJSONErr(w, 404, "session not found")
		return
	}
	writeJSON(w, 200, m)
}

func (n *Node) adminTranscript(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	m, err := n.store.GetSession(id)
	if err != nil {
		writeJSONErr(w, 404, "session not found")
		return
	}
	data, err := n.store.ReadTranscript(id)
	if err != nil {
		writeJSONErr(w, 500, err.Error())
		return
	}
	if len(data) == 0 && (m.TranscriptState == "pending" || m.TranscriptState == "purged") {
		writeJSONErr(w, 404, "transcript not available")
		return
	}
	state, sha, _ := n.store.TranscriptStateOf(id)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Transcript-State", state)
	w.Header().Set("X-Transcript-Sha256", sha)
	w.WriteHeader(200)
	_, _ = w.Write(data)
}

func (n *Node) adminTerminate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Reason string `json:"reason"`
		State  string `json:"state"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&body)
	if body.State == "" {
		body.State = "killed"
	}
	m, err := n.TerminateSession(id, body.Reason, body.State)
	if err != nil {
		writeJSONErr(w, 404, "session not found")
		return
	}
	writeJSON(w, 200, m)
}

func (n *Node) adminTerminateBulk(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Reason string `json:"reason"`
		Port   int    `json:"port"`
		State  string `json:"state"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&body)
	if body.State == "" {
		body.State = "killed"
	}
	count := n.TerminateAll(body.Reason, body.Port)
	writeJSON(w, 200, map[string]any{"terminated": count})
}

func (n *Node) adminStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	n.mu.RLock()
	ls := n.sessions[id]
	n.mu.RUnlock()
	if ls == nil {
		if _, err := n.store.GetSession(id); err != nil {
			writeJSONErr(w, 404, "session not found")
		} else {
			writeJSONErr(w, 409, "session is not live")
		}
		return
	}
	conn, err := adminUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	snapshot, ch, state := ls.subscribe()
	if state != "live" && state != "detached" {
		ls.unsubscribe(ch)
		_ = conn.WriteJSON(map[string]any{"type": "closed", "state": state})
		return
	}
	defer ls.unsubscribe(ch)
	var writeMu sync.Mutex
	writeFrame := func(mt int, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.WriteMessage(mt, data)
	}
	// Snapshot first, then any control metadata.
	if len(snapshot) > 0 {
		if err := writeFrame(websocket.BinaryMessage, snapshot); err != nil {
			return
		}
	}
	ls.mu.Lock()
	meta := ls.meta
	ls.mu.Unlock()
	_ = writeFrame(websocket.TextMessage, []byte(fmt.Sprintf(`{"type":"meta","session_id":%q,"state":%q,"attribution":%q,"record_input":%t}`,
		meta.ID, meta.State, meta.Attribution, meta.RecordInput)))

	// Reader: console input + control frames.
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		conn.SetReadLimit(64 << 10)
		for {
			mt, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if mt == websocket.TextMessage && len(data) > 0 && data[0] == '{' {
				var ctl struct {
					Type   string `json:"type"`
					Reason string `json:"reason"`
				}
				if json.Unmarshal(data, &ctl) == nil {
					switch ctl.Type {
					case "ping":
						_ = writeFrame(websocket.TextMessage, []byte(`{"type":"pong"}`))
					case "terminate":
						ls.node.finishSession(ls, "killed", ctl.Reason, "killed")
						return
					case "detach":
						return
					}
				}
				continue
			}
			if mt == websocket.BinaryMessage || mt == websocket.TextMessage {
				if err := ls.sendInput(data); err != nil {
					return
				}
			}
		}
	}()

	for {
		select {
		case frame, ok := <-ch:
			if !ok {
				ls.mu.Lock()
				st := ls.meta.State
				ls.mu.Unlock()
				_ = writeFrame(websocket.TextMessage, []byte(fmt.Sprintf(`{"type":"closed","state":%q}`, st)))
				return
			}
			if err := writeFrame(frame.Type, frame.Data); err != nil {
				return
			}
		case <-readDone:
			return
		case <-r.Context().Done():
			return
		}
	}
}
