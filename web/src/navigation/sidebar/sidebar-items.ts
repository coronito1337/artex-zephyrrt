import {
  Activity,
  Bug,
  Crosshair,
  FolderOpen,
  Globe,
  KeyRound,
  LayoutDashboard,
  type LucideIcon,
  Mail,
  MessageSquare,
  Settings2,
  Shield,
  Target,
} from "lucide-react";

import { t } from "@/i18n";

export type NavBadge = "new" | "soon";

export interface NavSubItem {
  id: string;
  title: string;
  url: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  disabled?: boolean;
  newTab?: boolean;
}

interface NavItemBase {
  id: string;
  title: string;
  icon?: LucideIcon;
  badge?: NavBadge;
  disabled?: boolean;
  newTab?: boolean;
}

export interface NavMainLinkItem extends NavItemBase {
  url: string;
  /** Extra path prefixes that keep this item highlighted (hub pages). */
  match?: readonly string[];
  subItems?: never;
}

export interface NavMainParentItem extends NavItemBase {
  subItems: NavSubItem[];
}

export type NavMainItem = NavMainLinkItem | NavMainParentItem;

export interface NavGroup {
  id: number;
  label?: string;
  items: NavMainItem[];
}

export interface HubTab {
  id: string;
  title: string;
  url: string;
  icon?: LucideIcon;
}

export interface HubSection {
  id: string;
  title: string;
  items: HubTab[];
}

/** Dashboard hub: Overview + Costs share one shell. */
export const dashboardHubPath = "/dashboard";

export const dashboardHubTabs: HubTab[] = [
  { id: "overview", title: t("Overview"), url: "/dashboard", icon: LayoutDashboard },
  { id: "costs", title: t("Costs"), url: "/costs", icon: Activity },
];

/** Evidence hub: every collected-evidence view in one tab strip. */
export const evidenceHubTabs: HubTab[] = [
  { id: "assets", title: t("Assets"), url: "/function/assets" },
  { id: "sync", title: t("Asset Sync"), url: "/function/sync" },
  { id: "traffic", title: t("Traffic"), url: "/function/traffic" },
  { id: "commands", title: t("Tool Execution"), url: "/function/commands" },
  { id: "llm-records", title: t("LLM Recording"), url: "/function/llm-records" },
  { id: "workspace", title: t("Workspace"), url: "/function/workspace" },
];

/** Settings hub: grouped secondary navigation for every configuration page. */
export const settingsHubSections: HubSection[] = [
  {
    id: "ai-tools",
    title: t("AI & Tools"),
    items: [
      { id: "llm", title: t("LLM"), url: "/system/llm" },
      { id: "agents", title: t("Agent"), url: "/system/agents" },
      { id: "skills", title: t("Skill Library"), url: "/system/skills" },
      { id: "skill-updates", title: t("Skill Updates"), url: "/system/skills/updates" },
      { id: "tools", title: t("Tools"), url: "/system/tools" },
      { id: "mcp", title: t("MCP"), url: "/system/mcp" },
      { id: "oob", title: t("OOB Nodes"), url: "/system/oob" },
      { id: "interactsh", title: t("Interactsh"), url: "/system/interactsh" },
    ],
  },
  {
    id: "guardrails",
    title: t("Guardrails"),
    items: [
      { id: "intercept", title: t("Interception Rules"), url: "/system/intercept" },
      { id: "asset-intercept", title: t("Asset Interception"), url: "/system/intercept/assets" },
      { id: "approvals", title: t("Approval Records"), url: "/system/intercept/approvals" },
    ],
  },
  {
    id: "system",
    title: t("System"),
    items: [
      { id: "notify", title: t("Notifications"), url: "/system/notify" },
      { id: "mail", title: t("Mail"), url: "/system/mail" },
      { id: "chat-bridge", title: t("Chat bot"), url: "/system/chat-bridge" },
      { id: "logs", title: t("Logs"), url: "/system/logs" },
      { id: "settings", title: t("System Settings"), url: "/system/settings" },
    ],
  },
];

/** Primary destinations. Dashboard and Settings are hubs wrapping existing routes. */
export const sidebarItems: NavGroup[] = [
  {
    id: 1,
    items: [
      { id: "chat", title: t("Chat"), url: "/chat", icon: MessageSquare },
      {
        id: "dashboard",
        title: t("Dashboard"),
        url: dashboardHubPath,
        icon: LayoutDashboard,
        match: ["/dashboard", "/costs"],
      },
      { id: "browser", title: t("Browser"), url: "/function/browser", icon: Globe },
      {
        id: "pentest",
        title: t("Pentest"),
        icon: Shield,
        subItems: [
          { id: "projects", title: t("Projects"), url: "/projects", icon: FolderOpen },
          { id: "tasks", title: t("Tasks"), url: "/function/tasks", icon: Target },
          { id: "findings", title: t("Findings"), url: "/function/findings", icon: Bug },
          { id: "pentest-mailboxes", title: t("Mailboxes"), url: "/pentest/mailboxes", icon: Mail },
        ],
      },
      {
        id: "bounty",
        title: t("Bounty"),
        icon: Crosshair,
        subItems: [
          { id: "bounty-programs", title: t("Programs"), url: "/bounty", icon: Crosshair },
          { id: "bounty-tasks", title: t("Tasks"), url: "/bounty/tasks", icon: Target },
          { id: "bounty-mailboxes", title: t("Mailboxes"), url: "/bounty/mailboxes", icon: Mail },
          { id: "bounty-accounts", title: t("Platform accounts"), url: "/bounty#accounts", icon: KeyRound },
        ],
      },
      {
        id: "settings",
        title: t("Settings"),
        url: settingsHubSections[0].items[0].url,
        icon: Settings2,
        match: ["/system"],
      },
    ],
  },
];
