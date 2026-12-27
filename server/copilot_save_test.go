package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
)

// TestCopilotProfileSave covers the browser-facing half of the GitHub sign-in:
// the sheet never holds the token, only a one-time login handle that the save
// exchanges. Needs PostgreSQL (ARTEX_PG_DSN); skipped without it.
func TestCopilotProfileSave(t *testing.T) {
	skipWithoutDSN(t)
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	if m.pg == nil {
		db.SkipNoPG(t)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, m, t.TempDir(), t.TempDir(), t.TempDir())
	s.allowLoopbackModels = true // the loopback base URL below is a test-only guard seam

	save := func(t *testing.T, body map[string]any) (int, map[string]any) {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		s.pgSaveProfile(rec, httptest.NewRequest(http.MethodPost, "/api/llm/profiles", bytes.NewReader(raw)))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	const endpoint = "http://127.0.0.1:40210"
	base := func(name string) map[string]any {
		return map[string]any{"name": name, "format": "copilot", "model": "gpt-5.4", "base_url": endpoint}
	}

	// No token and no sign-in: refuse with a message the operator can act on.
	code, out := save(t, base("t-copilot-notoken"))
	if code != http.StatusBadRequest || !strings.Contains(strings.ToUpper(str(out["error"])), "GITHUB TOKEN") {
		t.Fatalf("no-token save = %d %v, want 400 mentioning the GitHub token", code, out)
	}

	// A stale/unknown login handle must not create a profile.
	body := base("t-copilot-badlogin")
	body["copilot_login_id"] = "not-a-login"
	if code, out = save(t, body); code != http.StatusBadRequest {
		t.Fatalf("bad login handle = %d %v, want 400", code, out)
	}

	// A completed sign-in supplies the token and is consumed by the save.
	const token = "github_pat_copilot_device_test"
	s.copilotMu.Lock()
	s.copilotLogins = map[string]*copilotLogin{
		"login-1": {Status: "authorized", Token: token, Hint: "…test", ExpiresAt: time.Now().Add(5 * time.Minute)},
	}
	s.copilotMu.Unlock()

	name := "t-copilot-signedin"
	body = base(name)
	body["copilot_login_id"] = "login-1"
	code, out = save(t, body)
	if code != http.StatusOK {
		t.Fatalf("signed-in save = %d %v, want 200", code, out)
	}
	id, ok := out["id"].(float64)
	if !ok || id == 0 {
		t.Fatalf("save returned no id: %v", out)
	}
	t.Cleanup(func() { _ = m.pg.DeleteProfile(int64(id)) })

	stored, err := m.pg.ProfileByID(int64(id))
	if err != nil || stored == nil {
		t.Fatalf("ProfileByID: %v", err)
	}
	if stored.Format != "copilot" || stored.Model != "gpt-5.4" {
		t.Fatalf("stored profile = %+v", stored)
	}
	if stored.APIKey != token {
		t.Fatal("the signed-in token was not stored")
	}
	if _, _, ok := s.copilotLoginToken("login-1"); ok {
		t.Fatal("the login handle survived the save")
	}

	// A classic PAT cannot work with Copilot; reject it before it is stored.
	body = base("t-copilot-classic")
	body["api_key"] = "ghp_classic_pat"
	code, out = save(t, body)
	if code != http.StatusBadRequest || !strings.Contains(strings.ToLower(str(out["error"])), "classic") {
		t.Fatalf("classic PAT save = %d %v, want a 400 explaining the token type", code, out)
	}

	// An edit that keeps the stored token must not require signing in again.
	body = base(name)
	body["id"] = id
	body["price_input_per_m"] = 2
	if code, out = save(t, body); code != http.StatusOK {
		t.Fatalf("edit keeping the stored token = %d %v, want 200", code, out)
	}
}

func str(v any) string {
	s, _ := v.(string)
	return s
}
