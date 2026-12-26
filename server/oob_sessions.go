package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/gorilla/websocket"
)

type oobAttachTicket struct {
	ID        string
	SessionID string
	ProjectID int64
	Actor     string
	Reason    string
	ExpiresAt time.Time
	Used      bool
}

var browserUpgrader = websocket.Upgrader{
	ReadBufferSize:  16 << 10,
	WriteBufferSize: 16 << 10,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

func (s *Server) ensureOOBMapsLocked() {
	if s.oobTickets == nil {
		s.oobTickets = map[string]*oobAttachTicket{}
	}
	if s.oobConsoles == nil {
		s.oobConsoles = map[string]string{}
	}
}

func randomTicketID() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ---------- project session listing ----------

func (s *Server) pgListSessions(w http.ResponseWriter, r *http.Request) {
	id, p, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	limit := atoiDefault(r.URL.Query().Get("limit"), 100)
	if limit > 500 {
		limit = 500
	}
	taskID, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("task_id")), 10, 64)
	var out []*db.OOBShellSession
	var err error
	if taskID > 0 {
		out, err = pg.ListShellSessionsByTask(r.Context(), id, taskID, limit)
	} else {
		out, err = pg.ListShellSessions(r.Context(), id, limit)
	}
	if err != nil {
		writePGErr(w, err, "sessions not found")
		return
	}
	writeJSON(w, 200, map[string]any{
		"sessions": out, "retention_days": p.RetentionDays, "server_time": time.Now().UTC(),
	})
}

func (s *Server) pgGetSession(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	sid := r.PathValue("sessionId")
	ses, err := s.m.pg.GetShellSession(r.Context(), id, sid)
	if err != nil {
		// Quarantine sessions are invisible to project APIs.
		writeErr(w, 404, "session not found")
		return
	}
	out := map[string]any{"session": ses}
	if r.URL.Query().Get("include_transcript") == "1" && ses.TranscriptRef != "" {
		if raw, err := s.m.pg.GetBlob(r.Context(), ses.TranscriptRef); err == nil {
			out["transcript_text"] = sanitizeOOBText(string(raw), 256<<10)
			out["transcript_truncated"] = len(raw) > 256<<10
		}
	}
	writeJSON(w, 200, out)
}

// ---------- attach / console ----------

type roeView struct {
	InteractiveShells string `json:"interactive_shells"`
}

func parseROE(raw json.RawMessage) roeView {
	var v roeView
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &v)
	}
	return v
}

func (s *Server) pgAttachSession(w http.ResponseWriter, r *http.Request) {
	id, p, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	sid := r.PathValue("sessionId")
	var req struct {
		Confirm bool   `json:"confirm"`
		Reason  string `json:"reason"`
		Force   bool   `json:"force"`
		Note    string `json:"note"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ses, err := pg.GetShellSession(r.Context(), id, sid)
	if err != nil {
		writeErr(w, 404, "session not found in this project (quarantine sessions must be claimed first)")
		return
	}
	if ses.State != "live" && ses.State != "detached" {
		writeErr(w, 409, "session is not live")
		return
	}
	if p.Status == "archived" || p.EngagementStage == "closed" {
		writeErr(w, 409, "project is closed/archived")
		return
	}
	if p.EngagementStage != "testing" {
		writeErr(w, 409, "console attach is only allowed while the project is in the Testing stage")
		return
	}
	now := time.Now().UTC()
	if p.WindowStart != nil && now.Before(*p.WindowStart) {
		writeErr(w, 409, "engagement window has not opened")
		return
	}
	if p.WindowEnd != nil && now.After(*p.WindowEnd) {
		writeErr(w, 409, "engagement window has ended")
		return
	}
	roe := parseROE(p.Roe)
	switch strings.ToLower(roe.InteractiveShells) {
	case "denied":
		writeErr(w, 403, "rules of engagement deny interactive shells")
		return
	case "allowed":
		if !req.Confirm {
			writeErr(w, 400, "explicit confirm:true is required for every attach")
			return
		}
	default: // operator_confirm or unset
		if !req.Confirm {
			writeErr(w, 400, "rules of engagement require explicit operator confirmation (confirm:true)")
			return
		}
	}
	if ses.RemoteAddr == "" {
		writeErr(w, 409, "session has no remote address to verify against project scope")
		return
	}
	if err := pg.CheckProjectIP(r.Context(), id, ses.RemoteAddr); err != nil {
		if errors.Is(err, db.ErrScopeDenied) {
			writeErr(w, 403, "session remote address is explicitly denied by project scope")
			return
		}
		writeErr(w, 403, "session remote address is not in approved project allow scope; approve scope for the target first (a shell never self-expands scope)")
		return
	}
	switch ses.Attribution {
	case "token", "sni":
		// strong attribution, no extra note needed
	case "dns_ip_time", "operator_claim":
		reason := strings.TrimSpace(req.Reason)
		if req.Note != "" && reason == "" {
			reason = strings.TrimSpace(req.Note)
		}
		if reason == "" || !req.Confirm {
			writeErr(w, 400, "weak/claimed attribution requires confirm:true and a reason note")
			return
		}
	default:
		writeErr(w, 409, "unattributed sessions cannot be attached")
		return
	}
	// Single console lock unless force takeover.
	s.oobTicketMu.Lock()
	s.ensureOOBMapsLocked()
	for k, t := range s.oobTickets {
		if time.Now().After(t.ExpiresAt) {
			delete(s.oobTickets, k)
		}
	}
	if holder, active := s.oobConsoles[sid]; active && holder != "" {
		if !req.Force {
			s.oobTicketMu.Unlock()
			writeErr(w, 409, "another operator console is already attached; pass force:true for an audited takeover")
			return
		}
		log.Printf("[oob] console takeover for session %s (previous ticket %s)", sid, holder)
	}
	tid, terr := randomTicketID()
	if terr != nil {
		s.oobTicketMu.Unlock()
		writeErr(w, 500, terr.Error())
		return
	}
	actor, uid := requestActor(r)
	t := &oobAttachTicket{
		ID: tid, SessionID: sid, ProjectID: id, Actor: actor, Reason: sanitizeOOBText(req.Reason, 256),
		ExpiresAt: time.Now().Add(30 * time.Second),
	}
	s.oobTickets[tid] = t
	s.oobTicketMu.Unlock()
	_ = uid
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "session.attach.ticket", "session:"+sid, map[string]any{
		"ticket_id": tid[:8], "reason": t.Reason, "force": req.Force, "expires_at": t.ExpiresAt,
		"attribution": ses.Attribution, "remote_addr": ses.RemoteAddr,
	})
	writeJSON(w, 200, map[string]any{
		"ticket": tid, "expires_at": t.ExpiresAt,
		"ws_url":  fmt.Sprintf("/api/projects/%d/oob/sessions/%s/ws?ticket=%s", id, sid, tid),
		"session": ses,
	})
}

// pgSessionWS is registered Public because browsers cannot set Authorization
// on a WebSocket upgrade. It is protected by the single-use attach ticket
// issued by the authenticated pgAttachSession handler.
func (s *Server) pgSessionWS(w http.ResponseWriter, r *http.Request) {
	pg := s.m.pg
	if pg == nil {
		writeErr(w, 503, "postgres unavailable")
		return
	}
	pid, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	sid := r.PathValue("sessionId")
	ticket := r.URL.Query().Get("ticket")
	if ticket == "" {
		writeErr(w, 401, "missing attach ticket")
		return
	}
	s.oobTicketMu.Lock()
	s.ensureOOBMapsLocked()
	t := s.oobTickets[ticket]
	if t == nil || t.Used || time.Now().After(t.ExpiresAt) || t.SessionID != sid || t.ProjectID != pid {
		s.oobTicketMu.Unlock()
		writeErr(w, 401, "attach ticket is invalid, expired or already used")
		return
	}
	t.Used = true
	actor := t.Actor
	reason := t.Reason
	tid := t.ID
	delete(s.oobTickets, ticket)
	prevHolder := s.oobConsoles[sid]
	s.oobConsoles[sid] = tid
	s.oobTicketMu.Unlock()

	release := func() {
		s.oobTicketMu.Lock()
		if s.oobConsoles[sid] == tid {
			delete(s.oobConsoles, sid)
		}
		s.oobTicketMu.Unlock()
		_ = pg.AddProjectAudit(context.Background(), &pid, actor, "session.detach", "session:"+sid, map[string]any{"ticket_id": tid[:8], "reason": reason})
	}
	defer release()
	if prevHolder != "" && prevHolder != tid {
		_ = pg.AddProjectAudit(r.Context(), &pid, actor, "session.attach.takeover", "session:"+sid, map[string]any{"previous_ticket_id": prevHolder[:8], "ticket_id": tid[:8], "reason": reason})
	}

	ses, err := pg.GetShellSession(r.Context(), pid, sid)
	if err != nil {
		writeErr(w, 404, "session not found in this project")
		return
	}
	if ses.State != "live" && ses.State != "detached" {
		writeErr(w, 409, "session is no longer live")
		return
	}
	// Re-check the cheap gates at upgrade time (stage/window/scope).
	proj, err := pg.GetProject(r.Context(), pid)
	if err != nil || proj.Status == "archived" || proj.EngagementStage != "testing" {
		writeErr(w, 409, "project is not in an attachable testing state")
		return
	}
	now := time.Now().UTC()
	if (proj.WindowStart != nil && now.Before(*proj.WindowStart)) || (proj.WindowEnd != nil && now.After(*proj.WindowEnd)) {
		writeErr(w, 409, "testing window is not open")
		return
	}
	if err := pg.CheckProjectIP(r.Context(), pid, ses.RemoteAddr); err != nil {
		writeErr(w, 403, "session remote address is outside approved project scope")
		return
	}
	node, err := pg.GetOOBNode(r.Context(), ses.NodeID)
	if err != nil {
		writeErr(w, 502, "session node not found")
		return
	}
	nc, err := s.nodeClient(r.Context(), node)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	wsBase := strings.Replace(strings.Replace(nc.base, "https://", "wss://", 1), "http://", "ws://", 1)
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+nc.token)
	nodeConn, _, derr := websocket.DefaultDialer.Dial(wsBase+"/v1/sessions/"+sid+"/stream", hdr)
	if derr != nil {
		writeErr(w, 502, "node console relay unavailable: "+derr.Error())
		return
	}
	defer nodeConn.Close()
	browserConn, uerr := browserUpgrader.Upgrade(w, r, nil)
	if uerr != nil {
		return
	}
	defer browserConn.Close()
	_ = pg.AddProjectAudit(r.Context(), &pid, actor, "session.attach", "session:"+sid, map[string]any{"ticket_id": tid[:8], "reason": reason})

	done := make(chan struct{})
	var closeOnce sync.Once
	finish := func() { closeOnce.Do(func() { close(done) }) }
	// node -> browser
	go func() {
		defer finish()
		for {
			mt, data, err := nodeConn.ReadMessage()
			if err != nil {
				_ = browserConn.WriteJSON(map[string]any{"type": "closed"})
				return
			}
			_ = browserConn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := browserConn.WriteMessage(mt, data); err != nil {
				return
			}
		}
	}()
	// browser -> node with frame cap and coarse input rate limit
	go func() {
		defer finish()
		windowStart := time.Now()
		bytesInWindow := 0
		for {
			mt, data, err := browserConn.ReadMessage()
			if err != nil {
				return
			}
			if mt != websocket.BinaryMessage && mt != websocket.TextMessage {
				continue
			}
			if len(data) > 64<<10 {
				continue
			}
			if time.Since(windowStart) > time.Second {
				windowStart = time.Now()
				bytesInWindow = 0
			}
			bytesInWindow += len(data)
			if bytesInWindow > 128<<10 {
				continue
			}
			_ = nodeConn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := nodeConn.WriteMessage(mt, data); err != nil {
				return
			}
		}
	}()
	<-done
	_ = nodeConn.Close()
	_ = browserConn.Close()
}

// ---------- terminate / delete / purge / claim ----------

func (s *Server) terminateOneSession(ctx context.Context, sess *db.OOBShellSession, reason string) error {
	if sess.State != "live" && sess.State != "detached" {
		return nil
	}
	pg := s.m.pg
	node, err := pg.GetOOBNode(ctx, sess.NodeID)
	if err != nil {
		return err
	}
	nc, err := s.nodeClient(ctx, node)
	if err != nil {
		return err
	}
	var out map[string]any
	code, raw, err := nc.do(ctx, http.MethodPost, "/v1/sessions/"+sess.ID+"/terminate", map[string]any{"reason": reason, "state": "killed"}, &out)
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return errors.New(nodeErrorText(code, raw))
	}
	_, _, _ = s.pollNodeOnce(ctx, node)
	return nil
}

func (s *Server) pgTerminateSession(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	sid := r.PathValue("sessionId")
	var req struct {
		Reason string `json:"reason"`
	}
	_ = decode(w, r, &req)
	if req.Reason == "" {
		req.Reason = "operator terminated session"
	}
	ses, err := pg.GetShellSession(r.Context(), id, sid)
	if err != nil {
		writeErr(w, 404, "session not found")
		return
	}
	if err := s.terminateOneSession(r.Context(), ses, req.Reason); err != nil {
		writeErr(w, 502, "terminate failed: "+err.Error())
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "session.terminate", "session:"+sid, map[string]any{"reason": req.Reason})
	updated, _ := pg.GetShellSession(r.Context(), id, sid)
	writeJSON(w, 200, map[string]any{"ok": true, "session": updated})
}

func (s *Server) pgDeleteSession(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	sid := r.PathValue("sessionId")
	unbind := r.URL.Query().Get("unbind") == "1" && r.URL.Query().Get("confirm") == "1"
	if err := pg.DeleteShellSession(r.Context(), id, sid, unbind); err != nil {
		switch {
		case errors.Is(err, db.ErrLiveSession):
			writeErr(w, 409, "session is still live; terminate it before deleting")
		case errors.Is(err, db.ErrPinnedEvidence):
			writeErr(w, 409, "session is pinned to a finding; pass unbind=1&confirm=1 to unbind and delete")
		default:
			writeErr(w, 404, "session not found")
		}
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "session.delete", "session:"+sid, map[string]any{"unbind": unbind})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) pgPurgeSessions(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	var req struct {
		OlderThanDays int    `json:"older_than_days"`
		State         string `json:"state"`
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
	if req.OlderThanDays <= 0 && req.State == "" {
		writeErr(w, 400, "specify older_than_days and/or state (live sessions are never purged here)")
		return
	}
	deleted, skipped, blobs, err := pg.PurgeSessions(r.Context(), id, req.OlderThanDays, req.State)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "session.purge", fmt.Sprintf("project:%d", id), map[string]any{
		"deleted": deleted, "pinned_skipped": skipped, "blobs_deleted": blobs, "older_than_days": req.OlderThanDays, "state": req.State,
	})
	writeJSON(w, 200, map[string]any{"deleted": deleted, "pinned_skipped": skipped, "blobs_deleted": blobs})
}

func (s *Server) pgClaimQuarantine(w http.ResponseWriter, r *http.Request) {
	id, p, ok := s.requireProject(w, r)
	if !ok {
		return
	}
	pg := s.m.pg
	sid := r.PathValue("sessionId")
	var req struct {
		ProbeID string `json:"probe_id"`
		TaskID  int64  `json:"task_id"`
		Note    string `json:"note"`
		Confirm bool   `json:"confirm"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if strings.TrimSpace(req.Note) == "" {
		writeErr(w, 400, "a claim note is required")
		return
	}
	if !req.Confirm {
		writeErr(w, 400, "confirm:true is required to claim a quarantine session")
		return
	}
	if strings.TrimSpace(req.ProbeID) == "" {
		writeErr(w, 400, "probe_id is required")
		return
	}
	if p.Status == "archived" || p.EngagementStage == "closed" {
		writeErr(w, 409, "project is closed/archived")
		return
	}
	// Verify probe exists in this project before mutating.
	if _, err := pg.GetProbeByID(r.Context(), id, req.ProbeID); err != nil {
		writeErr(w, 404, "probe not found in this project")
		return
	}
	ses, err := pg.ClaimQuarantineSession(r.Context(), sid, id, req.ProbeID, 0, req.TaskID, req.Note)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			writeErr(w, 404, err.Error())
		} else {
			writeErr(w, 409, err.Error())
		}
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "session.claim", "session:"+sid, map[string]any{"probe_id": req.ProbeID, "note": req.Note})
	// If the session already ended while quarantined, fetch/finalize the transcript now.
	if ses.State != "live" && ses.State != "detached" && ses.TranscriptRef == "" {
		if node, err := pg.GetOOBNode(r.Context(), ses.NodeID); err == nil {
			if nc, err := s.nodeClient(r.Context(), node); err == nil {
				s.ingestClosedSessionTranscript(r.Context(), nc, node, ses)
				if fresh, err := pg.GetShellSession(r.Context(), id, sid); err == nil {
					ses = fresh
				}
			}
		}
		_ = pg.AddProjectAudit(r.Context(), &id, actor, "session.claim.finalize", "session:"+sid, map[string]any{"transcript_state": ses.TranscriptState})
	}
	writeJSON(w, 200, map[string]any{"session": ses})
}

// ---------- bulk termination helpers (project archive/close/delete, probe/endpoint) ----------

func (s *Server) terminateProjectSessions(ctx context.Context, projectID int64, reason, actor string) int {
	pg := s.m.pg
	if pg == nil {
		return 0
	}
	ss, err := pg.ListShellSessions(ctx, projectID, 500)
	if err != nil {
		return 0
	}
	n := 0
	for _, x := range ss {
		if x.State != "live" && x.State != "detached" {
			continue
		}
		if err := s.terminateOneSession(ctx, x, reason); err != nil {
			// Fall back to marking killed locally if node is unreachable.
			_, _ = pg.UpsertShellSession(ctx, db.ShellSessionSync{
				ID: x.ID, NodeID: x.NodeID, ProjectID: x.ProjectID, ProbeID: x.ProbeID, TaskID: x.TaskID, EndpointID: x.EndpointID,
				Attribution: x.Attribution, ListenerPort: x.ListenerPort, Transport: x.Transport, State: "killed",
				RemoteAddr: x.RemoteAddr, RemotePort: x.RemotePort, ClientHint: x.ClientHint, StartedAt: x.StartedAt,
				LastActivityAt: time.Now().UTC(), EndedAt: &x.StartedAt, BytesIn: x.BytesIn, BytesOut: x.BytesOut,
				TranscriptState: x.TranscriptState, RecordedInput: x.RecordedInput, RetentionDays: 7,
			})
		}
		n++
	}
	if n > 0 {
		_ = pg.AddProjectAudit(ctx, &projectID, actor, "session.terminate_all", fmt.Sprintf("project:%d", projectID), map[string]any{"count": n, "reason": reason})
	}
	return n
}

func (s *Server) terminateProbeSessions(ctx context.Context, projectID int64, probeID, reason, actor string) int {
	pg := s.m.pg
	ss, err := pg.LiveProjectSessionsForProbe(ctx, projectID, probeID)
	if err != nil {
		return 0
	}
	n := 0
	for _, x := range ss {
		if err := s.terminateOneSession(ctx, x, reason); err == nil {
			n++
		}
	}
	if n > 0 {
		_ = pg.AddProjectAudit(ctx, &projectID, actor, "session.terminate_probe", "probe:"+probeID, map[string]any{"count": n, "reason": reason})
	}
	return n
}

func (s *Server) terminateEndpointSessions(ctx context.Context, projectID, endpointID int64, reason, actor string) int {
	pg := s.m.pg
	ss, err := pg.ListShellSessions(ctx, projectID, 500)
	if err != nil {
		return 0
	}
	n := 0
	for _, x := range ss {
		if x.State != "live" && x.State != "detached" {
			continue
		}
		if x.EndpointID == nil || *x.EndpointID != endpointID {
			continue
		}
		if err := s.terminateOneSession(ctx, x, reason); err == nil {
			n++
		}
	}
	if n > 0 {
		_ = pg.AddProjectAudit(ctx, &projectID, actor, "session.terminate_endpoint", fmt.Sprintf("endpoint:%d", endpointID), map[string]any{"count": n, "reason": reason})
	}
	return n
}
