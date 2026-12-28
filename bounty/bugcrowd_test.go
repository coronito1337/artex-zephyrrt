package bounty

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBugcrowdFetchNormalizesScope(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/engagements/e-1", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Token tok" {
			t.Fatalf("authorization = %q", got)
		}
		_, _ = w.Write([]byte(`{"data":{"id":"e-1","attributes":{"code":"acme","name":"Acme","state":"in_progress","engagement_type":"Bug Bounty","safe_harbor_status":"full"}}}`))
	})
	mux.HandleFunc("/v1/engagements/e-1/brief", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"attributes":{"description":"Be nice.","targets_overview":"Web and API","additional_information":"No DoS","safe_harbor_status":"full","disclosure":{"coordinated_disclosure":true}}}}`))
	})
	mux.HandleFunc("/v1/engagements/e-1/scope", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"attributes":{"vrt_version":"1.14","in_scope":[
			{"id":"t1","type":"website","value":"example.com","description":"main site","target_group_name":"Core","categories":["web"],"reward_range":{"p1":{"min_cents":100000,"max_cents":200000}}},
			{"id":"t2","type":"api","value":"https://api.example.com/v1","description":"API"},
			{"id":"t3","type":"android","value":"com.example.app","description":"app"}
		],"out_of_scope":[{"type":"website","value":"blog.example.com","reason":"marketing"}],"vrt_exclusions":[{"exclusion_type":"out_of_scope","vrt_ids":[{"id":"6","version":"1.14"}],"notes":"self-XSS"}]}}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	b := &Bugcrowd{Account: Account{Token: "tok", Region: RegionUS}, BaseURL: srv.URL}
	snap, err := b.Fetch(context.Background(), "e-1")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Program.Name != "Acme" || snap.Program.Region != RegionUS {
		t.Fatalf("program = %+v", snap.Program)
	}
	if len(snap.Entries) != 5 {
		t.Fatalf("entries = %d: %+v", len(snap.Entries), snap.Entries)
	}
	byValue := map[string]Entry{}
	for _, e := range snap.Entries {
		byValue[e.Value] = e
	}
	if e := byValue["example.com"]; e.Kind != "domain" || e.Effect != "allow" || e.TargetGroup != "Core" {
		t.Fatalf("website = %+v", e)
	}
	if e := byValue["https://api.example.com/v1"]; e.Kind != "url_prefix" {
		t.Fatalf("api = %+v", e)
	}
	if e := byValue["com.example.app"]; e.Kind != "mobile" {
		t.Fatalf("android = %+v", e)
	}
	if e := byValue["blog.example.com"]; e.Kind != "domain" || e.Effect != "deny" {
		t.Fatalf("out of scope = %+v", e)
	}
	if e := byValue["out_of_scope"]; e.Kind != "other" || e.Effect != "deny" || e.Instruction == "" {
		t.Fatalf("vrt = %+v", e)
	}
}

func TestBugcrowdSubmitUnsupported(t *testing.T) {
	b := &Bugcrowd{}
	if _, err := b.SubmitReport(context.Background(), "e-1", ReportDraft{}); err == nil {
		t.Fatal("expected ErrNotSupported")
	}
}
