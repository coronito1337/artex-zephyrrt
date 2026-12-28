import {
  hasUnresolvedTaskTemplateTarget,
  resolveTemplateTarget,
  TASK_TEMPLATE_TARGET_TOKEN,
  templateUsesTarget,
} from "./task-templates.ts";
import assert from "node:assert/strict";
import test from "node:test";

test("detects templates that need a target", () => {
  assert.equal(templateUsesTarget({ description: "Assess {{target}}", goal: "no placeholder" }), true);
  assert.equal(templateUsesTarget({ description: "no placeholder", goal: "Assess {{target}}" }), true);
  assert.equal(templateUsesTarget({ description: "Assess app.example.com", goal: "Confirm impact" }), false);
});

test("replaces every target placeholder and trims the operator value", () => {
  const resolved = resolveTemplateTarget(
    {
      description: "Assess {{target}} and its {{target}} services.",
      goal: "Test {{target}}.",
    },
    "  app.example.com  ",
  );
  assert.deepEqual(resolved, {
    description: "Assess app.example.com and its app.example.com services.",
    goal: "Test app.example.com.",
  });
  assert.equal(hasUnresolvedTaskTemplateTarget(resolved), false);
  assert.equal(TASK_TEMPLATE_TARGET_TOKEN, "{{target}}");
});
