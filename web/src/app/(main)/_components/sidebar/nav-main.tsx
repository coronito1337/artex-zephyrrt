"use client";

import * as React from "react";

import Link from "next/link";
import { usePathname } from "next/navigation";

import { ChevronDown } from "lucide-react";

import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import {
  SidebarGroup,
  SidebarGroupContent,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
  useSidebar,
} from "@/components/ui/sidebar";
import { cn } from "@/lib/utils";
import type {
  NavBadge,
  NavGroup,
  NavMainItem,
  NavMainLinkItem,
  NavMainParentItem,
} from "@/navigation/sidebar/sidebar-items";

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

function NavGlyph({
  icon: Icon,
  title,
  showFallback,
}: {
  icon?: NavMainItem["icon"];
  title: string;
  showFallback: boolean;
}) {
  if (Icon) return <Icon />;
  if (showFallback) return <CollapsedIconFallback title={title} />;
  return null;
}

function pathMatches(path: string, url: string) {
  return path === url || path.startsWith(`${url}/`);
}

function matches(item: NavMainItem, path: string) {
  if (item.subItems?.length) {
    return item.subItems.some((sub) => pathMatches(path, sub.url.split("#")[0]));
  }
  const link = item as NavMainLinkItem;
  const prefixes = link.match?.length ? link.match : [link.url];
  return prefixes.some((prefix) => pathMatches(path, prefix));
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
            group.items.map((item) =>
              item.subItems?.length ? (
                <NavParentItem
                  key={item.id}
                  item={item}
                  path={path}
                  isActive={matches(item, path)}
                  showIconFallback={collapsed}
                  collapsed={collapsed}
                />
              ) : (
                <NavLinkItem
                  key={item.id}
                  item={item as NavMainLinkItem}
                  isActive={matches(item, path)}
                  showIconFallback={collapsed}
                />
              ),
            ),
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
  readonly item: NavMainLinkItem;
  readonly isActive: boolean;
  readonly showIconFallback: boolean;
}) {
  const Icon = item.icon;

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
          href={item.url}
          aria-current={isActive ? "page" : undefined}
          target={item.newTab ? "_blank" : undefined}
          rel={item.newTab ? "noreferrer" : undefined}
        >
          <NavGlyph icon={Icon} title={item.title} showFallback={showIconFallback} />
          <span>{item.title}</span>
        </Link>
      </SidebarMenuButton>{" "}
      <NavItemBadge badge={item.badge} />
    </SidebarMenuItem>
  );
}

function NavParentItem({
  item,
  path,
  isActive,
  showIconFallback,
  collapsed,
}: {
  readonly item: NavMainParentItem;
  readonly path: string;
  readonly isActive: boolean;
  readonly showIconFallback: boolean;
  readonly collapsed: boolean;
}) {
  const [open, setOpen] = React.useState(isActive);
  React.useEffect(() => {
    if (isActive) setOpen(true);
  }, [isActive]);

  const Icon = item.icon;
  const first = item.subItems[0];

  // In icon-only mode there is no room for the child list. The parent icon
  // opens the first destination; the sidebar rail expands for the full menu.
  if (collapsed) {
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
          <Link prefetch={false} href={first.url} aria-current={isActive ? "page" : undefined} aria-label={item.title}>
            <NavGlyph icon={Icon} title={item.title} showFallback={showIconFallback} />
            <span>{item.title}</span>
          </Link>
        </SidebarMenuButton>
        <NavItemBadge badge={item.badge} />
      </SidebarMenuItem>
    );
  }

  return (
    <SidebarMenuItem>
      <Collapsible open={open} onOpenChange={setOpen}>
        <CollapsibleTrigger asChild>
          <SidebarMenuButton
            tooltip={item.title}
            isActive={isActive}
            className={cn(
              "h-8 rounded-[8px] px-2.5 text-[13px] text-sidebar-foreground/80 data-active:bg-sidebar-accent data-active:text-sidebar-accent-foreground",
              "[&[data-active=true]_svg]:text-[var(--zephyr-ice)]",
            )}
          >
            <NavGlyph icon={Icon} title={item.title} showFallback={showIconFallback} />
            <span>{item.title}</span>
            <ChevronDown
              className={cn(
                "ms-auto size-3.5 shrink-0 text-muted-foreground transition-transform",
                open && "rotate-180",
              )}
            />
          </SidebarMenuButton>
        </CollapsibleTrigger>
        <CollapsibleContent>
          <SidebarMenuSub>
            {item.subItems.map((sub) => {
              const SubIcon = sub.icon;
              const active = sub.url.includes("#") ? false : pathMatches(path, sub.url);
              return (
                <SidebarMenuSubItem key={sub.id}>
                  <SidebarMenuSubButton asChild size="sm" isActive={active}>
                    <Link
                      prefetch={false}
                      href={sub.url}
                      aria-disabled={sub.disabled}
                      aria-current={active ? "page" : undefined}
                      target={sub.newTab ? "_blank" : undefined}
                      rel={sub.newTab ? "noreferrer" : undefined}
                    >
                      {SubIcon ? <SubIcon /> : null}
                      <span>{sub.title}</span>
                    </Link>
                  </SidebarMenuSubButton>
                </SidebarMenuSubItem>
              );
            })}
          </SidebarMenuSub>
        </CollapsibleContent>
      </Collapsible>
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
