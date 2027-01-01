package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/bounty"
	"github.com/Autumn-27/artex/db"
)

func (s *Server) bountyListAccounts(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	list, err := s.m.pg.ListBountyAccounts(r.Context(), userID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"accounts": list})
}

func (s *Server) bountyCreateAccount(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	var req struct {
		Platform string `json:"platform"`
		Region   string `json:"region"`
		Label    string `json:"label"`
		Username string `json:"username"`
		Token    string `json:"token"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	req.Platform = strings.ToLower(strings.TrimSpace(req.Platform))
	req.Region = strings.ToLower(strings.TrimSpace(req.Region))
	if req.Platform == bounty.PlatformHackerOne {
		req.Region = ""
		if strings.TrimSpace(req.Username) == "" {
			writeErr(w, 400, "HackerOne needs the API token identifier as the username")
			return
		}
	}
	if req.Platform == bounty.PlatformBugcrowd {
		if req.Region == "" {
			req.Region = bounty.RegionUS
		}
		if req.Region != bounty.RegionUS && req.Region != bounty.RegionEU {
			writeErr(w, 400, "Bugcrowd region must be us or eu")
			return
		}
	}
	// For "other" platform, token is optional (no API access)
	if req.Platform != bounty.PlatformOther && strings.TrimSpace(req.Token) == "" {
		writeErr(w, 400, "token is required")
		return
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	ref := "bounty-account-" + hex.EncodeToString(raw[:])
	token := strings.TrimSpace(req.Token)
	hint := "…"
	if len(token) > 4 {
		hint = "…" + token[len(token)-4:]
	}
	if _, _, err := s.m.pg.PutBlob(r.Context(), ref, "bounty_account", []byte(token)); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	acct, err := s.m.pg.CreateBountyAccount(r.Context(), userID, req.Platform, req.Region, req.Label, req.Username, ref, hint)
	if err != nil {
		_ = s.m.pg.DeleteBlob(r.Context(), ref)
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 201, acct)
}

func (s *Server) bountyDeleteAccount(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad account id")
		return
	}
	if err := s.m.pg.DeleteBountyAccount(r.Context(), id, userID); err != nil {
		writePGErr(w, err, "account not found")
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": true})
}

func (s *Server) bountyTestAccount(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad account id")
		return
	}
	acct, err := s.bountyAccountForUser(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "account not found")
		return
	}
	token, err := bountyToken(r.Context(), s.m.pg, acct)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	client := bountyClient(&db.BountyProgram{Platform: acct.Platform, Region: acct.Region}, acct, token)
	programs, err := client.ListPrograms(r.Context())
	if err != nil {
		if errors.Is(err, bounty.ErrUnauthorized) {
			writeErr(w, 400, "the platform rejected this token")
			return
		}
		writeErr(w, 502, err.Error())
		return
	}
	names := make([]string, 0, 5)
	for i, p := range programs {
		if i == 5 {
			break
		}
		names = append(names, p.Name)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "count": len(programs), "programs": names})
}

func (s *Server) bountyListPrograms(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	list, err := s.m.pg.ListBountyProgramsByUser(r.Context(), userID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	views := make([]map[string]any, 0, len(list))
	for _, p := range list {
		views = append(views, s.bountyProgramView(r.Context(), p))
	}
	writeJSON(w, 200, map[string]any{"items": views})
}

func (s *Server) bountyCreateProgram(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	var req struct {
		Platform    string `json:"platform"`
		Region      string `json:"region"`
		Handle      string `json:"handle"`
		Name        string `json:"name"`
		URL         string `json:"url"`
		AccountID   *int64 `json:"account_id"`
		Fetch       *bool  `json:"fetch"`
		SyncEnabled *bool  `json:"sync_enabled"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	req.Platform = strings.ToLower(strings.TrimSpace(req.Platform))
	req.Region = strings.ToLower(strings.TrimSpace(req.Region))
	req.Handle = normalizeBountyHandle(req.Platform, req.Handle)
	if req.Handle == "" {
		writeErr(w, 400, "program handle or URL is required")
		return
	}
	if req.Platform == bounty.PlatformBugcrowd && req.Region == "" {
		req.Region = bounty.RegionUS
	}
	// For "other" platform, extract domain from URL as region
	if req.Platform == bounty.PlatformOther {
		if u, err := url.Parse(req.Handle); err == nil && u.Hostname() != "" {
			req.Region = u.Hostname()
		} else {
			req.Region = req.Handle
		}
	}
	if req.Name == "" {
		req.Name = req.Handle
	}
	if req.URL == "" {
		if req.Platform == bounty.PlatformHackerOne {
			req.URL = "https://hackerone.com/" + url.PathEscape(req.Handle)
		} else if req.Platform == bounty.PlatformBugcrowd {
			req.URL = "https://bugcrowd.com/engagements/" + url.PathEscape(req.Handle)
		} else {
			// For "other" platform, use the handle as URL if it's a URL, otherwise construct one
			if strings.HasPrefix(req.Handle, "http://") || strings.HasPrefix(req.Handle, "https://") {
				req.URL = req.Handle
			} else {
				req.URL = "https://" + req.Handle
			}
		}
	}
	if req.AccountID != nil {
		if _, err := s.bountyAccountForUser(r.Context(), *req.AccountID, userID); err != nil {
			writeErr(w, 400, "platform account not found")
			return
		}
	}
	syncEnabled := true
	if req.SyncEnabled != nil {
		syncEnabled = *req.SyncEnabled
	}
	p, err := s.m.pg.CreateBountyProgram(r.Context(), &db.BountyProgram{
		Platform: req.Platform, Region: req.Region, Handle: req.Handle, Name: req.Name,
		URL: req.URL, Status: "active", SyncEnabled: syncEnabled, AccountID: req.AccountID,
		Policy: json.RawMessage(`{}`), Rewards: json.RawMessage(`{}`), CreatedBy: &userID,
	})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	_ = s.m.pg.AddProjectAudit(r.Context(), &p.ProjectID, "bounty", "bounty.program.create", fmt.Sprintf("bounty:%d", p.ID), map[string]any{"platform": p.Platform, "handle": p.Handle})
	fetch := true
	if req.Fetch != nil {
		fetch = *req.Fetch
	}
	var syncErr string
	if fetch && p.AccountID != nil {
		if _, _, err := s.syncBountyProgram(r.Context(), p, userID, "api"); err != nil {
			syncErr = err.Error()
			_ = s.m.pg.MarkBountySync(r.Context(), p.ID, syncErr, time.Now().UTC())
			if p2, e := s.m.pg.GetBountyProgram(r.Context(), p.ID); e == nil {
				p = p2
			}
		}
	}
	view := s.bountyProgramView(r.Context(), p)
	if syncErr != "" {
		view["sync_error"] = syncErr
	}
	writeJSON(w, 201, view)
}

func (s *Server) bountyGetProgram(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, 200, s.bountyProgramView(r.Context(), p))
}

func (s *Server) bountyPatchProgram(w http.ResponseWriter, r *http.Request) {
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
		Name        *string         `json:"name"`
		URL         *string         `json:"url"`
		PolicyURL   *string         `json:"policy_url"`
		Status      *string         `json:"status"`
		SyncEnabled *bool           `json:"sync_enabled"`
		AccountID   *int64          `json:"account_id"`
		Policy      json.RawMessage `json:"policy"`
		PolicyText  *string         `json:"policy_text"`
		Rewards     json.RawMessage `json:"rewards"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.Name != nil {
		p.Name = strings.TrimSpace(*req.Name)
	}
	if req.URL != nil {
		p.URL = strings.TrimSpace(*req.URL)
	}
	if req.PolicyURL != nil {
		p.PolicyURL = strings.TrimSpace(*req.PolicyURL)
	}
	if req.Status != nil {
		p.Status = strings.ToLower(strings.TrimSpace(*req.Status))
	}
	if req.SyncEnabled != nil {
		p.SyncEnabled = *req.SyncEnabled
	}
	if req.AccountID != nil {
		if *req.AccountID <= 0 {
			p.AccountID = nil
		} else {
			if _, err := s.bountyAccountForUser(r.Context(), *req.AccountID, userID); err != nil {
				writeErr(w, 400, "platform account not found")
				return
			}
			v := *req.AccountID
			p.AccountID = &v
		}
	}
	if len(req.Policy) > 0 {
		if !json.Valid(req.Policy) {
			writeErr(w, 400, "policy must be valid JSON")
			return
		}
		p.Policy = req.Policy
	}
	if req.PolicyText != nil {
		p.PolicyText = *req.PolicyText
	}
	if len(req.Rewards) > 0 {
		if !json.Valid(req.Rewards) {
			writeErr(w, 400, "rewards must be valid JSON")
			return
		}
		p.Rewards = req.Rewards
	}
	updated, err := s.m.pg.UpdateBountyProgram(r.Context(), p)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, s.bountyProgramView(r.Context(), updated))
}

// bountyDeleteProgram removes a program and its hidden project. Bounty runs are
// normal tasks that reference the project with ON DELETE RESTRICT, and the
// Bounty workspace hides them from the pentest Tasks list, so the handler
// deletes terminal runs itself. A run that is still live blocks the removal:
// deleting its database rows while an agent executes would orphan the runtime.
func (s *Server) bountyDeleteProgram(w http.ResponseWriter, r *http.Request) {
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
	runIDs, err := s.m.pg.BountyProgramTaskIDs(r.Context(), p.ProjectID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	for _, runID := range runIDs {
		t, err := s.m.pg.GetTask(runID)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		if t != nil && !db.IsTerminal(t.Status) {
			name := t.Name
			if name == "" {
				name = "run " + strconv.FormatInt(runID, 10)
			}
			writeErr(w, 409, "stop "+name+" before removing the program")
			return
		}
	}
	for _, runID := range runIDs {
		taskID := strconv.FormatInt(runID, 10)
		if err := s.releaseTaskSandbox(r.Context(), taskID); err != nil {
			slog.Warn("[bounty] sandbox cleanup failed", "program", p.ID, "task", taskID, "err", err)
		}
		if _, err := s.m.DeleteTask(taskID, DeleteTaskOptions{
			DeleteFiles:      true,
			DeleteFindings:   true,
			DeleteLLMRecords: true,
		}); err != nil {
			writeErr(w, 500, "delete run "+taskID+": "+err.Error())
			return
		}
		s.engine.StopTask(taskID)
		s.taskAgentMu.Lock()
		delete(s.taskAgents, taskID)
		s.taskAgentMu.Unlock()
	}
	if err := s.m.pg.DeleteBountyProgram(r.Context(), p.ID); err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": true, "runs_deleted": len(runIDs)})
}

func (s *Server) bountySyncProgram(w http.ResponseWriter, r *http.Request) {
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
	version, unchanged, err := s.syncBountyProgram(r.Context(), p, userID, "api")
	if err != nil {
		_ = s.m.pg.MarkBountySync(r.Context(), p.ID, err.Error(), time.Now().UTC())
		writeErr(w, 502, err.Error())
		return
	}
	updated, _ := s.m.pg.GetBountyProgram(r.Context(), p.ID)
	var diff *db.BountyScopeDiff
	if version != nil {
		diff, _ = s.m.pg.BountyScopeDiff(r.Context(), version.ID)
	}
	out := map[string]any{"program": updated, "unchanged": unchanged, "version": version, "diff": diff}
	if updated != nil {
		out["stats"] = mustStats(s, r, updated.ID)
	}
	writeJSON(w, 200, out)
}

// syncBountyProgram fetches a program, stores a scope version and, when the
// snapshot differs from the approved one, leaves it pending for approval.
func (s *Server) syncBountyProgram(ctx context.Context, p *db.BountyProgram, userID int64, source string) (*db.BountyScopeVersion, bool, error) {
	if p.AccountID == nil {
		return nil, false, errors.New("link a platform account to sync this program")
	}
	acct, err := s.m.pg.GetBountyAccount(ctx, *p.AccountID)
	if err != nil {
		return nil, false, errors.New("the linked platform account no longer exists")
	}
	if userID > 0 && acct.OwnerUserID != userID {
		return nil, false, errors.New("the linked platform account belongs to another user")
	}
	token, err := bountyToken(ctx, s.m.pg, acct)
	if err != nil {
		return nil, false, err
	}
	client := bountyClient(p, acct, token)
	snap, err := client.Fetch(ctx, p.Handle)
	if err != nil {
		return nil, false, err
	}
	raw, err := json.Marshal(snap.Raw)
	if err != nil {
		return nil, false, err
	}
	rawHash := bountyHash(raw)
	policyHash := bountyHash([]byte(snap.Program.PolicyText))
	unchanged := false
	// Skip sync if current approved scope is identical.
	if cur, err := s.m.pg.LatestApprovedBountyScope(ctx, p.ID); err == nil && cur != nil &&
		cur.RawSHA256 == rawHash && cur.PolicyHash == policyHash {
		unchanged = true
	}
	// Do not stack identical pending snapshots on consecutive daily checks.
	if !unchanged {
		if versions, err := s.m.pg.ListBountyScopeVersions(ctx, p.ID, 1); err == nil && len(versions) == 1 &&
			versions[0].Status == "pending" && versions[0].RawSHA256 == rawHash && versions[0].PolicyHash == policyHash {
			unchanged = true
		}
	}
	if unchanged {
		_ = s.m.pg.MarkBountySync(ctx, p.ID, "", time.Now().UTC())
		_ = s.mergeBountyProgramMetadata(ctx, p, snap)
		return nil, true, nil
	}
	entries := make([]*db.BountyScopeEntry, 0, len(snap.Entries))
	for _, e := range snap.Entries {
		norm, _ := json.Marshal(e.Normalized)
		entries = append(entries, &db.BountyScopeEntry{
			Kind: e.Kind, Effect: e.Effect, AssetType: e.AssetType, Value: e.Value,
			Normalized: norm, EligibleBounty: e.EligibleBounty, EligibleSubmission: e.EligibleSubmission,
			MaxSeverity: e.MaxSeverity, Instruction: e.Instruction, RewardGroup: e.RewardGroup,
			TargetGroup: e.TargetGroup, Notes: e.Notes,
		})
	}
	version, err := s.m.pg.CreateBountyScopeVersion(ctx, &db.BountyScopeVersion{
		ProgramID: p.ID, Source: source, Status: "pending", Raw: raw, RawSHA256: rawHash,
		PolicyText: snap.Program.PolicyText, PolicyHash: policyHash,
	}, entries)
	if err != nil {
		return nil, false, err
	}
	_ = s.mergeBountyProgramMetadata(ctx, p, snap)
	_ = s.m.pg.MarkBountySync(ctx, p.ID, "", time.Now().UTC())
	return version, false, nil
}

func (s *Server) mergeBountyProgramMetadata(ctx context.Context, p *db.BountyProgram, snap *bounty.Snapshot) error {
	if snap.Program.Name != "" {
		p.Name = snap.Program.Name
	}
	if snap.Program.URL != "" {
		p.URL = snap.Program.URL
	}
	if snap.Program.PolicyURL != "" {
		p.PolicyURL = snap.Program.PolicyURL
	}
	p.PolicyText = snap.Program.PolicyText
	if snap.Program.Rewards != nil {
		if raw, err := json.Marshal(snap.Program.Rewards); err == nil {
			p.Rewards = raw
		}
	}
	// Keep the operator-confirmed flags; put the platform's raw policy beside them.
	var flags map[string]any
	_ = json.Unmarshal(p.Policy, &flags)
	if flags == nil {
		flags = map[string]any{}
	}
	flags["platform"] = snap.Program.Policy
	if raw, err := json.Marshal(flags); err == nil {
		p.Policy = raw
	}
	_, err := s.m.pg.UpdateBountyProgram(ctx, p)
	return err
}
