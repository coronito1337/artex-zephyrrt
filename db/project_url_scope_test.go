package db

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestProjectURLScopeAndCredentials(t *testing.T) {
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
		fmt.Sprintf("url scope %d", stamp), fmt.Sprintf("url-scope-%d", stamp)).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupExec(t, d, `DELETE FROM projects WHERE id=$1`, projectID) })

	task, err := d.CreateTaskWithOptions("url task", "url task goal", TaskCreateOptions{ProjectID: &projectID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })

	const rawURL = "https://App.Example.com:443/admin?x=1"
	const canonURL = "https://app.example.com/admin?x=1"
	if _, err := d.AddProjectScopeRule(ctx, &ProjectScopeRule{
		ProjectID: projectID, Kind: "url", Effect: "allow", Origin: "operator",
		Raw: rawURL, Reason: "exact web target",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.AddProjectScopeRule(ctx, &ProjectScopeRule{
		ProjectID: projectID, Kind: "url", Effect: "deny", Origin: "operator",
		Raw: rawURL, Reason: "deny wins",
	}); err != nil {
		t.Fatal(err)
	}

	allow, deny, err := d.TaskURLRules(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(allow) != 1 || allow[0] != canonURL {
		t.Fatalf("allow URL rules = %v, want [%s]", allow, canonURL)
	}
	if len(deny) != 1 || deny[0] != canonURL {
		t.Fatalf("deny URL rules = %v, want [%s]", deny, canonURL)
	}
	covered, err := d.ProjectScopeMatchesDeny(ctx, projectID, &ProjectScopeRule{
		ProjectID: projectID, Kind: "url", Effect: "allow", Value: canonURL,
	})
	if err != nil || !covered {
		t.Fatalf("same-URL deny coverage = %v (%v), want true", covered, err)
	}
	grants, err := d.TaskEgressGrants(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range grants {
		if g.Kind == "url" || g.Value == canonURL {
			t.Fatalf("URL scope leaked into host/CIDR egress grants: %+v", grants)
		}
	}

	cred, err := d.UpsertProjectCredential(ctx, projectID, ProjectCredentialInput{
		Domain: "app.example.com", Username: "tester", Password: "s3cr3t-demo", Note: "demo account",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cred.Password != "s3cr3t-demo" {
		t.Fatalf("upsert returned password %q", cred.Password)
	}
	var stored string
	if err := d.QueryRow(`SELECT password FROM project_credentials WHERE id=$1`, cred.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "s3cr3t-demo" {
		t.Fatal("project credential password is stored in plaintext")
	}
	list, err := d.ProjectCredentials(ctx, projectID)
	if err != nil || len(list) != 1 || list[0].Password != "s3cr3t-demo" {
		t.Fatalf("ProjectCredentials = %+v (%v)", list, err)
	}
	taskList, err := d.TaskProjectCredentials(ctx, task.ID)
	if err != nil || len(taskList) != 1 || taskList[0].Username != "tester" {
		t.Fatalf("TaskProjectCredentials = %+v (%v)", taskList, err)
	}
	if err := d.DeleteProjectCredential(ctx, projectID, cred.ID); err != nil {
		t.Fatal(err)
	}
}
