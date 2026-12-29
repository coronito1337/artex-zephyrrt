package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestOllamaAPIBaseURL(t *testing.T) {
	const want = "http://localhost:11434"
	for _, raw := range []string{
		"http://localhost:11434",
		"http://localhost:11434/",
		"http://localhost:11434/v1",
		"http://localhost:11434/api",
		"http://localhost:11434/api/chat",
		"http://localhost:11434/v1/chat/completions",
	} {
		got, err := ollamaAPIBaseURL(raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if got != want {
			t.Fatalf("%s -> %s, want %s", raw, got, want)
		}
	}
	if _, err := ollamaAPIBaseURL("not a URL"); err == nil {
		t.Fatal("expected an invalid URL error")
	}
}

func TestOllamaSessionAndSignout(t *testing.T) {
	var signedIn atomic.Bool
	var mu sync.Mutex
	var paths []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/me":
			if signedIn.Load() {
				_, _ = w.Write([]byte(`{"id":"u1","name":"David","email":"d@example.com","plan":"pro"}`))
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized","signin_url":"https://ollama.com/connect?name=host&key=abc"}`))
		case "/api/signout":
			_, _ = w.Write([]byte(`null`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fake.Close)

	s := &Server{allowLoopbackModels: true}

	call := func(handler http.HandlerFunc, action string, body map[string]any) map[string]any {
		payload, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, action, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler(rec, req)
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v (%s)", action, err, rec.Body.String())
		}
		return out
	}

	// /v1 is stripped; /api/me lives at the server root.
	signedOut := call(s.ollamaSession, "/api/llm/ollama/session", map[string]any{"base_url": fake.URL + "/v1"})
	if signedOut["ok"] != true || signedOut["signed_in"] != false {
		t.Fatalf("signed-out session: %+v", signedOut)
	}
	if got, _ := signedOut["signin_url"].(string); !strings.Contains(got, "ollama.com/connect") {
		t.Fatalf("signin_url=%q", got)
	}

	signedIn.Store(true)
	signed := call(s.ollamaSession, "/api/llm/ollama/session", map[string]any{"base_url": fake.URL + "/v1"})
	if signed["ok"] != true || signed["signed_in"] != true {
		t.Fatalf("signed-in session: %+v", signed)
	}
	user, _ := signed["user"].(map[string]any)
	if user["name"] != "David" || user["plan"] != "pro" {
		t.Fatalf("user=%+v", user)
	}

	out := call(s.ollamaSignout, "/api/llm/ollama/signout", map[string]any{"base_url": fake.URL + "/v1"})
	if out["ok"] != true {
		t.Fatalf("signout: %+v", out)
	}

	mu.Lock()
	gotPaths := append([]string(nil), paths...)
	mu.Unlock()
	want := []string{"/api/me", "/api/me", "/api/signout"}
	if len(gotPaths) != len(want) {
		t.Fatalf("paths=%v, want %v", gotPaths, want)
	}
	for i := range want {
		if gotPaths[i] != want[i] {
			t.Fatalf("paths=%v, want %v", gotPaths, want)
		}
	}
}

func TestOllamaSessionRejectsCloudHost(t *testing.T) {
	s := &Server{allowLoopbackModels: true}

	payload, _ := json.Marshal(map[string]any{"base_url": "https://ollama.com/v1"})
	req := httptest.NewRequest(http.MethodPost, "/api/llm/ollama/session", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.ollamaSession(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["ok"] != false || !strings.Contains(out["error"].(string), "API key") {
		t.Fatalf("cloud session: %+v", out)
	}
}

func TestOllamaPullProgress(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/pull" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Model != "publisher/model" || !body.Stream {
			t.Errorf("pull body=%+v", body)
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		flusher, _ := w.(http.Flusher)
		for _, line := range []string{
			`{"status":"pulling manifest"}`,
			`{"status":"pulling 123","total":100,"completed":40}`,
			`{"status":"success"}`,
		} {
			_, _ = io.WriteString(w, line+"\n")
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	t.Cleanup(fake.Close)

	s := &Server{allowLoopbackModels: true}
	payload, _ := json.Marshal(map[string]any{"base_url": fake.URL + "/v1", "model": "publisher/model"})
	req := httptest.NewRequest(http.MethodPost, "/api/llm/ollama/pull", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.ollamaPull(rec, req)
	var start struct {
		OK    bool   `json:"ok"`
		JobID string `json:"job_id"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &start); err != nil {
		t.Fatal(err)
	}
	if !start.OK || start.JobID == "" {
		t.Fatalf("start: %+v", start)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		statusReq := httptest.NewRequest(http.MethodGet, "/api/llm/ollama/pull/"+start.JobID, nil)
		statusReq.SetPathValue("id", start.JobID)
		statusRec := httptest.NewRecorder()
		s.ollamaPullStatus(statusRec, statusReq)
		var st struct {
			OK        bool   `json:"ok"`
			Status    string `json:"status"`
			Total     int64  `json:"total"`
			Completed int64  `json:"completed"`
			Done      bool   `json:"done"`
			Error     string `json:"error"`
		}
		if err := json.Unmarshal(statusRec.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		if !st.OK {
			t.Fatalf("status: %+v", st)
		}
		if st.Done {
			if st.Error != "" {
				t.Fatalf("pull error: %s", st.Error)
			}
			if st.Status != "success" || st.Total != 100 || st.Completed != 40 {
				t.Fatalf("final status: %+v", st)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for pull")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestOllamaPullValidation(t *testing.T) {
	s := &Server{allowLoopbackModels: true}
	call := func(body map[string]any) map[string]any {
		payload, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/api/llm/ollama/pull", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.ollamaPull(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}

	out := call(map[string]any{"base_url": "https://ollama.com/v1", "model": "gemma4:cloud"})
	if out["ok"] != false || !strings.Contains(out["error"].(string), "API key") {
		t.Fatalf("cloud pull: %+v", out)
	}

	out = call(map[string]any{"base_url": "http://127.0.0.1:11434", "model": "   "})
	if out["ok"] != false || !strings.Contains(out["error"].(string), "model id") {
		t.Fatalf("empty model: %+v", out)
	}
}
