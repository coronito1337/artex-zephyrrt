package server

import (
	"fmt"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
)

// A Bounty run is one operator-selected model for the whole hunt. The task's
// profile chain must outrank the global bindings of the planner and workers, so
// choosing DeepSeek on the run is not silently replaced by the agents' GLM
// bindings. Non-Bounty tasks keep the binding → task chain → global precedence.
func TestTaskLLMResolutionBountyChainOverridesAgentBinding(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	defer m.Close()

	stamp := time.Now().UnixNano()
	boundID, err := m.pg.SaveProfile(&db.LLMProfile{
		Name: fmt.Sprintf("bounty-bound-%d", stamp), Format: "openai",
		Model: "bound-model", APIKey: "test-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	chainID, err := m.pg.SaveProfile(&db.LLMProfile{
		Name: fmt.Sprintf("bounty-chain-%d", stamp), Format: "openai",
		Model: "chain-model", APIKey: "test-key",
	})
	if err != nil {
		_ = m.pg.DeleteProfile(boundID)
		t.Fatal(err)
	}
	task, err := m.CreateTaskWithOptions("bounty model precedence", "hunt with the selected profile", db.TaskCreateOptions{
		TaskMode:      db.TaskModeBounty,
		LLMProfileIDs: []int64{chainID},
	})
	if err != nil {
		_ = m.pg.DeleteProfile(boundID)
		_ = m.pg.DeleteProfile(chainID)
		t.Fatal(err)
	}
	defer func() {
		_, _ = m.DeleteTask(task.ID, DeleteTaskOptions{})
		_ = m.pg.SetAgentLLMProfile("worker", nil)
		_ = m.pg.SetAgentLLMProfile("planner", nil)
		_ = m.pg.DeleteProfile(boundID)
		_ = m.pg.DeleteProfile(chainID)
	}()

	for _, key := range []string{"worker", "planner"} {
		if err := m.pg.SetAgentLLMProfile(key, &boundID); err != nil {
			t.Fatal(err)
		}
	}

	s := &Server{m: m, provByProfile: map[int64]*provEntry{}}
	for _, key := range []string{"worker", "planner"} {
		got, err := s.resolveTaskRoleLLM(task, key)
		if err != nil {
			t.Fatal(err)
		}
		if got.Source != "task_chain" || got.Model != "chain-model" {
			t.Fatalf("%s resolution=%+v, want the Bounty task chain over the agent binding", key, got)
		}
	}
}
