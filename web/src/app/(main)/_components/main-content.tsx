"use client";

import { type ReactNode, useEffect, useState } from "react";

import { usePathname } from "next/navigation";

import { X } from "lucide-react";

import { SidebarTrigger } from "@/components/ui/sidebar";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { getLocalStorageValue, setLocalStorageValue } from "@/lib/local-storage.client";
import { cn } from "@/lib/utils";

import {
  DashboardHubTabs,
  EvidenceHubTabs,
  hubForPath,
  normalizePath,
  pageTitleForPath,
  SettingsHubNav,
} from "./hub-nav";
import { SearchDialog } from "./sidebar/search-dialog";
import { TargetGatePostureBanner } from "./target-gate-posture-banner";

// Task detail pages stay as-is: they bring their own header/Tabs and padding, so no extra global header or padding is stacked here.
function isFullBleed(pathname: string) {
  // Static export enables trailingSlash, so the list page's own pathname is "/function/tasks/",
  // strip the trailing slash before the prefix test, or the list page would be mistaken for a detail page and lose the global header.
  return normalizePath(pathname).startsWith("/function/tasks/");
}

const RELEASES_URL = "https://github.com/coronito1337/artex-zephyrrt/releases";
const UPDATE_DISMISSED_KEY = "artex-update-dismissed";

const CONTENT_CLASS =
  "min-h-0 min-w-0 flex-1 overflow-x-hidden p-4 has-data-[content-padding=false]:p-0 md:p-6 md:has-data-[content-padding=false]:p-0";

export function MainContent({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  // Only set when the backend has the opt-in update check on (ARTEX_UPDATE_CHECK) and found a newer release.
  const [latest, setLatest] = useState("");
  // Set when the server started with agent isolation degraded (server/isolation.go): the self-test failure.
  const [degraded, setDegraded] = useState<string | null>(null);

  useEffect(() => {
    api
      .health()
      .then((h) => {
        const l = h.latest_version ?? "";
        setLatest(l && getLocalStorageValue(UPDATE_DISMISSED_KEY) !== l ? l : "");
        setDegraded(h.isolation?.mode === "degraded" ? (h.isolation.reason ?? "") : null);
      })
      .catch(() => undefined);
  }, []);

  // Not dismissible: it stays as long as the server runs without agent isolation.
  const isolationBanner =
    degraded !== null ? (
      <div
        role="alert"
        title={degraded}
        className="flex shrink-0 items-center justify-center gap-2 border-b border-destructive/40 bg-destructive/10 px-4 py-1 text-destructive text-xs"
      >
        {t(
          "Agent isolation is degraded: agent shells, tools and file tools run with the server's identity and may read its keys, config and database credentials.",
        )}
      </div>
    ) : null;

  const updateBanner = latest ? (
    <div className="flex shrink-0 items-center justify-center gap-2 border-b bg-muted/50 px-4 py-1 text-xs">
      <a href={RELEASES_URL} target="_blank" rel="noreferrer" className="underline-offset-2 hover:underline">
        {t("{version} is available. See the release notes.", { version: latest })}
      </a>
      <button
        type="button"
        aria-label={t("Dismiss update notice")}
        className="text-muted-foreground hover:text-foreground"
        onClick={() => {
          setLocalStorageValue(UPDATE_DISMISSED_KEY, latest);
          setLatest("");
        }}
      >
        <X className="size-3.5" />
      </button>
    </div>
  ) : null;

  if (isFullBleed(pathname)) {
    return (
      <>
        {isolationBanner}
        <TargetGatePostureBanner />
        {updateBanner}
        {children}
      </>
    );
  }

  const hub = hubForPath(pathname);
  const pageTitle = pageTitleForPath(pathname);

  return (
    <>
      {isolationBanner}
      <TargetGatePostureBanner />
      {updateBanner}
      <header className="flex h-12 shrink-0 items-center gap-2 border-b border-border transition-[width,height] ease-linear group-has-data-[collapsible=icon]/sidebar-wrapper:h-12">
        <div className="flex w-full items-center justify-between gap-3 px-3 lg:px-5">
          <div className="flex min-w-0 items-center gap-2">
            <SidebarTrigger className="-ms-1 size-7 text-muted-foreground" />
            <nav aria-label={t("Breadcrumb")} className="flex min-w-0 items-center gap-1.5 text-[13px]">
              <span className="hidden font-mono text-[11px] uppercase tracking-wider text-muted-foreground sm:inline">
                ZephyrRT
              </span>
              {pageTitle && (
                <>
                  <span aria-hidden="true" className="hidden text-border sm:inline">
                    /
                  </span>
                  <span className="truncate font-medium text-foreground">{pageTitle}</span>
                </>
              )}
            </nav>
          </div>
          <SearchDialog />
        </div>
      </header>
      {hub === "dashboard" && <DashboardHubTabs />}
      {hub === "evidence" && <EvidenceHubTabs />}
      {hub === "settings" ? (
        <div className="flex min-h-0 min-w-0 flex-1 flex-col md:flex-row">
          <SettingsHubNav />
          <div className={cn(CONTENT_CLASS, "flex flex-col")}>{children}</div>
        </div>
      ) : (
        <div className={CONTENT_CLASS}>{children}</div>
      )}
    </>
  );
}
