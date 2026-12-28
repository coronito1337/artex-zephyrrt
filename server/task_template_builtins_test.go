package server

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Autumn-27/artex/db"
)

func TestBuiltinTaskTemplatesAreUsable(t *testing.T) {
	if len(builtinTaskTemplates) != 6 {
		t.Fatalf("builtin template count = %d, want 6", len(builtinTaskTemplates))
	}
	wantNames := []string{
		"External perimeter",
		"Internal perimeter",
		"Web applications",
		"API",
		"Web + API",
		"Infrastructure",
	}
	seenKeys := map[string]bool{}
	seenUIDs := map[string]bool{}
	for i, template := range builtinTaskTemplates {
		if template.Name != wantNames[i] {
			t.Errorf("template %d name = %q, want %q", i, template.Name, wantNames[i])
		}
		if !template.Builtin {
			t.Errorf("%q is not marked builtin", template.Name)
		}
		if template.Key == "" || seenKeys[template.Key] {
			t.Errorf("%q has a missing or duplicate key %q", template.Name, template.Key)
		}
		seenKeys[template.Key] = true
		if want := "builtin:" + template.Key; template.UID != want {
			t.Errorf("%q uid = %q, want %q", template.Name, template.UID, want)
		}
		if seenUIDs[template.UID] {
			t.Errorf("duplicate uid %q", template.UID)
		}
		seenUIDs[template.UID] = true
		if template.ID != 0 {
			t.Errorf("%q has a database id %d", template.Name, template.ID)
		}
		if strings.TrimSpace(template.Description) == "" || strings.TrimSpace(template.Goal) == "" {
			t.Errorf("%q has an empty description or goal", template.Name)
		}
		if utf8.RuneCountInString(template.Description) > db.MaxTaskTemplateTextRunes {
			t.Errorf("%q description exceeds the limit", template.Name)
		}
		if utf8.RuneCountInString(template.Goal) > db.MaxTaskTemplateTextRunes {
			t.Errorf("%q goal exceeds the limit", template.Name)
		}
		for field, value := range map[string]string{"description": template.Description, "goal": template.Goal} {
			if !strings.Contains(value, "{{target}}") {
				t.Errorf("%q %s has no target placeholder", template.Name, field)
			}
			if strings.Contains(strings.ReplaceAll(value, "{{target}}", ""), "{{") {
				t.Errorf("%q %s has another unresolved placeholder", template.Name, field)
			}
		}
		resolved := strings.ReplaceAll(template.Goal, "{{target}}", "app.example.com")
		if err := goalGateCheck(resolved); err != nil {
			t.Errorf("%q goal does not pass the target gate after substitution: %v", template.Name, err)
		}
	}
}
