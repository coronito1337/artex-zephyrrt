package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/bounty"
	"github.com/Autumn-27/artex/db"
)

func bountyUserID(r *http.Request) (int64, bool) {
	p, ok := requestPrincipal(r)
	if !ok || p.UserID <= 0 {
		return 0, false
	}
	return p.UserID, true
}

func (s *Server) bountyAccountForUser(ctx context.Context, id, userID int64) (*db.BountyAccount, error) {
	a, err := s.m.pg.GetBountyAccount(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.OwnerUserID != userID {
		return nil, db.ErrNotFound
	}
	return a, nil
}

func (s *Server) bountyProgramForUser(ctx context.Context, id, userID int64) (*db.BountyProgram, error) {
	p, err := s.m.pg.GetBountyProgram(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.CreatedBy != nil && *p.CreatedBy != userID {
		return nil, db.ErrNotFound
	}
	return p, nil
}

func bountyClient(p *db.BountyProgram, a *db.BountyAccount, token string) bounty.Client {
	acc := bounty.Account{Platform: p.Platform, Region: p.Region, Username: a.Username, Token: token}
	if p.Platform == bounty.PlatformHackerOne {
		return &bounty.HackerOne{Account: acc}
	}
	return &bounty.Bugcrowd{Account: acc}
}

func normalizeBountyHandle(platform, raw string) string {
	raw = strings.TrimSpace(raw)
	if platform == bounty.PlatformHackerOne {
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) > 0 && parts[0] != "" {
				return parts[0]
			}
		}
		return strings.TrimPrefix(raw, "@")
	}
	// Bugcrowd engagement URLs end in a UUID; accept either the id or the URL.
	if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		for i := len(parts) - 1; i >= 0; i-- {
			if looksLikeUUID(parts[i]) {
				return parts[i]
			}
		}
	}
	return raw
}

func looksLikeUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
				return false
			}
		}
	}
	return true
}

func bountyToken(ctx context.Context, pg *db.DB, a *db.BountyAccount) (string, error) {
	if a == nil {
		return "", errors.New("no platform account is linked")
	}
	return pg.BountyAccountToken(ctx, a.ID)
}

func (s *Server) bountyProgramView(ctx context.Context, p *db.BountyProgram) map[string]any {
	stats, _ := s.m.pg.BountyProgramStats(ctx, p.ID)
	return map[string]any{"program": p, "stats": stats}
}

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
	if strings.TrimSpace(req.Token) == "" {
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
	if req.Name == "" {
		req.Name = req.Handle
	}
	if req.URL == "" {
		if req.Platform == bounty.PlatformHackerOne {
			req.URL = "https://hackerone.com/" + url.PathEscape(req.Handle)
		} else {
			req.URL = "https://bugcrowd.com/engagements/" + url.PathEscape(req.Handle)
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
	if err := s.m.pg.DeleteBountyProgram(r.Context(), p.ID); err != nil {
		writeErr(w, 409, "delete the program's runs first: "+err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": true})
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
	rawHash, err := hashBytes(raw)
	if err != nil {
		return nil, false, err
	}
	policyHash, err := hashBytes([]byte(snap.Program.PolicyText))
	if err != nil {
		return nil, false, err
	}
	if cur, err := s.m.pg.LatestApprovedBountyScope(ctx, p.ID); err == nil && cur != nil &&
		cur.RawSHA256 == rawHash && cur.PolicyHash == policyHash {
		_ = s.m.pg.MarkBountySync(ctx, p.ID, "", time.Now().UTC())
		_ = s.mergeBountyProgramMetadata(ctx, p, snap)
		return nil, true, nil
	}
	// Do not stack identical pending snapshots on consecutive daily checks.
	if versions, err := s.m.pg.ListBountyScopeVersions(ctx, p.ID, 1); err == nil && len(versions) == 1 &&
		versions[0].Status == "pending" && versions[0].RawSHA256 == rawHash && versions[0].PolicyHash == policyHash {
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
		switch kind {
		case "domain", "url", "ip", "cidr", "mobile", "source", "hardware", "other":
		default:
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
		Name           string  `json:"name"`
		Goal           string  `json:"goal"`
		LLMProfileID   *int64  `json:"llm_profile_id"`
		LLMProfileIDs  []int64 `json:"llm_profile_ids"`
		TimeoutSeconds int     `json:"timeout_seconds"`
		SeedFirst      *bool   `json:"seed_first_intent"`
		PlanQuietMode  *bool   `json:"plan_quiet_mode"`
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
	desc := fmt.Sprintf("Bug bounty program %s (%s %s). Approved scope snapshot #%d. Find high-impact, in-scope, policy-compliant vulnerabilities and produce a platform-ready report draft. Do not submit.",
		p.Name, p.Platform, p.Handle, scope.ID)
	targetGate := true
	turbo := false
	coverage := false
	quiet := true
	if req.PlanQuietMode != nil {
		quiet = *req.PlanQuietMode
	}
	projectID := p.ProjectID
	t, err := s.m.CreateTaskWithOptions(desc, req.Goal, db.TaskCreateOptions{
		Name: req.Name, ProjectID: &projectID, TaskMode: db.TaskModeBounty,
		LLMProfileIDs: req.LLMProfileIDs, TimeoutSeconds: req.TimeoutSeconds,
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

func (s *Server) bountyListReports(w http.ResponseWriter, r *http.Request) {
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
	reports, err := s.m.pg.ListBountyReports(r.Context(), p.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"reports": reports})
}

func (s *Server) bountyCreateReport(w http.ResponseWriter, r *http.Request) {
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
		FindingID int64 `json:"finding_id"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	report, err := s.m.pg.CreateBountyReportFromFinding(r.Context(), p.ID, req.FindingID, userID)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 201, report)
}

func (s *Server) bountyReportForUser(ctx context.Context, reportID, userID int64) (*db.BountyReport, *db.BountyProgram, error) {
	rep, err := s.m.pg.GetBountyReport(ctx, reportID)
	if err != nil {
		return nil, nil, err
	}
	p, err := s.bountyProgramForUser(ctx, rep.ProgramID, userID)
	if err != nil {
		return nil, nil, err
	}
	return rep, p, nil
}

func (s *Server) bountyGetReport(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad report id")
		return
	}
	rep, p, err := s.bountyReportForUser(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "report not found")
		return
	}
	writeJSON(w, 200, map[string]any{"report": rep, "program": p})
}

func (s *Server) bountyPatchReport(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad report id")
		return
	}
	rep, _, err := s.bountyReportForUser(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "report not found")
		return
	}
	var req struct {
		Status      *string         `json:"status"`
		Title       *string         `json:"title"`
		Severity    *string         `json:"severity"`
		CVSSVector  *string         `json:"cvss_vector"`
		CVSSScore   *float64        `json:"cvss_score"`
		CWE         *string         `json:"cwe"`
		Asset       *string         `json:"asset"`
		BodyMD      *string         `json:"body_md"`
		ImpactMD    *string         `json:"impact_md"`
		Platform    json.RawMessage `json:"platform_fields"`
		PlatformID  *string         `json:"platform_report_id"`
		PlatformURL *string         `json:"platform_url"`
		DuplicateOf *string         `json:"duplicate_of"`
		Notes       *string         `json:"notes"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.Status != nil {
		rep.Status = *req.Status
	}
	if req.Title != nil {
		rep.Title = *req.Title
	}
	if req.Severity != nil {
		rep.Severity = *req.Severity
	}
	if req.CVSSVector != nil {
		rep.CVSSVector = *req.CVSSVector
	}
	if req.CVSSScore != nil {
		rep.CVSSScore = req.CVSSScore
	}
	if req.CWE != nil {
		rep.CWE = *req.CWE
	}
	if req.Asset != nil {
		rep.Asset = *req.Asset
	}
	if req.BodyMD != nil {
		rep.BodyMD = *req.BodyMD
	}
	if req.ImpactMD != nil {
		rep.ImpactMD = *req.ImpactMD
	}
	if len(req.Platform) > 0 {
		if !json.Valid(req.Platform) {
			writeErr(w, 400, "platform_fields must be valid JSON")
			return
		}
		rep.PlatformFields = req.Platform
	}
	if req.PlatformID != nil {
		rep.PlatformReportID = *req.PlatformID
	}
	if req.PlatformURL != nil {
		rep.PlatformURL = *req.PlatformURL
	}
	if req.DuplicateOf != nil {
		rep.DuplicateOf = *req.DuplicateOf
	}
	if req.Notes != nil {
		rep.Notes = *req.Notes
	}
	updated, err := s.m.pg.UpdateBountyReport(r.Context(), rep)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, updated)
}

func (s *Server) bountyDeleteReport(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad report id")
		return
	}
	if _, _, err := s.bountyReportForUser(r.Context(), id, userID); err != nil {
		writePGErr(w, err, "report not found")
		return
	}
	if err := s.m.pg.DeleteBountyReport(r.Context(), id); err != nil {
		writePGErr(w, err, "report not found")
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": true})
}

func (s *Server) bountySubmitReport(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad report id")
		return
	}
	rep, p, err := s.bountyReportForUser(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "report not found")
		return
	}
	if p.Platform != bounty.PlatformHackerOne {
		writeErr(w, 400, "Bugcrowd draft submission is not available through its API yet; export the report")
		return
	}
	if p.AccountID == nil {
		writeErr(w, 400, "link a HackerOne account to submit")
		return
	}
	acct, err := s.bountyAccountForUser(r.Context(), *p.AccountID, userID)
	if err != nil {
		writeErr(w, 400, "the linked HackerOne account is not yours")
		return
	}
	token, err := bountyToken(r.Context(), s.m.pg, acct)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var req struct {
		WeaknessID        int64             `json:"weakness_id"`
		StructuredScopeID int64             `json:"structured_scope_id"`
		Severity          string            `json:"severity"`
		CustomFields      map[string]string `json:"custom_fields"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.WeaknessID <= 0 {
		writeErr(w, 400, "weakness_id is required (get it from the program's weaknesses endpoint)")
		return
	}
	if req.StructuredScopeID <= 0 {
		writeErr(w, 400, "structured_scope_id is required (get it from the program's scope)")
		return
	}
	severity := bountyFirstNonEmpty(req.Severity, rep.Severity)
	draft := bounty.ReportDraft{
		Title: rep.Title, VulnerabilityDetails: rep.BodyMD, Impact: rep.ImpactMD,
		Severity: severity, WeaknessID: req.WeaknessID, StructuredScopeID: req.StructuredScopeID,
		CustomFields: req.CustomFields,
	}
	res, err := (&bounty.HackerOne{Account: bounty.Account{Username: acct.Username, Token: token}}).
		SubmitReport(r.Context(), p.Handle, draft)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	if err := s.m.pg.MarkBountyReportSubmitted(r.Context(), rep.ID, res.ID, res.URL, "submitted"); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	_ = s.m.pg.AddProjectAudit(r.Context(), &p.ProjectID, "bounty", "bounty.report.submit", fmt.Sprintf("bounty:%d", p.ID), map[string]any{"report": rep.ID, "platform_report": res.ID})
	updated, _ := s.m.pg.GetBountyReport(r.Context(), rep.ID)
	writeJSON(w, 200, map[string]any{"report": updated, "platform_id": res.ID, "platform_url": res.URL})
}

func (s *Server) bountyAddPayout(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad report id")
		return
	}
	if _, _, err := s.bountyReportForUser(r.Context(), id, userID); err != nil {
		writePGErr(w, err, "report not found")
		return
	}
	var req struct {
		Amount    float64    `json:"amount"`
		Bonus     float64    `json:"bonus"`
		Currency  string     `json:"currency"`
		AwardedAt *time.Time `json:"awarded_at"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	pay, err := s.m.pg.AddBountyPayout(r.Context(), &db.BountyPayout{
		ReportID: id, Amount: req.Amount, Bonus: req.Bonus, Currency: req.Currency,
		AwardedAt: req.AwardedAt, Source: "manual",
	})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 201, pay)
}

func (s *Server) bountyDeletePayout(w http.ResponseWriter, r *http.Request) {
	userID, ok := bountyUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, 400, "bad report id")
		return
	}
	pid, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if err != nil || pid <= 0 {
		writeErr(w, 400, "bad payout id")
		return
	}
	if _, _, err := s.bountyReportForUser(r.Context(), id, userID); err != nil {
		writePGErr(w, err, "report not found")
		return
	}
	if err := s.m.pg.DeleteBountyPayout(r.Context(), id, pid); err != nil {
		writePGErr(w, err, "payout not found")
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": true})
}

func mustStats(s *Server, r *http.Request, programID int64) *db.BountyProgramStats {
	st, _ := s.m.pg.BountyProgramStats(r.Context(), programID)
	return st
}

func hashBytes(b []byte) (string, error) {
	h := sha256Sum(b)
	return h, nil
}

// sha256Sum is a tiny wrapper so the imports stay local to the handlers.
func sha256Sum(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func bountyFirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
