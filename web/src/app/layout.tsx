import type { ReactNode } from "react";

import type { Metadata } from "next";

import { AppDirectionProvider } from "@/components/app-direction-provider";
import { QueryProvider } from "@/components/query-provider";
import { Toaster } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";
import { APP_CONFIG } from "@/config/app-config";
import { fontVars } from "@/lib/fonts/registry";
import { PREFERENCE_DEFAULTS } from "@/lib/preferences/preferences-config";
import { ThemeBootScript } from "@/scripts/theme-boot";
import { PreferencesStoreProvider } from "@/stores/preferences/preferences-provider";

import "./globals.css";

export const metadata: Metadata = {
  title: APP_CONFIG.meta.title,
  description: APP_CONFIG.meta.description,
};

export default function RootLayout({ children }: Readonly<{ children: ReactNode }>) {
  const theme_mode = PREFERENCE_DEFAULTS.theme_mode;
  return (
    <html lang="en" dir="ltr" className={fontVars} data-theme-mode={theme_mode} suppressHydrationWarning>
      <head>
        {/* Applies the saved theme before first paint to avoid a theme flash. */}
        <ThemeBootScript />
      </head>
      <body className="min-h-screen antialiased">
        <AppDirectionProvider>
          <QueryProvider>
            <TooltipProvider>
              <PreferencesStoreProvider themeMode={theme_mode}>
                {children}
                <Toaster />
              </PreferencesStoreProvider>
            </TooltipProvider>
          </QueryProvider>
        </AppDirectionProvider>
      </body>
    </html>
  );
}
