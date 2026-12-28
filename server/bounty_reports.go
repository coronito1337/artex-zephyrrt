package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/bounty"
	"github.com/Autumn-27/artex/db"
)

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
	severity := req.Severity
	if strings.TrimSpace(severity) == "" {
		severity = rep.Severity
	}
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
