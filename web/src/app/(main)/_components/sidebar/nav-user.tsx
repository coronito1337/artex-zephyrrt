"use client";

import * as React from "react";

import { ChevronRight, EllipsisVertical, KeyRound, Languages, LogOut, Moon, Sun, UserRound } from "lucide-react";

import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  focusSidebarTrigger,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@/components/ui/sidebar";
import { LOCALES, type Locale, locale, setLocale, t } from "@/i18n";
import { signOut } from "@/lib/api-fetch";
import { persistPreference } from "@/lib/preferences/preferences-storage";
import type { ThemeMode } from "@/lib/preferences/theme";
import { usePreferencesStore } from "@/stores/preferences/preferences-provider";

import { ChangePasswordDialog } from "./change-password-dialog";

export function NavUser({
  user,
}: {
  readonly user: {
    readonly name: string;
    readonly email: string;
    readonly avatar: string;
  };
}) {
  const { isMobile } = useSidebar();
  const [pwOpen, setPwOpen] = React.useState(false);
  const profileButton = React.useRef<HTMLButtonElement>(null);
  const themeMode = usePreferencesStore((s) => s.themeMode);
  const setThemeMode = usePreferencesStore((s) => s.setThemeMode);

  function handleThemeMode(value: string) {
    const mode = value as ThemeMode;
    if (mode !== "dark" && mode !== "light") return;
    setThemeMode(mode);
    void persistPreference("theme_mode", mode);
  }

  function handleLogout() {
    // Revokes the session, clears the token and cookie, then a hard navigation
    // to /login so the route guard reads the cleared cookie.
    void signOut();
  }

  return (
    <SidebarMenu className="gap-1">
      <SidebarMenuItem>
        <button
          type="button"
          onClick={() => handleThemeMode(themeMode === "dark" ? "light" : "dark")}
          aria-label={themeMode === "dark" ? t("Switch to light theme") : t("Switch to dark theme")}
          title={themeMode === "dark" ? t("Switch to light theme") : t("Switch to dark theme")}
          className="flex h-8 w-full items-center gap-2.5 rounded-[8px] px-2.5 text-[13px] text-sidebar-foreground/75 transition-colors hover:bg-sidebar-accent hover:text-sidebar-accent-foreground group-data-[collapsible=icon]:size-8 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:p-0"
        >
          {themeMode === "dark" ? <Moon className="size-4 shrink-0" /> : <Sun className="size-4 shrink-0" />}
          <span className="truncate group-data-[collapsible=icon]:hidden">
            {themeMode === "dark" ? t("Dark theme") : t("Light theme")}
          </span>
        </button>
      </SidebarMenuItem>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger ref={profileButton} asChild>
            <SidebarMenuButton
              size="lg"
              className="h-9 rounded-[8px] px-1.5 group-data-[collapsible=icon]:size-8 group-data-[collapsible=icon]:p-1 data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground"
            >
              <Avatar className="h-6 w-6 rounded-[6px]">
                <AvatarImage src={user.avatar || undefined} alt={user.name} />
                <AvatarFallback className="rounded-[6px]">
                  <UserRound className="size-3.5" />
                </AvatarFallback>
              </Avatar>
              <div className="grid flex-1 text-start text-[13px] leading-tight">
                <span className="truncate font-medium">{user.name}</span>
                <span className="truncate text-muted-foreground text-[11px]">{user.email}</span>
              </div>
              <EllipsisVertical className="ms-auto size-3.5 text-muted-foreground group-data-[collapsible=icon]:hidden" />
            </SidebarMenuButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            className="w-(--radix-dropdown-menu-trigger-width) min-w-56 rounded-[10px]"
            side={isMobile ? "bottom" : "right"}
            align="end"
            sideOffset={6}
            onCloseAutoFocus={(e) => {
              if (profileButton.current?.closest("[inert]")) {
                e.preventDefault();
                focusSidebarTrigger(profileButton.current);
              }
            }}
          >
            <DropdownMenuLabel className="p-0 font-normal">
              <div className="flex items-center gap-2 px-1 py-1.5 text-start text-sm">
                <Avatar className="h-7 w-7 rounded-[6px]">
                  <AvatarImage src={user.avatar || undefined} alt={user.name} />
                  <AvatarFallback className="rounded-[6px]">
                    <UserRound className="size-3.5" />
                  </AvatarFallback>
                </Avatar>
                <div className="grid flex-1 text-start text-[13px] leading-tight">
                  <span className="truncate font-medium">{user.name}</span>
                  <span className="truncate text-muted-foreground text-[11px]">{user.email}</span>
                </div>
              </div>
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            <DropdownMenuLabel className="font-mono text-[10px] uppercase tracking-wider text-muted-foreground">
              {t("Theme Mode")}
            </DropdownMenuLabel>
            <DropdownMenuRadioGroup value={themeMode} onValueChange={handleThemeMode}>
              <DropdownMenuRadioItem value="dark">
                <Moon />
                {t("Dark")}
              </DropdownMenuRadioItem>
              <DropdownMenuRadioItem value="light">
                <Sun />
                {t("Light")}
              </DropdownMenuRadioItem>
            </DropdownMenuRadioGroup>
            <DropdownMenuSeparator />
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                <Languages />
                {t("Language")}
                <ChevronRight className="ms-auto" />
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent className="max-h-80 overflow-y-auto rounded-[10px]">
                <DropdownMenuRadioGroup
                  value={locale}
                  onValueChange={(value) => {
                    if (value !== locale) setLocale(value as Locale);
                  }}
                >
                  {LOCALES.map((item) => (
                    <DropdownMenuRadioItem key={item.code} value={item.code}>
                      {item.label}
                    </DropdownMenuRadioItem>
                  ))}
                </DropdownMenuRadioGroup>
              </DropdownMenuSubContent>
            </DropdownMenuSub>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => setPwOpen(true)}>
              <KeyRound />
              {t("Change password")}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={handleLogout} className="text-destructive focus:text-destructive">
              <LogOut />
              {t("Sign out")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
      <ChangePasswordDialog open={pwOpen} onOpenChange={setPwOpen} />
    </SidebarMenu>
  );
}
