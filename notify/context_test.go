package notify

import (
	"strings"
	"testing"
)

func TestTelegramFindingShowsTaskAndProjectContext(t *testing.T) {
	it := Item{
		Kind:      EventFindingCreated,
		FindingID: 9,
		TaskID:    39,
		Project:   "Acme",
		Name:      "SQLi in login",
		VulnClass: "SQL Injection",
		Severity:  "high",
		Summary:   "Boolean-based injection",
		Assets:    []string{"shop.example.test"},
	}
	msg := Message{Kind: EventFindingCreated, Items: []Item{it}, Limits: &Limits{}}
	text, kept := telegramHTML(msg)
	if kept != 1 {
		t.Fatalf("kept = %d, want 1", kept)
	}
	for _, want := range []string{"Task #39", "Project Acme"} {
		if !strings.Contains(text, want) {
			t.Fatalf("telegram body missing %q:\n%s", want, text)
		}
	}
	line := digestLine(it, 1, Limits{})
	if !strings.Contains(line, "Task #39") || !strings.Contains(line, "Project Acme") {
		t.Fatalf("digest line missing task/project context: %q", line)
	}
}

func TestTelegramDigestTitleNamesSharedTaskOnce(t *testing.T) {
	items := []Item{
		{Kind: EventFindingCreated, FindingID: 1, TaskID: 39, Project: "Acme", Name: "A", Severity: "high"},
		{Kind: EventFindingCreated, FindingID: 2, TaskID: 39, Project: "Acme", Name: "B", Severity: "low"},
	}
	msg := Message{Kind: EventFindingCreated, Items: items, Batch: true}
	title := digestTitle(msg, msg.Items, len(items))
	if !strings.Contains(title, "Task #39") || !strings.Contains(title, "Project Acme") {
		t.Fatalf("digest title missing shared context: %q", title)
	}
	// A mixed batch must not claim one task for everything.
	items[1].TaskID = 40
	if got := digestTitle(msg, msg.Items, len(items)); strings.Contains(got, "Task #") {
		t.Fatalf("mixed batch must not name a single task: %q", got)
	}
}

func TestItemTaskProjectSuffixEmptyWhenUnknown(t *testing.T) {
	if got := itemTaskProjectSuffix(Item{}); got != "" {
		t.Fatalf("suffix = %q, want empty", got)
	}
	if got := itemTaskProjectSuffix(Item{TaskID: 7}); got != "Task #7" {
		t.Fatalf("suffix = %q, want Task #7", got)
	}
	if got := itemTaskProjectSuffix(Item{Project: "P"}); got != "Project P" {
		t.Fatalf("suffix = %q, want Project P", got)
	}
}
