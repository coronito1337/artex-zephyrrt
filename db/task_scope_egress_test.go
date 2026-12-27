package db

import (
	"strings"
	"testing"
)

// TestTaskEgressGrants checks the gate-facing view of a task's approved
// egress: the task's own operator-approved unexpanded rows plus the task
// project's live approved allow rules, normalized as the sandbox proxy builds
// them. Unapproved and expanded rows grant nothing, and project deny rules
// subtract anything they cover.
func TestTaskEgressGrants(t *testing.T) {
	dsn := scratchDSN(t, "egress_grants")
	d, err := Open(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer d.Close()
	var projectID, expID, taskID int64
	if err := d.QueryRow(`INSERT INTO projects(name, slug, engagement_mode, engagement_stage)
		VALUES ('Grant Project','grant-project','grey_box','testing') RETURNING id`).Scan(&projectID); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	if err := d.QueryRow(`INSERT INTO explorations(goal) VALUES ('grant fixture') RETURNING id`).Scan(&expID); err != nil {
		t.Fatalf("insert exploration: %v", err)
	}
	if err := d.QueryRow(`INSERT INTO tasks(name, description, goal, exploration_id, project_id)
		VALUES ('grants', 'grants', 'grants', $1, $2) RETURNING id`, expID, projectID).Scan(&taskID); err != nil {
		t.Fatalf("insert task: %v", err)
	}
	if _, err := d.AddProjectScopeRule(t.Context(), &ProjectScopeRule{
		ProjectID: projectID, Kind: "domain", Effect: "allow", Origin: "operator",
		Raw: "lab.test", Reason: "test",
	}); err != nil {
		t.Fatalf("project allow domain: %v", err)
	}
	if _, err := d.AddProjectScopeRule(t.Context(), &ProjectScopeRule{
		ProjectID: projectID, Kind: "cidr", Effect: "allow", Origin: "operator",
		Raw: "198.51.100.0/24", Reason: "test",
	}); err != nil {
		t.Fatalf("project allow cidr: %v", err)
	}
	seeds := []struct {
		stmt string
		args []any
	}{
		{`INSERT INTO task_scope(task_id, kind, net, source, approved_by_operator) VALUES ($1, 'ip', '192.0.2.5/32', 'manual', true)`, []any{taskID}},
		{`INSERT INTO task_scope(task_id, kind, domain, source, approved_by_operator) VALUES ($1, 'root_domain', 'unapproved.test', 'agent', false)`, []any{taskID}},
		{`INSERT INTO task_scope(task_id, kind, domain, source, approved_by_operator, expanded) VALUES ($1, 'subdomain', 'expanded.test', 'manual', true, true)`, []any{taskID}},
	}
	for _, s := range seeds {
		if _, err := d.Exec(s.stmt, s.args...); err != nil {
			t.Fatalf("seed (%s): %v", s.stmt, err)
		}
	}
	grants, err := d.TaskEgressGrants(taskID)
	if err != nil {
		t.Fatalf("TaskEgressGrants: %v", err)
	}
	byKind := map[string]map[string]bool{}
	for _, g := range grants {
		if byKind[g.Kind] == nil {
			byKind[g.Kind] = map[string]bool{}
		}
		byKind[g.Kind][g.Value] = true
	}
	if !byKind["domain"]["lab.test"] {
		t.Errorf("domains %v, want lab.test", byKind["domain"])
	}
	for _, bad := range []string{"unapproved.test", "expanded.test"} {
		if byKind["domain"][bad] {
			t.Errorf("domains %v, must not hold %s", byKind["domain"], bad)
		}
	}
	cidrOK := false
	for v := range byKind["cidr"] {
		if strings.HasPrefix(v, "192.0.2.5") {
			cidrOK = true
		}
	}
	if !cidrOK {
		t.Errorf("cidrs %v, want the approved 192.0.2.5", byKind["cidr"])
	}
	if !byKind["cidr"]["198.51.100.0/24"] {
		t.Errorf("cidrs %v, want the project's 198.51.100.0/24", byKind["cidr"])
	}
	if got, err := d.TaskEgressGrants(0); err != nil || got != nil {
		t.Errorf("TaskEgressGrants(0) = %v, %v, want nil, nil", got, err)
	}
}
