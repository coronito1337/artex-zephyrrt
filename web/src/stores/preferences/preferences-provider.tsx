"use client";

import { createContext, useContext, useEffect, useState } from "react";

import { type StoreApi, useStore } from "zustand";

import { readPreferenceAttribute } from "@/lib/preferences/layout-utils";
import { THEME_MODE_VALUES } from "@/lib/preferences/theme";
import { applyThemeMode } from "@/lib/preferences/theme-utils";

import { createPreferencesStore, type PreferencesState } from "./preferences-store";

const PreferencesStoreContext = createContext<StoreApi<PreferencesState> | null>(null);

export const PreferencesStoreProvider = ({
  children,
  themeMode,
}: {
  children: React.ReactNode;
  themeMode: PreferencesState["themeMode"];
}) => {
  const [store] = useState<StoreApi<PreferencesState>>(() => createPreferencesStore({ themeMode }));

  useEffect(() => {
    const mode = readPreferenceAttribute(document.documentElement, "data-theme-mode", THEME_MODE_VALUES, themeMode);
    store.setState({ themeMode: mode, resolvedThemeMode: applyThemeMode(mode), isSynced: true });

    return store.subscribe((s, p) => {
      if (s.themeMode !== p.themeMode) {
        store.setState({ resolvedThemeMode: applyThemeMode(s.themeMode) });
      }
    });
  }, [store, themeMode]);

  return <PreferencesStoreContext.Provider value={store}>{children}</PreferencesStoreContext.Provider>;
};

export const usePreferencesStore = <T,>(selector: (state: PreferencesState) => T): T => {
  const store = useContext(PreferencesStoreContext);
  if (!store) throw new Error("Missing PreferencesStoreProvider");
  return useStore(store, selector);
};
