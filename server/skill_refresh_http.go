package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/server/perm"
	"github.com/Autumn-27/artex/skillrefresh"
)

// registerSkillRefreshRoutes wires the system-scoped skill refresh API. None of
// these routes are under /api/projects and none read project/client/task data.
func (s *Server) registerSkillRefreshRoutes(mux *apiMux) {
	s.handle(mux, "GET /api/skills/refresh/settings", perm.Authenticated, s.srGetSettings)
	s.handle(mux, "PUT /api/skills/refresh/settings", perm.Authenticated, s.srPutSettings)
	s.handle(mux, "GET /api/skills/refresh/status", perm.Authenticated, s.srStatus)
	s.handle(mux, "POST /api/skills/refresh/run", perm.Authenticated, s.srRun)
	s.handle(mux, "GET /api/skills/refresh/runs", perm.Authenticated, s.srListRuns)
	s.handle(mux, "GET /api/skills/refresh/runs/{id}", perm.Authenticated, s.srGetRun)
	s.handle(mux, "GET /api/skills/refresh/sources", perm.Authenticated, s.srListSources)
	s.handle(mux, "POST /api/skills/refresh/sources", perm.Authenticated, s.srCreateSource)
	s.handle(mux, "GET /api/skills/refresh/sources/catalog", perm.Authenticated, s.srCatalog)
	s.handle(mux, "PATCH /api/skills/refresh/sources/{id}", perm.Authenticated, s.srPatchSource)
	s.handle(mux, "DELETE /api/skills/refresh/sources/{id}", perm.Authenticated, s.srDeleteSource)
	s.handle(mux, "POST /api/skills/refresh/sources/{id}/test", perm.Authenticated, s.srTestSource)
	s.handle(mux, "GET /api/skills/refresh/proposals", perm.Authenticated, s.srListProposals)
	s.handle(mux, "GET /api/skills/refresh/proposals/{id}", perm.Authenticated, s.srGetProposal)
	s.handle(mux, "POST /api/skills/refresh/proposals/{id}/approve", perm.Authenticated, s.srApproveProposal)
	s.handle(mux, "POST /api/skills/refresh/proposals/{id}/reject", perm.Authenticated, s.srRejectProposal)
	s.handle(mux, "POST /api/skills/refresh/proposals/{id}/regenerate", perm.Authenticated, s.srRegenerateProposal)
	s.handle(mux, "GET /api/skills/{name}/revisions", perm.Authenticated, s.srListRevisions)
	s.handle(mux, "GET /api/skills/{name}/revisions/{rev}/diff", perm.Authenticated, s.srRevisionDiff)
	s.handle(mux, "POST /api/skills/{name}/rollback", perm.Authenticated, s.srRollback)
	s.handle(mux, "GET /api/skills/{name}/intel", perm.Authenticated, s.srSkillIntel)
	// An artificial distinction keeps the route list above grouped; shadowDevice
	// is never called. (No-op anchor removed in production builds.)
}

// skillRefreshAllowPrivate is a development-only escape hatch for local test
// feeds (ARTEX_SKILL_REFRESH_ALLOW_PRIVATE=1). Production default is strict:
// only public IPs may be fetched.
func skillRefreshAllowPrivate() bool {
	return os.Getenv("ARTEX_SKILL_REFRESH_ALLOW_PRIVATE") == "1"
}

// ---------- settings / status ----------

func (s *Server) srGetSettings(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	st, err := s.skillRefreshLoadSettings()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	profiles, _ := pg.ListProfiles()
	type profBrief struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		Model     string `json:"model"`
		IsDefault bool   `json:"is_default"`
	}
	ps := make([]profBrief, 0, len(profiles))
	for _, p := range profiles {
		ps = append(ps, profBrief{ID: p.ID, Name: p.Name, Model: p.Model, IsDefault: p.IsDefault})
	}
	writeJSON(w, 200, map[string]any{"settings": st, "defaults": skillrefresh.DefaultSettings(), "profiles": ps})
}

func (s *Server) srPutSettings(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	cur, err := s.skillRefreshLoadSettings()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	base, _ := json.Marshal(cur)
	var merged map[string]any
	_ = json.Unmarshal(base, &merged)
	if merged == nil {
		merged = map[string]any{}
	}
	var patch map[string]any
	if err := decode(w, r, &patch); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	for k, v := range patch {
		// Only known keys are merged; ignore extras.
		switch k {
		case "enabled", "interval_seconds", "model_profile_id", "auto_apply_mode", "item_ttl_days",
			"daily_input_token_limit", "max_items_per_source", "max_items_per_run", "max_proposals_per_run",
			"max_entries", "max_block_bytes", "max_item_age_days", "locale":
			merged[k] = v
		}
	}
	raw, _ := json.Marshal(merged)
	var next skillrefresh.Settings
	if err := json.Unmarshal(raw, &next); err != nil {
		writeErr(w, 400, "invalid settings: "+err.Error())
		return
	}
	next.Normalize()
	if next.ModelProfileID != nil && *next.ModelProfileID > 0 {
		p, err := pg.ProfileByID(*next.ModelProfileID)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		if p == nil {
			writeErr(w, 400, "model profile not found")
			return
		}
	}
	if err := s.skillRefreshSaveSettings(next); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "skill.refresh.settings", "skill_refresh.settings", map[string]any{
		"enabled": next.Enabled, "interval_seconds": next.IntervalSeconds, "auto_apply_mode": next.AutoApplyMode,
		"model_profile_id": next.ModelProfileID, "daily_input_token_limit": next.DailyInputTokenLimit,
	})
	writeJSON(w, 200, map[string]any{"settings": next})
}

func (s *Server) srStatus(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	st, err := s.skillRefreshLoadSettings()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	runs, _ := pg.ListSkillRefreshRuns(r.Context(), 20)
	pending, _ := pg.ListSkillRefreshProposals(r.Context(), "pending", "", 100)
	var lastRun *db.SkillRefreshRun
	if len(runs) > 0 {
		lastRun = runs[0]
	}
	var nextRun *time.Time
	if st.Enabled {
		if len(runs) > 0 && runs[0].Status == "running" {
			now := time.Now().UTC()
			nextRun = &now
		} else {
			t := time.Now().UTC()
			for _, run := range runs {
				if run.Trigger == "schedule" && run.FinishedAt != nil {
					cand := run.FinishedAt.UTC().Add(time.Duration(st.IntervalSeconds) * time.Second)
					if cand.After(t) {
						t = cand
					}
					break
				}
			}
			nextRun = &t
		}
	}
	s.skillRefreshStateMu.Lock()
	activeRun := s.skillRefreshActiveRun
	activeTrigger := s.skillRefreshActiveTrigger
	activeSince := s.skillRefreshActiveSince
	s.skillRefreshStateMu.Unlock()
	var activeSinceOut *time.Time
	if activeRun != 0 {
		activeSinceOut = &activeSince
	}
	writeJSON(w, 200, map[string]any{
		"settings":           st,
		"enabled":            st.Enabled,
		"next_run_at":        nextRun,
		"active_run_id":      activeRun,
		"active_trigger":     activeTrigger,
		"active_since":       activeSinceOut,
		"last_run":           lastRun,
		"runs":               runs,
		"pending_count":      len(pending),
		"pending_proposals":  pending,
		"active_model_calls": lastRun,
	})
}

// ---------- runs ----------

func (s *Server) srRun(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		SourceIDs  []int64  `json:"source_ids"`
		SkillNames []string `json:"skill_names"`
		DryRun     bool     `json:"dry_run"`
	}
	if err := decode(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, 400, err.Error())
		return
	}
	actor, uid := requestActor(r)
	runID, err := s.startSkillRefreshRun(r.Context(), "manual", uid, skillRefreshRunOpts{
		SourceIDs: req.SourceIDs, SkillNames: req.SkillNames, DryRun: req.DryRun, ForceSources: true,
	})
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "disabled") || strings.Contains(msg, "already active") || strings.Contains(msg, "holds the skill refresh") {
			writeErr(w, 409, msg)
			return
		}
		writeErr(w, 500, msg)
		return
	}
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "skill.refresh.run", fmt.Sprintf("run:%d", runID), map[string]any{
		"dry_run": req.DryRun, "source_ids": req.SourceIDs, "skill_names": req.SkillNames,
	})
	writeJSON(w, 202, map[string]any{"run_id": runID, "status": "running"})
}

func (s *Server) srListRuns(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	limit := atoiDefault(r.URL.Query().Get("limit"), 50)
	runs, err := pg.ListSkillRefreshRuns(r.Context(), limit)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"runs": runs})
}

func (s *Server) srGetRun(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid run id")
		return
	}
	run, err := pg.GetSkillRefreshRun(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "run not found")
		return
	}
	props, _ := pg.ListSkillRefreshProposals(r.Context(), "all", "", 200)
	related := []*db.SkillRefreshProposal{}
	for _, p := range props {
		if p.RunID != nil && *p.RunID == id {
			if srcs, serr := pg.SkillRefreshProposalSources(r.Context(), p.ID); serr == nil {
				p.Sources = srcs
			}
			related = append(related, p)
		}
	}
	writeJSON(w, 200, map[string]any{"run": run, "proposals": related})
}

// ---------- sources ----------

func (s *Server) srListSources(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	srcs, err := pg.ListSkillRefreshSources(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"sources": srcs})
}

func (s *Server) srCatalog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"catalog": skillSourceCatalog()})
}

func (s *Server) srCreateSource(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		db.SkillRefreshSourceInput
		Auth string `json:"auth"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	src, err := pg.CreateSkillRefreshSource(r.Context(), req.SkillRefreshSourceInput, req.Auth)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "skill.refresh.source.create", src.URL, map[string]any{
		"source_id": src.ID, "name": src.Name, "kind": src.Kind, "trust": src.Trust, "auto_apply": src.AutoApply, "has_auth": src.HasAuth,
	})
	writeJSON(w, 201, map[string]any{"source": src})
}

func (s *Server) srPatchSource(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid source id")
		return
	}
	cur, err := pg.GetSkillRefreshSource(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "source not found")
		return
	}
	var req struct {
		Name          *string   `json:"name"`
		Kind          *string   `json:"kind"`
		URL           *string   `json:"url"`
		Enabled       *bool     `json:"enabled"`
		Trust         *string   `json:"trust"`
		AutoApply     *bool     `json:"auto_apply"`
		PollIntervalS *int      `json:"poll_interval_s"`
		TargetSkills  *[]string `json:"target_skills"`
		Auth          *string   `json:"auth"`
		ClearAuth     bool      `json:"clear_auth"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	in := db.SkillRefreshSourceInput{
		Name: cur.Name, Kind: cur.Kind, URL: cur.URL, Enabled: cur.Enabled, Trust: cur.Trust,
		AutoApply: cur.AutoApply, PollIntervalS: cur.PollIntervalS, TargetSkills: cur.TargetSkills,
	}
	if req.Name != nil {
		in.Name = *req.Name
	}
	if req.Kind != nil {
		in.Kind = *req.Kind
	}
	if req.URL != nil {
		in.URL = *req.URL
	}
	if req.Enabled != nil {
		in.Enabled = *req.Enabled
	}
	if req.Trust != nil {
		in.Trust = *req.Trust
	}
	if req.AutoApply != nil {
		in.AutoApply = *req.AutoApply
	}
	if req.PollIntervalS != nil {
		in.PollIntervalS = *req.PollIntervalS
	}
	if req.TargetSkills != nil {
		in.TargetSkills = *req.TargetSkills
	}
	var auth *string
	if req.ClearAuth {
		empty := ""
		auth = &empty
	} else if req.Auth != nil {
		auth = req.Auth
	}
	src, err := pg.UpdateSkillRefreshSource(r.Context(), id, in, auth)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeErr(w, 404, "source not found")
			return
		}
		writeErr(w, 400, err.Error())
		return
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "skill.refresh.source.update", src.URL, map[string]any{
		"source_id": src.ID, "enabled": src.Enabled, "trust": src.Trust, "auto_apply": src.AutoApply, "auth_changed": auth != nil,
	})
	writeJSON(w, 200, map[string]any{"source": src})
}

func (s *Server) srDeleteSource(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid source id")
		return
	}
	cur, _ := pg.GetSkillRefreshSource(r.Context(), id)
	if err := pg.DeleteSkillRefreshSource(r.Context(), id); err != nil {
		writePGErr(w, err, "source not found")
		return
	}
	target := fmt.Sprintf("source:%d", id)
	if cur != nil {
		target = cur.URL
	}
	actor, _ := requestActor(r)
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "skill.refresh.source.delete", target, map[string]any{"source_id": id})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) srTestSource(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid source id")
		return
	}
	src, err := pg.GetSkillRefreshSource(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "source not found")
		return
	}
	auth, _ := pg.SkillRefreshSourceAuth(r.Context(), id)
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	res, ferr := skillrefresh.Fetch(ctx, src.Kind, src.URL, auth, "", "", skillrefresh.FetchOptions{
		AllowPrivate: skillRefreshAllowPrivate(), MaxItems: 5, UserAgent: "artex-skill-refresh/1.0",
	})
	if ferr != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": srClip(ferr.Error(), 500)})
		return
	}
	type preview struct {
		ExternalID   string `json:"external_id,omitempty"`
		Title        string `json:"title"`
		CanonicalURL string `json:"canonical_url"`
		Publisher    string `json:"publisher,omitempty"`
		PublishedAt  string `json:"published_at,omitempty"`
		Summary      string `json:"summary,omitempty"`
	}
	items := make([]preview, 0, len(res.Items))
	for _, it := range res.Items {
		items = append(items, preview{
			ExternalID: it.ExternalID, Title: it.Title, CanonicalURL: it.CanonicalURL,
			Publisher: it.Publisher, PublishedAt: skillrefresh.SourceRefDate(it.PublishedAt),
			Summary: srClip(skillrefresh.CollapseWS(it.Summary), 300),
		})
	}
	writeJSON(w, 200, map[string]any{
		"ok": true, "item_count": len(res.Items), "items": items,
		"final_url": res.FinalURL, "content_type": res.ContentType,
	})
}

// ---------- proposals ----------

func (s *Server) attachProposalMeta(ctx context.Context, pg *db.DB, p *db.SkillRefreshProposal) map[string]any {
	baseValid := false
	curSHA := ""
	if raw, err := s.readSkillFileBytes(p.SkillName); err == nil {
		curSHA = skillSHA(raw)
		baseValid = curSHA == p.BaseSHA256
	}
	return map[string]any{"proposal": p, "sources": p.Sources, "base_valid": baseValid, "current_sha256": curSHA}
}

func (s *Server) srListProposals(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "all"
	}
	skill := r.URL.Query().Get("skill")
	limit := atoiDefault(r.URL.Query().Get("limit"), 50)
	props, err := pg.ListSkillRefreshProposals(r.Context(), status, skill, limit)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	for _, p := range props {
		if srcs, serr := pg.SkillRefreshProposalSources(r.Context(), p.ID); serr == nil {
			p.Sources = srcs
		}
	}
	writeJSON(w, 200, map[string]any{"proposals": props})
}

func (s *Server) srGetProposal(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid proposal id")
		return
	}
	p, err := pg.GetSkillRefreshProposal(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "proposal not found")
		return
	}
	if srcs, serr := pg.SkillRefreshProposalSources(r.Context(), p.ID); serr == nil {
		p.Sources = srcs
	}
	writeJSON(w, 200, s.attachProposalMeta(r.Context(), pg, p))
}

func (s *Server) srApproveProposal(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid proposal id")
		return
	}
	var req struct {
		Confirm bool   `json:"confirm"`
		Note    string `json:"note"`
	}
	if err := decode(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, 400, err.Error())
		return
	}
	if !req.Confirm {
		writeErr(w, 400, "confirm:true is required to approve and apply a proposal")
		return
	}
	actor, uid := requestActor(r)
	prop, err := s.applySkillRefreshProposal(r.Context(), id, uid, actor, false)
	if err != nil {
		switch {
		case errors.Is(err, db.ErrNotFound):
			writeErr(w, 404, "proposal not found")
		case errors.Is(err, db.ErrRefreshConflict), strings.Contains(err.Error(), "not pending"), strings.Contains(err.Error(), "changed since"), strings.Contains(err.Error(), "failed validation"):
			writeErr(w, 409, err.Error())
		default:
			writeErr(w, 500, err.Error())
		}
		return
	}
	if strings.TrimSpace(req.Note) != "" {
		_ = pg.SetSkillRefreshProposalStatus(r.Context(), id, "", "", nil, srClip(req.Note, 300), nil, false)
		if fresh, ferr := pg.GetSkillRefreshProposal(r.Context(), id); ferr == nil {
			prop = fresh
		}
	}
	writeJSON(w, 200, map[string]any{"proposal": prop})
}

func (s *Server) srRejectProposal(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid proposal id")
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	if err := decode(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, 400, err.Error())
		return
	}
	prop, err := pg.GetSkillRefreshProposal(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "proposal not found")
		return
	}
	if prop.Status != "pending" && prop.Status != "stale" {
		writeErr(w, 409, "only pending or stale proposals can be rejected (current status: "+prop.Status+")")
		return
	}
	actor, uid := requestActor(r)
	if err := pg.SetSkillRefreshProposalStatus(r.Context(), id, prop.Status, "rejected", uid, srClip(req.Note, 300), nil, false); err != nil {
		if errors.Is(err, db.ErrRefreshConflict) {
			writeErr(w, 409, "proposal state changed; refresh and try again")
			return
		}
		writeErr(w, 500, err.Error())
		return
	}
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "skill.refresh.reject", fmt.Sprintf("proposal:%d", id), map[string]any{
		"skill": prop.SkillName, "note": srClip(req.Note, 300),
	})
	fresh, _ := pg.GetSkillRefreshProposal(r.Context(), id)
	writeJSON(w, 200, map[string]any{"proposal": fresh})
}

func (s *Server) srRegenerateProposal(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid proposal id")
		return
	}
	prop, err := pg.GetSkillRefreshProposal(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "proposal not found")
		return
	}
	if prop.Status != "pending" && prop.Status != "stale" && prop.Status != "rejected" {
		writeErr(w, 409, "only pending, stale or rejected proposals can be regenerated (current status: "+prop.Status+")")
		return
	}
	skills, err := s.skillCatalog()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var sk *skillrefresh.SkillInfo
	for i := range skills {
		if skills[i].Name == prop.SkillName {
			sk = &skills[i]
			break
		}
	}
	if sk == nil {
		writeErr(w, 404, "target skill no longer exists; the job never creates new skills")
		return
	}
	cites, err := pg.SkillRefreshProposalSources(r.Context(), id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	allSrc, _ := pg.ListSkillRefreshSources(r.Context())
	srcByID := map[int64]*db.SkillRefreshSource{}
	for _, src := range allSrc {
		srcByID[src.ID] = src
	}
	itemsByRef := map[string]skillrefresh.DraftItem{}
	var ditems []skillrefresh.DraftItem
	for _, c := range cites {
		if c.ItemID == nil {
			continue
		}
		it, ierr := pg.GetSkillRefreshItem(r.Context(), *c.ItemID)
		if ierr != nil || it == nil {
			continue
		}
		ref := fmt.Sprintf("S%d", len(ditems)+1)
		di := skillrefresh.DraftItem{
			RefKey: ref, ID: it.ID, Title: it.Title, Publisher: it.Publisher, Summary: it.Summary,
			CanonicalURL: it.CanonicalURL, PublishedAt: it.PublishedAt, ContentSHA256: it.ContentSHA256,
			TargetSkills: []string{sk.Name},
		}
		if src := srcByID[it.SourceID]; src != nil {
			di.SourceTrust, di.SourceAutoApply, di.SourceEnabled = src.Trust, src.AutoApply, src.Enabled
		}
		ditems = append(ditems, di)
		itemsByRef[ref] = di
	}
	if len(ditems) == 0 {
		writeErr(w, 409, "the cited source items are no longer available; reject this proposal instead")
		return
	}
	st, err := s.skillRefreshLoadSettings()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	d := skillrefresh.DeterministicDraft([]skillrefresh.SkillInfo{*sk}, ditems, s.skillRefreshCaps(st), time.Now().UTC())
	var upd *skillrefresh.Update
	for i := range d.Updates {
		if d.Updates[i].Skill == sk.Name {
			upd = &d.Updates[i]
			break
		}
	}
	if upd == nil {
		writeErr(w, 409, "could not draft a valid update from the cited items")
		return
	}
	actor, uid := requestActor(r)
	newProp, _, verr := s.stageSkillRefreshProposal(r.Context(), 0, st, *sk, *upd, itemsByRef, srcByID, uid, actor)
	if verr != nil {
		writeErr(w, 409, verr.Error())
		return
	}
	if newProp == nil {
		writeErr(w, 409, "an identical proposal already exists; reject or resolve it first")
		return
	}
	_ = pg.AddProjectAudit(r.Context(), nil, actor, "skill.refresh.regenerate", fmt.Sprintf("proposal:%d", newProp.ID), map[string]any{
		"previous_proposal_id": id, "skill": sk.Name,
	})
	writeJSON(w, 200, map[string]any{"proposal": newProp})
}

// ---------- revisions / rollback / intel ----------

func (s *Server) srListRevisions(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	name := r.PathValue("name")
	if !validSkillName(name) {
		writeErr(w, 400, "illegal skill name")
		return
	}
	revs, err := pg.ListSkillRevisions(r.Context(), name)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	latest, _ := pg.LatestSkillRevision(r.Context(), name)
	currentSHA := ""
	if raw, rerr := s.readSkillFileBytes(name); rerr == nil {
		currentSHA = skillSHA(raw)
	}
	drifted := latest != nil && currentSHA != "" && currentSHA != latest.ContentSHA256
	writeJSON(w, 200, map[string]any{"skill": name, "revisions": revs, "current_sha256": currentSHA, "drifted": drifted})
}

func (s *Server) srRevisionDiff(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	name := r.PathValue("name")
	if !validSkillName(name) {
		writeErr(w, 400, "illegal skill name")
		return
	}
	rev, ok := pathInt(r, "rev")
	if !ok || rev < 1 {
		writeErr(w, 400, "invalid revision")
		return
	}
	if rev > 1<<30 {
		writeErr(w, 400, "invalid revision")
		return
	}
	cur, err := pg.GetSkillRevision(r.Context(), name, int(rev))
	if err != nil {
		writePGErr(w, err, "revision not found")
		return
	}
	curContent, err := pg.SkillRevisionContent(r.Context(), cur)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var prevContent []byte
	if rev > 1 {
		if prev, perr := pg.GetSkillRevision(r.Context(), name, int(rev-1)); perr == nil {
			prevContent, _ = pg.SkillRevisionContent(r.Context(), prev)
		}
	}
	diff := skillrefresh.UnifiedDiff(string(prevContent), string(curContent), name)
	writeJSON(w, 200, map[string]any{
		"skill": name, "revision": cur.Revision, "previous_revision": cur.Revision - 1,
		"diff": diff, "source": cur.Source, "applied_at": cur.AppliedAt, "note": cur.Note,
		"content_sha256": cur.ContentSHA256,
	})
}

func (s *Server) srRollback(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	name := r.PathValue("name")
	if !validSkillName(name) {
		writeErr(w, 400, "illegal skill name")
		return
	}
	var req struct {
		Revision int    `json:"revision"`
		Confirm  bool   `json:"confirm"`
		Note     string `json:"note"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if !req.Confirm {
		writeErr(w, 400, "confirm:true is required to roll back a skill")
		return
	}
	if req.Revision < 1 {
		writeErr(w, 400, "revision is required")
		return
	}
	actor, uid := requestActor(r)
	rev, err := s.rollbackSkill(r.Context(), name, req.Revision, req.Note, actor, uid)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) || strings.Contains(err.Error(), "not found") {
			writeErr(w, 404, err.Error())
			return
		}
		if strings.Contains(err.Error(), "empty") || strings.Contains(err.Error(), "malformed") || strings.Contains(err.Error(), "does not parse") || strings.Contains(err.Error(), "invalid skill name") {
			writeErr(w, 409, err.Error())
			return
		}
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "revision": rev})
}

func (s *Server) srSkillIntel(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	name := r.PathValue("name")
	if !validSkillName(name) {
		writeErr(w, 400, "illegal skill name")
		return
	}
	raw, err := s.readSkillFileBytes(name)
	if err != nil {
		if os.IsNotExist(err) || errors.Is(err, db.ErrNotFound) {
			writeErr(w, 404, "skill not found")
			return
		}
		writeErr(w, 500, err.Error())
		return
	}
	block, found, berr := skillrefresh.ExtractBlock(raw)
	latest, _ := pg.LatestSkillRevision(r.Context(), name)
	out := map[string]any{
		"skill": name, "has_block": found, "block": block, "block_bytes": len(block),
		"entries": skillrefresh.ParseBlockEntries(block), "current_sha256": skillSHA(raw),
		"latest_revision": latest,
	}
	if berr != nil {
		out["error"] = berr.Error()
	}
	writeJSON(w, 200, out)
}
