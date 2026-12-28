// UI text layer.
//
// The English source text is the key: t("System logs") returns "System logs".
// The call shape is kept so the console can be translated later by adding a
// dictionary here, and placeholders already use {name}: t("{count} lines", { count: 3 }).
//
// The console ships English only. Nothing is loaded at runtime, so t() is a pure
// function usable anywhere: components, module constants, toasts, non-React helpers.

export type Direction = "ltr" | "rtl";

/** BCP 47 tag for Intl / toLocaleString calls, e.g. date.toLocaleString(intlLocale). */
export const intlLocale = "en-US";

/** Active writing direction; Radix primitives read it through DirectionProvider. */
export const direction: Direction = "ltr";

if (typeof document !== "undefined") {
  document.documentElement.lang = "en";
  document.documentElement.dir = direction;
}

export type TVars = Record<string, string | number>;

export function t(key: string, vars?: TVars): string {
  if (!vars) return key;
  return key.replace(/\{(\w+)\}/g, (m, name: string) => (Object.hasOwn(vars, name) ? String(vars[name]) : m));
}
