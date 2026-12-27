package server

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/notify"
)

func TestTaskIssueItemRendering(t *testing.T) {
	n := &Notifier{}
	item, err := n.itemFor(context.Background(), notify.Snapshot{
		Kind:        notify.EventTaskIssue,
		TaskID:      9,
		TaskName:    "Northwind review",
		ProjectName: "Intake",
		IssueKind:   "budget",
		Reason:      "run budget exhausted",
	}, "https://panel.example")
	if err != nil {
		t.Fatal(err)
	}
	if item.Title() != "Task #9 · Northwind review" || item.VulnClass != "Run budget exhausted" {
		t.Fatalf("item = %+v", item)
	}
	if item.DetailURL != "https://panel.example/function/tasks/detail?id=9" {
		t.Fatalf("detail url = %q", item.DetailURL)
	}
	if item.Summary != "Project: Intake · run budget exhausted" {
		t.Fatalf("summary = %q", item.Summary)
	}
	if got := taskIssueLabel("paused_health"); got != "Paused: target unreachable" {
		t.Fatalf("label = %q", got)
	}
}

func TestNotifyTaskIssueRecordsProjectEvent(t *testing.T) {
	dsn, _, err := db.DSN()
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	pg, err := db.Open(dsn)
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { pg.Close() })
	stamp := time.Now().UnixNano()
	var projectID int64
	if err := pg.QueryRow(`INSERT INTO projects(name,slug,engagement_mode,engagement_stage)
		VALUES ($1,$2,'grey_box','testing') RETURNING id`,
		"issue project", fmt.Sprintf("issue-project-%d", stamp)).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	task, err := pg.CreateTaskWithOptions("issue task", "goal", db.TaskCreateOptions{ProjectID: &projectID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pg.Exec(`DELETE FROM notification_events WHERE snapshot->>'task_id'=$1`, task.ID)
		_ = pg.DeleteTask(task.ID)
		_, _ = pg.Exec(`DELETE FROM projects WHERE id=$1`, projectID)
	})
	s := &Server{m: &Manager{pg: pg}}
	s.notifyTaskIssue(task.ID, "failed", "boom")
	s.notifyTaskIssue(task.ID, "failed", "boom") // deduped within the window
	var (
		count    int
		snapshot []byte
	)
	if err := pg.QueryRow(`SELECT count(*) FROM notification_events WHERE kind=$1 AND snapshot->>'task_id'=$2`,
		notify.EventTaskIssue, fmt.Sprint(task.ID)).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("task issue events = %d, want 1", count)
	}
	if err := pg.QueryRow(`SELECT snapshot FROM notification_events WHERE kind=$1 AND snapshot->>'task_id'=$2`,
		notify.EventTaskIssue, fmt.Sprint(task.ID)).Scan(&snapshot); err != nil {
		t.Fatal(err)
	}
	var snap notify.Snapshot
	if err := json.Unmarshal(snapshot, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.ProjectID != projectID || snap.TaskName == "" || snap.ProjectName == "" || snap.IssueKind != "failed" {
		t.Fatalf("snapshot = %+v", snap)
	}
	if !notify.Match(notify.Filter{OnTaskIssues: true, ProjectIDs: []int64{projectID}}, snap) {
		t.Fatal("project-scoped task issue did not match")
	}
}
