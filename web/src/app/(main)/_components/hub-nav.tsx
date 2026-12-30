"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";

import { t } from "@/i18n";
import { cn } from "@/lib/utils";
import {
  dashboardHubTabs,
  evidenceHubTabs,
  type HubTab,
  settingsHubSections,
} from "@/navigation/sidebar/sidebar-items";

export type HubKind = "dashboard" | "evidence" | "settings";

export function normalizePath(pathname: string) {
  const raw = pathname.replace(/\/+$/, "") || "/";
  try {
    return decodeURIComponent(raw);
  } catch {
    return raw;
  }
}

export function hubForPath(pathname: string): HubKind | null {
  const path = normalizePath(pathname);
  if (path === "/dashboard" || path === "/costs") return "dashboard";
  if (evidenceHubTabs.some((tab) => path === tab.url)) return "evidence";
  if (path === "/system" || path.startsWith("/system/")) return "settings";
  return null;
}

/** Breadcrumb page title for the top bar. */
export function pageTitleForPath(pathname: string): string {
  const path = normalizePath(pathname);
  if (path === "/dashboard") return t("Overview");
  if (path === "/costs") return t("Costs");
  if (path === "/chat") return t("Chat");
  if (path === "/function/browser") return t("Browser");
  if (path === "/projects") return t("Projects");
  if (path === "/function/tasks") return t("Tasks");
  if (path.startsWith("/function/tasks/")) return t("Task");
  if (path === "/function/findings") return t("Findings");
  if (path.startsWith("/function/findings/")) return t("Finding");
  if (path.startsWith("/system/agents/")) return t("Agent");

  const evidence = evidenceHubTabs.find((tab) => tab.url === path);
  if (evidence) return evidence.title;

  for (const section of settingsHubSections) {
    const item = section.items.find((entry) => entry.url === path);
    if (item) return item.title;
  }
  return "";
}

function isActive(url: string, path: string) {
  return path === url;
}

export function HubTabs({ tabs }: { readonly tabs: readonly HubTab[] }) {
  const path = normalizePath(usePathname());

  return (
    <nav
      aria-label={t("Sections")}
      className="no-scrollbar flex h-10 shrink-0 items-center gap-5 overflow-x-auto border-b border-border px-4 lg:px-6"
    >
      {tabs.map((tab) => {
        const active = isActive(tab.url, path);
        return (
          <Link
            key={tab.id}
            prefetch={false}
            href={tab.url}
            aria-current={active ? "page" : undefined}
            className={cn(
              "relative inline-flex h-10 shrink-0 items-center text-[13px] font-medium transition-colors",
              active ? "text-foreground" : "text-muted-foreground hover:text-foreground",
            )}
          >
            {tab.title}
            {active && (
              <span aria-hidden="true" className="absolute inset-x-0 -bottom-px h-[1.5px] bg-[var(--zephyr-ice)]" />
            )}
          </Link>
        );
      })}
    </nav>
  );
}

export function DashboardHubTabs() {
  return <HubTabs tabs={dashboardHubTabs} />;
}

export function EvidenceHubTabs() {
  return <HubTabs tabs={evidenceHubTabs} />;
}

export function SettingsHubNav() {
  const path = normalizePath(usePathname());

  return (
    <>
      {/* Desktop grouped secondary nav */}
      <aside className="hidden w-52 shrink-0 flex-col gap-5 overflow-y-auto border-e border-border bg-sidebar/40 p-3 md:flex">
        {settingsHubSections.map((section) => (
          <div key={section.id} className="flex flex-col gap-0.5">
            <div className="mb-1 px-2 font-mono text-[10px] font-medium uppercase tracking-[0.08em] text-muted-foreground">
              {section.title}
            </div>
            {section.items.map((item) => {
              const active = isActive(item.url, path);
              return (
                <Link
                  key={item.id}
                  prefetch={false}
                  href={item.url}
                  aria-current={active ? "page" : undefined}
                  className={cn(
                    "flex h-7 items-center rounded-[7px] px-2 text-[13px] transition-colors",
                    active
                      ? "bg-accent font-medium text-foreground"
                      : "text-muted-foreground hover:bg-accent/60 hover:text-foreground",
                  )}
                >
                  {item.title}
                </Link>
              );
            })}
          </div>
        ))}
      </aside>
      {/* Mobile horizontal strip */}
      <nav
        aria-label={t("Settings")}
        className="no-scrollbar flex shrink-0 items-center gap-1 overflow-x-auto border-b border-border px-3 py-2 md:hidden"
      >
        {settingsHubSections
          .flatMap((section) => section.items)
          .map((item) => {
            const active = isActive(item.url, path);
            return (
              <Link
                key={item.id}
                prefetch={false}
                href={item.url}
                aria-current={active ? "page" : undefined}
                className={cn(
                  "shrink-0 rounded-[7px] px-2.5 py-1 text-xs transition-colors",
                  active ? "bg-accent font-medium text-foreground" : "text-muted-foreground hover:text-foreground",
                )}
              >
                {item.title}
              </Link>
            );
          })}
      </nav>
    </>
  );
}
