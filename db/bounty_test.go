package db

import "testing"

func TestBountyTaskModeIsAccepted(t *testing.T) {
	mode, profile, classes, err := NormalizeTaskModeAndCoverage("bounty", "", nil)
	if err != nil || mode != TaskModeBounty || profile != "" || len(classes) != 0 {
		t.Fatalf("bounty mode = %q %q %v (%v)", mode, profile, classes, err)
	}
}

func TestBountyEntryRule(t *testing.T) {
	cases := []struct {
		name    string
		entry   BountyScopeEntry
		wantOK  bool
		wantK   string
		wantVal string
		wantNet string
	}{
		{"wildcard", BountyScopeEntry{Kind: "domain", Effect: "allow", Value: "*.api.example.com"}, true, "domain", "api.example.com", ""},
		{"url", BountyScopeEntry{Kind: "url", Effect: "deny", Value: "https://App.Example.com:443/admin?x=1"}, true, "url", "https://app.example.com/admin?x=1", ""},
		{"ip", BountyScopeEntry{Kind: "ip", Effect: "allow", Value: "10.1.2.3"}, true, "ip", "", "10.1.2.3/32"},
		{"cidr", BountyScopeEntry{Kind: "cidr", Effect: "allow", Value: "10.0.0.0/24"}, true, "cidr", "", "10.0.0.0/24"},
		{"mobile", BountyScopeEntry{Kind: "mobile", Effect: "allow", Value: "com.example.app"}, false, "", "", ""},
		{"empty", BountyScopeEntry{Kind: "domain", Effect: "allow", Value: ""}, false, "", "", ""},
	}
	for _, tc := range cases {
		r, ok := bountyEntryRule(1, &tc.entry)
		if ok != tc.wantOK {
			t.Fatalf("%s: ok=%v want %v", tc.name, ok, tc.wantOK)
		}
		if !ok {
			continue
		}
		if r.Kind != tc.wantK {
			t.Fatalf("%s: kind=%q want %q", tc.name, r.Kind, tc.wantK)
		}
		switch tc.wantK {
		case "domain":
			if r.Domain != tc.wantVal {
				t.Fatalf("%s: domain=%q want %q", tc.name, r.Domain, tc.wantVal)
			}
		case "url":
			if r.Value != tc.wantVal {
				t.Fatalf("%s: value=%q want %q", tc.name, r.Value, tc.wantVal)
			}
		case "ip", "cidr":
			if r.Net != tc.wantNet {
				t.Fatalf("%s: net=%q want %q", tc.name, r.Net, tc.wantNet)
			}
		}
		if r.Effect != tc.entry.Effect || !r.ApprovedByOperator || r.Origin != "imported" {
			t.Fatalf("%s: %+v", tc.name, r)
		}
	}
}
