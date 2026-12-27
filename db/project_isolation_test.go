package db

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// TestProjectIsolationUnderOneCompany is the core isolation contract: two
// projects under the same company are separate worlds. Reusing the same IP,
// URL, host and credentials in both projects must produce independent asset
// rows, and a task in one project must never see the other's assets, scope or
// egress grants. A project allow revoke takes effect immediately, and a project
// deny wins over an allow.
func TestProjectIsolationUnderOneCompany(t *testing.T) {
	d, assets, companies := testSetup(t)
	t.Cleanup(func() { d.Close() })

	stamp := time.Now().UnixNano()
	ip := fmt.Sprintf("198.18.%d.%d", (stamp>>8)%254+1, stamp%254+1)
	rootDomain := fmt.Sprintf("proj-isolation-%d.invalid", stamp)

	company, _, err := companies.UpsertCompany(fmt.Sprintf("isolation-company-%d", stamp), "")
	if err != nil {
		t.Fatal(err)
	}
	mkProject := func(name, slug string) int64 {
		t.Helper()
		var id int64
		if err := d.QueryRow(`
INSERT INTO projects(company_id, name, slug, engagement_mode, engagement_stage)
VALUES ($1,$2,$3,'grey_box','testing') RETURNING id`, company, name, slug).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	projectA := mkProject("Isolation A", fmt.Sprintf("isolation-a-%d", stamp))
	projectB := mkProject("Isolation B", fmt.Sprintf("isolation-b-%d", stamp))

	addAllow := func(projectID int64, kind, value string) {
		t.Helper()
		if _, err := d.AddProjectScopeRule(t.Context(), &ProjectScopeRule{
			ProjectID: projectID, Kind: kind, Effect: "allow", Origin: "operator",
			Raw: value, Reason: "isolation test",
		}); err != nil {
			t.Fatal(err)
		}
	}
	addAllow(projectA, "cidr", ip+"/32")
	addAllow(projectA, "domain", rootDomain)
	addAllow(projectB, "cidr", ip+"/32")
	addAllow(projectB, "domain", rootDomain)

	mkTask := func(projectID int64, name string) *Task {
		t.Helper()
		task, err := d.CreateTaskWithOptions(name, "goal", TaskCreateOptions{ProjectID: &projectID})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	taskA := mkTask(projectA, "isolation A")
	taskB := mkTask(projectB, "isolation B")

	t.Cleanup(func() {
		cleanupExec(t, d, `DELETE FROM assets WHERE project_id=ANY($1::bigint[])`, []int64{projectA, projectB})
		cleanupExec(t, d, `DELETE FROM tasks WHERE id=ANY($1::bigint[])`, []int64{taskA.ID, taskB.ID})
		cleanupExec(t, d, `DELETE FROM projects WHERE id=ANY($1::bigint[])`, []int64{projectA, projectB})
		cleanupExec(t, d, `DELETE FROM companies WHERE id=$1`, company)
	})

	// Same IP in both projects: each project gets its own row.
	ipA, err := assets.UpsertIP(UpsertIPReq{IP: ip, TaskID: taskA.ID})
	if err != nil {
		t.Fatal(err)
	}
	ipB, err := assets.UpsertIP(UpsertIPReq{IP: ip, TaskID: taskB.ID})
	if err != nil {
		t.Fatal(err)
	}
	if ipA == ipB {
		t.Fatalf("reusing an IP across projects shared asset row %d; projects must be isolated", ipA)
	}
	projectOf := func(id int64) int64 {
		t.Helper()
		var pid int64
		if err := d.QueryRow(`SELECT project_id FROM assets WHERE id=$1`, id).Scan(&pid); err != nil {
			t.Fatal(err)
		}
		return pid
	}
	if got := projectOf(ipA); got != projectA {
		t.Fatalf("task A IP project = %d, want %d", got, projectA)
	}
	if got := projectOf(ipB); got != projectB {
		t.Fatalf("task B IP project = %d, want %d", got, projectB)
	}

	oldURL := fmt.Sprintf("http://%s:18080/old-a-route", ip)
	oldSvc, err := assets.UpsertHTTPService(UpsertHTTPServiceReq{URL: oldURL, IP: ip, TaskID: taskA.ID})
	if err != nil {
		t.Fatal(err)
	}
	oldEndpoint, err := assets.UpsertEndpoint(UpsertEndpointReq{URL: oldURL, Method: "GET", IP: ip, TaskID: taskA.ID})
	if err != nil {
		t.Fatal(err)
	}
	sharedURL := fmt.Sprintf("http://%s:18080/shared-cred-route", ip)
	sharedA, err := assets.UpsertHTTPService(UpsertHTTPServiceReq{
		URL: sharedURL, IP: ip, TaskID: taskA.ID,
		Auth: []map[string]any{{"type": "bearer", "token": "project-a-credential"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sharedB, err := assets.UpsertHTTPService(UpsertHTTPServiceReq{URL: sharedURL, IP: ip, TaskID: taskB.ID})
	if err != nil {
		t.Fatal(err)
	}
	if sharedA == sharedB {
		t.Fatalf("same URL across projects shared service row %d", sharedA)
	}
	gotSharedB, err := assets.GetByIDsInScope(taskB.ID, []int64{sharedB})
	if err != nil {
		t.Fatal(err)
	}
	if len(gotSharedB) != 1 {
		t.Fatalf("task B could not read its own service: %+v", gotSharedB)
	}
	authJSON, _ := json.Marshal(gotSharedB[0].Auth)
	if len(authJSON) > 2 && string(authJSON) != "null" && string(authJSON) != "[]" {
		t.Fatalf("project A credentials leaked into project B service: %s", authJSON)
	}

	// A task only sees its own project's assets, even for the identical IP/URL.
	for _, tc := range []struct {
		name   string
		taskID int64
		own    []int64
		other  []int64
	}{
		{"A", taskA.ID, []int64{ipA, oldSvc, oldEndpoint, sharedA}, []int64{ipB, sharedB}},
		{"B", taskB.ID, []int64{ipB, sharedB}, []int64{ipA, oldSvc, oldEndpoint, sharedA}},
	} {
		got, err := assets.QueryDSLInScope("ip=="+ip, "", tc.taskID, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[int64]bool{}
		for _, a := range got {
			seen[a.ID] = true
		}
		for _, id := range tc.own {
			if !seen[id] {
				t.Errorf("task %s did not see its own asset %d", tc.name, id)
			}
		}
		for _, id := range tc.other {
			if seen[id] {
				t.Errorf("task %s saw the other project's asset %d", tc.name, id)
			}
		}
	}

	// Project filter vs company grouping: two rows under the company, one per project.
	total, err := assets.CountByCompany(company, "ip")
	if err != nil {
		t.Fatal(err)
	}
	if total < 2 {
		t.Fatalf("company filter counted %d IP assets, want both projects' rows", total)
	}
	countA, err := assets.CountByProject(projectA, "ip")
	if err != nil || countA != 1 {
		t.Fatalf("project A IP count = %d (%v), want 1", countA, err)
	}
	countB, err := assets.CountByProject(projectB, "ip")
	if err != nil || countB != 1 {
		t.Fatalf("project B IP count = %d (%v), want 1", countB, err)
	}

	// Egress grants are per task and come from the task's own project only.
	grantsA, err := d.TaskEgressGrants(taskA.ID)
	if err != nil {
		t.Fatal(err)
	}
	grantsB, err := d.TaskEgressGrants(taskB.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(grantsA) == 0 || len(grantsB) == 0 {
		t.Fatalf("expected each project's allow rules as grants, got A=%v B=%v", grantsA, grantsB)
	}

	// Deny wins inside its own project and does not touch the other project.
	if _, err := d.AddProjectScopeRule(t.Context(), &ProjectScopeRule{
		ProjectID: projectA, Kind: "cidr", Effect: "deny", Origin: "operator",
		Raw: ip + "/32", Reason: "deny wins",
	}); err != nil {
		t.Fatal(err)
	}
	var denyStored bool
	if err := d.QueryRow(`SELECT EXISTS(SELECT 1 FROM project_scope WHERE project_id=$1 AND effect='deny' AND net=$2::cidr)`,
		projectA, ip+"/32").Scan(&denyStored); err != nil {
		t.Fatal(err)
	}
	if !denyStored {
		t.Fatal("project deny rule was not stored: allow and deny for the same value must coexist")
	}
	grantsA, err = d.TaskEgressGrants(taskA.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range grantsA {
		if g.Kind == "cidr" && (g.Value == ip || g.Value == ip+"/32") {
			t.Fatalf("project A deny did not remove the covered allow: %+v", grantsA)
		}
	}
	grantsB, err = d.TaskEgressGrants(taskB.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(grantsB) == 0 {
		t.Fatalf("project A deny removed project B's grants: %+v", grantsB)
	}

	// Revoking a project allow is immediate for every task in that project.
	rules, err := d.ListProjectScope(t.Context(), projectB)
	if err != nil {
		t.Fatal(err)
	}
	var cidrRule int64
	for _, r := range rules {
		if r.Effect == "allow" && r.Kind == "cidr" {
			cidrRule = r.ID
		}
	}
	if cidrRule == 0 {
		t.Fatal("project B CIDR allow rule not found")
	}
	if err := d.DeleteProjectScopeRule(t.Context(), projectB, cidrRule); err != nil {
		t.Fatal(err)
	}
	grantsB, err = d.TaskEgressGrants(taskB.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range grantsB {
		if g.Kind == "cidr" && g.Value == ip {
			t.Fatalf("revoked project allow still grants egress: %+v", grantsB)
		}
	}
}
