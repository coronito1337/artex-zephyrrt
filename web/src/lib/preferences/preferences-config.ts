import type { ThemeMode } from "./theme";

export type PreferenceValueMap = {
  theme_mode: ThemeMode;
};

export type PreferenceKey = keyof PreferenceValueMap;

/** Dark by default; the light theme is a single toggle away. */
export const PREFERENCE_DEFAULTS: PreferenceValueMap = {
  theme_mode: "dark",
};

export const PREFERENCE_PERSISTENCE: Record<PreferenceKey, "client-cookie"> = {
  theme_mode: "client-cookie",
};
