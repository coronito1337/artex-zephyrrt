package bounty

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHackerOneFetchNormalizesScope(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/hackers/programs/acme", func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "alice" || pass != "tok" {
			t.Fatalf("bad basic auth %q/%q/%v", user, pass, ok)
		}
		_, _ = w.Write([]byte(`{"data":{"id":"1","attributes":{"handle":"acme","name":"Acme","policy":"Be nice.","gateway":true}}}`))
	})
	mux.HandleFunc("/hackers/programs/acme/structured_scopes", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page[number]") != "1" {
			t.Fatalf("page = %q", r.URL.Query().Get("page[number]"))
		}
		_, _ = w.Write([]byte(`{"data":[
			{"id":"11","attributes":{"asset_type":"WILDCARD","asset_identifier":"*.example.com","eligible_for_bounty":true,"eligible_for_submission":true,"max_severity":"critical","instruction":"No DoS"}},
			{"id":"12","attributes":{"asset_type":"URL","asset_identifier":"https://api.example.com","eligible_for_bounty":true,"eligible_for_submission":true,"max_severity":"high"}},
			{"id":"13","attributes":{"asset_type":"URL","asset_identifier":"https://api.example.com/v1/admin","eligible_for_bounty":true,"eligible_for_submission":true,"max_severity":"high"}},
			{"id":"14","attributes":{"asset_type":"MOBILE","asset_identifier":"com.example.app","eligible_for_bounty":false,"eligible_for_submission":false}},
			{"id":"15","attributes":{"asset_type":"CIDR","asset_identifier":"10.0.0.0/24","eligible_for_bounty":true,"eligible_for_submission":true}}
		]}`))
	})
	mux.HandleFunc("/hackers/programs/acme/scope_exclusions", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"attributes":{"category":"Self-XSS","details":"not accepted"}}]}`))
	})
	mux.HandleFunc("/hackers/programs/acme/bounty_table", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"attributes":{"low":50,"critical":5000}}}`))
	})
	mux.HandleFunc("/hackers/programs/acme/weaknesses", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"77","attributes":{"name":"IDOR","external_id":"CWE-639"}}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	h := &HackerOne{Account: Account{Username: "alice", Token: "tok"}, BaseURL: srv.URL}
	snap, err := h.Fetch(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Program.Name != "Acme" || !strings.HasPrefix(snap.Program.PolicyText, "Be nice.") {
		t.Fatalf("program = %+v", snap.Program)
	}
	if got := snap.Program.Policy["gateway"]; got != true {
		t.Fatalf("gateway = %v", got)
	}
	if len(snap.Entries) != 6 {
		t.Fatalf("entries = %d: %+v", len(snap.Entries), snap.Entries)
	}
	byValue := map[string]Entry{}
	for _, e := range snap.Entries {
		byValue[e.Value] = e
	}
	if e := byValue["example.com"]; e.Kind != "domain" || e.Effect != "allow" {
		t.Fatalf("wildcard = %+v", e)
	}
	if e := byValue["api.example.com"]; e.Kind != "domain" {
		t.Fatalf("host URL = %+v", e)
	}
	if e := byValue["https://api.example.com/v1/admin"]; e.Kind != "url_prefix" {
		t.Fatalf("path URL = %+v", e)
	}
	if e := byValue["com.example.app"]; e.Kind != "mobile" || e.Effect != "deny" {
		t.Fatalf("mobile = %+v", e)
	}
	if e := byValue["10.0.0.0/24"]; e.Kind != "cidr" {
		t.Fatalf("cidr = %+v", e)
	}
	if e := byValue["Self-XSS"]; e.Kind != "other" || e.Effect != "deny" {
		t.Fatalf("exclusion = %+v", e)
	}
	if snap.Program.Policy["weaknesses"].(map[string]int64)["CWE-639"] != 77 {
		t.Fatalf("weaknesses = %+v", snap.Program.Policy["weaknesses"])
	}
}

// TestHackerOneFetchReadsPolicyFromTopLevelProgramAndVersions covers the live
// API shape: Get Program returns the program object at the top level (no
// "data" wrapper), and the policy text lives in the newest policy version.
func TestHackerOneFetchReadsPolicyFromTopLevelProgramAndVersions(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/hackers/programs/acme", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"9","type":"program","attributes":{
			"handle":"acme","name":"Acme","policy":null,
			"introduction":"We build tools for security teams.",
			"disclosure_declaration":"Standard",
			"gold_standard_safe_harbor":false,
			"ai_safe_harbor":true,
			"open_scope":true
		}}`))
	})
	mux.HandleFunc("/hackers/programs/acme/policy_versions", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("page[number]"); got != "1" {
			t.Fatalf("page = %q", got)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"42","type":"policy-version","attributes":{
			"policy":"# Rules\nTest only in scope.",
			"introduction":"Welcome.",
			"has_open_scope":false,
			"pays_within_one_month":true,
			"protected_by_gold_standard_safe_harbor":true,
			"protected_by_ai_safe_harbor":false,
			"disclosure_declaration":"Standard",
			"platform_standards_exclusions":[{"platform_standard":"IDOR","justification":"Public ids."}],
			"scope_exclusions":[{"category":"Self-XSS","details":"not accepted"}]
		}}]}`))
	})
	mux.HandleFunc("/hackers/programs/acme/structured_scopes", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	})
	mux.HandleFunc("/hackers/programs/acme/scope_exclusions", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"attributes":{"category":"Self-XSS","details":"not accepted"}}]}`))
	})
	mux.HandleFunc("/hackers/programs/acme/bounty_table", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"attributes":{"low":50}}}`))
	})
	mux.HandleFunc("/hackers/programs/acme/weaknesses", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	h := &HackerOne{Account: Account{Username: "alice", Token: "tok"}, BaseURL: srv.URL}
	snap, err := h.Fetch(context.Background(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Program.Name != "Acme" || snap.Program.Handle != "acme" {
		t.Fatalf("program = %+v", snap.Program)
	}
	text := snap.Program.PolicyText
	for _, want := range []string{
		"Welcome.", "# Rules\nTest only in scope.",
		"Safe harbor: Gold Standard Safe Harbor.",
		"Bounties are paid within one month.",
		"Disclosure declaration: Standard.",
		"Excluded platform standard: IDOR. Public ids.",
		"Excluded category: Self-XSS. not accepted",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("policy text missing %q:\n%s", want, text)
		}
	}
	// The policy version and the scope_exclusions endpoint list the same
	// exclusion: it must appear once in the text and once in the entries.
	if got := strings.Count(text, "Excluded category: Self-XSS"); got != 1 {
		t.Fatalf("exclusion repeated %d times:\n%s", got, text)
	}
	denials := 0
	for _, e := range snap.Entries {
		if e.Kind == "other" && e.Value == "Self-XSS" && e.Effect == "deny" {
			denials++
		}
	}
	if denials != 1 {
		t.Fatalf("exclusion entries = %d: %+v", denials, snap.Entries)
	}
	if _, ok := snap.Raw["policy_version"]; !ok {
		t.Fatalf("raw policy version missing: %+v", snap.Raw)
	}
}

func TestHackerOneSubmitReport(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/hackers/reports" {
			t.Fatalf("%s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`{"data":{"id":"9001","attributes":{"url":"https://hackerone.com/reports/9001"}}}`))
	}))
	defer srv.Close()
	h := &HackerOne{Account: Account{Username: "alice", Token: "tok"}, BaseURL: srv.URL}
	res, err := h.SubmitReport(context.Background(), "acme", ReportDraft{
		Title: "IDOR", VulnerabilityDetails: "steps", Impact: "read other rows", Severity: "high",
		WeaknessID: 77, StructuredScopeID: 12, CustomFields: map[string]string{"5": "test account"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.ID != "9001" || res.URL != "https://hackerone.com/reports/9001" {
		t.Fatalf("res = %+v", res)
	}
	attrs := got["data"].(map[string]any)["attributes"].(map[string]any)
	if attrs["team_handle"] != "acme" || attrs["severity_rating"] != "high" || attrs["weakness_id"] != float64(77) {
		t.Fatalf("body = %+v", attrs)
	}
	if !strings.Contains(strings.ToLower(attrs["vulnerability_information"].(string)), "steps") {
		t.Fatalf("body = %+v", attrs)
	}
}
