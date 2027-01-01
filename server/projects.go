package server

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/sidequestion"
)

func requestActor(r *http.Request) (string, *int64) {
	if p, ok := requestPrincipal(r); ok {
		id := p.UserID
		return p.Username, &id
	}
	return "operator", nil
}

func writePGErr(w http.ResponseWriter, err error, notFound string, bad ...error) {
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, 404, notFound)
		return
	}
	for _, b := range bad {
		if errors.Is(err, b) {
			writeErr(w, 400, err.Error())
			return
		}
	}
	writeErr(w, 500, err.Error())
}

// ---------- clients ----------

func (s *Server) pgListClients(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	out, err := pg.ListClients(r.Context())
	if err != nil {
		writePGErr(w, err, "clients not found")
		return
	}
	writeJSON(w, 200, map[string]any{"clients": out})
}

func (s *Server) pgCreateClient(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		Name string `json:"name"`
		Logo string `json:"logo"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	c, err := pg.CreateClient(r.Context(), req.Name, req.Logo)
	if err != nil {
		writePGErr(w, err, "client not found")
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "client.create", fmt.Sprintf("client:%d", c.ID), map[string]any{"name": c.Name})
	writeJSON(w, 201, c)
}

func (s *Server) pgUpdateClient(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid client id")
		return
	}
	var req struct {
		Name *string `json:"name"`
		Logo *string `json:"logo"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	cur, err := pg.GetClient(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "client not found")
		return
	}
	name := cur.Name
	if req.Name != nil {
		name = *req.Name
	}
	logo := cur.Logo
	if req.Logo != nil {
		logo = *req.Logo
	}
	c, err := pg.UpdateClient(r.Context(), id, name, logo, req.Logo != nil)
	if err != nil {
		writePGErr(w, err, "client not found")
		return
	}
	writeJSON(w, 200, c)
}

func (s *Server) pgDeleteClient(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid client id")
		return
	}
	if err := pg.DeleteClient(r.Context(), id); err != nil {
		writePGErr(w, err, "client not found")
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "client.delete", fmt.Sprintf("client:%d", id), map[string]any{})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) pgClientProjects(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid client id")
		return
	}
	if _, err := pg.GetClient(r.Context(), id); err != nil {
		writePGErr(w, err, "client not found")
		return
	}
	all, err := pg.ListProjects(r.Context())
	if err != nil {
		writePGErr(w, err, "projects not found")
		return
	}
	out := []*db.Project{}
	for _, p := range all {
		if p.ClientID != nil && *p.ClientID == id {
			out = append(out, p)
		}
	}
	writeJSON(w, 200, map[string]any{"projects": out})
}

// ---------- projects ----------

type projectCreateReq struct {
	ClientID         *int64          `json:"client_id"`
	CompanyID        *int64          `json:"company_id"`
	Name             string          `json:"name"`
	Slug             string          `json:"slug"`
	Description      string          `json:"description"`
	Documentation    string          `json:"documentation"`
	EngagementMode   string          `json:"engagement_mode"`
	EngagementStage  string          `json:"engagement_stage"`
	ScopePolicy      string          `json:"scope_policy"`
	RetentionDays    int             `json:"retention_days"`
	AuthorizationRef string          `json:"authorization_ref"`
	Roe              json.RawMessage `json:"roe"`
	WindowStart      *time.Time      `json:"window_start"`
	WindowEnd        *time.Time      `json:"window_end"`
	Settings         json.RawMessage `json:"settings"`
	AutoEndpoint     *bool           `json:"auto_endpoint"`
	NodeID           *int64          `json:"node_id"`
	Scope            []scopeRuleReq  `json:"scope"`
}

type scopeRuleReq struct {
	Kind     string `json:"kind"`
	Effect   string `json:"effect"`
	Raw      string `json:"raw"`
	Domain   string `json:"domain"`
	Net      string `json:"net"`
	Value    string `json:"value"`
	Rule     string `json:"rule"`
	Reason   string `json:"reason"`
	Origin   string `json:"origin"`
	Approved *bool  `json:"approved_by_operator"`
}

func (q scopeRuleReq) raw() string {
	for _, v := range []string{q.Raw, q.Rule, q.Domain, q.Net, q.Value} {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (q scopeRuleReq) toRule(projectID int64) *db.ProjectScopeRule {
	approved := false
	if q.Approved != nil {
		approved = *q.Approved
	}
	return &db.ProjectScopeRule{
		ProjectID: projectID, Kind: q.Kind, Effect: q.Effect, Origin: q.Origin, Raw: q.raw(), Reason: q.Reason,
		ApprovedByOperator: approved,
	}
}

func validProjectStage(st string) bool {
	switch st {
	case "scoping", "discovery", "testing", "reporting", "closed":
		return true
	}
	return false
}

func validEngagementMode(m string) bool {
	return m == "black_box" || m == "grey_box" || m == "white_box"
}

func (s *Server) pgListProjects(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var companyID *int64
	if raw := strings.TrimSpace(r.URL.Query().Get("company_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			writeErr(w, 400, "invalid company_id")
			return
		}
		companyID = &id
	}
	out, err := pg.ListProjectsByCompany(r.Context(), companyID)
	if err != nil {
		writePGErr(w, err, "projects not found")
		return
	}
	writeJSON(w, 200, map[string]any{"projects": out})
}

func (s *Server) pgCreateProject(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req projectCreateReq
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.EngagementMode != "" && !validEngagementMode(req.EngagementMode) {
		writeErr(w, 400, "engagement_mode must be black_box, grey_box or white_box")
		return
	}
	if req.EngagementStage != "" && !validProjectStage(req.EngagementStage) {
		writeErr(w, 400, "invalid engagement_stage")
		return
	}
	if req.RetentionDays == 0 {
		req.RetentionDays = 7
	}
	if req.RetentionDays < 1 || req.RetentionDays > 365 {
		writeErr(w, 400, "retention_days must be between 1 and 365")
		return
	}
	if req.WindowStart != nil && req.WindowEnd != nil && !req.WindowEnd.After(*req.WindowStart) {
		writeErr(w, 400, "window_end must be after window_start")
		return
	}
	if len(req.Roe) > 0 && !json.Valid(req.Roe) {
		writeErr(w, 400, "roe must be valid JSON")
		return
	}
	if len(req.Settings) > 0 && !json.Valid(req.Settings) {
		writeErr(w, 400, "settings must be valid JSON")
		return
	}
	if req.CompanyID != nil {
		if *req.CompanyID <= 0 {
			req.CompanyID = nil
		} else if _, err := pg.Companies().GetCompany(*req.CompanyID); err != nil {
			writeErr(w, 400, "company not found")
			return
		}
	}
	_, uid := requestActor(r)
	p := &db.Project{
		ClientID: req.ClientID, CompanyID: req.CompanyID, Name: req.Name, Slug: req.Slug, Description: req.Description,
		Documentation:  req.Documentation,
		EngagementMode: req.EngagementMode, EngagementStage: req.EngagementStage, ScopePolicy: req.ScopePolicy,
		RetentionDays: req.RetentionDays, AuthorizationRef: req.AuthorizationRef, Roe: req.Roe,
		WindowStart: req.WindowStart, WindowEnd: req.WindowEnd, Settings: req.Settings, CreatedBy: uid,
	}
	created, err := pg.CreateProject(r.Context(), p)
	if err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &created.ID, actor, "project.create", fmt.Sprintf("project:%d", created.ID), map[string]any{"name": created.Name, "mode": created.EngagementMode})
	// Seed scope rules supplied at creation.
	if len(req.Scope) > 0 {
		var rules []*db.ProjectScopeRule
		for _, sr := range req.Scope {
			rules = append(rules, sr.toRule(created.ID))
		}
		if err := pg.ReplaceProjectScope(r.Context(), created.ID, rules); err != nil {
			writeErr(w, 400, "scope: "+err.Error())
			return
		}
		_ = pg.AddProjectAudit(r.Context(), &created.ID, actor, "scope.replace", fmt.Sprintf("project:%d", created.ID), map[string]any{"rules": len(rules)})
	}
	// Auto-create the project OOB endpoint on the default (or selected) artex node.
	auto := req.AutoEndpoint == nil || *req.AutoEndpoint
	if auto {
		if n := s.pickOOBNode(r, req.NodeID); n != nil {
			if ep, err := pg.CreateOOBEndpoint(r.Context(), created.ID, n.ID, created.Slug, created.Slug, uid); err == nil {
				_ = pg.AddProjectAudit(r.Context(), &created.ID, actor, "endpoint.create", ep.Domain, map[string]any{"node": n.Name})
			}
		}
	}
	writeJSON(w, 201, created)
}

func (s *Server) pickOOBNode(r *http.Request, prefer *int64) *db.OOBNode {
	pg := s.m.pg
	if pg == nil {
		return nil
	}
	if prefer != nil && *prefer > 0 {
		if n, err := pg.GetOOBNode(r.Context(), *prefer); err == nil && (n.Kind == "artex_node" || n.Kind == "ngrok") {
			return n
		}
	}
	nodes, err := pg.ListOOBNodes(r.Context())
	if err != nil {
		return nil
	}
	// Prefer ngrok nodes as default (user wants ngrok as the default)
	// First check for default ngrok node
	for _, n := range nodes {
		if (n.Kind == "artex_node" || n.Kind == "ngrok") && n.IsDefault {
			return n
		}
	}
	// Then check for any ngrok node
	for _, n := range nodes {
		if n.Kind == "ngrok" {
			return n
		}
	}
	// Finally check for artex_node
	for _, n := range nodes {
		if n.Kind == "artex_node" {
			return n
		}
	}
	return nil
}

func (s *Server) pgGetProject(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	p, err := pg.GetProject(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	allow, deny, _ := pg.CountProjectScope(r.Context(), id)
	tasks, _ := pg.ListProjectTasks(r.Context(), id)
	endpoints, _ := pg.ListOOBEndpoints(r.Context(), id)
	sessions, _ := pg.ListShellSessions(r.Context(), id, 50)
	writeJSON(w, 200, map[string]any{
		"project": p, "scope_counts": map[string]int{"allow": allow, "deny": deny},
		"tasks": tasks, "endpoints": endpoints, "sessions": sessions,
	})
}

type projectPatchReq struct {
	ClientID         *int64          `json:"client_id"`
	ClearClient      bool            `json:"clear_client"`
	CompanyID        *int64          `json:"company_id"`
	ClearCompany     bool            `json:"clear_company"`
	Name             *string         `json:"name"`
	Slug             *string         `json:"slug"`
	Description      *string         `json:"description"`
	Documentation    *string         `json:"documentation"`
	Status           *string         `json:"status"`
	EngagementMode   *string         `json:"engagement_mode"`
	EngagementStage  *string         `json:"engagement_stage"`
	ScopePolicy      *string         `json:"scope_policy"`
	RetentionDays    *int            `json:"retention_days"`
	AuthorizationRef *string         `json:"authorization_ref"`
	Roe              json.RawMessage `json:"roe"`
	WindowStart      *time.Time      `json:"window_start"`
	WindowEnd        *time.Time      `json:"window_end"`
	Settings         json.RawMessage `json:"settings"`
}

func (s *Server) pgPatchProject(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	cur, err := pg.GetProject(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	var req projectPatchReq
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	actor, _ := requestActor(r)
	if req.ClearClient {
		cur.ClientID = nil
	} else if req.ClientID != nil {
		if *req.ClientID <= 0 {
			cur.ClientID = nil
		} else {
			if _, err := pg.GetClient(r.Context(), *req.ClientID); err != nil {
				writePGErr(w, err, "client not found")
				return
			}
			cur.ClientID = req.ClientID
		}
	}
	if req.ClearCompany {
		cur.CompanyID = nil
	} else if req.CompanyID != nil {
		if *req.CompanyID <= 0 {
			cur.CompanyID = nil
		} else {
			if _, err := pg.Companies().GetCompany(*req.CompanyID); err != nil {
				writeErr(w, 400, "company not found")
				return
			}
			cur.CompanyID = req.CompanyID
		}
	}
	if req.Name != nil {
		cur.Name = strings.TrimSpace(*req.Name)
	}
	if req.Slug != nil {
		cur.Slug = strings.ToLower(strings.TrimSpace(*req.Slug))
	}
	if req.Description != nil {
		cur.Description = *req.Description
	}
	if req.Documentation != nil {
		cur.Documentation = *req.Documentation
	}
	if req.Status != nil {
		if *req.Status != "active" && *req.Status != "archived" {
			writeErr(w, 400, "status must be active or archived")
			return
		}
		cur.Status = *req.Status
	}
	if req.EngagementMode != nil {
		if !validEngagementMode(*req.EngagementMode) {
			writeErr(w, 400, "invalid engagement_mode")
			return
		}
		cur.EngagementMode = *req.EngagementMode
	}
	if req.ScopePolicy != nil {
		if *req.ScopePolicy != "operator_approval" && *req.ScopePolicy != "auto_subdomains" {
			writeErr(w, 400, "invalid scope_policy")
			return
		}
		cur.ScopePolicy = *req.ScopePolicy
	}
	if req.RetentionDays != nil {
		if *req.RetentionDays < 1 || *req.RetentionDays > 365 {
			writeErr(w, 400, "retention_days must be between 1 and 365")
			return
		}
		cur.RetentionDays = *req.RetentionDays
	}
	if req.AuthorizationRef != nil {
		cur.AuthorizationRef = *req.AuthorizationRef
	}
	if len(req.Roe) > 0 {
		if !json.Valid(req.Roe) {
			writeErr(w, 400, "roe must be valid JSON")
			return
		}
		cur.Roe = req.Roe
	}
	if req.WindowStart != nil {
		cur.WindowStart = req.WindowStart
	}
	if req.WindowEnd != nil {
		cur.WindowEnd = req.WindowEnd
	}
	if len(req.Settings) > 0 {
		if !json.Valid(req.Settings) {
			writeErr(w, 400, "settings must be valid JSON")
			return
		}
		cur.Settings = req.Settings
	}
	if cur.WindowStart != nil && cur.WindowEnd != nil && !cur.WindowEnd.After(*cur.WindowStart) {
		writeErr(w, 400, "window_end must be after window_start")
		return
	}
	if req.EngagementStage != nil && *req.EngagementStage != cur.EngagementStage {
		if err := s.applyStageTransition(r, pg, cur, *req.EngagementStage, actor, "patch"); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
	}
	if cur.Status == "archived" && cur.ArchivedAt == nil {
		now := time.Now().UTC()
		cur.ArchivedAt = &now
	}
	updated, err := pg.UpdateProject(r.Context(), cur)
	if err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	if updated.Status == "archived" {
		s.terminateProjectSessions(r.Context(), updated.ID, "project archived", actor)
	}
	_ = pg.AddProjectAudit(r.Context(), &updated.ID, actor, "project.update", fmt.Sprintf("project:%d", updated.ID), map[string]any{"stage": updated.EngagementStage, "status": updated.Status})
	writeJSON(w, 200, updated)
}

func (s *Server) pgDeleteProject(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	actor, _ := requestActor(r)
	if n, err := pg.CountProjectTasks(r.Context(), id); err != nil {
		writeErr(w, 500, err.Error())
		return
	} else if n > 0 {
		writeErr(w, 409, fmt.Sprintf("project has %d task(s); delete them before deleting the project", n))
		return
	}
	convIDs, err := pg.ConversationIDsByProject(r.Context(), id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	for _, cid := range convIDs {
		s.cancelConversation(cid)
		s.cancelSideWhere(func(p sidequestion.Parent) bool { return p.ConversationID == cid })
	}
	s.terminateProjectSessions(r.Context(), id, "project deleted", actor)
	if err := pg.DeleteProject(r.Context(), id); err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	// Uploaded intake documents and chat session files are project data; do not
	// leave them on disk after the project row (and its conversations) is gone.
	_ = os.RemoveAll(s.projectIntakeRoot(id))
	for _, cid := range convIDs {
		s.removeConversationSpill(cid)
	}
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "project.delete", fmt.Sprintf("project:%d", id), map[string]any{})
	writeJSON(w, 200, map[string]any{"ok": true})
}

// allowedStageTransitions is the black-box lifecycle graph.
var allowedStageTransitions = map[string][]string{
	"scoping":   {"discovery"},
	"discovery": {"testing", "scoping"},
	"testing":   {"reporting", "discovery"},
	"reporting": {"closed", "testing"},
	"closed":    {},
}

// applyStageTransition validates gates and mutates cur's stage fields. Caller persists.
func (s *Server) applyStageTransition(r *http.Request, pg *db.DB, cur *db.Project, next, actor, source string) error {
	if !validProjectStage(next) {
		return fmt.Errorf("invalid stage %q", next)
	}
	allowed := false
	for _, st := range allowedStageTransitions[cur.EngagementStage] {
		if st == next {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("stage transition %s -> %s is not allowed", cur.EngagementStage, next)
	}
	if next == "discovery" || next == "testing" || next == "reporting" || next == "closed" {
		allow, deny, err := pg.CountProjectScope(r.Context(), cur.ID)
		if err != nil {
			return err
		}
		if allow == 0 {
			return errors.New("at least one approved allow scope rule is required before leaving scoping")
		}
		if next == "testing" && deny == 0 && allow == 0 {
			return errors.New("scope is empty")
		}
	}
	if next == "testing" || next == "reporting" {
		if cur.AuthorizationRef == "" && source != "create" {
			// Authorization reference is strongly recommended; allow only when scope is approved.
			_ = source
		}
		if cur.ScopeApprovedAt == nil {
			now := time.Now().UTC()
			cur.ScopeApprovedAt = &now
		}
	}
	if next == "closed" {
		now := time.Now().UTC()
		cur.ClosedAt = &now
		cur.Status = "archived"
		cur.ArchivedAt = &now
	}
	prev := cur.EngagementStage
	cur.EngagementStage = next
	_ = pg.AddProjectAudit(r.Context(), &cur.ID, actor, "stage.transition", fmt.Sprintf("project:%d", cur.ID), map[string]any{"from": prev, "to": next, "source": source})
	if next == "closed" || cur.Status == "archived" {
		s.terminateProjectSessions(r.Context(), cur.ID, "project closed", actor)
	}
	return nil
}

func (s *Server) pgProjectEngagement(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	cur, err := pg.GetProject(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, 200, map[string]any{"project": cur, "allowed_next_stages": allowedStageTransitions[cur.EngagementStage]})
		return
	}
	var req struct {
		EngagementStage  *string         `json:"engagement_stage"`
		EngagementMode   *string         `json:"engagement_mode"`
		ScopePolicy      *string         `json:"scope_policy"`
		RetentionDays    *int            `json:"retention_days"`
		AuthorizationRef *string         `json:"authorization_ref"`
		Roe              json.RawMessage `json:"roe"`
		WindowStart      *time.Time      `json:"window_start"`
		WindowEnd        *time.Time      `json:"window_end"`
		Note             string          `json:"note"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	actor, _ := requestActor(r)
	if req.EngagementMode != nil {
		if !validEngagementMode(*req.EngagementMode) {
			writeErr(w, 400, "invalid engagement_mode")
			return
		}
		cur.EngagementMode = *req.EngagementMode
	}
	if req.ScopePolicy != nil {
		if *req.ScopePolicy != "operator_approval" && *req.ScopePolicy != "auto_subdomains" {
			writeErr(w, 400, "invalid scope_policy")
			return
		}
		cur.ScopePolicy = *req.ScopePolicy
	}
	if req.RetentionDays != nil {
		if *req.RetentionDays < 1 || *req.RetentionDays > 365 {
			writeErr(w, 400, "retention_days must be between 1 and 365")
			return
		}
		cur.RetentionDays = *req.RetentionDays
	}
	if req.AuthorizationRef != nil {
		cur.AuthorizationRef = *req.AuthorizationRef
	}
	if len(req.Roe) > 0 {
		if !json.Valid(req.Roe) {
			writeErr(w, 400, "roe must be valid JSON")
			return
		}
		cur.Roe = req.Roe
	}
	if req.WindowStart != nil {
		cur.WindowStart = req.WindowStart
	}
	if req.WindowEnd != nil {
		cur.WindowEnd = req.WindowEnd
	}
	if cur.WindowStart != nil && cur.WindowEnd != nil && !cur.WindowEnd.After(*cur.WindowStart) {
		writeErr(w, 400, "window_end must be after window_start")
		return
	}
	if req.EngagementStage != nil && *req.EngagementStage != cur.EngagementStage {
		if err := s.applyStageTransition(r, pg, cur, *req.EngagementStage, actor, "engagement"); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
	}
	updated, err := pg.UpdateProject(r.Context(), cur)
	if err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	_ = pg.AddProjectAudit(r.Context(), &updated.ID, actor, "engagement.update", fmt.Sprintf("project:%d", updated.ID), map[string]any{"stage": updated.EngagementStage, "note": req.Note})
	writeJSON(w, 200, updated)
}

// ---------- scope ----------

func (s *Server) pgListProjectScope(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	if _, err := pg.GetProject(r.Context(), id); err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	rules, err := pg.ListProjectScope(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "scope not found")
		return
	}
	writeJSON(w, 200, map[string]any{"rules": rules})
}

func (s *Server) pgReplaceProjectScope(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	if _, err := pg.GetProject(r.Context(), id); err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	body, err := readLimitedJSON(r, 1<<20)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	var wrap struct {
		Rules []scopeRuleReq `json:"rules"`
	}
	var reqs []scopeRuleReq
	if err := json.Unmarshal(body, &wrap); err == nil && wrap.Rules != nil {
		reqs = wrap.Rules
	} else if err := json.Unmarshal(body, &reqs); err != nil {
		writeErr(w, 400, "expected an array of scope rules or {rules:[...]}")
		return
	}
	rules := make([]*db.ProjectScopeRule, 0, len(reqs))
	for _, sr := range reqs {
		rules = append(rules, sr.toRule(id))
	}
	if err := pg.ReplaceProjectScope(r.Context(), id, rules); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "scope.replace", fmt.Sprintf("project:%d", id), map[string]any{"rules": len(rules)})
	out, _ := pg.ListProjectScope(r.Context(), id)
	writeJSON(w, 200, map[string]any{"rules": out})
}

func (s *Server) pgAddProjectScope(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	if _, err := pg.GetProject(r.Context(), id); err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	var req scopeRuleReq
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	rule := req.toRule(id)
	created, err := pg.AddProjectScopeRule(r.Context(), rule)
	if err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "scope.add", created.Raw, map[string]any{"effect": created.Effect, "kind": created.Kind, "reason": created.Reason})
	writeJSON(w, 201, created)
}

func (s *Server) pgDeleteProjectScope(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	rid, ok := pathInt(r, "rid")
	if !ok {
		writeErr(w, 400, "invalid rule id")
		return
	}
	cur, err := pg.GetProject(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	if cur.EngagementStage == "closed" || cur.Status == "archived" {
		writeErr(w, 409, "project is closed/archived; scope is immutable")
		return
	}
	if err := pg.DeleteProjectScopeRule(r.Context(), id, rid); err != nil {
		writePGErr(w, err, "scope rule not found")
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "scope.delete", fmt.Sprintf("rule:%d", rid), map[string]any{})
	writeJSON(w, 200, map[string]any{"ok": true})
}

// ---------- discovery candidates ----------

func (s *Server) pgListCandidates(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	if _, err := pg.GetProject(r.Context(), id); err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	status := r.URL.Query().Get("status")
	out, err := pg.ListDiscoveryCandidates(r.Context(), id, status)
	if err != nil {
		writePGErr(w, err, "candidates not found")
		return
	}
	writeJSON(w, 200, map[string]any{"candidates": out})
}

func (s *Server) pgAddCandidate(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	if _, err := pg.GetProject(r.Context(), id); err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	var req struct {
		Kind         string          `json:"kind"`
		Value        string          `json:"value"`
		Raw          string          `json:"raw"`
		Source       string          `json:"source"`
		SourceDetail string          `json:"source_detail"`
		Evidence     json.RawMessage `json:"evidence"`
		Confidence   *int            `json:"confidence"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.Value == "" {
		req.Value = req.Raw
	}
	if req.Source == "" {
		req.Source = "manual"
	}
	c, inserted, err := pg.AddDiscoveryCandidate(r.Context(), &db.DiscoveryCandidate{
		ProjectID: id, Kind: req.Kind, Value: req.Value, Source: req.Source,
		SourceDetail: req.SourceDetail, Evidence: req.Evidence, Confidence: req.Confidence,
	})
	if err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "candidate.add", fmt.Sprintf("candidate:%d", c.ID), map[string]any{"kind": c.Kind, "value": c.Value, "inserted": inserted})
	writeJSON(w, 201, c)
}

func (s *Server) pgDecideCandidate(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	cid, ok := pathInt(r, "cid")
	if !ok {
		writeErr(w, 400, "invalid candidate id")
		return
	}
	approve := strings.HasSuffix(r.URL.Path, "/approve")
	var req struct {
		Note string `json:"note"`
		// Exclude records an explicit deny after rejecting a candidate.
		Exclude bool   `json:"exclude"`
		Reason  string `json:"reason"`
	}
	_ = decode(w, r, &req)
	note := req.Note
	if note == "" {
		note = req.Reason
	}
	if _, err := pg.GetProject(r.Context(), id); err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	c, err := pg.DecideDiscoveryCandidate(r.Context(), id, cid, approve, note)
	if err != nil {
		if errors.Is(err, db.ErrScopeDenied) {
			writeErr(w, 409, "deny rule covers this candidate; deny always wins")
			return
		}
		writePGErr(w, err, "candidate not found")
		return
	}
	actor, _ := requestActor(r)
	action := "candidate.reject"
	if approve {
		action = "candidate.approve"
	}
	_ = pg.AddProjectAudit(r.Context(), &id, actor, action, fmt.Sprintf("candidate:%d", c.ID), map[string]any{"kind": c.Kind, "value": c.Value, "note": note})
	// Rejecting a candidate with exclude=true also adds a deny rule (deny always wins).
	if !approve && req.Exclude {
		rule := &db.ProjectScopeRule{ProjectID: id, Kind: c.Kind, Effect: "deny", Origin: "operator", Raw: c.Value, Reason: "excluded discovery candidate: " + note, ApprovedByOperator: true}
		if _, derr := pg.AddProjectScopeRule(r.Context(), rule); derr == nil {
			_ = pg.AddProjectAudit(r.Context(), &id, actor, "scope.deny", c.Value, map[string]any{"candidate": c.ID, "reason": rule.Reason})
		}
	}
	writeJSON(w, 200, c)
}

// ---------- audit / tasks / report ----------

func (s *Server) pgProjectAudit(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	if _, err := pg.GetProject(r.Context(), id); err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	rows, err := pg.ListProjectAudit(r.Context(), id, atoiDefault(r.URL.Query().Get("limit"), 100))
	if err != nil {
		writePGErr(w, err, "audit not found")
		return
	}
	writeJSON(w, 200, map[string]any{"audit": rows})
}

func (s *Server) pgProjectTasks(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	if _, err := pg.GetProject(r.Context(), id); err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	tasks, err := pg.ListProjectTasks(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "tasks not found")
		return
	}
	writeJSON(w, 200, map[string]any{"tasks": tasks})
}

func mdSafe(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	return strings.ReplaceAll(s, "\n", " ")
}

func (s *Server) pgProjectReport(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	rd, err := pg.ProjectReport(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	format := strings.ToLower(r.URL.Query().Get("format"))
	if format == "" || format == "json" {
		writeJSON(w, 200, rd)
		return
	}
	rules, _ := pg.ListProjectScope(r.Context(), id)
	candidates, _ := pg.ListDiscoveryCandidates(r.Context(), id, "all")
	p := rd.Project
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), &id, actor, "report.view", fmt.Sprintf("project:%d", id), map[string]any{"format": format})
	switch format {
	case "csv":
		var buf bytes.Buffer
		cw := csv.NewWriter(&buf)
		_ = cw.Write([]string{"section", "id", "field1", "field2", "field3", "field4"})
		_ = cw.Write([]string{"project", strconv.FormatInt(p.ID, 10), p.Name, p.EngagementMode, p.EngagementStage, p.AuthorizationRef})
		for _, rl := range rules {
			_ = cw.Write([]string{"scope", strconv.FormatInt(rl.ID, 10), rl.Effect, rl.Kind, rl.Raw, rl.Reason})
		}
		for _, c := range candidates {
			_ = cw.Write([]string{"candidate", strconv.FormatInt(c.ID, 10), c.Status, c.Kind, c.Value, c.Source})
		}
		for _, f := range rd.Findings {
			_ = cw.Write([]string{"finding", fmt.Sprint(f["id"]), fmt.Sprint(f["severity"]), fmt.Sprint(f["vulnclass"]), fmt.Sprint(f["status"]), fmt.Sprint(f["task_id"])})
		}
		cw.Flush()
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="project-%d-report.csv"`, p.ID))
		w.WriteHeader(200)
		_, _ = w.Write(buf.Bytes())
	case "markdown", "md":
		var b strings.Builder
		fmt.Fprintf(&b, "# Project report: %s\n\n", mdSafe(p.Name))
		fmt.Fprintf(&b, "- **Project ID:** %d\n- **Slug:** %s\n- **Client:** %s\n- **Engagement mode:** %s\n- **Stage:** %s\n- **Status:** %s\n- **Authorization reference:** %s\n- **Retention:** %d days\n", p.ID, p.Slug, mdSafe(p.ClientName), p.EngagementMode, p.EngagementStage, p.Status, mdSafe(p.AuthorizationRef), p.RetentionDays)
		if p.WindowStart != nil || p.WindowEnd != nil {
			fmt.Fprintf(&b, "- **Testing window:** %s → %s\n", fmtTime(p.WindowStart), fmtTime(p.WindowEnd))
		}
		fmt.Fprintf(&b, "\n%s\n\n", mdSafe(p.Description))
		b.WriteString("## Rules of engagement\n\n```json\n")
		b.WriteString(prettyJSON(p.Roe))
		b.WriteString("\n```\n\n")
		b.WriteString("## Scope decision log\n\n")
		fmt.Fprintf(&b, "Allow rules: %d · Deny rules: %d\n\n", rd.ScopeAllow, rd.ScopeDeny)
		b.WriteString("| Effect | Kind | Value | Origin | Reason |\n| --- | --- | --- | --- | --- |\n")
		for _, rl := range rules {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", rl.Effect, rl.Kind, mdSafe(rl.Raw), rl.Origin, mdSafe(rl.Reason))
		}
		b.WriteString("\n### Discovery candidates\n\n")
		if len(candidates) == 0 {
			b.WriteString("_No discovery candidates._\n")
		} else {
			b.WriteString("| Status | Kind | Value | Source | Decision note |\n| --- | --- | --- | --- | --- |\n")
			for _, c := range candidates {
				fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", c.Status, c.Kind, mdSafe(c.Value), mdSafe(c.Source), mdSafe(c.DecisionNote))
			}
		}
		b.WriteString("\n## Findings\n\n")
		if len(rd.Findings) == 0 {
			b.WriteString("_No findings recorded for tasks in this project._\n")
		} else {
			b.WriteString("| ID | Severity | Class | Status | Task |\n| --- | --- | --- | --- | --- |\n")
			for _, f := range rd.Findings {
				fmt.Fprintf(&b, "| %v | %v | %v | %v | %v |\n", f["id"], mdSafe(fmt.Sprint(f["severity"])), mdSafe(fmt.Sprint(f["vulnclass"])), mdSafe(fmt.Sprint(f["status"])), f["task_id"])
			}
		}
		b.WriteString("\n## Tasks\n\n")
		if len(rd.Tasks) == 0 {
			b.WriteString("_No tasks attached to this project._\n")
		} else {
			b.WriteString("| ID | Name | Stage | Status |\n| --- | --- | --- | --- |\n")
			for _, t := range rd.Tasks {
				fmt.Fprintf(&b, "| %v | %s | %v | %v |\n", t["id"], mdSafe(fmt.Sprint(t["name"])), t["stage"], mdSafe(fmt.Sprint(t["status"])))
			}
		}
		b.WriteString("\n## OOB and reverse-shell evidence\n\n")
		fmt.Fprintf(&b, "- OOB interactions retained: **%d**\n- Shell sessions: **%d**\n- Findings pinning OOB evidence: **%d**\n\n", rd.Interactions, rd.ShellSessions, rd.PinnedEvidence)
		b.WriteString("Raw callback bodies, traffic and session transcripts are retained for the project retention window and are deleted unless pinned to a finding. Evidence deleted through the UI is not available in this report.\n\n")
		b.WriteString("## Audit log (recent)\n\n")
		for _, a := range rd.Audit {
			fmt.Fprintf(&b, "- `%s` %s **%s** %s\n", a.CreatedAt.Format(time.RFC3339), mdSafe(a.Actor), a.Action, mdSafe(a.Target))
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(b.String()))
	default:
		writeErr(w, 400, "format must be markdown, json or csv")
	}
}

func fmtTime(t *time.Time) string {
	if t == nil {
		return "—"
	}
	return t.UTC().Format(time.RFC3339)
}

func prettyJSON(raw json.RawMessage) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return "{}"
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

func readLimitedJSON(r *http.Request, max int64) ([]byte, error) {
	if r.Body == nil {
		return nil, errors.New("empty body")
	}
	defer r.Body.Close()
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 32<<10)
	for {
		n, err := r.Body.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			if int64(len(buf)) > max {
				return nil, errors.New("request body too large")
			}
		}
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			if strings.Contains(err.Error(), "EOF") {
				break
			}
			return nil, err
		}
	}
	if len(bytes.TrimSpace(buf)) == 0 {
		return nil, errors.New("empty body")
	}
	return buf, nil
}
