package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/Autumn-27/artex/db"
)

var validScopeKinds = map[string]struct{}{
	"domain":     {},
	"url":        {},
	"url_prefix": {},
	"ip":         {},
	"cidr":       {},
	"mobile":     {},
	"source":     {},
	"hardware":   {},
	"other":      {},
}

func (s *Server) bountyGetScope(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad program id")
		return
	}
	p, err := s.bountyProgramForUser(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "program not found")
		return
	}
	versions, err := s.m.pg.ListBountyScopeVersions(r.Context(), p.ID, 20)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	approved, _ := s.m.pg.LatestApprovedBountyScope(r.Context(), p.ID)
	var pending *db.BountyScopeVersion
	var diff *db.BountyScopeDiff
	for _, v := range versions {
		if v.Status == "pending" {
			pending, _ = s.m.pg.GetBountyScopeVersion(r.Context(), v.ID)
			if pending != nil {
				diff, _ = s.m.pg.BountyScopeDiff(r.Context(), pending.ID)
			}
			break
		}
	}
	writeJSON(w, 200, map[string]any{
		"program": p, "approved": approved, "versions": versions,
		"pending": pending, "diff": diff,
	})
}

func (s *Server) bountyAddManualScope(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad program id")
		return
	}
	p, err := s.bountyProgramForUser(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "program not found")
		return
	}
	var req struct {
		PolicyText string          `json:"policy_text"`
		Raw        json.RawMessage `json:"raw"`
		Entries    []struct {
			Kind               string `json:"kind"`
			Effect             string `json:"effect"`
			AssetType          string `json:"asset_type"`
			Value              string `json:"value"`
			Instruction        string `json:"instruction"`
			MaxSeverity        string `json:"max_severity"`
			EligibleBounty     *bool  `json:"eligible_bounty"`
			EligibleSubmission *bool  `json:"eligible_submission"`
		} `json:"entries"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if len(req.Entries) == 0 {
		writeErr(w, 400, "at least one scope entry is required")
		return
	}
	entries := make([]*db.BountyScopeEntry, 0, len(req.Entries))
	for _, e := range req.Entries {
		kind := strings.ToLower(strings.TrimSpace(e.Kind))
		if _, ok := validScopeKinds[kind]; !ok {
			writeErr(w, 400, "invalid scope kind: "+kind)
			return
		}
		effect := strings.ToLower(strings.TrimSpace(e.Effect))
		if effect != "deny" {
			effect = "allow"
		}
		eligibleBounty, eligibleSubmission := true, true
		if e.EligibleBounty != nil {
			eligibleBounty = *e.EligibleBounty
		}
		if e.EligibleSubmission != nil {
			eligibleSubmission = *e.EligibleSubmission
		}
		entries = append(entries, &db.BountyScopeEntry{
			Kind: kind, Effect: effect, AssetType: e.AssetType, Value: strings.TrimSpace(e.Value),
			Instruction: e.Instruction, MaxSeverity: e.MaxSeverity,
			EligibleBounty: eligibleBounty, EligibleSubmission: eligibleSubmission,
			Normalized: json.RawMessage(`{}`),
		})
	}
	raw := req.Raw
	if len(raw) == 0 || !json.Valid(raw) {
		raw, _ = json.Marshal(map[string]any{"source": "manual"})
	}
	version, err := s.m.pg.CreateBountyScopeVersion(r.Context(), &db.BountyScopeVersion{
		ProgramID: p.ID, Source: "manual", Status: "pending", PolicyText: req.PolicyText, Raw: raw,
	}, entries)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if strings.TrimSpace(req.PolicyText) != "" {
		p.PolicyText = req.PolicyText
		if updated, uerr := s.m.pg.UpdateBountyProgram(r.Context(), p); uerr == nil {
			p = updated
		}
	}
	diff, _ := s.m.pg.BountyScopeDiff(r.Context(), version.ID)
	writeJSON(w, 201, map[string]any{"version": version, "diff": diff, "program": p})
}

func (s *Server) bountyVersionForUser(ctx context.Context, versionID, userID int64) (*db.BountyScopeVersion, *db.BountyProgram, error) {
	v, err := s.m.pg.GetBountyScopeVersion(ctx, versionID)
	if err != nil {
		return nil, nil, err
	}
	p, err := s.bountyProgramForUser(ctx, v.ProgramID, userID)
	if err != nil {
		return nil, nil, err
	}
	return v, p, nil
}

func (s *Server) bountyApproveVersion(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad version id")
		return
	}
	v, p, err := s.bountyVersionForUser(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "scope version not found")
		return
	}
	approved, err := s.m.pg.ApproveBountyScopeVersion(r.Context(), v.ID, userID)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	_ = s.m.pg.AddProjectAudit(r.Context(), &p.ProjectID, "bounty", "bounty.scope.approve", fmt.Sprintf("bounty:%d", p.ID), map[string]any{"version": v.ID})
	writeJSON(w, 200, map[string]any{"version": approved, "program": p, "stats": mustStats(s, r, p.ID)})
}

func (s *Server) bountyRejectVersion(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad version id")
		return
	}
	v, p, err := s.bountyVersionForUser(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "scope version not found")
		return
	}
	if err := s.m.pg.RejectBountyScopeVersion(r.Context(), v.ID); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	_ = s.m.pg.AddProjectAudit(r.Context(), &p.ProjectID, "bounty", "bounty.scope.reject", fmt.Sprintf("bounty:%d", p.ID), map[string]any{"version": v.ID})
	writeJSON(w, 200, map[string]any{"rejected": true})
}

func (s *Server) bountyVersionDiff(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad version id")
		return
	}
	v, _, err := s.bountyVersionForUser(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "scope version not found")
		return
	}
	diff, err := s.m.pg.BountyScopeDiff(r.Context(), v.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"version": v, "diff": diff})
}

func (s *Server) bountyListTasks(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	programs, err := s.m.pg.ListBountyProgramsByUser(r.Context(), userID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	projects := make(map[int64]bool, len(programs))
	programRefs := make([]map[string]any, 0, len(programs))
	for _, p := range programs {
		projects[p.ProjectID] = true
		programRefs = append(programRefs, map[string]any{"id": p.ID, "project_id": p.ProjectID, "handle": p.Handle})
	}
	metrics, err := s.m.pg.TaskListMetricsAll()
	if err != nil {
		log.Printf("[bounty] task list metrics query failed — metrics zeroed: %v", err)
	}
	archiveBlockers, _ := s.m.pg.TaskArchiveBlockers()
	costs, cerr := s.m.pg.TaskCostsAll(r.Context())
	if cerr != nil {
		log.Printf("[bounty] task cost query failed — costs zeroed: %v", cerr)
	}
	type bountyTaskDTO struct {
		TaskDTO
		CostUSD float64 `json:"cost_usd"`
	}
	tasks := make([]bountyTaskDTO, 0)
	for _, t := range s.m.List() {
		if !projects[t.ProjectID] {
			continue
		}
		dto := taskDTO(t, s.resolvedTaskStatus(t))
		applyTaskArchiveBlocker(&dto, archiveBlockers)
		s.applyTaskMetrics(&dto, t, metrics[t.ExpID])
		tasks = append(tasks, bountyTaskDTO{TaskDTO: dto, CostUSD: costs[dto.ID]})
	}
	writeJSON(w, 200, map[string]any{"tasks": tasks, "programs": programRefs})
}

func (s *Server) bountyListRuns(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad program id")
		return
	}
	p, err := s.bountyProgramForUser(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "program not found")
		return
	}
	tasks := []TaskDTO{}
	for _, t := range s.m.List() {
		if t.ProjectID == p.ProjectID {
			tasks = append(tasks, taskDTO(t, s.resolvedTaskStatus(t)))
		}
	}
	writeJSON(w, 200, map[string]any{"tasks": tasks})
}

// bountyAutoAcceptApprovals reads the operator's program-level run default:
// when true, a new run starts in Turbo mode, which accepts its approval
// requests automatically. It is not a program rule and does not change the
// target gate, block rules or sandbox egress; the normal Turbo safeguards stay.
func bountyAutoAcceptApprovals(raw json.RawMessage) bool {
	var flags struct {
		AutoAcceptApprovals bool `json:"auto_accept_approvals"`
	}
	_ = json.Unmarshal(raw, &flags)
	return flags.AutoAcceptApprovals
}

func (s *Server) bountyCreateRun(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad program id")
		return
	}
	p, err := s.bountyProgramForUser(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "program not found")
		return
	}
	if p.Status != "active" {
		writeErr(w, 400, "the program is not active")
		return
	}
	scope, err := s.m.pg.LatestApprovedBountyScope(r.Context(), p.ID)
	if err != nil || scope == nil {
		writeErr(w, 400, "approve a scope snapshot before starting a run")
		return
	}
	var req struct {
		Name              string  `json:"name"`
		Goal              string  `json:"goal"`
		LLMProfileID      *int64  `json:"llm_profile_id"`
		LLMProfileIDs     []int64 `json:"llm_profile_ids"`
		AgentProfileID    int64   `json:"agent_profile_id"`
		ApplyAgentProfile bool    `json:"apply_agent_profile"`
		TimeoutSeconds    int     `json:"timeout_seconds"`
		SeedFirst         *bool   `json:"seed_first_intent"`
		PlanQuietMode     *bool   `json:"plan_quiet_mode"`
		Turbo             *bool   `json:"turbo"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if strings.TrimSpace(req.Goal) == "" {
		writeErr(w, 400, "goal is required")
		return
	}
	if len(req.LLMProfileIDs) == 0 && req.LLMProfileID != nil {
		req.LLMProfileIDs = []int64{*req.LLMProfileID}
	}
	if err := s.validateTaskProfileIDs(req.LLMProfileIDs); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.AgentProfileID < 0 {
		writeErr(w, 400, "invalid agent_profile_id")
		return
	}
	if req.AgentProfileID > 0 || req.ApplyAgentProfile {
		if err := s.resolveAgentProfileForRun(r.Context(), req.AgentProfileID, req.ApplyAgentProfile); err != nil {
			if errors.Is(err, db.ErrAgentProfileNotFound) {
				writeErr(w, 404, err.Error())
				return
			}
			writeErr(w, 400, err.Error())
			return
		}
	}
	desc := fmt.Sprintf("Bug bounty program %s (%s %s). Approved scope snapshot #%d. Find high-impact, in-scope, policy-compliant vulnerabilities and produce a platform-ready report draft. Do not submit.",
		p.Name, p.Platform, p.Handle, scope.ID)
	targetGate := true
	turbo := bountyAutoAcceptApprovals(p.Policy)
	if req.Turbo != nil {
		turbo = *req.Turbo
	}
	coverage := false
	quiet := true
	if req.PlanQuietMode != nil {
		quiet = *req.PlanQuietMode
	}
	projectID := p.ProjectID
	t, err := s.m.CreateTaskWithOptions(desc, req.Goal, db.TaskCreateOptions{
		Name: req.Name, ProjectID: &projectID, TaskMode: db.TaskModeBounty,
		LLMProfileIDs:  req.LLMProfileIDs,
		AgentProfileID: req.AgentProfileID, ApplyAgentProfile: req.ApplyAgentProfile,
		TimeoutSeconds:  req.TimeoutSeconds,
		CoverageEnabled: &coverage, TargetGate: &targetGate, Turbo: turbo,
		PlanQuietMode: &quiet,
	})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	seed := true
	if req.SeedFirst != nil {
		seed = *req.SeedFirst
	}
	s.launchTask(t, desc+"\n\nGoal: "+req.Goal, seed, false)
	writeJSON(w, 201, map[string]any{"task": taskDTO(t, s.resolvedTaskStatus(t))})
}

// bountyDeleteRun deletes one run of a program. A run is a normal task in the
// program's hidden project, so the shared task-deletion path (runtime drain,
// sandbox release, cascade) is reused; the program ownership + project check
// here is what makes the run id safe to pass to it. Findings and reports are
// kept unless the caller asks for them, because deleting a finding cascades its
// bounty report.
func (s *Server) bountyDeleteRun(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	programID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || programID <= 0 {
		writeErr(w, 400, "bad program id")
		return
	}
	p, err := s.bountyProgramForUser(r.Context(), programID, userID)
	if err != nil {
		writePGErr(w, err, "program not found")
		return
	}
	taskID, ok := canonicalTaskID(r.PathValue("taskID"))
	if !ok {
		writeErr(w, 400, "invalid run id")
		return
	}
	numericID, err := strconv.ParseInt(taskID, 10, 64)
	if err != nil {
		writeErr(w, 400, "invalid run id")
		return
	}
	t, err := s.m.pg.GetTask(numericID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if t == nil || t.ProjectID != p.ProjectID {
		writeErr(w, 404, "run not found")
		return
	}
	var opts DeleteTaskOptions
	if err := decode(w, r, &opts); err != nil && err != io.EOF {
		writeErr(w, 400, "invalid JSON: "+err.Error())
		return
	}
	s.deleteTaskWithOptions(w, r, taskID, opts)
}

func (s *Server) bountyListFindings(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad program id")
		return
	}
	p, err := s.bountyProgramForUser(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "program not found")
		return
	}
	fs, err := s.m.pg.ListFindingsByProject(r.Context(), p.ProjectID, 200)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	assets := s.resolveFindingAssets(fs)
	out := make([]FindingDTO, 0, len(fs))
	for _, f := range fs {
		out = append(out, findingFromDB(f, assets))
	}
	writeJSON(w, 200, map[string]any{"findings": out})
}
