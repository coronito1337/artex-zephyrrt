import { apiFetch, errorMessage } from "@/lib/api-fetch";

export async function mailApi<T = unknown>(path: string, init?: RequestInit): Promise<T> {
  const headers: Record<string, string> = {};
  if (init?.body) headers["Content-Type"] = "application/json";
  const res = await apiFetch(path, {
    ...init,
    headers: { ...headers, ...((init?.headers as Record<string, string> | undefined) ?? {}) },
  });
  if (!res.ok) throw new Error(await errorMessage(res, `HTTP ${res.status}`));
  const text = await res.text();
  return (text ? JSON.parse(text) : {}) as T;
}

export function mailErr(e: unknown): string {
  return (e as Error)?.message ?? String(e);
}

export type MailWorkspace = "pentest" | "bounty";
export type MailProvider = "gmail" | "outlook";

export interface Mailbox {
  id: number;
  owner_user_id: number;
  workspace: MailWorkspace;
  provider: MailProvider;
  email_address: string;
  label: string;
  scopes: string[];
  capabilities: string[];
  status: "connected" | "needs_reauth";
  last_error: string;
  last_verified_at?: string;
  created_at: string;
  updated_at: string;
}

export interface MailboxAccess extends Mailbox {
  allow_send: boolean;
}

export interface MailProviderConfig {
  provider: MailProvider;
  client_id: string;
  configured: boolean;
  secret_set: boolean;
  source: "settings" | "environment" | "none";
  tenant?: string;
  redirect_uri: string;
  env_client_id?: boolean;
  env_secret?: boolean;
}

export interface MailConfig {
  public_base_url: string;
  public_base_url_env: boolean;
  providers: MailProviderConfig[];
}

export interface MailFolder {
  id: string;
  name: string;
  kind?: string;
  unread?: number;
  total?: number;
}

export interface MailMessageSummary {
  id: string;
  thread_id?: string;
  subject: string;
  from: string;
  to?: string[];
  cc?: string[];
  date: string;
  snippet?: string;
  unread: boolean;
  has_attachments: boolean;
  folder_id?: string;
  web_link?: string;
}

export interface MailAttachment {
  id: string;
  filename: string;
  content_type: string;
  size: number;
}

export interface MailMessage extends MailMessageSummary {
  bcc?: string[];
  message_id?: string;
  in_reply_to?: string;
  references?: string;
  text?: string;
  html?: string;
  attachments?: MailAttachment[];
}

export interface MailPage {
  messages: MailMessageSummary[];
  next_token?: string;
}

export interface MailOutbox {
  id: number;
  mailbox_id: number;
  owner_user_id: number;
  task_id?: number;
  conversation_id?: number;
  requested_by: string;
  to: string[];
  cc: string[];
  bcc: string[];
  subject: string;
  body: string;
  status: "pending" | "approved" | "denied" | "sent" | "failed";
  error: string;
  provider_message_id: string;
  created_at: string;
  decided_at?: string;
  sent_at?: string;
  mailbox_email?: string;
  mailbox_provider?: string;
}

export interface MailStart {
  ok: boolean;
  login_id: string;
  authorize_url: string;
  redirect_uri: string;
  expires_in: number;
}

export interface MailStatus {
  status: "pending" | "authorized" | "denied" | "expired" | "error";
  account_id?: number;
  error?: string;
}
