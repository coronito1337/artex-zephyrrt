package notify

import "testing"

func TestMatchProjectAndTaskIssueScope(t *testing.T) {
	finding := Snapshot{Kind: EventFindingCreated, ProjectID: 7, TaskID: 3, Severity: "high"}
	if Match(Filter{ProjectIDs: []int64{8}}, finding) {
		t.Fatal("finding from another project matched")
	}
	if !Match(Filter{ProjectIDs: []int64{7, 8}}, finding) {
		t.Fatal("finding in a selected project did not match")
	}
	issue := Snapshot{Kind: EventTaskIssue, ProjectID: 7, TaskID: 3, IssueKind: "failed"}
	if Match(Filter{OnTaskIssues: false}, issue) {
		t.Fatal("task issue matched without opting in")
	}
	if !Match(Filter{OnTaskIssues: true}, issue) {
		t.Fatal("task issue did not match when enabled")
	}
	if Match(Filter{OnTaskIssues: true, ProjectIDs: []int64{8}}, issue) {
		t.Fatal("task issue from another project matched")
	}
	if !Match(Filter{OnTaskIssues: true, MinSeverity: "critical"}, issue) {
		t.Fatal("task issue with no severity was stopped by a severity threshold")
	}
}

func TestTaskIssueRendering(t *testing.T) {
	item := Item{
		Kind:       EventTaskIssue,
		TaskID:     12,
		Name:       "Northwind review",
		IssueLabel: "Timed out",
		VulnClass:  "Timed out",
		Summary:    "Project: Intake · task timed out",
	}
	if got := item.Title(); got != "Task #12 · Northwind review" {
		t.Fatalf("title = %q", got)
	}
	msg := Message{Kind: EventTaskIssue, Items: []Item{item}, Limits: &Limits{}}
	if got := markdownTitle(msg); got != "Task issue · Task #12 · Northwind review" {
		t.Fatalf("markdown title = %q", got)
	}
	msg.Batch = true
	if got := digestTitle(msg, msg.Items, 1); got != "Task issue digest · 1 total (Task #12)" {
		t.Fatalf("digest title = %q", got)
	}
	line := digestLine(item, 1, Limits{})
	if line != "1. Task #12 · Northwind review · Timed out — Project: Intake · task timed out" {
		t.Fatalf("digest line = %q", line)
	}
}
