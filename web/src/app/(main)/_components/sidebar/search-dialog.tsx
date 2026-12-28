"use client";

import * as React from "react";

import { useRouter } from "next/navigation";

import { Search } from "lucide-react";

import {
  Command,
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
} from "@/components/ui/command";
import { t } from "@/i18n";
import {
  dashboardHubTabs,
  evidenceHubTabs,
  settingsHubSections,
  sidebarItems,
} from "@/navigation/sidebar/sidebar-items";

type SearchItem = {
  id: string;
  group: string;
  label: string;
  url: string;
  icon?: (typeof sidebarItems)[number]["items"][number]["icon"];
  disabled?: boolean;
  newTab?: boolean;
};

const primaryItems: SearchItem[] = sidebarItems.flatMap((group) =>
  group.items.flatMap((item) => {
    if (item.subItems?.length) {
      return item.subItems.map((sub) => ({
        id: `${item.id}-${sub.id}`,
        group: item.title,
        label: sub.title,
        url: sub.url,
        icon: sub.icon,
        disabled: sub.disabled,
        newTab: sub.newTab,
      }));
    }
    if (!("url" in item)) return [];
    return [
      {
        id: item.id,
        group: t("Workspace"),
        label: item.title,
        url: item.url,
        icon: item.icon,
        disabled: item.disabled,
        newTab: item.newTab,
      },
    ];
  }),
);

const hubItems: SearchItem[] = [
  ...dashboardHubTabs.map((tab) => ({
    id: `dashboard-${tab.id}`,
    group: t("Dashboard"),
    label: tab.title,
    url: tab.url,
    icon: tab.icon,
  })),
  ...evidenceHubTabs.map((tab) => ({
    id: `evidence-${tab.id}`,
    group: t("Evidence"),
    label: tab.title,
    url: tab.url,
  })),
  ...settingsHubSections.flatMap((section) =>
    section.items.map((item) => ({
      id: `settings-${item.id}`,
      group: section.title,
      label: item.title,
      url: item.url,
    })),
  ),
];

// Primary destinations also appear inside hub groups; keep the workspace list short
// and let the hubs own the detailed entries.
const searchItems: SearchItem[] = [
  ...primaryItems.filter((item) => item.id !== "dashboard" && item.id !== "evidence" && item.id !== "settings"),
  ...hubItems,
];

function isSearchShortcut(e: KeyboardEvent) {
  return (
    e.key.toLowerCase() === "k" &&
    (e.metaKey || e.ctrlKey) &&
    !e.defaultPrevented &&
    !e.isComposing &&
    e.keyCode !== 229
  );
}

function groupBy(items: SearchItem[]) {
  const groups = [...new Set(items.map((item) => item.group))];
  return groups.map((group) => ({
    group,
    items: items.filter((item) => item.group === group),
  }));
}

export function SearchDialog() {
  const [open, setOpen] = React.useState(false);
  const [query, setQuery] = React.useState("");
  const router = useRouter();

  React.useEffect(() => {
    const down = (e: KeyboardEvent) => {
      if (!isSearchShortcut(e) || e.repeat) return;
      const target = e.target;
      if (target instanceof HTMLElement && (target.isContentEditable || target.matches("input, textarea, select"))) {
        return;
      }
      e.preventDefault();
      setOpen(true);
    };
    document.addEventListener("keydown", down);
    return () => document.removeEventListener("keydown", down);
  }, []);

  const handleOpenChange = (value: boolean) => {
    setOpen(value);
    if (!value) setQuery("");
  };

  const handleSelect = (item: SearchItem) => {
    if (item.disabled) return;
    handleOpenChange(false);
    if (item.newTab) {
      window.open(item.url, "_blank", "noopener,noreferrer");
    } else {
      router.push(item.url);
    }
  };

  const renderGroups = (items: SearchItem[]) =>
    groupBy(items).map(({ group, items: groupItems }, index) => (
      <React.Fragment key={group}>
        {index > 0 && <CommandSeparator />}
        <CommandGroup heading={group}>
          {groupItems.map((item) => (
            <CommandItem
              disabled={item.disabled}
              key={`${group}-${item.id}`}
              value={`${item.group} ${item.label}`}
              onSelect={() => handleSelect(item)}
            >
              <span className="flex min-w-0 items-center gap-2">
                {item.icon && <item.icon />}
                <span className="truncate">{item.label}</span>
              </span>
            </CommandItem>
          ))}
        </CommandGroup>
      </React.Fragment>
    ));

  return (
    <>
      <button
        type="button"
        onClick={() => handleOpenChange(true)}
        className="flex h-8 w-9 items-center justify-center gap-2 rounded-[8px] border border-border bg-transparent px-0 text-[13px] text-muted-foreground transition-colors hover:bg-accent hover:text-foreground sm:w-56 sm:justify-start sm:px-2.5"
        aria-label={t("Search")}
      >
        <Search className="size-3.5 shrink-0" />
        <span className="hidden flex-1 text-start sm:inline">{t("Search")}…</span>
        <kbd className="hidden h-5 select-none items-center rounded-[5px] border border-border bg-muted px-1.5 font-mono text-[10px] font-medium text-muted-foreground sm:inline-flex">
          ⌘K
        </kbd>
      </button>
      <CommandDialog open={open} onOpenChange={handleOpenChange}>
        <Command
          onKeyDown={(e) => {
            // Handle the shortcut before cmdk uses it to move the selection.
            if (!isSearchShortcut(e.nativeEvent)) return;
            e.preventDefault();
            if (!e.repeat) handleOpenChange(false);
          }}
        >
          <CommandInput placeholder={t("Search pages and settings…")} value={query} onValueChange={setQuery} />
          <CommandList>
            <CommandEmpty>{t("No results found.")}</CommandEmpty>
            {renderGroups(searchItems.filter((item) => !item.disabled))}
          </CommandList>
        </Command>
      </CommandDialog>
    </>
  );
}
