package db

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestCreatePausedTaskAndProjectIntakeRun(t *testing.T) {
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
		fmt.Sprintf("intake %d", stamp), fmt.Sprintf("intake-%d", stamp)).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupExec(t, d, `DELETE FROM projects WHERE id=$1`, projectID) })

	run, err := d.CreateProjectIntakeRun(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "uploading" || run.TaskID != nil {
		t.Fatalf("run = %+v (a task must not exist before the draft is ready)", run)
	}
	if _, err := d.CreateProjectIntakeRun(ctx, projectID); err == nil {
		t.Fatal("a second active intake run was accepted")
	}
	file, err := d.AddProjectIntakeFile(ctx, run.ID, "docs/scope.md", `/tmp/scope.md`, 12, "abc", "text/markdown")
	if err != nil || file.RelPath != "docs/scope.md" {
		t.Fatalf("file = %+v (%v)", file, err)
	}
	// Re-uploading the same relative path replaces the row instead of failing.
	again, err := d.AddProjectIntakeFile(ctx, run.ID, "docs/scope.md", `/tmp/scope2.md`, 34, "def", "text/markdown")
	if err != nil || again.ID != file.ID || again.Size != 34 {
		t.Fatalf("re-uploaded file = %+v (%v)", again, err)
	}
	if files, err := d.ListProjectIntakeFiles(ctx, run.ID); err != nil || len(files) != 1 {
		t.Fatalf("files after re-upload = %+v (%v)", files, err)
	}

	task, err := d.CreateTaskWithOptions("generated description", "generated goal", TaskCreateOptions{
		Name: "Intake: demo", ProjectID: &projectID, CreatePaused: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })
	if !task.Paused || task.Status != "paused" {
		t.Fatalf("task = paused:%v status:%q, want paused", task.Paused, task.Status)
	}
	if n, err := d.CountProjectTasks(ctx, projectID); err != nil || n != 1 {
		t.Fatalf("CountProjectTasks = %d (%v), want 1", n, err)
	}
	if got, err := d.GetTask(task.ID); err != nil || got.Name != "Intake: demo" || got.Goal != "generated goal" || !got.Paused {
		t.Fatalf("task = %+v (%v)", got, err)
	}

	if err := d.SetProjectIntakeReady(ctx, run.ID, task.ID, []byte(`{"task":{"goal":"demo"}}`)); err != nil {
		t.Fatal(err)
	}
	latest, err := d.LatestProjectIntakeRun(ctx, projectID)
	if err != nil || latest == nil || latest.Status != "ready" || latest.TaskID == nil || *latest.TaskID != task.ID {
		t.Fatalf("latest = %+v (%v)", latest, err)
	}
	if err := d.ClearProjectIntakeTask(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	if cleared, err := d.GetProjectIntakeRun(ctx, projectID, run.ID); err != nil || cleared.TaskID != nil {
		t.Fatalf("cleared run = %+v (%v)", cleared, err)
	}
}

func TestProjectCredentialProposalsApproval(t *testing.T) {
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
		fmt.Sprintf("cred proposal %d", stamp), fmt.Sprintf("cred-proposal-%d", stamp)).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupExec(t, d, `DELETE FROM projects WHERE id=$1`, projectID) })

	pending, err := d.UpsertProjectCredential(ctx, projectID, ProjectCredentialInput{
		Domain: "app.example.test", Username: "intake-user", Password: "secret", Source: "intake", Note: "from docs",
	})
	if err != nil {
		t.Fatal(err)
	}
	if pending.Status != "pending" {
		t.Fatalf("intake credential status = %q, want pending", pending.Status)
	}
	approved, err := d.ProjectCredentials(ctx, projectID)
	if err != nil || len(approved) != 0 {
		t.Fatalf("approved credentials before approval = %+v (%v)", approved, err)
	}
	proposals, err := d.ProjectCredentialProposals(ctx, projectID)
	if err != nil || len(proposals) != 1 || proposals[0].Password != "secret" {
		t.Fatalf("proposals = %+v (%v)", proposals, err)
	}
	if err := d.ApproveProjectCredential(ctx, projectID, pending.ID); err != nil {
		t.Fatal(err)
	}
	approved, err = d.ProjectCredentials(ctx, projectID)
	if err != nil || len(approved) != 1 || approved[0].Status != "approved" {
		t.Fatalf("approved credentials = %+v (%v)", approved, err)
	}
	var raw string
	if err := d.QueryRow(`SELECT password FROM project_credentials WHERE id=$1`, pending.ID).Scan(&raw); err != nil || raw == "secret" {
		t.Fatalf("stored password = %q (%v), want ciphertext", raw, err)
	}

	// A later intake proposal for the same account must not overwrite an
	// approved secret or downgrade it back to pending.
	if _, err := d.UpsertProjectCredential(ctx, projectID, ProjectCredentialInput{
		Domain: "app.example.test", Username: "intake-user", Password: "attacker-supplied", Source: "intake", Status: "pending",
	}); err != nil {
		t.Fatal(err)
	}
	approved, err = d.ProjectCredentials(ctx, projectID)
	if err != nil || len(approved) != 1 || approved[0].Password != "secret" || approved[0].Status != "approved" {
		t.Fatalf("approved credential after intake collision = %+v (%v)", approved, err)
	}
	if proposals, err := d.ProjectCredentialProposals(ctx, projectID); err != nil || len(proposals) != 0 {
		t.Fatalf("pending proposals after approval = %+v (%v)", proposals, err)
	}
}
