"use client";

import { setClientCookie } from "../cookie.client";
import type { PreferenceKey } from "./preferences-config";

/** Static export has no Node server: every persisted preference is a browser cookie. */
export async function persistPreference(key: PreferenceKey, value: string) {
  setClientCookie(key, value);
}
