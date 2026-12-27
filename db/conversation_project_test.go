package db

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestRetestConversationInheritsTaskProject(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { d.Close() })
	ctx := context.Background()
	stamp := time.Now().UnixNano()

	var projectID int64
	if err := d.QueryRow(`INSERT INTO projects(name,slug,engagement_mode,engagement_stage)
		VALUES ($1,$2,'grey_box','testing') RETURNING id`,
		fmt.Sprintf("retest project %d", stamp), fmt.Sprintf("retest-project-%d", stamp)).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	task, err := d.CreateTaskWithOptions("retest finding task", "goal", TaskCreateOptions{ProjectID: &projectID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM conversations WHERE id IN (SELECT conversation_id FROM finding_retests WHERE finding_id IN (SELECT id FROM findings WHERE task_id=$1))`, task.ID)
		_, _ = d.Exec(`DELETE FROM findings WHERE task_id=$1`, task.ID)
		_ = d.DeleteTask(task.ID)
		_, _ = d.Exec(`DELETE FROM projects WHERE id=$1`, projectID)
	})
	fid, err := d.AddFinding(task.ID, 0, "retest-project", "vulnerability", "high", "summary", "evidence", "worker", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, conv, created, err := d.CreateFindingRetest(ctx, fid, "")
	if err != nil || !created || conv == nil {
		t.Fatalf("retest = %+v created=%v err=%v", conv, created, err)
	}
	if conv.ProjectID == nil || *conv.ProjectID != projectID {
		t.Fatalf("retest conversation project = %v, want %d", conv.ProjectID, projectID)
	}
}

func TestConversationProjectOwnership(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { d.Close() })
	ctx := context.Background()
	stamp := time.Now().UnixNano()

	newProject := func(label string) int64 {
		t.Helper()
		var id int64
		if err := d.QueryRow(`INSERT INTO projects(name,slug,engagement_mode,engagement_stage)
			VALUES ($1,$2,'grey_box','testing') RETURNING id`,
			fmt.Sprintf("%s %d", label, stamp), fmt.Sprintf("%s-%d", label, stamp)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	projectID := newProject("conv-project")
	otherID := newProject("conv-other")
	t.Cleanup(func() {
		cleanupExec(t, d, `DELETE FROM projects WHERE id IN ($1,$2)`, projectID, otherID)
	})

	c, err := d.CreateConversationInProject(projectID, "auto", "project chat", nil, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if c.ProjectID == nil || *c.ProjectID != projectID || c.ProjectName == "" {
		t.Fatalf("created conversation = %+v", c)
	}
	legacy, err := d.CreateConversation("auto", "legacy chat", nil)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.ProjectID != nil {
		t.Fatalf("legacy conversation got a project: %+v", legacy)
	}

	list, err := d.ListConversationsByProject(ctx, projectID)
	if err != nil || len(list) != 1 || list[0].ID != c.ID {
		t.Fatalf("project list = %+v (%v), want only #%d", list, err, c.ID)
	}

	moved, err := d.UpdateConversation(legacy.ID, ConversationPatch{ProjectID: &projectID})
	if err != nil || moved == nil || moved.ProjectID == nil || *moved.ProjectID != projectID {
		t.Fatalf("moved conversation = %+v (%v)", moved, err)
	}
	if moved.ProjectName == "" {
		t.Fatal("moved conversation has no project name")
	}
	ids, err := d.ConversationIDsByProject(ctx, projectID)
	if err != nil || len(ids) != 2 {
		t.Fatalf("project conversation ids = %v (%v), want 2", ids, err)
	}

	// Deleting the project removes its conversations (ON DELETE CASCADE).
	if err := d.DeleteProject(ctx, projectID); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if got, err := d.GetConversation(id); err != nil || got != nil {
			t.Fatalf("conversation %d after project delete = %+v (%v), want gone", id, got, err)
		}
	}
}
