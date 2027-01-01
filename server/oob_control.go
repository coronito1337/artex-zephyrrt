package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/google/uuid"
)

// ---------- node admin API client ----------

type nodeClient struct {
	base  string
	token string
	http  *http.Client
}

func (s *Server) nodeClient(ctx context.Context, n *db.OOBNode) (*nodeClient, error) {
	pg := s.m.pg
	tok, err := pg.OOBNodeToken(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	return &nodeClient{
		base:  strings.TrimRight(n.APIURL, "/"),
		token: tok,
		http:  &http.Client{Timeout: 15 * time.Second},
	}, nil
}

func (c *nodeClient) do(ctx context.Context, method, path string, body any, out any) (int, []byte, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rdr)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if out != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, raw, fmt.Errorf("decode node response: %w", err)
		}
	}
	return resp.StatusCode, raw, nil
}

func nodeErrorText(code int, raw []byte) string {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error != "" {
		return fmt.Sprintf("node returned %d: %s", code, e.Error)
	}
	s := strings.TrimSpace(string(raw))
	if len(s) > 200 {
		s = s[:200]
	}
	return fmt.Sprintf("node returned %d: %s", code, s)
}

type nodeHealth struct {
	Status        string           `json:"status"`
	Version       string           `json:"version"`
	BaseDomain    string           `json:"base_domain"`
	PublicHost    string           `json:"public_host"`
	UptimeSeconds int              `json:"uptime_seconds"`
	Listeners     []map[string]any `json:"listeners"`
	LiveSessions  int              `json:"live_sessions"`
	Capabilities  json.RawMessage  `json:"capabilities"`
}

// nodePublicHost returns the address a target should use to reach this node's
// listeners (for reverse shells and raw callbacks). It prefers the node-reported
// public host, falls back to the stored capability, and finally to the base
// domain. A loopback host is valid only when the target runs on the same host.
func nodePublicHost(n *db.OOBNode) string {
	if n == nil {
		return ""
	}
	var caps struct {
		PublicHost string `json:"public_host"`
	}
	if len(n.Capabilities) > 0 {
		_ = json.Unmarshal(n.Capabilities, &caps)
	}
	if h := strings.TrimSpace(caps.PublicHost); h != "" {
		return h
	}
	return strings.TrimSpace(n.BaseDomain)
}

func (s *Server) probeNodeHealth(ctx context.Context, n *db.OOBNode) (*nodeHealth, error) {
	c, err := s.nodeClient(ctx, n)
	if err != nil {
		return nil, err
	}
	var h nodeHealth
	code, raw, err := c.do(ctx, http.MethodGet, "/v1/health", nil, &h)
	if err != nil {
		return nil, err
	}
	if code < 200 || code >= 300 {
		return nil, errors.New(nodeErrorText(code, raw))
	}
	return &h, nil
}

// applyStoredNodeListeners re-pushes the panel's persisted listener set to a
// reachable node and records the statuses the node reports. A node restart
// starts with an empty listener table; this makes the Test action restore it
// instead of leaving OOB callbacks silently dead.
func (s *Server) applyStoredNodeListeners(ctx context.Context, pg *db.DB, n *db.OOBNode) error {
	ls, err := pg.ListOOBListeners(ctx, n.ID)
	if err != nil {
		return err
	}
	if len(ls) == 0 {
		return nil
	}
	nc, err := s.nodeClient(ctx, n)
	if err != nil {
		return err
	}
	var resp struct {
		Listeners []map[string]any `json:"listeners"`
	}
	code, raw, err := nc.do(ctx, http.MethodPut, "/v1/listeners", ls, &resp)
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return errors.New(nodeErrorText(code, raw))
	}
	applied := convertNodeListeners(resp.Listeners)
	byKey := map[string]*db.OOBListener{}
	for _, a := range applied {
		byKey[fmt.Sprintf("%d/%s", a.Port, a.Transport)] = a
	}
	for _, l := range ls {
		if a, ok := byKey[fmt.Sprintf("%d/%s", l.Port, l.Transport)]; ok {
			l.Status = a.Status
			l.StatusDetail = a.StatusDetail
			if a.Mode != "" {
				l.Mode = a.Mode
			}
		} else {
			l.Status = "error"
			l.StatusDetail = "node did not report this listener"
		}
	}
	if err := pg.ReplaceOOBListeners(ctx, n.ID, ls); err != nil {
		return err
	}
	_ = nc.notifyListeners(ctx, ls)
	return nil
}

// ---------- system OOB nodes ----------

func (s *Server) pgListOOBNodes(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	nodes, err := pg.ListOOBNodes(r.Context())
	if err != nil {
		writePGErr(w, err, "nodes not found")
		return
	}
	live, quarantine, _ := pg.SessionCounts(r.Context())
	listeners := map[int64][]*db.OOBListener{}
	for _, n := range nodes {
		ls, _ := pg.ListOOBListeners(r.Context(), n.ID)
		if ls == nil {
			ls = []*db.OOBListener{}
		}
		listeners[n.ID] = ls
	}
	writeJSON(w, 200, map[string]any{
		"nodes": nodes, "listeners": listeners,
		"counts": map[string]int{"live_sessions": live, "quarantine": quarantine},
	})
}

func (s *Server) pgCreateOOBNode(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		Name       string `json:"name"`
		Kind       string `json:"kind"`
		APIURL     string `json:"api_url"`
		BaseDomain string `json:"base_domain"`
		Token      string `json:"token"`
		AuthToken  string `json:"auth_token"`
		IsDefault  bool   `json:"is_default"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.Token == "" {
		req.Token = req.AuthToken
	}
	if req.Kind == "" {
		req.Kind = "artex_node"
	}
	if req.Kind != "artex_node" && req.Kind != "interactsh" && req.Kind != "ngrok" {
		writeErr(w, 400, "kind must be artex_node, interactsh or ngrok")
		return
	}
	if req.Kind == "ngrok" && strings.TrimSpace(req.BaseDomain) == "" {
		req.BaseDomain = "ngrok.local"
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.BaseDomain) == "" {
		writeErr(w, 400, "name and base_domain are required")
		return
	}
	if req.Kind == "artex_node" && strings.TrimSpace(req.Token) == "" {
		writeErr(w, 400, "token is required for an artex_node")
		return
	}
	if req.Kind == "ngrok" {
		req.APIURL = fmt.Sprintf("http://127.0.0.1:%d", ngrokDefaultAdminPort)
	}
	n := &db.OOBNode{Name: req.Name, Kind: req.Kind, APIURL: req.APIURL, BaseDomain: req.BaseDomain, IsDefault: req.IsDefault}
	if req.Kind == "ngrok" {
		n.Managed = true
		tr := &ngrokTransport{TCPEnabled: true}
		tr.normalize()
		n.Transport, _ = json.Marshal(tr)
		n.Capabilities = json.RawMessage(`{}`)
	}
	if req.Kind == "artex_node" {
		tmp := &db.OOBNode{APIURL: req.APIURL}
		c := &nodeClient{base: strings.TrimRight(req.APIURL, "/"), token: req.Token, http: &http.Client{Timeout: 8 * time.Second}}
		var h nodeHealth
		code, raw, err := c.do(r.Context(), http.MethodGet, "/v1/health", nil, &h)
		if err != nil {
			writeErr(w, 400, "cannot reach node health endpoint: "+err.Error())
			return
		}
		if code < 200 || code >= 300 {
			writeErr(w, 400, nodeErrorText(code, raw))
			return
		}
		_ = tmp
		if len(h.Capabilities) > 0 {
			n.Capabilities = h.Capabilities
		} else {
			n.Capabilities = json.RawMessage(`{}`)
		}
	} else if req.Kind != "ngrok" {
		n.Capabilities = json.RawMessage(`{"passive":true}`)
	}
	created, err := pg.CreateOOBNode(r.Context(), n, req.Token)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") || strings.Contains(err.Error(), "23505") {
			writeErr(w, 409, "a node with this name already exists")
			return
		}
		writeErr(w, 400, err.Error())
		return
	}
	// For ngrok nodes, store auth_token AFTER CreateOOBNode (using created.ID)
	// Only store if a non-empty token was provided
	if req.Kind == "ngrok" && strings.TrimSpace(req.AuthToken) != "" {
		if err := pg.SetOOBNodeNgrokToken(r.Context(), created.ID, req.AuthToken); err != nil {
			writeErr(w, 400, "cannot store ngrok auth token: "+err.Error())
			return
		}
	}
	if req.Kind == "artex_node" {
		_ = pg.SetOOBNodeHealth(r.Context(), created.ID, "online", "", "", "")
		created, _ = pg.GetOOBNode(r.Context(), created.ID)
	} else if req.Kind == "ngrok" {
		// For ngrok nodes, start the managed node and populate capabilities once available
		// Start the node in background - it will update health automatically
		if s.oobNgrok != nil {
			nodeForStart := created
			go func() {
				if err := s.oobNgrok.ensure(context.WithoutCancel(r.Context()), nodeForStart); err != nil {
					log.Printf("[oob] ngrok node %d start failed: %v", nodeForStart.ID, err)
					_ = pg.SetOOBNodeHealth(context.Background(), nodeForStart.ID, "degraded", "", "", err.Error())
				}
			}()
		}
		created, _ = pg.GetOOBNode(r.Context(), created.ID)
	} else {
		// Interactsh-compatible providers are modelled for the data model, but
		// registration/poll/decrypt is not part of this build. Surface that in the
		// node status instead of silently leaving it looking healthy.
		_ = pg.SetOOBNodeHealth(r.Context(), created.ID, "offline", "", "", "interactsh polling is not implemented in this build")
		created, _ = pg.GetOOBNode(r.Context(), created.ID)
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "oob.node.create", fmt.Sprintf("node:%d", created.ID), map[string]any{"name": created.Name, "kind": created.Kind, "base_domain": created.BaseDomain})
	writeJSON(w, 201, created)
}

func (s *Server) pgPatchOOBNode(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid node id")
		return
	}
	cur, err := pg.GetOOBNode(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "node not found")
		return
	}
	var req struct {
		Name        *string `json:"name"`
		APIURL      *string `json:"api_url"`
		BaseDomain  *string `json:"base_domain"`
		Token       *string `json:"token"`
		AuthToken   *string `json:"auth_token"`
		IsDefault   *bool   `json:"is_default"`
		Transport   *string `json:"transport"`
		TCPEnabled  *bool   `json:"tcp_enabled"`
		HTTPPort    *int    `json:"http_port"`
		TCPPort     *int    `json:"tcp_port"`
		AdminPort   *int    `json:"admin_port"`
		InspectPort *int    `json:"inspect_port"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.Name != nil {
		cur.Name = *req.Name
	}
	if req.APIURL != nil {
		cur.APIURL = *req.APIURL
	}
	if req.BaseDomain != nil {
		cur.BaseDomain = *req.BaseDomain
	}
	if req.IsDefault != nil {
		cur.IsDefault = *req.IsDefault
	}
	// Handle transport fields for ngrok nodes
	if cur.Kind == "ngrok" {
		tr, _ := decodeNgrokTransport(cur.Transport)
		if tr == nil {
			tr = &ngrokTransport{}
		}
		changed := false
		if req.TCPEnabled != nil {
			tr.TCPEnabled = *req.TCPEnabled
			changed = true
		}
		if req.HTTPPort != nil {
			tr.HTTPPort = *req.HTTPPort
			changed = true
		}
		if req.TCPPort != nil {
			tr.TCPPort = *req.TCPPort
			changed = true
		}
		if req.AdminPort != nil {
			tr.AdminPort = *req.AdminPort
			changed = true
		}
		if req.InspectPort != nil {
			tr.InspectPort = *req.InspectPort
			changed = true
		}
		if changed {
			tr.normalize()
			transportRaw, _ := json.Marshal(tr)
			cur.Transport = transportRaw
		}
	}
	// Determine if this is a ngrok auth token change (requires restart)
	var ngrokAuthChanged bool
	if cur.Kind == "ngrok" && req.AuthToken != nil && strings.TrimSpace(*req.AuthToken) != "" {
		if err := pg.SetOOBNodeNgrokToken(r.Context(), id, *req.AuthToken); err != nil {
			writeErr(w, 400, "cannot update ngrok auth token: "+err.Error())
			return
		}
		ngrokAuthChanged = true
		// For ngrok nodes, don't rotate the admin token through UpdateOOBNode
		req.Token = nil
		req.AuthToken = nil
	}
	tok := req.Token
	if tok == nil {
		tok = req.AuthToken
	}
	if tok != nil && strings.TrimSpace(*tok) == "" {
		tok = nil
	}
	updated, err := pg.UpdateOOBNode(r.Context(), cur, tok)
	if err != nil {
		if strings.Contains(err.Error(), "23505") {
			writeErr(w, 409, "a node with this name already exists")
			return
		}
		writeErr(w, 400, err.Error())
		return
	}
	// Restart ngrok node if auth token or transport changed
	if cur.Kind == "ngrok" && cur.Managed && ngrokAuthChanged && s.oobNgrok != nil {
		if err := s.oobNgrok.restart(r.Context(), updated); err != nil {
			log.Printf("[oob] restart ngrok node %d failed: %v", id, err)
			_ = pg.SetOOBNodeHealth(r.Context(), id, "degraded", "", "", err.Error())
		}
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "oob.node.update", fmt.Sprintf("node:%d", id), map[string]any{"name": updated.Name, "token_rotated": tok != nil})
	writeJSON(w, 200, updated)
}

func (s *Server) pgDeleteOOBNode(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid node id")
		return
	}
	node, err := pg.GetOOBNode(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "node not found")
		return
	}
	// Stop ngrok supervisor for managed nodes before deletion
	if node.Kind == "ngrok" && s.oobNgrok != nil {
		s.oobNgrok.stopOne(id)
	}
	if err := pg.DeleteOOBNode(r.Context(), id); err != nil {
		if strings.Contains(err.Error(), "foreign key") {
			writeErr(w, 409, "node still owns project OOB endpoints; deleting it would orphan project data")
			return
		}
		writePGErr(w, err, "node not found")
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "oob.node.delete", fmt.Sprintf("node:%d", id), map[string]any{})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) pgTestOOBNode(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid node id")
		return
	}
	n, err := pg.GetOOBNode(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "node not found")
		return
	}
	h, herr := s.probeNodeHealth(r.Context(), n)
	if herr != nil {
		_ = pg.SetOOBNodeHealth(r.Context(), id, "offline", "", "", herr.Error())
		writeJSON(w, 200, map[string]any{"ok": false, "error": herr.Error()})
		return
	}
	if n.Kind == "artex_node" {
		if lerr := s.applyStoredNodeListeners(r.Context(), pg, n); lerr != nil {
			msg := "node reachable, but listeners could not be applied: " + lerr.Error()
			_ = pg.SetOOBNodeHealth(r.Context(), id, "degraded", "", "", msg)
			writeJSON(w, 200, map[string]any{"ok": false, "error": msg})
			return
		}
		// Reprobe so the response reports the listeners now attached.
		if h2, err := s.probeNodeHealth(r.Context(), n); err == nil {
			h = h2
		}
	}
	if n.Kind == "ngrok" {
		// A managed ngrok node's capabilities describe its PUBLIC tunnels, which
		// only the ngrok agent knows. The local artex-oob health payload must
		// never replace them: doing so erased the discovered public URLs, so
		// pressing Test made a working node look dead.
		if rerr := s.refreshNgrokCapabilities(r.Context(), pg, n); rerr != nil {
			_ = pg.SetOOBNodeHealth(r.Context(), id, "degraded", "", "", rerr.Error())
			writeJSON(w, 200, map[string]any{"ok": false, "error": rerr.Error()})
			return
		}
		fresh, _ := pg.GetOOBNode(r.Context(), id)
		if fresh == nil {
			fresh = n
		}
		writeJSON(w, 200, map[string]any{"ok": true, "health": h, "capabilities": json.RawMessage(fresh.Capabilities)})
		return
	}
	caps := h.Capabilities
	if len(caps) == 0 {
		caps = json.RawMessage(`{}`)
	}
	_ = pg.SetOOBNodeCapabilities(r.Context(), id, caps)
	_ = pg.SetOOBNodeHealth(r.Context(), id, "online", "", "", "")
	writeJSON(w, 200, map[string]any{"ok": true, "health": h})
}

// ---------- listeners ----------

// refreshNgrokCapabilities re-reads a managed node's live tunnels from its ngrok
// agent and stores them. Those capabilities describe the PUBLIC tunnels, which
// only the agent knows, so they must never be replaced by the local artex-oob
// health payload: that erased working public URLs and made Test look like the
// node had stopped working.
func (s *Server) refreshNgrokCapabilities(ctx context.Context, pg *db.DB, n *db.OOBNode) error {
	if s.oobNgrok == nil {
		return errors.New("ngrok supervisor not initialized")
	}
	tr, err := decodeNgrokTransport(n.Transport)
	if err != nil {
		return err
	}
	tr.normalize()
	caps, cerr := s.oobNgrok.discoverTunnels(ctx, tr, n.ID)
	if cerr != nil {
		msg := cerr.Error()
		if reason := ngrokLogReason(filepath.Join(s.oobNgrok.base, fmt.Sprintf("node-%d", n.ID))); reason != "" {
			msg = reason
		}
		if raw, merr := json.Marshal(ngrokCapabilities{AuthRequired: true, Error: msg}); merr == nil {
			_ = pg.SetOOBNodeCapabilities(ctx, n.ID, raw)
		}
		return errors.New(msg)
	}
	raw, merr := json.Marshal(caps)
	if merr != nil {
		return merr
	}
	if err := pg.SetOOBNodeCapabilities(ctx, n.ID, raw); err != nil {
		return err
	}
	_ = pg.SetOOBNodeHealth(ctx, n.ID, "online", "", "", "")
	return nil
}

func convertNodeListeners(in []map[string]any) []*db.OOBListener {
	out := make([]*db.OOBListener, 0, len(in))
	for _, m := range in {
		l := &db.OOBListener{}
		l.Port = intFromAny(m["port"])
		l.Transport = strFromAny(m["transport"])
		l.Mode = strFromAny(m["mode"])
		l.TLS = boolFromAny(m["tls"])
		l.Enabled = boolFromAny(m["enabled"])
		l.Interactive = boolFromAny(m["interactive"])
		l.RecordInput = boolFromAny(m["record_input"])
		l.MaxSessions = intFromAny(m["max_sessions"])
		l.IdleTimeoutS = intFromAny(m["idle_timeout_s"])
		l.Status = strFromAny(m["status"])
		l.StatusDetail = strFromAny(m["status_detail"])
		if l.MaxSessions == 0 {
			l.MaxSessions = 16
		}
		if l.IdleTimeoutS == 0 {
			l.IdleTimeoutS = 900
		}
		out = append(out, l)
	}
	return out
}

func intFromAny(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	}
	return 0
}
func strFromAny(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
func boolFromAny(v any) bool {
	b, _ := v.(bool)
	return b
}

func (s *Server) pgGetNodeListeners(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid node id")
		return
	}
	if _, err := pg.GetOOBNode(r.Context(), id); err != nil {
		writePGErr(w, err, "node not found")
		return
	}
	ls, err := pg.ListOOBListeners(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "listeners not found")
		return
	}
	writeJSON(w, 200, map[string]any{"listeners": ls})
}

func (s *Server) pgPutNodeListeners(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid node id")
		return
	}
	node, err := pg.GetOOBNode(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "node not found")
		return
	}
	body, err := readLimitedJSON(r, 1<<20)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	var ls []*db.OOBListener
	var wrap struct {
		Listeners []*db.OOBListener `json:"listeners"`
	}
	if err := json.Unmarshal(body, &wrap); err == nil && wrap.Listeners != nil {
		ls = wrap.Listeners
	} else if err := json.Unmarshal(body, &ls); err != nil {
		writeErr(w, 400, "expected a JSON array of listeners or {listeners:[...]}")
		return
	}
	if node.Kind != "artex_node" && node.Kind != "ngrok" {
		writeErr(w, 400, "interactsh-compatible nodes do not support operator-managed listeners")
		return
	}
	var ngrokHTTP, ngrokTCP int
	ngrokTCPEnabled := false
	if node.Kind == "ngrok" {
		tr, terr := decodeNgrokTransport(node.Transport)
		if terr != nil {
			writeErr(w, 400, "cannot read node transport: "+terr.Error())
			return
		}
		tr.normalize()
		ngrokHTTP, ngrokTCP, ngrokTCPEnabled = tr.HTTPPort, tr.TCPPort, tr.TCPEnabled
	}
	// Validate locally before pushing so the DB never stores invalid rows.
	seen := map[string]bool{}
	for _, l := range ls {
		l.Transport = strings.ToLower(strings.TrimSpace(l.Transport))
		l.Mode = strings.ToLower(strings.TrimSpace(l.Mode))
		if l.Port < 1 || l.Port > 65535 {
			writeErr(w, 400, fmt.Sprintf("port %d out of range", l.Port))
			return
		}
		if node.Kind == "ngrok" {
			if l.Port != ngrokHTTP && !(ngrokTCPEnabled && l.Port == ngrokTCP) {
				tcpNote := ""
				if !ngrokTCPEnabled {
					tcpNote = ", tcp disabled"
				} else {
					tcpNote = fmt.Sprintf(", %d tcp", ngrokTCP)
				}
				writeErr(w, 400, fmt.Sprintf("ngrok publishes only its forwarded ports (%d http%s); a listener on %d would never be reachable", ngrokHTTP, tcpNote, l.Port))
				return
			}
			if l.Port == ngrokTCP && l.Mode != "raw_tcp" && l.Mode != "tls" {
				l.Mode = "raw_tcp"
			}
		}
		if l.Transport != "tcp" && l.Transport != "udp" {
			writeErr(w, 400, "transport must be tcp or udp")
			return
		}
		if l.Mode == "" {
			l.Mode = "auto"
		}
		if l.Interactive && (l.Transport != "tcp" || (l.Mode != "raw_tcp" && l.Mode != "tls")) {
			writeErr(w, 400, "interactive listeners require tcp raw_tcp or tls")
			return
		}
		key := fmt.Sprintf("%d/%s", l.Port, l.Transport)
		if seen[key] {
			writeErr(w, 400, "duplicate listener port/transport "+key)
			return
		}
		seen[key] = true
		if l.MaxSessions == 0 {
			l.MaxSessions = 16
		}
		if l.IdleTimeoutS == 0 {
			l.IdleTimeoutS = 900
		}
		if l.MaxSessions < 1 || l.MaxSessions > 256 || l.IdleTimeoutS < 30 || l.IdleTimeoutS > 86400 {
			writeErr(w, 400, "max_sessions must be 1..256 and idle_timeout_s 30..86400")
			return
		}
		l.Status = "pending"
		l.StatusDetail = ""
	}
	// Push to node and read back the actual statuses.
	nc, err := s.nodeClient(r.Context(), node)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var resp struct {
		Listeners []map[string]any `json:"listeners"`
	}
	code, raw, err := nc.do(r.Context(), http.MethodPut, "/v1/listeners", ls, &resp)
	if err != nil {
		writeErr(w, 502, "push listeners: "+err.Error())
		return
	}
	if code < 200 || code >= 300 {
		writeErr(w, 502, nodeErrorText(code, raw))
		return
	}
	applied := convertNodeListeners(resp.Listeners)
	// Keep the operator's desired comment/ordering; actual status comes from node.
	byKey := map[string]*db.OOBListener{}
	for _, a := range applied {
		byKey[fmt.Sprintf("%d/%s", a.Port, a.Transport)] = a
	}
	for _, l := range ls {
		if a, ok := byKey[fmt.Sprintf("%d/%s", l.Port, l.Transport)]; ok {
			l.Status = a.Status
			l.StatusDetail = a.StatusDetail
			if a.Mode != "" {
				l.Mode = a.Mode
			}
		} else {
			l.Status = "error"
			l.StatusDetail = "node did not report this listener"
		}
	}
	if err := pg.ReplaceOOBListeners(r.Context(), id, ls); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	stored, _ := pg.ListOOBListeners(r.Context(), id)
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "oob.listeners.replace", fmt.Sprintf("node:%d", id), map[string]any{"count": len(ls)})
	// Push the persisted listeners with their statuses right away.
	_ = nc.notifyListeners(r.Context(), ls)
	writeJSON(w, 200, map[string]any{"listeners": stored})
}

// notifyListeners re-applies listener settings that are not part of the bind
// status report, keeping record_input/max/idle in sync after persistence.
func (c *nodeClient) notifyListeners(ctx context.Context, ls []*db.OOBListener) error {
	if len(ls) == 0 {
		return nil
	}
	code, raw, err := c.do(ctx, http.MethodPut, "/v1/listeners", ls, nil)
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return errors.New(nodeErrorText(code, raw))
	}
	return nil
}

func (s *Server) pgTerminateNodeSessions(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid node id")
		return
	}
	node, err := pg.GetOOBNode(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "node not found")
		return
	}
	var req struct {
		Reason string `json:"reason"`
		Port   int    `json:"port"`
	}
	_ = decode(w, r, &req)
	if req.Reason == "" {
		req.Reason = "operator terminate all"
	}
	nc, err := s.nodeClient(r.Context(), node)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var out struct {
		Terminated int `json:"terminated"`
	}
	code, raw, err := nc.do(r.Context(), http.MethodPost, "/v1/sessions/terminate", map[string]any{"reason": req.Reason, "port": req.Port}, &out)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	if code < 200 || code >= 300 {
		writeErr(w, 502, nodeErrorText(code, raw))
		return
	}
	// Sync immediately so the panel shows the sessions as killed.
	_, _, _ = s.pollNodeOnce(r.Context(), node)
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "oob.node.terminate_sessions", fmt.Sprintf("node:%d", id), map[string]any{"terminated": out.Terminated, "reason": req.Reason, "port": req.Port})
	writeJSON(w, 200, map[string]any{"terminated": out.Terminated})
}

// ---------- quarantine ----------

func (s *Server) pgListQuarantine(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	rows, err := pg.ListQuarantineSessions(r.Context())
	if err != nil {
		writePGErr(w, err, "quarantine not found")
		return
	}
	writeJSON(w, 200, map[string]any{"sessions": rows})
}

func (s *Server) pgDeleteQuarantine(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	sid := r.PathValue("sessionId")
	if _, err := uuid.Parse(sid); err != nil {
		writeErr(w, 400, "invalid session id")
		return
	}
	ses, err := pg.GetShellSessionAny(r.Context(), sid)
	if err != nil {
		writePGErr(w, err, "session not found")
		return
	}
	if ses.ProjectID != nil {
		writeErr(w, 409, "session belongs to a project; use the project sessions API")
		return
	}
	if ses.State == "live" || ses.State == "detached" {
		writeErr(w, 409, "session is still live; terminate it before deleting")
		return
	}
	n, err := pg.PurgeQuarantineSessions(r.Context(), sid)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if n == 0 {
		writeErr(w, 404, "session not found")
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "oob.quarantine.delete", "session:"+sid, map[string]any{})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) pgPurgeQuarantine(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		Confirm bool `json:"confirm"`
	}
	_ = decode(w, r, &req)
	if !req.Confirm {
		writeErr(w, 400, "confirm:true is required to purge quarantine sessions")
		return
	}
	// Purge closed quarantine sessions only; live sessions must be terminated first.
	all, err := pg.ListQuarantineSessions(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	deleted, liveSkipped := 0, 0
	for _, ses := range all {
		if ses.State == "live" || ses.State == "detached" {
			liveSkipped++
			continue
		}
		n, err := pg.PurgeQuarantineSessions(r.Context(), ses.ID)
		if err == nil && n > 0 {
			deleted++
		}
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "oob.quarantine.purge", "quarantine", map[string]any{"deleted": deleted, "live_skipped": liveSkipped})
	writeJSON(w, 200, map[string]any{"deleted": deleted, "live_skipped": liveSkipped})
}

// ---------- project OOB endpoints / probes / interactions ----------

func (s *Server) requireProject(w http.ResponseWriter, r *http.Request) (int64, *db.Project, bool) {
	pg := s.pg(w)
	if pg == nil {
		return 0, nil, false
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return 0, nil, false
	}
	p, err := pg.GetProject(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "project not found")
		return 0, nil, false
	}
	return id, p, true
}

func (s *Server) pgListEndpoints(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	out, err := pg.ListOOBEndpoints(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "endpoints not found")
		return
	}
	writeJSON(w, 200, map[string]any{"endpoints": out})
}

func (s *Server) pgCreateEndpoint(w http.ResponseWriter, r *http.Request) {
	id, p, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	var req struct {
		NodeID    *int64 `json:"node_id"`
		Name      string `json:"name"`
		Subdomain string `json:"subdomain"`
	}
	_ = decode(w, r, &req)
	if p.Status == "archived" || p.EngagementStage == "closed" {
		writeErr(w, 409, "project is closed/archived")
		return
	}
	var node *db.OOBNode
	if req.NodeID != nil && *req.NodeID > 0 {
		n, err := pg.GetOOBNode(r.Context(), *req.NodeID)
		if err != nil {
			writeErr(w, 404, "node not found")
			return
		}
		if n.Kind != "artex_node" {
			writeErr(w, 400, "endpoints can only be created on artex_node nodes")
			return
		}
		node = n
	} else {
		node = s.pickOOBNode(r, nil)
	}
	if node == nil {
		writeErr(w, 400, "no artex_node is registered; add an OOB node in System → OOB Nodes first")
		return
	}
	sub := req.Subdomain
	if strings.TrimSpace(sub) == "" {
		sub = p.Slug
	}
	if strings.TrimSpace(req.Name) == "" {
		req.Name = sub
	}
	_, uid := requestActor(r)
	ep, err := pg.CreateOOBEndpoint(r.Context(), id, node.ID, req.Name, sub, uid)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "endpoint.create", ep.Domain, map[string]any{"node": node.Name})
	writeJSON(w, 201, ep)
}

func (s *Server) pgPatchEndpoint(w http.ResponseWriter, r *http.Request) {
	id, p, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	eid, ok := pathInt(r, "eid")
	if !ok {
		writeErr(w, 400, "invalid endpoint id")
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.Status != "active" && req.Status != "disabled" {
		writeErr(w, 400, "status must be active or disabled")
		return
	}
	if p.Status == "archived" || p.EngagementStage == "closed" {
		writeErr(w, 409, "project is closed/archived")
		return
	}
	if err := pg.SetOOBEndpointStatus(r.Context(), id, eid, req.Status); err != nil {
		writePGErr(w, err, "endpoint not found")
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "endpoint.status", fmt.Sprintf("endpoint:%d", eid), map[string]any{"status": req.Status})
	if req.Status == "disabled" {
		s.terminateEndpointSessions(r.Context(), id, eid, "endpoint disabled", actor)
	}
	ep, err := pg.GetOOBEndpoint(r.Context(), id, eid)
	if err != nil {
		writePGErr(w, err, "endpoint not found")
		return
	}
	writeJSON(w, 200, ep)
}

func (s *Server) pgDeleteEndpoint(w http.ResponseWriter, r *http.Request) {
	id, p, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	eid, ok := pathInt(r, "eid")
	if !ok {
		writeErr(w, 400, "invalid endpoint id")
		return
	}
	if p.Status == "archived" || p.EngagementStage == "closed" {
		// archived projects still allow cleanup of endpoints
	}
	actor, _ := requestActor(r)
	s.terminateEndpointSessions(r.Context(), id, eid, "endpoint deleted", actor)
	if err := pg.DeleteOOBEndpoint(r.Context(), id, eid); err != nil {
		writePGErr(w, err, "endpoint not found")
		return
	}
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "endpoint.delete", fmt.Sprintf("endpoint:%d", eid), map[string]any{})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func mintOOBToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "oob_" + hex.EncodeToString(b), nil
}

func (s *Server) pgListProbes(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	out, err := s.m.pg.ListProbes(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "probes not found")
		return
	}
	writeJSON(w, 200, map[string]any{"probes": out})
}

func (s *Server) pgCreateProbe(w http.ResponseWriter, r *http.Request) {
	id, p, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	if p.Status == "archived" || p.EngagementStage == "closed" {
		writeErr(w, 409, "project is closed/archived; cannot allocate probes")
		return
	}
	var req struct {
		EndpointID   int64  `json:"endpoint_id"`
		Label        string `json:"label"`
		PayloadClass string `json:"payload_class"`
		Target       string `json:"target"`
		Param        string `json:"param"`
		Note         string `json:"note"`
		TTLSeconds   int    `json:"ttl_seconds"`
		TaskID       *int64 `json:"task_id"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	eps, err := pg.ListOOBEndpoints(r.Context(), id)
	if err != nil || len(eps) == 0 {
		writeErr(w, 409, "project has no OOB endpoint; create one first")
		return
	}
	var ep *db.OOBEndpoint
	for _, e := range eps {
		if req.EndpointID == 0 || e.ID == req.EndpointID {
			if e.Status == "active" {
				ep = e
				break
			}
		}
	}
	if ep == nil {
		writeErr(w, 409, "no active OOB endpoint matches")
		return
	}
	node, err := pg.GetOOBNode(r.Context(), ep.NodeID)
	if err != nil {
		writeErr(w, 500, "endpoint node not found")
		return
	}
	if node.Kind != "artex_node" {
		writeErr(w, 409, "probe allocation is only implemented for artex_node endpoints in this build")
		return
	}
	listeners, _ := pg.ListOOBListeners(r.Context(), node.ID)
	services := make([]map[string]any, 0, len(listeners))
	hasInteractive := false
	for _, l := range listeners {
		if !l.Enabled {
			continue
		}
		services = append(services, map[string]any{
			"port": l.Port, "transport": l.Transport, "mode": l.Mode, "tls": l.TLS,
			"interactive": l.Interactive, "status": l.Status,
		})
		if l.Interactive && l.Transport == "tcp" && l.Status != "error" {
			hasInteractive = true
		}
	}
	if req.PayloadClass == "reverse_shell" && !hasInteractive {
		writeErr(w, 409, "payload_class=reverse_shell requires an enabled interactive TCP/TLS listener on the endpoint node")
		return
	}
	token, err := mintOOBToken()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	svcRaw, _ := json.Marshal(services)
	if req.Label == "" {
		req.Label = "probe"
	}
	if req.TTLSeconds == 0 {
		req.Label = strings.TrimSpace(req.Label)
		req.TTLSeconds = 7 * 24 * 3600
	}
	var expires *time.Time
	if req.TTLSeconds > 0 {
		t := time.Now().UTC().Add(time.Duration(req.TTLSeconds) * time.Second)
		expires = &t
	}
	probe := &db.OOBProbe{
		ID: strUUID(), ProjectID: id, EndpointID: ep.ID, TaskID: req.TaskID,
		Label: req.Label, PayloadClass: req.PayloadClass, Target: req.Target, Param: req.Param, Note: req.Note,
		CallbackDomain: token + "." + ep.Domain, CallbackServices: svcRaw, ExpiresAt: expires,
	}
	created, err := pg.CreateProbe(r.Context(), probe, token)
	if err != nil {
		writePGErr(w, err, "probe not found")
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "probe.create", created.ID, map[string]any{"label": created.Label, "class": created.PayloadClass, "domain": created.CallbackDomain})
	host := nodePublicHost(node)
	if host == "" {
		host = node.APIURL
		if i := strings.Index(host, "://"); i >= 0 {
			host = host[i+3:]
		}
		if i := strings.IndexByte(host, '/'); i >= 0 {
			host = host[:i]
		}
		if h, _, e := strings.Cut(host, ":"); e {
			host = h
		}
	}
	writeJSON(w, 201, map[string]any{
		"probe": created, "probe_id": created.ID, "token": token,
		"callback_domain": created.CallbackDomain, "endpoint_domain": ep.Domain,
		"callback_host": host, "services": services,
		"token_warning": "the raw token is shown once; callers resolve callbacks by token hash",
	})
}

func strUUID() string {
	id, _ := uuid.NewRandom()
	return id.String()
}

func (s *Server) pgCloseProbe(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	pid := r.PathValue("pid")
	if _, err := uuid.Parse(pid); err != nil {
		writeErr(w, 400, "invalid probe id")
		return
	}
	if err := pg.CloseProbe(r.Context(), id, pid); err != nil {
		writePGErr(w, err, "probe not found")
		return
	}
	actor, _ := requestActor(r)
	killed := s.terminateProbeSessions(r.Context(), id, pid, "probe closed", actor)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "probe.close", pid, map[string]any{"terminated_sessions": killed})
	writeJSON(w, 200, map[string]any{"ok": true, "terminated_sessions": killed})
}

func (s *Server) pgListInteractions(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	limit := atoiDefault(q.Get("limit"), 100)
	if limit > 500 {
		limit = 500
	}
	out, err := s.m.pg.ListInteractions(r.Context(), id, limit, q.Get("probe_id"), q.Get("protocol"), q.Get("kind"))
	if err != nil {
		writePGErr(w, err, "interactions not found")
		return
	}
	writeJSON(w, 200, map[string]any{
		"interactions": out,
		"server_time":  time.Now().UTC(),
	})
}

// sanitizeOOBText strips controls/bidi and bounds length for display.
func sanitizeOOBText(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r == '\r':
			continue
		case r < 0x20 || r == 0x7f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r == 0x200e || r == 0x200f:
			continue
		default:
			b.WriteRune(r)
		}
		if max > 0 && b.Len() >= max {
			break
		}
	}
	return b.String()
}

func (s *Server) pgGetInteraction(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	iid, ok := pathInt(r, "iid")
	if !ok {
		writeErr(w, 400, "invalid interaction id")
		return
	}
	x, err := pg.GetInteraction(r.Context(), id, iid)
	if err != nil {
		writePGErr(w, err, "interaction not found")
		return
	}
	out := map[string]any{"interaction": x}
	if r.URL.Query().Get("include_body") == "1" && x.BodyRef != "" {
		if raw, err := pg.GetBlob(r.Context(), x.BodyRef); err == nil {
			out["body_text"] = sanitizeOOBText(string(raw), 64<<10)
			out["body_truncated"] = len(raw) > 64<<10
		}
	}
	if x.InteractionKind == "shell_session" {
		if ses, err := pg.GetShellSession(r.Context(), id, x.NodeEventID[len("session:"):]); err == nil {
			out["session"] = ses
			if x.BodyRef != "" {
				if raw, err := pg.GetBlob(r.Context(), x.BodyRef); err == nil {
					out["transcript_text"] = sanitizeOOBText(string(raw), 256<<10)
					out["transcript_truncated"] = len(raw) > 256<<10
				}
			}
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) pgDeleteInteraction(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	iid, ok := pathInt(r, "iid")
	if !ok {
		writeErr(w, 400, "invalid interaction id")
		return
	}
	unbind := r.URL.Query().Get("unbind") == "1" && r.URL.Query().Get("confirm") == "1"
	if err := pg.DeleteInteraction(r.Context(), id, iid, unbind); err != nil {
		switch {
		case errors.Is(err, db.ErrPinnedEvidence):
			writeErr(w, 409, "interaction is pinned to a finding; pass unbind=1&confirm=1 to unbind and delete")
		case errors.Is(err, db.ErrLiveSession):
			writeErr(w, 409, "linked shell session is still live; terminate it first")
		default:
			writePGErr(w, err, "interaction not found")
		}
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "interaction.delete", fmt.Sprintf("interaction:%d", iid), map[string]any{"unbind": unbind})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) pgPurgeInteractions(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	var req struct {
		ProbeID       string `json:"probe_id"`
		Protocol      string `json:"protocol"`
		OlderThanDays int    `json:"older_than_days"`
		All           bool   `json:"all"`
		ExpiredOnly   bool   `json:"expired_only"`
		Confirm       bool   `json:"confirm"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if !req.Confirm {
		writeErr(w, 400, "confirm:true is required")
		return
	}
	if !req.All && !req.ExpiredOnly && req.OlderThanDays <= 0 {
		writeErr(w, 400, "specify older_than_days, expired_only:true or all:true")
		return
	}
	deleted, pinned, blobs, err := pg.PurgeInteractions(r.Context(), id, req.ProbeID, req.Protocol, req.OlderThanDays, req.All, req.ExpiredOnly)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "interaction.purge", fmt.Sprintf("project:%d", id), map[string]any{
		"deleted": deleted, "pinned_skipped": pinned, "blobs_deleted": blobs,
		"older_than_days": req.OlderThanDays, "all": req.All, "expired_only": req.ExpiredOnly,
		"probe_id": req.ProbeID, "protocol": req.Protocol,
	})
	writeJSON(w, 200, map[string]any{"deleted": deleted, "pinned_skipped": pinned, "blobs_deleted": blobs})
}

func (s *Server) pgBindFindingOOB(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	fid, ok := pathInt(r, "fid")
	if !ok {
		writeErr(w, 400, "invalid finding id")
		return
	}
	var req struct {
		InteractionID int64  `json:"interaction_id"`
		Role          string `json:"role"`
		Note          string `json:"note"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.InteractionID <= 0 {
		writeErr(w, 400, "interaction_id is required")
		return
	}
	if err := pg.BindFindingOOB(r.Context(), id, fid, req.InteractionID, req.Role, req.Note); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeErr(w, 404, "finding or interaction not found in this project")
			return
		}
		writeErr(w, 409, err.Error())
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "finding.oob.bind", fmt.Sprintf("finding:%d", fid), map[string]any{"interaction_id": req.InteractionID, "role": req.Role})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) pgUnbindFindingOOB(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	fid, ok := pathInt(r, "fid")
	if !ok {
		writeErr(w, 400, "invalid finding id")
		return
	}
	iid, ok := pathInt(r, "iid")
	if !ok {
		writeErr(w, 400, "invalid interaction id")
		return
	}
	if err := pg.UnbindFindingOOB(r.Context(), id, fid, iid); err != nil {
		writePGErr(w, err, "binding not found")
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "finding.oob.unbind", fmt.Sprintf("finding:%d", fid), map[string]any{"interaction_id": iid})
	writeJSON(w, 200, map[string]any{"ok": true})
}
