package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
)

func TestConversationsRequireAndFilterProject(t *testing.T) {
	g := newGateServer(t)
	pid := g.projectKey(t)
	other := g.projectKey(t)

	code, body := g.do(t, "POST", "/api/conversations", `{"agent_key":"auto","title":"no project"}`)
	if code != 400 {
		t.Fatalf("conversation without project: %d %v, want 400", code, body)
	}

	code, body = g.do(t, "POST", "/api/conversations", fmt.Sprintf(`{"agent_key":"auto","title":"project chat","project_id":%d}`, pid))
	if code != 200 || body["project_id"] != float64(pid) || fmt.Sprint(body["project_name"]) == "" {
		t.Fatalf("create project conversation: %d %v", code, body)
	}
	convID := int64(body["id"].(float64))
	t.Cleanup(func() { _ = g.m.pg.DeleteConversation(convID) })

	// Another project's conversation must not appear in the filtered list.
	code, otherBody := g.do(t, "POST", "/api/conversations", fmt.Sprintf(`{"agent_key":"auto","title":"other chat","project_id":%d}`, other))
	if code != 200 {
		t.Fatalf("create other conversation: %d %v", code, otherBody)
	}
	otherID := int64(otherBody["id"].(float64))
	t.Cleanup(func() { _ = g.m.pg.DeleteConversation(otherID) })

	code, body = g.do(t, "GET", fmt.Sprintf("/api/conversations?project_id=%d", pid), "")
	if code != 200 {
		t.Fatalf("list project conversations: %d %v", code, body)
	}
	rows, _ := body["conversations"].([]any)
	if len(rows) != 1 {
		t.Fatalf("project list = %v, want one row", body["conversations"])
	}
	if got := rows[0].(map[string]any); int64(got["id"].(float64)) != convID {
		t.Fatalf("project list contains %v, want conversation %d", got["id"], convID)
	}

	// A legacy unassigned conversation can be assigned once, not moved again.
	legacy, err := g.m.pg.CreateConversation("auto", "legacy", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.m.pg.DeleteConversation(legacy.ID) })
	code, body = g.do(t, "PATCH", fmt.Sprintf("/api/conversations/%d", legacy.ID), fmt.Sprintf(`{"project_id":%d}`, pid))
	if code != 200 || int64(body["project_id"].(float64)) != pid {
		t.Fatalf("assign legacy conversation: %d %v", code, body)
	}
	code, body = g.do(t, "PATCH", fmt.Sprintf("/api/conversations/%d", legacy.ID), fmt.Sprintf(`{"project_id":%d}`, other))
	if code != 409 {
		t.Fatalf("move conversation across projects: %d %v, want 409", code, body)
	}

	// Deleting the conversation removes its session directory.
	sessionDir := fmt.Sprintf("%s/sessions/conv-%d", g.m.dir, legacy.ID)
	if err := g.m.pg.DeleteConversation(legacy.ID); err != nil {
		t.Fatal(err)
	}
	g.s.removeConversationSpill(legacy.ID)
	if _, err := os.Stat(sessionDir); !os.IsNotExist(err) {
		t.Fatalf("session directory %s still exists after delete (%v)", sessionDir, err)
	}
}

func TestScheduledTriggerRequiresAndQueuesProject(t *testing.T) {
	if msg := validateTrigger(&triggerReq{IntervalSec: 60, Enabled: true}); msg == "" {
		t.Fatal("enabled scheduled trigger without a project was accepted")
	}
	if msg := validateTrigger(&triggerReq{IntervalSec: 60}); msg != "" {
		t.Fatalf("disabled scheduled trigger without a project rejected: %s", msg)
	}
	if msg := validateTrigger(&triggerReq{IntervalSec: 60, Enabled: true, ProjectID: 1}); msg != "" {
		t.Fatalf("scheduled trigger with a project rejected: %s", msg)
	}
	if msg := validateTrigger(&triggerReq{OnFinding: true}); msg != "" {
		t.Fatalf("event trigger without a project rejected: %s", msg)
	}

	g := newGateServer(t)
	pid := g.projectKey(t)
	g.s.cfgMu.Lock()
	g.s.chatAgent = agent.NewChatAgent(newScopeProbeProvider(), "test-model", g.m.dir, nil, 10000)
	g.s.cfgMu.Unlock()

	tr := &db.AgentTrigger{
		ID: 424242, AgentKey: "sched-project", Enabled: true, IntervalSec: 60,
		IntervalMessage: "inspect", ProjectID: &pid,
	}
	(&Scheduler{pg: g.m.pg, s: g.s}).fireIntervals([]*db.AgentTrigger{tr})
	g.s.queueMu.Lock()
	queue := append([]triggeredRun(nil), g.s.triggerQ["sched-project"]...)
	g.s.queueMu.Unlock()
	if len(queue) != 1 {
		t.Fatalf("scheduled fire queue = %+v, want one item", queue)
	}
	if queue[0].taskID != 0 || queue[0].projectID != pid {
		t.Fatalf("scheduled fire = task:%d project:%d, want task 0 project %d", queue[0].taskID, queue[0].projectID, pid)
	}

	// A legacy schedule without a project must not start an unassigned run.
	(&Scheduler{pg: g.m.pg, s: g.s}).fireIntervals([]*db.AgentTrigger{{
		ID: 424243, AgentKey: "sched-project", Enabled: true, IntervalSec: 60, IntervalMessage: "legacy",
	}})
	g.s.queueMu.Lock()
	after := len(g.s.triggerQ["sched-project"])
	g.s.queueMu.Unlock()
	if after != 1 {
		t.Fatalf("unassigned schedule queued a run: %d items", after)
	}
}

func TestSpawnTaskUsesConversationProjectAndRefusesCrossProjectTasks(t *testing.T) {
	g := newGateServer(t)
	pid := g.projectKey(t)
	other := g.projectKey(t)

	conv, err := g.m.pg.CreateConversationInProject(pid, "auto", "project spawner", nil, true, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.m.pg.DeleteConversation(conv.ID) })
	otherTask, err := g.m.CreateTaskWithOptions("other project task", "other goal", db.TaskCreateOptions{ProjectID: &other})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = g.m.DeleteTask(otherTask.ID, DeleteTaskOptions{}) })

	// The turn context carries the conversation's project, exactly as
	// runConversationTurn sets it.
	riCtx := agent.WithRunInfo(context.Background(), agent.RunInfo{SessionID: g.s.convBusyKey(conv.ID), ProjectID: pid})

	in, _ := json.Marshal(map[string]any{"description": "child in project", "goal": gateTestGoal})
	res, err := g.s.toolSpawnTask().Call(riCtx, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	childID, ok := strings.CutPrefix(res.Flatten(), "task created: ")
	if !ok {
		t.Fatalf("spawn_task = %q", res.Flatten())
	}
	g.cleanupTask(t, childID)
	child, _ := g.m.Task(childID)
	if child == nil || child.ProjectID != pid {
		t.Fatalf("spawned task project = %+v, want %d", child, pid)
	}

	// A task from another project is invisible to the conversation's tools.
	in, _ = json.Marshal(map[string]any{"task_id": otherTask.ID})
	if res, err := g.s.toolPauseTask().Call(riCtx, in, nil); err != nil || !strings.Contains(res.Flatten(), "task not found") {
		t.Fatalf("pause_task across projects = %q (%v)", res.Flatten(), err)
	}
	listRes, err := g.s.toolListTasks().Call(riCtx, json.RawMessage(`{}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(listRes.Flatten(), "other project task") || !strings.Contains(listRes.Flatten(), "child in project") {
		t.Fatalf("list_tasks project filter = %q", listRes.Flatten())
	}

	// No project context: project tools refuse instead of going global.
	if res, err := g.s.toolListTasks().Call(context.Background(), json.RawMessage(`{}`), nil); err != nil || !strings.Contains(res.Flatten(), "belongs to a project") {
		t.Fatalf("list_tasks without project = %q (%v)", res.Flatten(), err)
	}
}
