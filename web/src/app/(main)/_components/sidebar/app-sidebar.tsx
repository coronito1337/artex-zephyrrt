"use client";

import { Suspense, useEffect } from "react";

import Link from "next/link";
import { usePathname, useSearchParams } from "next/navigation";

import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@/components/ui/sidebar";
import { ZephyrLogo } from "@/components/zephyr-logo";
import { useCurrentUser } from "@/hooks/use-current-user";
import { sidebarItems } from "@/navigation/sidebar/sidebar-items";

import { CompanySwitcher } from "./company-switcher";
import { NavMain } from "./nav-main";
import { NavUser } from "./nav-user";

// Reading search parameters needs a Suspense boundary during static export.
export function AppSidebar(props: React.ComponentProps<typeof Sidebar>) {
  return (
    <Suspense fallback={null}>
      <AppSidebarInner {...props} />
    </Suspense>
  );
}

function AppSidebarInner(props: React.ComponentProps<typeof Sidebar>) {
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const { setOpenMobile } = useSidebar();
  // The shared layout keeps the sheet mounted even when only the conversation changes.
  useEffect(() => {
    if (pathname && searchParams) setOpenMobile(false);
  }, [pathname, searchParams, setOpenMobile]);

  const currentUser = useCurrentUser();

  return (
    <Sidebar {...props} variant="sidebar" collapsible="icon">
      <SidebarHeader className="gap-2 border-b border-sidebar-border p-2.5 group-data-[collapsible=icon]:p-2">
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton asChild className="h-9 rounded-[8px] px-1.5 hover:bg-transparent">
              <Link prefetch={false} href="/function/tasks" aria-label="ZephyrRT">
                <ZephyrLogo
                  markClassName="size-6"
                  wordmarkClassName="text-[15px] group-data-[collapsible=icon]:hidden"
                  className="gap-2"
                />
              </Link>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
        <CompanySwitcher />
      </SidebarHeader>
      <SidebarContent>
        <NavMain items={sidebarItems} />
      </SidebarContent>
      <SidebarFooter className="border-t border-sidebar-border p-2.5 group-data-[collapsible=icon]:p-2">
        <NavUser user={currentUser} />
      </SidebarFooter>
    </Sidebar>
  );
}
