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
	if _, err := parseIntakeDraft(`{"task":{"name":"x"}}`); err == nil {
		t.Fatal("draft without a goal was accepted")
	}
	if _, err := parseIntakeDraft("not json"); err == nil {
		t.Fatal("non-JSON output was accepted")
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
