package db

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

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
		{"url path prefix", BountyScopeEntry{Kind: "url", Effect: "allow", Value: "https://api.example.com/v1"}, true, "url_prefix", "https://api.example.com/v1", ""},
		{"explicit prefix", BountyScopeEntry{Kind: "url_prefix", Effect: "deny", Value: "https://api.example.com/v1/"}, true, "url_prefix", "https://api.example.com/v1", ""},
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
		case "url", "url_prefix":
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

func TestURLPrefixCoversPathSegment(t *testing.T) {
	cases := []struct {
		prefix, candidate string
		want              bool
	}{
		{"https://api.example.com/v1", "https://api.example.com/v1", true},
		{"https://api.example.com/v1", "https://api.example.com/v1/users", true},
		{"https://api.example.com/v1", "https://api.example.com/v10", false},
		{"https://api.example.com/v1", "https://other.example.com/v1/users", false},
		{"https://api.example.com/v1", "http://api.example.com/v1/users", false},
		{"https://api.example.com/v1", "https://api.example.com:8443/v1/users", false},
	}
	for _, tc := range cases {
		if got := urlPrefixCovers(tc.prefix, tc.candidate); got != tc.want {
			t.Fatalf("urlPrefixCovers(%q, %q) = %v, want %v", tc.prefix, tc.candidate, got, tc.want)
		}
	}
}

// TestBountyProgramRunsBlockDeletion pins the contract the remove-program
// handler relies on: a program's runs are discoverable by project, the program
// cannot be deleted while they exist, and deleting the project afterwards also
// removes the program row.
func TestBountyProgramRunsBlockDeletion(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()
	ctx := context.Background()

	prog, err := d.CreateBountyProgram(ctx, &BountyProgram{
		Platform: "hackerone",
		Handle:   fmt.Sprintf("remove-test-%d", time.Now().UnixNano()),
		Name:     "Remove test program",
		Policy:   json.RawMessage(`{}`),
		Rewards:  json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM bounty_programs WHERE project_id=$1`, prog.ProjectID)
		_, _ = d.Exec(`DELETE FROM tasks WHERE project_id=$1`, prog.ProjectID)
		_, _ = d.Exec(`DELETE FROM projects WHERE id=$1`, prog.ProjectID)
	})

	task, err := d.CreateTaskWithOptions("bounty remove fixture", "goal", TaskCreateOptions{ProjectID: &prog.ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	ids, err := d.BountyProgramTaskIDs(ctx, prog.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != task.ID {
		t.Fatalf("BountyProgramTaskIDs = %v, want [%d]", ids, task.ID)
	}
	if err := d.DeleteBountyProgram(ctx, prog.ID); err == nil {
		t.Fatal("DeleteBountyProgram succeeded with a run still present")
	}
	if _, err := d.Exec(`DELETE FROM tasks WHERE id=$1`, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DELETE FROM explorations WHERE id=$1`, task.ExplorationID); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteBountyProgram(ctx, prog.ID); err != nil {
		t.Fatalf("DeleteBountyProgram after run removal: %v", err)
	}
	if _, err := d.GetBountyProgram(ctx, prog.ID); err == nil {
		t.Fatal("program row still present after deletion")
	}
}
