package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/sandbox"
)

func TestProjectBrowserCheckEnforcesProjectScope(t *testing.T) {
	dsn, _, err := db.DSN()
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	pg, err := db.Open(dsn)
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { pg.Close() })
	ctx := sandbox.WithResolver(context.Background(), func(_ context.Context, _ string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("203.0.113.50")}, nil
	})
	stamp := time.Now().UnixNano()

	var projectID int64
	if err := pg.QueryRow(`INSERT INTO projects(name,slug,engagement_mode,engagement_stage)
		VALUES ($1,$2,'grey_box','testing') RETURNING id`,
		fmt.Sprintf("browser scope %d", stamp), fmt.Sprintf("browser-scope-%d", stamp)).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pg.Exec(`DELETE FROM projects WHERE id=$1`, projectID)
	})

	check := projectBrowserCheck(pg, projectID)
	nav := func(rawURL string) error {
		body, _ := json.Marshal(map[string]any{"url": rawURL})
		return check(ctx, "browser_navigate", body)
	}

	// No approved scope: deny by default.
	if err := nav("https://app.example.test/login"); err == nil {
		t.Fatal("browser navigation was allowed without approved project scope")
	}

	for _, rule := range []*db.ProjectScopeRule{
		{ProjectID: projectID, Kind: "domain", Effect: "allow", Raw: "app.example.test", ApprovedByOperator: true},
		{ProjectID: projectID, Kind: "url", Effect: "allow", Raw: "https://api.example.test/v1/token", ApprovedByOperator: true},
		{ProjectID: projectID, Kind: "url", Effect: "deny", Raw: "https://app.example.test/legacy-admin", ApprovedByOperator: true},
	} {
		if _, err := pg.AddProjectScopeRule(ctx, rule); err != nil {
			t.Fatalf("add scope %+v: %v", rule, err)
		}
	}

	if err := nav("https://app.example.test/login"); err != nil {
		t.Fatalf("in-scope domain navigation blocked: %v", err)
	}
	if err := nav("https://api.example.test/v1/token"); err != nil {
		t.Fatalf("exact allow URL navigation blocked: %v", err)
	}
	if err := nav("https://app.example.test/legacy-admin"); err == nil {
		t.Fatal("exact deny URL navigation allowed")
	}
	if err := nav("https://outside.example.test/"); err == nil {
		t.Fatal("out-of-project navigation allowed")
	}
	if err := nav("file:///etc/passwd"); err == nil {
		t.Fatal("file scheme allowed by the project browser check")
	}

	// The proxy-layer policy must also authorize the host of an exact URL allow,
	// so the page can load, while still denying out-of-scope hosts.
	policy, err := projectBrowserPolicy(pg, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.Check(ctx, "api.example.test", 443, "browser"); err != nil {
		t.Fatalf("exact URL host not authorized at the proxy layer: %v", err)
	}
	if _, err := policy.Check(ctx, "outside.example.test", 443, "browser"); err == nil {
		t.Fatal("out-of-project host allowed at the proxy layer")
	}
}

func TestParseProjectBrowserTaskID(t *testing.T) {
	for _, tc := range []struct {
		id   string
		want int64
		ok   bool
	}{
		{"project-12", 12, true},
		{" project-7 ", 7, true},
		{"project-0", 0, false},
		{"project-", 0, false},
		{"project-1x", 0, false},
		{"12", 0, false},
	} {
		got, ok := parseProjectBrowserTaskID(tc.id)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseProjectBrowserTaskID(%q) = %d,%v want %d,%v", tc.id, got, ok, tc.want, tc.ok)
		}
	}
}

func TestIsBrowserMCP(t *testing.T) {
	for _, tc := range []struct {
		name string
		m    *db.MCPServer
		want bool
	}{
		{"playwright", &db.MCPServer{Name: "browser", Transport: "stdio", Command: "npx", Args: []byte(`["@playwright/mcp"]`)}, true},
		{"custom chromium", &db.MCPServer{Name: "web", Transport: "stdio", Command: "chromium-browser"}, true},
		{"http api", &db.MCPServer{Name: "search", Transport: "http", Command: "https://search.example"}, false},
	} {
		if got := isBrowserMCP(tc.m); got != tc.want {
			t.Errorf("%s: isBrowserMCP = %v, want %v", tc.name, got, tc.want)
		}
	}
}
