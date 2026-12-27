import { ThemeBootScript } from "../../scripts/theme-boot.tsx";
import { readPreferenceAttribute } from "./layout-utils.ts";
import { PREFERENCE_DEFAULTS } from "./preferences-config.ts";
import assert from "node:assert/strict";
import test from "node:test";
import { runInNewContext } from "node:vm";

function runBoot(cookie = "") {
  const attributes = new Map();
  const classes = new Set();
  const documentElement = {
    classList: {
      toggle: (name, value) => (value ? classes.add(name) : classes.delete(name)),
    },
    style: {},
    setAttribute: (name, value) => attributes.set(name, value),
  };
  runInNewContext(ThemeBootScript().props.dangerouslySetInnerHTML.__html, {
    document: { documentElement, cookie },
    console,
  });
  return { attributes, classes, documentElement };
}

test("boot defaults to dark when no theme is saved", () => {
  const { attributes, classes, documentElement } = runBoot("");
  assert.equal(PREFERENCE_DEFAULTS.theme_mode, "dark");
  assert.equal(attributes.get("data-theme-mode"), "dark");
  assert.equal(classes.has("dark"), true);
  assert.equal(documentElement.style.colorScheme, "dark");
});

test("a saved light theme boots light and legacy layout/font cookies are ignored", () => {
  const { attributes, classes, documentElement } = runBoot("theme_mode=light; font=%; content_layout=centered");
  assert.equal(attributes.get("data-theme-mode"), "light");
  assert.equal(classes.has("dark"), false);
  assert.equal(documentElement.style.colorScheme, "light");
  assert.equal(attributes.has("data-font"), false);
  assert.equal(attributes.has("data-content-layout"), false);
});

test("unknown saved themes fall back to dark", () => {
  for (const cookie of ["theme_mode=system", "theme_mode=neon", "theme_mode="]) {
    const { attributes, classes } = runBoot(cookie);
    assert.equal(attributes.get("data-theme-mode"), "dark");
    assert.equal(classes.has("dark"), true);
  }
});

test("retired and missing preferences restore the fallback in the DOM", () => {
  for (const raw of [null, "", "retired"]) {
    const attributes = new Map([["data-theme-mode", raw]]);
    const root = {
      getAttribute: (name) => attributes.get(name) ?? null,
      setAttribute: (name, value) => attributes.set(name, value),
    };
    const mode = readPreferenceAttribute(root, "data-theme-mode", ["dark", "light"], "dark");
    assert.equal(mode, "dark");
    assert.equal(attributes.get("data-theme-mode"), "dark");
  }
});

test("valid persisted choices take precedence without rewriting the DOM", () => {
  const root = { getAttribute: () => "light", setAttribute: () => assert.fail("unexpected write") };
  assert.equal(readPreferenceAttribute(root, "data-theme-mode", ["dark", "light"], "dark"), "light");
});
