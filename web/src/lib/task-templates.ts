import type { TaskTemplate } from "@/lib/types";

/** Placeholder used by shipped templates for the operator-supplied target or scope. */
export const TASK_TEMPLATE_TARGET_TOKEN = "{{target}}";

/** True when applying the template needs a target before its content is usable. */
export function templateUsesTarget(template: Pick<TaskTemplate, "description" | "goal">): boolean {
  return (
    template.description.includes(TASK_TEMPLATE_TARGET_TOKEN) || template.goal.includes(TASK_TEMPLATE_TARGET_TOKEN)
  );
}

/** Replace every target placeholder; the caller is responsible for requiring a non-empty value. */
export function resolveTemplateTarget(
  template: Pick<TaskTemplate, "description" | "goal">,
  target: string,
): Pick<TaskTemplate, "description" | "goal"> {
  const value = target.trim();
  return {
    description: template.description.split(TASK_TEMPLATE_TARGET_TOKEN).join(value),
    goal: template.goal.split(TASK_TEMPLATE_TARGET_TOKEN).join(value),
  };
}

/** True when content still contains an unresolved placeholder, for the pre-create guard. */
export function hasUnresolvedTaskTemplateTarget(content: Pick<TaskTemplate, "description" | "goal">): boolean {
  return templateUsesTarget(content);
}
