package server

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
)

// A run-scoped Agent Profile pins a model per agent. Its bindings must outrank
// the agents' global bindings, while roles the profile leaves unbound keep
// following the task's LLM chain (including the Bounty chain override). The
// snapshot is copied at creation, so editing the profile afterwards cannot
// change the running task.
func TestAgentProfileRunPrecedenceAndSnapshot(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	defer m.Close()

	stamp := time.Now().UnixNano()
	newProfile := func(label, model string) int64 {
		t.Helper()
		id, err := m.pg.SaveProfile(&db.LLMProfile{
			Name: fmt.Sprintf("ap-%s-%d", label, stamp), Format: "openai", Model: model, APIKey: "test-key",
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	globalID := newProfile("global", "global-model")
	pinnedID := newProfile("pinned", "pinned-model")
	chainID := newProfile("chain", "chain-model")
	saved := map[string]*int64{}
	for _, key := range []string{"worker", "planner"} {
		agent, err := m.pg.GetAgentByKey(key)
		if err != nil {
			t.Fatal(err)
		}
		if agent != nil {
			saved[key] = agent.LLMProfileID
		}
	}

	agentProfile, err := m.pg.SaveAgentProfile(context.Background(), 0, db.AgentProfileInput{
		Name: fmt.Sprintf("ap-run-%d", stamp), Bindings: map[string]*int64{"worker": &pinnedID},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"worker", "planner"} {
		if err := m.pg.SetAgentLLMProfile(key, &globalID); err != nil {
			t.Fatal(err)
		}
	}

	task, err := m.CreateTaskWithOptions("agent profile precedence", "hunt", db.TaskCreateOptions{
		TaskMode:       db.TaskModeBounty,
		LLMProfileIDs:  []int64{chainID},
		AgentProfileID: agentProfile.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = m.DeleteTask(task.ID, DeleteTaskOptions{})
		_, _ = m.pg.Exec(`DELETE FROM agent_profiles WHERE id=$1`, agentProfile.ID)
		for key, id := range saved {
			_ = m.pg.SetAgentLLMProfile(key, id)
		}
		_ = m.pg.DeleteProfile(globalID)
		_ = m.pg.DeleteProfile(chainID)
		if pinnedID != 0 {
			_ = m.pg.DeleteProfile(pinnedID)
		}
	})

	// The snapshot carries only the role the profile binds.
	taskNum, err := strconv.ParseInt(task.ID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := m.pg.GetTask(taskNum)
	if err != nil || stored == nil {
		t.Fatalf("GetTask = %v, %v", stored, err)
	}
	if stored.AgentProfile == nil || stored.AgentProfile.ID != agentProfile.ID {
		t.Fatalf("task snapshot = %+v, want profile %d", stored.AgentProfile, agentProfile.ID)
	}
	if got, ok := stored.AgentProfile.ProfileFor("worker"); !ok || got != pinnedID {
		t.Fatalf("snapshot worker = %d present=%v, want %d", got, ok, pinnedID)
	}
	if _, ok := stored.AgentProfile.ProfileFor("planner"); ok {
		t.Fatalf("snapshot unexpectedly binds a role the profile leaves unbound")
	}

	s := &Server{m: m, provByProfile: map[int64]*provEntry{}}
	worker, err := s.resolveTaskRoleLLM(task, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if worker.Source != "agent_profile" || worker.Model != "pinned-model" {
		t.Fatalf("worker resolution = %+v, want the agent profile pin", worker)
	}
	planner, err := s.resolveTaskRoleLLM(task, "planner")
	if err != nil {
		t.Fatal(err)
	}
	if planner.Source != "task_chain" || planner.Model != "chain-model" {
		t.Fatalf("planner resolution = %+v, want the Bounty chain fallback", planner)
	}

	// Editing the saved profile afterwards leaves this task's snapshot alone.
	other, err := m.pg.SaveProfile(&db.LLMProfile{
		Name: fmt.Sprintf("ap-other-%d", stamp), Format: "openai", Model: "other-model", APIKey: "test-key",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = m.pg.Exec(`DELETE FROM llm_profiles WHERE id=$1`, other) })
	if _, err := m.pg.SaveAgentProfile(context.Background(), agentProfile.ID, db.AgentProfileInput{
		Name: agentProfile.Name, Bindings: map[string]*int64{"worker": &other},
	}); err != nil {
		t.Fatal(err)
	}
	again, err := s.resolveTaskRoleLLM(task, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if again.Model != "pinned-model" {
		t.Fatalf("running task followed a later profile edit: %+v", again)
	}

	// The "also make this global" launch option writes the profile in the same
	// transaction as the task. Roles the profile leaves out are untouched.
	applied, err := m.CreateTaskWithOptions("agent profile apply", "hunt", db.TaskCreateOptions{
		TaskMode:          db.TaskModeBounty,
		AgentProfileID:    agentProfile.ID,
		ApplyAgentProfile: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = m.DeleteTask(applied.ID, DeleteTaskOptions{}) })
	workerAgent, err := m.pg.GetAgentByKey("worker")
	if err != nil || workerAgent == nil {
		t.Fatalf("GetAgentByKey(worker) = %v, %v", workerAgent, err)
	}
	if workerAgent.LLMProfileID == nil || *workerAgent.LLMProfileID != other {
		t.Fatalf("worker global binding = %v, want the freshly saved profile %d", workerAgent.LLMProfileID, other)
	}
	plannerAgent, err := m.pg.GetAgentByKey("planner")
	if err != nil || plannerAgent == nil {
		t.Fatalf("GetAgentByKey(planner) = %v, %v", plannerAgent, err)
	}
	if plannerAgent.LLMProfileID == nil || *plannerAgent.LLMProfileID != globalID {
		t.Fatalf("planner global binding = %v, want it untouched (%d)", plannerAgent.LLMProfileID, globalID)
	}
}
