package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/oob"
	actool "github.com/Autumn-27/norma/tool"
)

func TestOOBProbeToolDisabledByDefault(t *testing.T) {
	s := &Server{m: &Manager{}}
	ctx := agent.WithRunInfo(context.Background(), agent.RunInfo{TaskID: 77, IntentID: 5})
	in, _ := json.Marshal(map[string]any{"label": "ssrf"})
	res, err := s.oobProbeTool().Call(ctx, in, &actool.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(res.Flatten(), "disabled") {
		t.Fatalf("disabled oob_probe result = isError=%v %q", res.IsError, res.Flatten())
	}
}

func TestOOBProbeToolRequiresTaskContext(t *testing.T) {
	s := &Server{m: &Manager{}}
	in, _ := json.Marshal(map[string]any{"label": "ssrf"})
	res, err := s.oobProbeTool().Call(context.Background(), in, &actool.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(res.Flatten(), "requires task context") {
		t.Fatalf("oob_probe without task = isError=%v %q", res.IsError, res.Flatten())
	}
}

// The correlation index is the single in-memory bridge between node-minted
// probe tokens and the traffic signal path: registering a token scopes it to
// the task, and recording a node callback raises the task's origin signal.
func TestOOBCorrelatorRegistersNodeTokensAndScopesCallbacks(t *testing.T) {
	store, err := oob.NewCorrelator()
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{oob: &oobLink{store: store}}
	m.registerProbeToken("oob_11111111111111111111111111111111", 77, 5, "ssrf")
	if !store.ValidToken("oob_11111111111111111111111111111111") {
		t.Fatal("registered node token not valid in correlator")
	}
	if store.IndexOutgoing("77", "ex-77", "POST", "https://app.example.test/search", "app.example.test:443", "/search", nil, []byte("oob_11111111111111111111111111111111")) == false {
		t.Fatal("registered token did not bind an outgoing exchange")
	}
	if store.IndexOutgoing("78", "ex-78", "POST", "https://app.example.test/search", "app.example.test:443", "/search", nil, []byte("oob_11111111111111111111111111111111")) {
		t.Fatal("another task cross-bound task 77 token")
	}
	m.recordProbeCallback("oob_11111111111111111111111111111111", "GET", "/oob/oob_11111111111111111111111111111111/hit", "203.0.113.5:1234")
	if got := store.Interactions("78"); len(got) != 0 {
		t.Fatalf("task 78 observed task 77 callback: %+v", got)
	}
	if got := store.Interactions("77"); len(got) != 1 || got[0].OriginExchangeID != "ex-77" {
		t.Fatalf("task 77 interactions = %+v", got)
	}
	sigs := store.OriginSignals([]int64{77})
	if len(sigs) != 1 || sigs[0].OriginExchangeID != "ex-77" {
		t.Fatalf("task 77 origin signals = %+v", sigs)
	}
}
