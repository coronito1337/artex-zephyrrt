package server

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestParseIntakeDraftFencedJSON(t *testing.T) {
	raw := "```json\n" + `{
  "task":{"name":"Acme web","description":"Test the portal","goal":"Test the Acme portal for access control issues and stop after evidence."},
  "template":{"uid":"builtin:web-application","target":"acme.example","reason":"browser app","confidence":"high"},
  "scope":[{"kind":"url","value":"https://acme.example/login","reason":"explicit","evidence":"scope.md"}],
  "credentials":[],
  "documentation":"# notes",
  "exclusions":["payments"],
  "contacts":[],
  "open_questions":[]
}` + "\n```"
	d, err := parseIntakeDraft(raw)
	if err != nil {
		t.Fatal(err)
	}
	if d.Task.Name != "Acme web" || len(d.Scope) != 1 || d.Scope[0].Kind != "url" || d.Documentation != "# notes" {
		t.Fatalf("draft = %+v", d)
	}
	if d.Template == nil || d.Template.UID != "builtin:web-application" || d.Template.Confidence != "high" {
		t.Fatalf("template choice = %+v", d.Template)
	}
	if _, err := parseIntakeDraft(`{"task":{"name":"x"}}`); err == nil {
		t.Fatal("draft without a goal was accepted")
	}
	if _, err := parseIntakeDraft("not json"); err == nil {
		t.Fatal("non-JSON output was accepted")
	}
}

func TestIntakeBuiltinTemplateSelection(t *testing.T) {
	catalog := intakeBuiltinTemplateCatalog()
	for _, template := range builtinTaskTemplates {
		if !strings.Contains(catalog, template.UID) || !strings.Contains(catalog, template.Name) {
			t.Errorf("catalog is missing %s / %s", template.UID, template.Name)
		}
	}

	var d intakeDraft
	d.Task.Name = "Acme portal"
	d.Task.Description = "The portal exposes a customer login and a JSON API."
	d.Task.Goal = "Confirm whether a customer can read another customer's invoices."
	d.Template = &intakeTemplateChoice{
		UID:        "builtin:web-api",
		Target:     "  app.acme.example  ",
		Reason:     "The documents describe a browser app backed by an API.",
		Confidence: "HIGH",
	}
	applyIntakeTemplate(&d)
	if d.Template == nil || !d.Template.Applied || d.Template.Name != "Web + API" || d.Template.Target != "app.acme.example" {
		t.Fatalf("template choice was not applied: %+v", d.Template)
	}
	if d.Template.Confidence != "high" {
		t.Fatalf("confidence = %q, want high", d.Template.Confidence)
	}
	if !strings.Contains(d.Task.Description, "Authorized combined web and API assessment of app.acme.example") ||
		!strings.Contains(d.Task.Description, "Project-specific context from intake:") {
		t.Fatalf("description was not composed from the template: %q", d.Task.Description)
	}
	if !strings.Contains(d.Task.Goal, "app.acme.example") ||
		!strings.Contains(d.Task.Goal, "Project-specific success criteria from intake:") {
		t.Fatalf("goal was not composed from the template: %q", d.Task.Goal)
	}

	for name, change := range map[string]func(*intakeDraft){
		"unknown uid": func(d *intakeDraft) { d.Template.UID = "builtin:does-not-exist" },
		"no target":   func(d *intakeDraft) { d.Template.Target = " " },
	} {
		t.Run(name, func(t *testing.T) {
			fallback := intakeDraft{}
			fallback.Task.Description = "fallback description"
			fallback.Task.Goal = "fallback goal"
			fallback.Template = &intakeTemplateChoice{UID: "builtin:api", Target: "api.acme.example"}
			change(&fallback)
			applyIntakeTemplate(&fallback)
			if fallback.Template != nil {
				t.Fatalf("invalid choice was kept: %+v", fallback.Template)
			}
			if fallback.Task.Description != "fallback description" || fallback.Task.Goal != "fallback goal" {
				t.Fatalf("fallback draft changed: %+v", fallback.Task)
			}
		})
	}
}

func TestExtractIntakeTextAndDOCX(t *testing.T) {
	dir := t.TempDir()
	txt := filepath.Join(dir, "scope.txt")
	if err := os.WriteFile(txt, []byte("hello intake"), 0o600); err != nil {
		t.Fatal(err)
	}
	text, ok, err := extractIntakeFile(txt, "docs/scope.txt")
	if err != nil || !ok || text != "hello intake" {
		t.Fatalf("txt = %q ok=%v err=%v", text, ok, err)
	}

	docx := filepath.Join(dir, "brief.docx")
	f, err := os.Create(docx)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(`<?xml version="1.0"?><w:document xmlns:w="x"><w:body><w:p><w:r><w:t>Acme portal</w:t></w:r></w:p><w:p><w:r><w:t>Scope: acme.example</w:t></w:r></w:p></w:body></w:document>`))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	text, ok, err = extractIntakeFile(docx, "docs/brief.docx")
	if err != nil || !ok || !containsAll(text, "Acme portal", "Scope: acme.example") {
		t.Fatalf("docx = %q ok=%v err=%v", text, ok, err)
	}

	bin := filepath.Join(dir, "tool.exe")
	if err := os.WriteFile(bin, []byte("MZ"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := extractIntakeFile(bin, "tool.exe"); ok || err != nil {
		t.Fatalf("exe extraction = ok:%v err:%v, want skipped", ok, err)
	}
}

func TestSafeIntakePathRejectsTraversal(t *testing.T) {
	for _, raw := range []string{"../etc/passwd", "docs/../../x", "/abs", "docs/.hidden", "", "a//b", "docs/..", "docs\\..\\x"} {
		if got, err := safeIntakePath(raw); err == nil {
			t.Errorf("safeIntakePath(%q) = %q, want an error", raw, got)
		}
	}
	got, err := safeIntakePath(`docs\scope.md`)
	if err != nil || got != "docs/scope.md" {
		t.Fatalf("safeIntakePath(docs\\scope.md) = %q (%v)", got, err)
	}
}

func TestTruncateIntakeTextKeepsRunesWhole(t *testing.T) {
	text := "abcdéfg"
	got := truncateIntakeText(text, 5) // cut inside the two-byte é
	if got != "abcd" || !utf8.ValidString(got) {
		t.Fatalf("truncateIntakeText = %q", got)
	}
	if got := truncateIntakeText("short", 50); got != "short" {
		t.Fatalf("short text changed: %q", got)
	}
}

func TestValidIntakeURL(t *testing.T) {
	for _, raw := range []string{"https://shop.example.test/login", "http://10.0.0.1:8080/a?b=c"} {
		if !validIntakeURL(raw) {
			t.Errorf("validIntakeURL(%q) = false, want true", raw)
		}
	}
	for _, raw := range []string{"javascript:alert(1)", "file:///etc/passwd", "ftp://example.test/x", "example.test", "", "https://"} {
		if validIntakeURL(raw) {
			t.Errorf("validIntakeURL(%q) = true, want false", raw)
		}
	}
}

func TestComposeIntakeDocumentationKeepsLists(t *testing.T) {
	var d intakeDraft
	d.Documentation = "# Brief"
	d.Exclusions = []string{"payments", " "}
	d.Contacts = []string{"security@example.test"}
	d.OpenQuestions = []string{"Is the staging account active?"}
	doc := composeIntakeDocumentation(d)
	if !containsAll(doc, "# Brief", "payments", "security@example.test", "Is the staging account active?") {
		t.Fatalf("doc = %q", doc)
	}
	if strings.Contains(doc, "-  \n") {
		t.Fatalf("blank list item kept: %q", doc)
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}
