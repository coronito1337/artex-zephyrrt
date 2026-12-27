import { t } from "@/i18n";

export const THEME_MODE_OPTIONS = [
  { label: t("Dark"), value: "dark" },
  { label: t("Light"), value: "light" },
] as const;

export const THEME_MODE_VALUES = THEME_MODE_OPTIONS.map((o) => o.value);
export type ThemeMode = (typeof THEME_MODE_VALUES)[number];
export type ResolvedThemeMode = ThemeMode;
