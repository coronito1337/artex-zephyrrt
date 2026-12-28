package bounty

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// HackerOne reads the HackerOne Hacker API. Authentication is HTTP Basic with
// the API token identifier as the username and the token as the password.
type HackerOne struct {
	Account Account
	BaseURL string
}

const hackerOneBase = "https://api.hackerone.com/v1"

func (h *HackerOne) base() string {
	if h.BaseURL != "" {
		return strings.TrimRight(h.BaseURL, "/")
	}
	return hackerOneBase
}

func (h *HackerOne) auth(req *http.Request) {
	req.SetBasicAuth(h.Account.Username, h.Account.Token)
}

type hackerOneDoc struct {
	Data  json.RawMessage `json:"data"`
	Links struct {
		Next string `json:"next"`
	} `json:"links"`
}

func (h *HackerOne) ListPrograms(ctx context.Context) ([]Program, error) {
	var out []Program
	for page := 1; page <= 20; page++ {
		u := fmt.Sprintf("%s/hackers/programs?page[size]=100&page[number]=%d", h.base(), page)
		data, _, err := httpDo(ctx, http.MethodGet, u, nil, h.auth)
		if err != nil {
			return nil, err
		}
		var doc struct {
			Data []struct {
				ID         string         `json:"id"`
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		if err := decodeJSON(data, &doc); err != nil {
			return nil, err
		}
		for _, item := range doc.Data {
			out = append(out, programFromHackerOne(item.Attributes, item.ID))
		}
		if len(doc.Data) < 100 {
			break
		}
	}
	return out, nil
}

func programFromHackerOne(attrs map[string]any, id string) Program {
	handle := str(attrs["handle"])
	if handle == "" {
		handle = id
	}
	p := Program{
		Platform:   PlatformHackerOne,
		Handle:     handle,
		Name:       firstNonEmpty(str(attrs["name"]), handle),
		URL:        "https://hackerone.com/" + url.PathEscape(handle),
		PolicyURL:  "https://hackerone.com/" + url.PathEscape(handle) + "/policy",
		PolicyText: str(attrs["policy"]),
		State:      firstNonEmpty(str(attrs["state"]), "active"),
		Policy:     map[string]any{},
		Rewards:    map[string]any{},
		Raw:        attrs,
	}
	for _, k := range []string{"submission_requirements", "credentials_available", "gateway", "has_required_custom_fields", "critical_submissions_enabled", "ai_safe_harbor", "gold_standard_safe_harbor", "currency"} {
		if v, ok := attrs[k]; ok {
			p.Policy[k] = v
		}
	}
	return p
}

func (h *HackerOne) Fetch(ctx context.Context, handle string) (*Snapshot, error) {
	handle = strings.TrimSpace(handle)
	if handle == "" {
		return nil, fmt.Errorf("HackerOne handle is required")
	}
	escaped := url.PathEscape(handle)
	var attrs map[string]any
	if data, _, err := httpDo(ctx, http.MethodGet, fmt.Sprintf("%s/hackers/programs/%s", h.base(), escaped), nil, h.auth); err != nil {
		return nil, err
	} else {
		var doc struct {
			Data struct {
				ID         string         `json:"id"`
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		if err := decodeJSON(data, &doc); err != nil {
			return nil, err
		}
		attrs = doc.Data.Attributes
	}
	program := programFromHackerOne(attrs, handle)
	if program.Handle == "" {
		program.Handle = handle
	}

	entries, rawScopes, err := h.fetchScopes(ctx, escaped)
	if err != nil {
		return nil, err
	}
	snap := &Snapshot{Program: program, Entries: entries, Raw: map[string]any{"program": attrs, "scopes": rawScopes}}

	if data, _, err := httpDo(ctx, http.MethodGet, fmt.Sprintf("%s/hackers/programs/%s/scope_exclusions", h.base(), escaped), nil, h.auth); err == nil {
		var doc struct {
			Data []struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		if decodeJSON(data, &doc) == nil {
			for _, item := range doc.Data {
				category := str(item.Attributes["category"])
				details := str(item.Attributes["details"])
				if category == "" && details == "" {
					continue
				}
				entries = append(entries, Entry{
					Kind: "other", Effect: "deny", AssetType: "exclusion",
					Value: category, Notes: details,
					Normalized: map[string]any{"category": category, "details": details},
				})
				if program.PolicyText != "" {
					program.PolicyText += "\n\n"
				}
				program.PolicyText += "Excluded category: " + category + ". " + details
			}
			snap.Raw["scope_exclusions"] = doc.Data
			snap.Entries = entries
		}
	}

	if data, _, err := httpDo(ctx, http.MethodGet, fmt.Sprintf("%s/hackers/programs/%s/bounty_table", h.base(), escaped), nil, h.auth); err == nil {
		var doc map[string]any
		if decodeJSON(data, &doc) == nil {
			program.Rewards = doc
			snap.Raw["bounty_table"] = doc
		}
	}

	weaknesses, _ := h.fetchWeaknesses(ctx, escaped)
	if len(weaknesses) > 0 {
		program.Policy["weaknesses"] = weaknesses
		snap.Raw["weaknesses"] = weaknesses
	}
	snap.Program = program
	return snap, nil
}

func (h *HackerOne) fetchScopes(ctx context.Context, escaped string) ([]Entry, []any, error) {
	var out []Entry
	var raw []any
	for page := 1; page <= 20; page++ {
		u := fmt.Sprintf("%s/hackers/programs/%s/structured_scopes?page[size]=100&page[number]=%d", h.base(), escaped, page)
		data, _, err := httpDo(ctx, http.MethodGet, u, nil, h.auth)
		if err != nil {
			return nil, nil, err
		}
		var doc struct {
			Data []struct {
				ID         string         `json:"id"`
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		if err := decodeJSON(data, &doc); err != nil {
			return nil, nil, err
		}
		for _, item := range doc.Data {
			a := item.Attributes
			raw = append(raw, a)
			scopeID, _ := strconv.ParseInt(item.ID, 10, 64)
			entry := normalizeHackerOneScope(item.Attributes)
			if scopeID > 0 {
				entry.Normalized["platform_id"] = scopeID
			}
			out = append(out, entry)
		}
		if len(doc.Data) < 100 {
			break
		}
	}
	return out, raw, nil
}

func normalizeHackerOneScope(a map[string]any) Entry {
	assetType := strings.ToUpper(strings.TrimSpace(str(a["asset_type"])))
	value := strings.TrimSpace(str(a["asset_identifier"]))
	eligibleBounty := boolValue(a["eligible_for_bounty"])
	eligibleSubmission := true
	if v, ok := a["eligible_for_submission"]; ok {
		eligibleSubmission = boolValue(v)
	}
	maxSeverity := str(a["max_severity"])
	instruction := str(a["instruction"])
	rewardGroup := ""
	if row := obj(a["bounty_table_row"]); row != nil {
		rewardGroup = firstNonEmpty(str(row["name"]), str(row["id"]))
	}
	e := Entry{
		AssetType: assetType, Value: value, EligibleBounty: eligibleBounty,
		EligibleSubmission: eligibleSubmission, MaxSeverity: maxSeverity,
		Instruction: instruction, RewardGroup: rewardGroup,
		Effect: "allow",
		Notes:  str(a["reference"]),
		Normalized: map[string]any{
			"asset_type": assetType, "eligible_for_bounty": eligibleBounty,
			"eligible_for_submission": eligibleSubmission, "max_severity": maxSeverity,
		},
	}
	if !eligibleSubmission {
		e.Effect = "deny"
	}
	switch {
	case assetType == "WILDCARD" || strings.HasPrefix(value, "*."):
		e.Kind = "domain"
		e.Value = strings.TrimPrefix(value, "*.")
	case assetType == "URL":
		e.Kind = "url"
		// A URL with no path is the host itself; a path-bearing URL stays exact.
		if u, err := url.Parse(value); err == nil && u.Hostname() != "" && (u.Path == "" || u.Path == "/") {
			e.Kind = "domain"
			e.Value = u.Hostname()
		}
	case assetType == "DOMAIN":
		e.Kind = "domain"
	case assetType == "IP_ADDRESS":
		e.Kind = "ip"
	case assetType == "CIDR":
		e.Kind = "cidr"
	case assetType == "MOBILE" || strings.Contains(assetType, "APP") || assetType == "MOBILE_APPLICATION":
		e.Kind = "mobile"
	case assetType == "SOURCE_CODE" || assetType == "DOWNLOADABLE_EXECUTABLES":
		e.Kind = "source"
	case assetType == "HARDWARE":
		e.Kind = "hardware"
	default:
		e.Kind = "other"
	}
	return e
}

func (h *HackerOne) fetchWeaknesses(ctx context.Context, escaped string) (map[string]int64, error) {
	out := map[string]int64{}
	for page := 1; page <= 10; page++ {
		data, _, err := httpDo(ctx, http.MethodGet,
			fmt.Sprintf("%s/hackers/programs/%s/weaknesses?page[size]=100&page[number]=%d", h.base(), escaped, page), nil, h.auth)
		if err != nil {
			return out, err
		}
		var doc struct {
			Data []struct {
				ID         string         `json:"id"`
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		if err := decodeJSON(data, &doc); err != nil {
			return out, err
		}
		for _, item := range doc.Data {
			ext := strings.ToUpper(str(item.Attributes["external_id"]))
			id, _ := strconv.ParseInt(item.ID, 10, 64)
			if ext != "" && id > 0 {
				out[ext] = id
			}
		}
		if len(doc.Data) < 100 {
			break
		}
	}
	return out, nil
}

// SubmitReport creates a HackerOne report. The caller must have confirmed the
// program accepts submissions and picked the weakness/scope IDs.
func (h *HackerOne) SubmitReport(ctx context.Context, handle string, draft ReportDraft) (*SubmittedReport, error) {
	severity := strings.ToLower(strings.TrimSpace(draft.Severity))
	switch severity {
	case "", "none", "low", "medium", "high", "critical":
	default:
		severity = "none"
	}
	attrs := map[string]any{
		"team_handle":               handle,
		"title":                     draft.Title,
		"vulnerability_information": draft.VulnerabilityDetails,
		"impact":                    draft.Impact,
		"severity_rating":           severity,
	}
	if draft.WeaknessID > 0 {
		attrs["weakness_id"] = draft.WeaknessID
	}
	if draft.StructuredScopeID > 0 {
		attrs["structured_scope_id"] = draft.StructuredScopeID
	}
	if len(draft.CustomFields) > 0 {
		var fields []map[string]any
		for id, value := range draft.CustomFields {
			n, err := strconv.ParseInt(id, 10, 64)
			if err == nil && n > 0 {
				fields = append(fields, map[string]any{"custom_field_attribute_id": n, "value": value})
			}
		}
		if len(fields) > 0 {
			attrs["custom_field_values"] = fields
		}
	}
	body := map[string]any{"data": map[string]any{"type": "report", "attributes": attrs}}
	data, _, err := httpDo(ctx, http.MethodPost, h.base()+"/hackers/reports", body, h.auth)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Data struct {
			ID         string         `json:"id"`
			Attributes map[string]any `json:"attributes"`
		} `json:"data"`
	}
	if err := decodeJSON(data, &doc); err != nil {
		return nil, err
	}
	reportURL := str(doc.Data.Attributes["url"])
	if reportURL == "" && doc.Data.ID != "" {
		reportURL = "https://hackerone.com/reports/" + doc.Data.ID
	}
	return &SubmittedReport{ID: doc.Data.ID, URL: reportURL}, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
