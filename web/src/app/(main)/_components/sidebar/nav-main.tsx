"use client";

import * as React from "react";

import Link from "next/link";
import { usePathname } from "next/navigation";

import {
  SidebarGroup,
  SidebarGroupContent,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@/components/ui/sidebar";
import { cn } from "@/lib/utils";
import type { NavBadge, NavGroup, NavMainItem, NavMainLinkItem } from "@/navigation/sidebar/sidebar-items";

interface NavMainProps {
  readonly items: readonly NavGroup[];
}

function CollapsedIconFallback({ title }: { title: string }) {
  return (
    <span className="flex size-4 shrink-0 items-center justify-center rounded-xs font-mono text-[10px] font-medium outline">
      {title.slice(0, 1)}
    </span>
  );
}

function matches(item: NavMainItem, path: string) {
  if (item.subItems?.length) {
    return item.subItems.some((sub) => path === sub.url || path.startsWith(`${sub.url}/`));
  }
  const link = item as NavMainLinkItem;
  const prefixes = link.match?.length ? link.match : [link.url];
  return prefixes.some((prefix) => path === prefix || path.startsWith(`${prefix}/`));
}

export function NavMain({ items }: NavMainProps) {
  const { state, isMobile } = useSidebar();
  const collapsed = state === "collapsed" && !isMobile;
  // Static exports append a trailing slash, while sidebar URLs omit it.
  const rawPath = usePathname().replace(/\/+$/, "") || "/";
  const path = (() => {
    try {
      return decodeURIComponent(rawPath);
    } catch {
      return rawPath;
    }
  })();

  return (
    <SidebarGroup className="p-2.5 group-data-[collapsible=icon]:px-1.5">
      <SidebarGroupContent>
        <SidebarMenu className="gap-0.5">
          {items.flatMap((group) =>
            group.items.map((item) => (
              <NavLinkItem key={item.id} item={item} isActive={matches(item, path)} showIconFallback={collapsed} />
            )),
          )}
        </SidebarMenu>
      </SidebarGroupContent>
    </SidebarGroup>
  );
}

function NavLinkItem({
  item,
  isActive,
  showIconFallback,
}: {
  readonly item: NavMainItem;
  readonly isActive: boolean;
  readonly showIconFallback: boolean;
}) {
  const Icon = item.icon;
  const url = item.subItems?.length ? item.subItems[0].url : (item as NavMainLinkItem).url;

  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        asChild
        aria-disabled={item.disabled}
        tooltip={item.title}
        isActive={isActive}
        className={cn(
          "h-8 rounded-[8px] px-2.5 text-[13px] text-sidebar-foreground/80 data-active:bg-sidebar-accent data-active:text-sidebar-accent-foreground",
          "[&[data-active=true]_svg]:text-[var(--zephyr-ice)]",
        )}
      >
        <Link
          prefetch={false}
          href={url}
          aria-current={isActive ? "page" : undefined}
          target={item.newTab ? "_blank" : undefined}
          rel={item.newTab ? "noreferrer" : undefined}
        >
          {Icon ? <Icon /> : showIconFallback ? <CollapsedIconFallback title={item.title} /> : null}
          <span>{item.title}</span>
        </Link>
      </SidebarMenuButton>
      <NavItemBadge badge={item.badge} />
    </SidebarMenuItem>
  );
}

function NavItemBadge({ badge }: { badge?: NavBadge }) {
  if (!badge) return null;

  return (
    <span
      className={cn(
        "pointer-events-none absolute end-2 top-1/2 -translate-y-1/2 rounded-sm border px-1 font-mono text-[9px] uppercase leading-4 tracking-wide group-data-[collapsible=icon]:hidden",
        badge === "new" && "border-[var(--zephyr-ice)]/40 text-[var(--zephyr-ice)]",
        badge === "soon" && "border-border text-muted-foreground",
      )}
    >
      {badge}
    </span>
  );
}
