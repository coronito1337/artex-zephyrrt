package server

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/oobnode"
)

const oobPollBatch = 200

// startOOBBackground starts the panel's OOB node poller and retention pruner.
func (s *Server) startOOBBackground() {
	if s == nil || s.m == nil || s.m.pg == nil {
		return
	}
	s.oobWG.Add(2)
	go func() {
		defer s.oobWG.Done()
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-t.C:
				s.pollAllOOBNodes(s.ctx)
			}
		}
	}()
	go func() {
		defer s.oobWG.Done()
		// Run a prune shortly after startup, then hourly.
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-timer.C:
				s.pruneOOBOnce(s.ctx)
			case <-t.C:
				s.pruneOOBOnce(s.ctx)
			}
		}
	}()
}

func (s *Server) pruneOOBOnce(ctx context.Context) {
	pg := s.m.pg
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if i, se, b, err := pg.PruneOOB(cctx); err != nil {
		log.Printf("[oob] prune failed: %v", err)
	} else if i+se+b > 0 {
		log.Printf("[oob] pruned %d interactions, %d sessions, %d blobs", i, se, b)
	}
}

func (s *Server) pollAllOOBNodes(ctx context.Context) {
	pg := s.m.pg
	nodes, err := pg.ListOOBNodes(ctx)
	if err != nil {
		return
	}
	for _, n := range nodes {
		if n.Kind != "artex_node" && n.Kind != "ngrok" {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		_, _, _ = s.pollNodeOnce(cctx, n)
		cancel()
	}
}

// pollNodeOnce pulls new callback events and shell sessions from one node.
func (s *Server) pollNodeOnce(ctx context.Context, node *db.OOBNode) (eventsIngested, sessionsSynced int, err error) {
	pg := s.m.pg
	nc, err := s.nodeClient(ctx, node)
	if err != nil {
		_ = pg.SetOOBNodeHealth(ctx, node.ID, "offline", "", "", err.Error())
		return 0, 0, err
	}

	// ---- events ----
	syncCur := node.SyncCursor
	for page := 0; page < 10; page++ {
		var resp struct {
			Events     []json.RawMessage `json:"events"`
			NextCursor string            `json:"next_cursor"`
			MaxID      *int64            `json:"max_id"`
		}
		code, raw, derr := nc.do(ctx, http.MethodGet, fmt.Sprintf("/v1/events?cursor=%s&limit=%d", syncCur, oobPollBatch), nil, &resp)
		if derr != nil || code < 200 || code >= 300 {
			msg := "event poll failed"
			if derr != nil {
				msg = derr.Error()
			} else {
				msg = nodeErrorText(code, raw)
			}
			_ = pg.SetOOBNodeHealth(ctx, node.ID, "offline", syncCur, "", msg)
			return eventsIngested, sessionsSynced, errors.New(msg)
		}
		if cursorAheadOfNode(syncCur, resp.MaxID) {
			// The node's event sequence restarted below our cursor: resync from 0.
			syncCur = ""
			continue
		}
		for _, rawEv := range resp.Events {
			var ev oobnode.Event
			if err := json.Unmarshal(rawEv, &ev); err != nil {
				continue
			}
			if ok := s.ingestNodeEvent(ctx, node, &ev); ok {
				eventsIngested++
			}
		}
		if resp.NextCursor == "" || resp.NextCursor == syncCur {
			break
		}
		syncCur = resp.NextCursor
		if len(resp.Events) < oobPollBatch {
			break
		}
	}

	// ---- sessions ----
	sessCur := node.SessionCursor
	for page := 0; page < 20; page++ {
		var resp struct {
			Sessions   []oobnode.Session `json:"sessions"`
			NextCursor string            `json:"next_cursor"`
			MaxSeq     *int64            `json:"max_seq"`
		}
		code, raw, derr := nc.do(ctx, http.MethodGet, fmt.Sprintf("/v1/sessions?cursor=%s&limit=%d", sessCur, oobPollBatch), nil, &resp)
		if derr != nil || code < 200 || code >= 300 {
			msg := "session poll failed"
			if derr != nil {
				msg = derr.Error()
			} else {
				msg = nodeErrorText(code, raw)
			}
			_ = pg.SetOOBNodeHealth(ctx, node.ID, "degraded", syncCur, sessCur, msg)
			return eventsIngested, sessionsSynced, errors.New(msg)
		}
		if cursorAheadOfNode(sessCur, resp.MaxSeq) {
			// The node's session sequence restarted below our cursor: resync
			// from 0. Safe to replay: UpsertShellSession is idempotent and
			// keeps existing attribution and transcripts.
			sessCur = ""
			continue
		}
		for i := range resp.Sessions {
			s.syncNodeSession(ctx, nc, node, &resp.Sessions[i])
			sessionsSynced++
		}
		if resp.NextCursor == "" || resp.NextCursor == sessCur {
			break
		}
		sessCur = resp.NextCursor
		if len(resp.Sessions) < oobPollBatch {
			break
		}
	}

	health := "online"
	note := ""
	// A managed ngrok node serves loopback artex-oob even when its public agent
	// is dead, so a successful poll says nothing about the tunnel: keep the
	// agent's recorded failure instead of clearing it with a clean "online".
	if node.Kind == "ngrok" {
		if capErr := ngrokCapabilityError(node.Capabilities); capErr != "" {
			health = "degraded"
			note = capErr
		}
	}
	_ = pg.SetOOBNodeHealth(ctx, node.ID, health, syncCur, sessCur, note)
	return eventsIngested, sessionsSynced, nil
}

// cursorAheadOfNode reports whether a stored cursor lies past the node's
// high-water mark, which happens when the node's spool database is rebuilt and
// its sequence restarts from zero. Polling then asks for rows past the end and
// silently returns nothing forever. A nil max means the node did not report one
// (an older node), and no reset can be decided from it.
func cursorAheadOfNode(cursor string, max *int64) bool {
	if max == nil || cursor == "" {
		return false
	}
	cur, err := strconv.ParseInt(cursor, 10, 64)
	if err != nil {
		return false
	}
	return cur > *max
}

// resolveProbeToken maps a raw token to an active probe on an active endpoint
// belonging to this node. It enforces project/endpoint/node ownership.
func (s *Server) resolveProbeToken(ctx context.Context, node *db.OOBNode, token string) (*db.OOBProbe, *db.OOBEndpoint, *db.Project, bool) {
	if token == "" {
		return nil, nil, nil, false
	}
	pg := s.m.pg
	p, err := pg.GetProbeByToken(ctx, token)
	if err != nil {
		return nil, nil, nil, false
	}
	if p.Status == "expired" {
		return nil, nil, nil, false
	}
	if p.ExpiresAt != nil && p.ExpiresAt.Before(time.Now().UTC()) {
		return nil, nil, nil, false
	}
	ep, err := pg.GetOOBEndpoint(ctx, p.ProjectID, p.EndpointID)
	if err != nil || ep.NodeID != node.ID || ep.Status != "active" {
		return nil, nil, nil, false
	}
	proj, err := pg.GetProject(ctx, p.ProjectID)
	if err != nil || proj.Status == "archived" {
		return nil, nil, nil, false
	}
	return p, ep, proj, true
}

func (s *Server) ingestNodeEvent(ctx context.Context, node *db.OOBNode, ev *oobnode.Event) bool {
	pg := s.m.pg
	if ev == nil {
		return false
	}
	body := ev.Body
	if len(body) == 0 && ev.BodyB64 != "" {
		if raw, err := base64.StdEncoding.DecodeString(ev.BodyB64); err == nil {
			body = raw
		}
	}
	// Collect token candidates from every protocol-specific location.
	cands := []string{
		ev.Token,
		oobnode.ExtractTokenFromHost(ev.Host),
		oobnode.ExtractTokenFromHost(ev.ServerName),
		oobnode.ExtractTokenFromHost(ev.QueryName),
		oobnode.ExtractToken(ev.Path),
		oobnode.ExtractToken(ev.MailFrom),
		oobnode.ExtractToken(strings.Join(ev.RcptTo, " ")),
		oobnode.ExtractToken(string(body)),
		oobnode.ExtractToken(ev.Summary),
	}
	var token string
	for _, c := range cands {
		if c != "" {
			token = c
			break
		}
	}
	if token == "" {
		return false
	}
	probe, ep, proj, ok := s.resolveProbeToken(ctx, node, token)
	if !ok {
		return false
	}
	// The event must come from the endpoint zone or carry the probe token.
	observed := ev.ObservedAt.UTC()
	if observed.IsZero() {
		observed = time.Now().UTC()
	}
	eventID := ev.IDStr
	if eventID == "" {
		eventID = fmt.Sprintf("evt:%d", ev.ID)
	}
	// Avoid re-storing body blobs for an event that was already ingested.
	nodeEventID := eventID
	if existing, _ := pg.ListInteractions(ctx, proj.ID, 1, probe.ID, "", ""); existing != nil {
		for _, x := range existing {
			if x.NodeEventID == nodeEventID && x.NodeID == node.ID {
				return false
			}
		}
	}
	bodyRef, bodySHA := "", ""
	bodySize := len(body)
	if bodySize > 0 {
		const maxBody = 1 << 20
		if bodySize > maxBody {
			body = body[:maxBody]
		}
		ref := fmt.Sprintf("oob/%d/%d/%s", proj.ID, node.ID, eventID)
		sha, n, err := pg.PutBlob(ctx, ref, "oob_body", body)
		if err == nil {
			bodyRef, bodySHA, bodySize = ref, sha, n
		}
	}
	remote := ""
	if ip := net.ParseIP(ev.RemoteAddr); ip != nil {
		remote = ip.String()
	}
	proto := normalizeNodeProtocol(ev.Protocol)
	headers, _ := json.Marshal(ev.Headers)
	if len(headers) == 0 || string(headers) == "null" {
		headers = []byte(`{}`)
	}
	in := db.IngestInteractionParams{
		ProjectID: proj.ID, ProbeID: probe.ID, TaskID: probe.TaskID, EndpointID: ep.ID, NodeID: node.ID,
		NodeEventID: nodeEventID, InteractionKind: "callback", Protocol: proto, Attribution: "token",
		ObservedAt: observed, RemoteAddr: remote, RemotePort: ev.RemotePort,
		ServerName: sanitizeOOBText(ev.ServerName, 255), QueryName: sanitizeOOBText(ev.QueryName, 255),
		QType: sanitizeOOBText(ev.QType, 32), Method: sanitizeOOBText(ev.Method, 16),
		Path: sanitizeOOBText(ev.Path, 2048), StatusCode: ev.StatusCode,
		MailFrom: sanitizeOOBText(ev.MailFrom, 512), RcptTo: sanitizeLimit(ev.RcptTo, 512),
		Headers: headers, BodyRef: bodyRef, BodySHA256: bodySHA, BodySize: bodySize,
		Summary: sanitizeOOBText(ev.Summary, 512), RetentionDays: proj.RetentionDays,
	}
	_, created, err := pg.IngestOOBInteraction(ctx, in)
	if err != nil {
		log.Printf("[oob] ingest event %s on node %d failed: %v", eventID, node.ID, err)
		return false
	}
	if created {
		// Mirror the callback into the in-memory correlation index so the
		// traffic signal path raises OOB_INTERACTION_CONFIRMED. Postgres remains
		// the authoritative record (oob_interactions).
		s.m.recordProbeCallback(token, ev.Method, ev.Path, ev.RemoteAddr)
	}
	return created
}

func sanitizeLimit(in []string, max int) []string {
	out := make([]string, 0, len(in))
	for i, s := range in {
		if i >= 32 {
			break
		}
		out = append(out, sanitizeOOBText(s, max))
	}
	return out
}

func normalizeNodeProtocol(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "dns", "http", "https", "smtp", "smtps", "ldap", "ldaps", "tcp", "tls", "udp", "raw":
		return strings.ToLower(p)
	case "":
		return "raw"
	default:
		return "raw"
	}
}

// syncNodeSession mirrors one node session into oob_shell_sessions and finalizes
// closed sessions (fetching the transcript and creating the shell_session interaction).
func (s *Server) syncNodeSession(ctx context.Context, nc *nodeClient, node *db.OOBNode, ns *oobnode.Session) {
	pg := s.m.pg
	if ns == nil || ns.ID == "" {
		return
	}
	var projID *int64
	var probeID string
	var taskID, endpointID *int64
	attr := "unattributed"
	note := ""
	if ns.Token != "" || ns.SNIToken != "" {
		// Prefer the sentinel token; fall back to the SNI token.
		cands := []string{ns.Token, ns.SNIToken}
		for _, tok := range cands {
			if tok == "" {
				continue
			}
			probe, ep, proj, ok := s.resolveProbeToken(ctx, node, tok)
			if !ok {
				continue
			}
			p := proj.ID
			pid := probe.ID
			projID, probeID = &p, pid
			taskID = probe.TaskID
			eid := ep.ID
			endpointID = &eid
			if tok == ns.SNIToken && ns.Token == "" {
				attr = "sni"
			} else {
				attr = "token"
			}
			break
		}
	}
	ret := 7
	if projID != nil {
		if proj, err := pg.GetProject(ctx, *projID); err == nil && proj.RetentionDays > 0 {
			ret = proj.RetentionDays
		}
	}
	remote := ""
	if ip := net.ParseIP(ns.RemoteAddr); ip != nil {
		remote = ip.String()
	}
	state := ns.State
	if state == "" {
		state = "live"
	}
	started := ns.StartedAt.UTC()
	if started.IsZero() {
		started = time.Now().UTC()
	}
	last := ns.LastActivityAt.UTC()
	if last.IsZero() {
		last = started
	}
	existing, _ := pg.GetShellSessionAny(ctx, ns.ID)
	in := db.ShellSessionSync{
		ID: ns.ID, NodeID: node.ID, ProjectID: projID, ProbeID: probeID, TaskID: taskID, EndpointID: endpointID,
		Attribution: attr, AttributionNote: note, ListenerPort: ns.ListenerPort, Transport: ns.Transport,
		State: state, RemoteAddr: remote, RemotePort: ns.RemotePort,
		ClientHint: sanitizeOOBText(ns.ClientHint, 255), StartedAt: started, LastActivityAt: last,
		EndedAt: ns.EndedAt, BytesIn: ns.BytesIn, BytesOut: ns.BytesOut,
		TranscriptState: ns.TranscriptState, RecordedInput: ns.RecordedInput, RetentionDays: ret,
	}
	if existing != nil && existing.ProjectID != nil && projID == nil {
		// Once attributed, never move back to quarantine.
		in.ProjectID, in.ProbeID, in.TaskID, in.EndpointID, in.Attribution = existing.ProjectID, existing.ProbeID, existing.TaskID, existing.EndpointID, existing.Attribution
		if existing.TranscriptState != "" && existing.TranscriptState != "pending" && in.TranscriptState == "" {
			in.TranscriptState = existing.TranscriptState
		}
	}
	if existing != nil && existing.ProjectID != nil && existing.TranscriptRef != "" {
		// Transcript already ingested; keep local metadata so re-syncs do not regress it.
		in.TranscriptState = existing.TranscriptState
	}
	ses, err := pg.UpsertShellSession(ctx, in)
	if err != nil {
		log.Printf("[oob] upsert session %s failed: %v", ns.ID, err)
		return
	}
	// Enforce termination conditions on live project sessions.
	if (ses.State == "live" || ses.State == "detached") && ses.ProjectID != nil && ses.ProbeID != "" {
		if reason := s.liveSessionBlockReason(ctx, ses); reason != "" {
			var out struct {
				Terminated bool `json:"terminated"`
			}
			_, _, _ = nc.do(ctx, http.MethodPost, "/v1/sessions/"+ses.ID+"/terminate", map[string]any{"reason": reason}, &out)
		}
		return
	}
	if ses.State == "live" || ses.State == "detached" {
		return
	}
	// Closed session: ingest transcript & finalize exactly once.
	if ses.ProjectID == nil {
		return
	}
	if ses.TranscriptRef != "" {
		return
	}
	if ses.TranscriptState != "pending" && ses.TranscriptState != "available" && ses.TranscriptState != "truncated" {
		return
	}
	s.ingestClosedSessionTranscript(ctx, nc, node, ses)
}

// liveSessionBlockReason returns a non-empty reason when the project/probe/
// endpoint/window no longer permits a live session.
func (s *Server) liveSessionBlockReason(ctx context.Context, ses *db.OOBShellSession) string {
	pg := s.m.pg
	proj, err := pg.GetProject(ctx, *ses.ProjectID)
	if err != nil {
		return "project unavailable"
	}
	if proj.Status == "archived" || proj.EngagementStage == "closed" {
		return "project closed/archived"
	}
	if proj.WindowEnd != nil && time.Now().UTC().After(*proj.WindowEnd) {
		return "engagement window closed"
	}
	if proj.WindowStart != nil && time.Now().UTC().Before(*proj.WindowStart) {
		return "engagement window not open"
	}
	if ses.EndpointID != nil {
		if ep, err := pg.GetOOBEndpoint(ctx, *ses.ProjectID, *ses.EndpointID); err != nil || ep.Status != "active" {
			return "endpoint disabled"
		}
	}
	if ses.ProbeID != "" {
		if pr, err := pg.GetProbeByID(ctx, *ses.ProjectID, ses.ProbeID); err == nil {
			if pr.ExpiresAt != nil && pr.ExpiresAt.Before(time.Now().UTC()) {
				return "probe expired"
			}
		}
	}
	return ""
}

// ingestClosedSessionTranscript fetches the transcript from the node, stores it
// in the encrypted blob store, and finalizes the shell_session interaction.
func (s *Server) ingestClosedSessionTranscript(ctx context.Context, nc *nodeClient, node *db.OOBNode, ses *db.OOBShellSession) {
	pg := s.m.pg
	if ses.ProjectID == nil {
		return
	}
	proj, err := pg.GetProject(ctx, *ses.ProjectID)
	if err != nil {
		return
	}
	ret := proj.RetentionDays
	if ret <= 0 {
		ret = 7
	}
	// If session was claimed/attributed but has no probe id, leave pending.
	if ses.ProbeID == "" || ses.EndpointID == nil {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, nc.base+"/v1/sessions/"+ses.ID+"/transcript", nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+nc.token)
	resp, err := nc.http.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		// Transcript gone (purged/never written). Mark expired so it is visibly unavailable.
		_ = pg.StoreShellTranscript(ctx, ses.ID, "expired", "", "", 0, ret)
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return
	}
	data, err := readAllBounded(resp.Body, oobnode.MaxTranscriptBytes+(1<<20))
	if err != nil {
		return
	}
	ref := "oob-shell/" + ses.ID
	sha, sizeInt, err := pg.PutBlob(ctx, ref, "shell_transcript", data)
	size := int64(sizeInt)
	if err != nil {
		log.Printf("[oob] store transcript %s failed: %v", ses.ID, err)
		return
	}
	ts := strings.ToLower(strings.TrimSpace(resp.Header.Get("X-Transcript-State")))
	if ts != "available" && ts != "truncated" {
		ts = "available"
		if strings.Contains(string(data), "[artex-oob: transcript truncated") {
			ts = "truncated"
		}
	}
	if ts == "truncated" && ses.ClientHint != "" && !strings.Contains(ses.ClientHint, "truncated") {
		// keep hint untouched; truncation is carried in transcript_state
	}
	if hsha := strings.TrimSpace(resp.Header.Get("X-Transcript-Sha256")); hsha != "" && len(hsha) == 64 {
		if _, err := hex.DecodeString(hsha); err == nil {
			sha = strings.ToLower(hsha)
		}
	}
	ended := ses.StartedAt
	if ses.EndedAt != nil {
		ended = *ses.EndedAt
	}
	proto := ses.Transport
	if proto != "tls" {
		proto = "tcp"
	}
	attr := ses.Attribution
	if attr == "" || attr == "unattributed" {
		attr = "operator_claim"
	}
	// Keep within DB check constraint.
	if attr != "token" && attr != "sni" && attr != "dns_ip_time" && attr != "operator_claim" {
		attr = "operator_claim"
	}
	summary := fmt.Sprintf("reverse shell session %s on %s port %d (%s, %s)", ses.State, proto, ses.ListenerPort, attr, ts)
	in := db.IngestInteractionParams{
		ProjectID: proj.ID, ProbeID: ses.ProbeID, TaskID: ses.TaskID, EndpointID: *ses.EndpointID,
		NodeID: ses.NodeID, NodeEventID: "session:" + ses.ID, InteractionKind: "shell_session",
		Protocol: proto, Attribution: attr, ObservedAt: ended,
		RemoteAddr: ses.RemoteAddr, RemotePort: ses.RemotePort, ServerName: "",
		BodyRef: ref, BodySHA256: sha, BodySize: int(size), Summary: summary,
		Headers: json.RawMessage(`{}`), RetentionDays: ret,
	}
	inter, _, err := pg.IngestOOBInteraction(ctx, in)
	if err != nil {
		log.Printf("[oob] finalize session interaction %s failed: %v", ses.ID, err)
		return
	}
	if err := pg.FinalizeShellSession(ctx, ses.ID, inter.ID, ts, sha, ref, size, ret); err != nil {
		log.Printf("[oob] finalize session %s failed: %v", ses.ID, err)
	}
}

func readAllBounded(r interface{ Read([]byte) (int, error) }, max int) ([]byte, error) {
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 32<<10)
	for {
		n, err := r.Read(tmp)
		if n > 0 {
			if len(buf)+n > max {
				return nil, errors.New("response too large")
			}
			buf = append(buf, tmp[:n]...)
		}
		if err != nil {
			if err.Error() == "EOF" || strings.Contains(err.Error(), "EOF") {
				return buf, nil
			}
			return buf, err
		}
	}
}
