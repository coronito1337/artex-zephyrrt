package bounty

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Bugcrowd reads the Bugcrowd Hacker API. The token is sent as
// "Authorization: Token <token>" and is valid only on the hacking platform
// (US or EU) where it was created.
type Bugcrowd struct {
	Account Account
	BaseURL string
}

const (
	bugcrowdUS = "https://hacker-api.bugcrowd.com"
	bugcrowdEU = "https://hacker-api.eu.bugcrowd.net"
)

func (b *Bugcrowd) base() string {
	if b.BaseURL != "" {
		return strings.TrimRight(b.BaseURL, "/")
	}
	if strings.EqualFold(b.Account.Region, RegionEU) {
		return bugcrowdEU
	}
	return bugcrowdUS
}

func (b *Bugcrowd) auth(req *http.Request) {
	token := strings.TrimSpace(b.Account.Token)
	if !strings.HasPrefix(strings.ToLower(token), "token ") {
		token = "Token " + token
	}
	req.Header.Set("Authorization", token)
}

func (b *Bugcrowd) ListPrograms(ctx context.Context) ([]Program, error) {
	var out []Program
	for offset := 0; offset < 500; {
		u := fmt.Sprintf("%s/v1/engagements?limit=100&offset=%d", b.base(), offset)
		data, _, err := httpDo(ctx, http.MethodGet, u, nil, b.auth)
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
			out = append(out, programFromBugcrowd(item.ID, item.Attributes))
		}
		if len(doc.Data) < 100 {
			break
		}
		offset += len(doc.Data)
	}
	return out, nil
}

func programFromBugcrowd(id string, attrs map[string]any) Program {
	code := firstNonEmpty(str(attrs["code"]), id)
	name := firstNonEmpty(str(attrs["name"]), str(attrs["tagline"]), code)
	p := Program{
		Platform:  PlatformBugcrowd,
		Region:    regionOfBugcrowd(attrs),
		Handle:    id,
		Name:      name,
		URL:       "https://bugcrowd.com/" + url.PathEscape(code),
		PolicyURL: "https://bugcrowd.com/" + url.PathEscape(code),
		State:     str(attrs["state"]),
		Policy:    map[string]any{},
		Rewards:   map[string]any{},
		Raw:       attrs,
	}
	for _, k := range []string{"engagement_type", "safe_harbor_status", "starts_at", "ends_at", "paused_reason"} {
		if v, ok := attrs[k]; ok {
			p.Policy[k] = v
		}
	}
	return p
}

func regionOfBugcrowd(attrs map[string]any) string {
	// The API does not return the platform; the caller's base URL does. Callers
	// set Region from the account before persisting.
	return ""
}

func (b *Bugcrowd) Fetch(ctx context.Context, handle string) (*Snapshot, error) {
	handle = strings.TrimSpace(handle)
	if handle == "" {
		return nil, fmt.Errorf("Bugcrowd engagement id is required")
	}
	escaped := url.PathEscape(handle)
	var attrs map[string]any
	if data, _, err := httpDo(ctx, http.MethodGet, fmt.Sprintf("%s/v1/engagements/%s", b.base(), escaped), nil, b.auth); err != nil {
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
	program := programFromBugcrowd(handle, attrs)
	program.Region = strings.ToLower(b.Account.Region)
	snap := &Snapshot{Program: program, Raw: map[string]any{"engagement": attrs}}

	// Brief: the human-readable rules. Scope is a separate endpoint.
	var brief map[string]any
	if data, _, err := httpDo(ctx, http.MethodGet, fmt.Sprintf("%s/v1/engagements/%s/brief", b.base(), escaped), nil, b.auth); err == nil {
		var doc struct {
			Data struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		if decodeJSON(data, &doc) == nil {
			brief = doc.Data.Attributes
			snap.Raw["brief"] = brief
			var parts []string
			for _, key := range []string{"description", "targets_overview", "additional_information"} {
				if v := strings.TrimSpace(str(brief[key])); v != "" {
					parts = append(parts, v)
				}
			}
			if d := obj(brief["disclosure"]); d != nil {
				if b, _ := json.Marshal(d); len(b) > 0 {
					parts = append(parts, "Disclosure: "+string(b))
				}
			}
			program.PolicyText = strings.Join(parts, "\n\n")
			if v, ok := brief["safe_harbor_status"]; ok {
				program.Policy["safe_harbor_status"] = v
			}
		}
	}

	var scope map[string]any
	if data, _, err := httpDo(ctx, http.MethodGet, fmt.Sprintf("%s/v1/engagements/%s/scope", b.base(), escaped), nil, b.auth); err != nil {
		return nil, err
	} else {
		var doc struct {
			Data struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"data"`
		}
		if err := decodeJSON(data, &doc); err != nil {
			return nil, err
		}
		scope = doc.Data.Attributes
		snap.Raw["scope"] = scope
	}
	for _, raw := range list(scope["in_scope"]) {
		m := obj(raw)
		snap.Entries = append(snap.Entries, bugcrowdTarget(m, "allow"))
	}
	for _, raw := range list(scope["out_of_scope"]) {
		m := obj(raw)
		snap.Entries = append(snap.Entries, bugcrowdTarget(m, "deny"))
	}
	for _, raw := range list(scope["vrt_exclusions"]) {
		m := obj(raw)
		excl := Entry{
			Kind: "other", Effect: "deny", AssetType: "vrt_exclusion",
			Value: str(m["exclusion_type"]), Notes: str(m["notes"]),
			Normalized: m,
		}
		var ids []string
		for _, vr := range list(m["vrt_ids"]) {
			if id := str(obj(vr)["id"]); id != "" {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			excl.Instruction = "VRT " + strings.Join(ids, ", ")
		}
		snap.Entries = append(snap.Entries, excl)
	}
	if v := str(scope["vrt_version"]); v != "" {
		program.Policy["vrt_version"] = v
	}
	snap.Program = program
	return snap, nil
}

func bugcrowdTarget(m map[string]any, effect string) Entry {
	assetType := strings.ToLower(strings.TrimSpace(str(m["type"])))
	value := strings.TrimSpace(str(m["value"]))
	e := Entry{
		Effect: effect, AssetType: assetType, Value: value,
		EligibleSubmission: effect == "allow",
		EligibleBounty:     effect == "allow",
		Instruction:        str(m["description"]),
		TargetGroup:        firstNonEmpty(str(m["target_group_name"]), str(m["target_group_description"])),
		Notes:              str(m["reason"]),
		Normalized:         m,
	}
	if effect == "deny" {
		e.Notes = firstNonEmpty(e.Notes, str(m["reason"]))
	}
	if rr := obj(m["reward_range"]); rr != nil {
		if b, err := json.Marshal(rr); err == nil {
			e.RewardGroup = string(b)
		}
	}
	switch {
	case assetType == "website" || assetType == "domain" || assetType == "host":
		e.Kind = "domain"
	case assetType == "api" || assetType == "url" || strings.Contains(value, "://"):
		if u, err := url.Parse(value); err == nil && u.Hostname() != "" && (u.Path == "" || u.Path == "/") {
			e.Kind = "domain"
			e.Value = u.Hostname()
		} else {
			e.Kind = "url"
		}
	case assetType == "ip_address" || assetType == "ip":
		e.Kind = "ip"
	case assetType == "network" || assetType == "cidr" || strings.Contains(value, "/"):
		e.Kind = "cidr"
	case strings.Contains(assetType, "android") || strings.Contains(assetType, "ios") || assetType == "mobile":
		e.Kind = "mobile"
	case assetType == "source_code":
		e.Kind = "source"
	case assetType == "hardware":
		e.Kind = "hardware"
	default:
		e.Kind = "other"
	}
	return e
}

// SubmitReport is not available: Bugcrowd's draft submission endpoint is
// documented as "coming soon". The UI exports the report for manual submission.
func (b *Bugcrowd) SubmitReport(context.Context, string, ReportDraft) (*SubmittedReport, error) {
	return nil, fmt.Errorf("%w: Bugcrowd draft submissions are not available yet", ErrNotSupported)
}
