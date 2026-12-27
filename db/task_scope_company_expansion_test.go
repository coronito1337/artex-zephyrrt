package db

import (
	"fmt"
	"testing"
	"time"
)

// A host the agent adds under a domain already allowed by the task's project is
// not a scope expansion: the project's live allow rules cover it. A host outside
// the project scope is an expansion and stays a coverage-only proposal.
func TestAddAgentScopeUnderProjectScopeIsNotExpansion(t *testing.T) {
	d, assets, _ := testSetup(t)
	t.Cleanup(func() { d.Close() })

	stamp := time.Now().UnixNano()
	root := fmt.Sprintf("acme%d.com", stamp)
	var projectID int64
	if err := d.QueryRow(`
INSERT INTO projects(name, slug, engagement_mode, engagement_stage)
VALUES ($1,$2,'grey_box','testing') RETURNING id`,
		fmt.Sprintf("agent scope %d", stamp), fmt.Sprintf("agent-scope-%d", stamp)).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupExec(t, d, `DELETE FROM projects WHERE id=$1`, projectID) })

	if _, err := d.AddProjectScopeRule(t.Context(), &ProjectScopeRule{
		ProjectID: projectID, Kind: "domain", Effect: "allow", Origin: "operator",
		Raw: root, Reason: "declared project scope",
	}); err != nil {
		t.Fatal(err)
	}

	task, err := d.CreateTaskWithOptions("project scope", "goal", TaskCreateOptions{ProjectID: &projectID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupErr(t, "task", d.DeleteTask(task.ID)) })

	for _, c := range []struct{ kind, value string }{
		{"subdomain", "api." + root},
		{"root_domain", root},
	} {
		ts, err := assets.AddAgentScope(task.ID, c.kind, c.value, "agent", "agent")
		if err != nil {
			t.Fatalf("%s %s: %v", c.kind, c.value, err)
		}
		if ts.Expanded {
			t.Errorf("%s %s: expanded=true, want false (covered by project scope %s)", c.kind, c.value, root)
		}
	}

	outside := fmt.Sprintf("other%d.com", stamp)
	ts, err := assets.AddAgentScope(task.ID, "root_domain", outside, "agent", "agent")
	if err != nil {
		t.Fatal(err)
	}
	if !ts.Expanded {
		t.Errorf("root_domain %s: expanded=false, want true (outside the project scope)", outside)
	}
}
