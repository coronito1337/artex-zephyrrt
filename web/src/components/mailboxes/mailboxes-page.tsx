"use client";

import * as React from "react";

import Link from "next/link";

import { CheckIcon, DownloadIcon, InboxIcon, MailIcon, SendIcon, Trash2Icon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import {
  type Mailbox,
  type MailboxAccess,
  type MailConfig,
  type MailFolder,
  type MailMessage,
  type MailMessageSummary,
  type MailOutbox,
  type MailPage,
  type MailProvider,
  type MailStart,
  type MailStatus,
  type MailWorkspace,
  mailApi,
  mailErr,
} from "@/lib/mail-api";

type ProjectOption = { id: number; name: string; kind?: string; project_id?: number };

function fmtTime(value?: string | null) {
  if (!value) return "—";
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? String(value) : d.toLocaleString();
}

function providerLabel(provider: string) {
  if (provider === "gmail") return "Gmail";
  if (provider === "outlook") return "Outlook";
  return provider;
}

function StatusBadge({ mailbox }: { mailbox: Mailbox }) {
  return mailbox.status === "connected" ? (
    <Badge variant="secondary">Connected</Badge>
  ) : (
    <Badge variant="destructive">Reconnect</Badge>
  );
}

function ConnectDialog({
  open,
  onOpenChange,
  workspace,
  configured,
  account,
  onConnected,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  workspace: MailWorkspace;
  configured: Record<MailProvider, boolean>;
  account: Mailbox | null;
  onConnected: () => void;
}) {
  const [provider, setProvider] = React.useState<MailProvider>("gmail");
  const [mode, setMode] = React.useState<"read" | "send">("read");
  const [label, setLabel] = React.useState("");
  const [busy, setBusy] = React.useState(false);
  const [loginID, setLoginID] = React.useState("");
  const [authorizeURL, setAuthorizeURL] = React.useState("");
  const [status, setStatus] = React.useState("");

  React.useEffect(() => {
    if (!open) {
      setLoginID("");
      setAuthorizeURL("");
      setStatus("");
      return;
    }
    if (account) {
      setProvider(account.provider);
      setMode(account.capabilities.includes("send") ? "send" : "read");
      setLabel(account.label);
    } else {
      setProvider("gmail");
      setMode("read");
      setLabel("");
    }
  }, [account, open]);

  React.useEffect(() => {
    if (!loginID) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const poll = async () => {
      try {
        const r = await mailApi<MailStatus>(`/mail/oauth/status/${encodeURIComponent(loginID)}`);
        if (cancelled) return;
        if (r.status === "authorized") {
          setStatus(r.error ? `Mailbox saved: ${r.error}` : "Mailbox connected");
          if (r.error) toast.warning(`Mailbox saved, but mail access needs attention: ${r.error}`);
          else toast.success("Mailbox connected");
          onConnected();
          onOpenChange(false);
          return;
        }
        if (r.status === "denied" || r.status === "expired" || r.status === "error") {
          setStatus(r.error || `Sign-in ${r.status}`);
          return;
        }
        timer = setTimeout(() => void poll(), 1500);
      } catch (e) {
        if (!cancelled) setStatus(mailErr(e));
      }
    };
    void poll();
    return () => {
      cancelled = true;
      if (timer) clearTimeout(timer);
    };
  }, [loginID, onConnected, onOpenChange]);

  const start = async () => {
    setBusy(true);
    setStatus("");
    try {
      const r = await mailApi<MailStart>("/mail/oauth/start", {
        method: "POST",
        body: JSON.stringify({ provider, workspace, mode, label, ...(account ? { account_id: account.id } : {}) }),
      });
      setLoginID(r.login_id);
      setAuthorizeURL(r.authorize_url);
      const popup = window.open(r.authorize_url, "_blank", "noopener,noreferrer");
      if (!popup) setStatus("The browser blocked the sign-in tab. Use the link below.");
    } catch (e) {
      toast.error(mailErr(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{account ? "Reconnect mailbox" : "Connect a mailbox"}</DialogTitle>
          <DialogDescription>
            Sign in through the provider in the new tab. Zephyr receives the OAuth code on the server and never sends
            the tokens to this browser.
          </DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-3">
          <div className="grid gap-2">
            <Label htmlFor="mail-provider">Provider</Label>
            <NativeSelect
              id="mail-provider"
              value={provider}
              disabled={Boolean(account)}
              onChange={(e) => setProvider(e.target.value as MailProvider)}
            >
              <NativeSelectOption value="gmail">Gmail</NativeSelectOption>
              <NativeSelectOption value="outlook">Microsoft Outlook</NativeSelectOption>
            </NativeSelect>
            {!configured[provider] ? (
              <p className="text-destructive text-xs">
                {providerLabel(provider)} OAuth is not configured yet.{" "}
                <Link href="/system/mail" className="underline">
                  Configure it in Settings → Mail
                </Link>
                .
              </p>
            ) : null}
          </div>
          <div className="grid gap-2">
            <Label htmlFor="mail-mode">Access</Label>
            <NativeSelect id="mail-mode" value={mode} onChange={(e) => setMode(e.target.value as "read" | "send")}>
              <NativeSelectOption value="read">Read and search</NativeSelectOption>
              <NativeSelectOption value="send">Read, search and send</NativeSelectOption>
            </NativeSelect>
            <p className="text-muted-foreground text-xs">
              Agent sends are always queued for your approval, even in Turbo mode.
            </p>
          </div>
          <div className="grid gap-2">
            <Label htmlFor="mail-label">Label (optional)</Label>
            <Input
              id="mail-label"
              value={label}
              onChange={(e) => setLabel(e.target.value)}
              placeholder="Work mailbox"
            />
          </div>
          {authorizeURL ? (
            <div className="rounded-md border bg-muted/40 p-3 text-sm">
              <p className="font-medium">Waiting for provider authorization…</p>
              <a
                href={authorizeURL}
                target="_blank"
                rel="noreferrer"
                className="mt-1 inline-block text-primary underline"
              >
                Open the sign-in page again
              </a>
              {status ? <p className="mt-2 text-muted-foreground text-xs">{status}</p> : null}
            </div>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Close
          </Button>
          <Button onClick={() => void start()} disabled={busy || !configured[provider]}>
            {busy ? "Starting…" : `Connect ${providerLabel(provider)}`}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function MailboxBrowser({
  mailbox,
  open,
  onOpenChange,
}: {
  mailbox: Mailbox | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const [folders, setFolders] = React.useState<MailFolder[]>([]);
  const [folder, setFolder] = React.useState("");
  const [query, setQuery] = React.useState("");
  const [messages, setMessages] = React.useState<MailMessageSummary[]>([]);
  const [nextToken, setNextToken] = React.useState("");
  const [selected, setSelected] = React.useState<MailMessage | null>(null);
  const [loading, setLoading] = React.useState(false);
  const [loadingMore, setLoadingMore] = React.useState(false);
  const [error, setError] = React.useState("");

  const loadMessages = React.useCallback(
    async (append = false, folderOverride?: string) => {
      if (!mailbox) return;
      const useFolder = folderOverride ?? folder;
      if (append) setLoadingMore(true);
      else setLoading(true);
      try {
        const q = new URLSearchParams({ limit: "25" });
        if (useFolder) q.set("folder", useFolder);
        if (query.trim()) q.set("q", query.trim());
        if (append && nextToken) q.set("cursor", nextToken);
        const page = await mailApi<MailPage>(`/mailboxes/${mailbox.id}/messages?${q.toString()}`);
        setMessages((old) => (append ? [...old, ...page.messages] : page.messages));
        setNextToken(page.next_token ?? "");
        setError("");
      } catch (e) {
        setError(mailErr(e));
      } finally {
        setLoading(false);
        setLoadingMore(false);
      }
    },
    [mailbox, folder, query, nextToken],
  );

  React.useEffect(() => {
    if (!open || !mailbox) return;
    let cancelled = false;
    setSelected(null);
    setMessages([]);
    setNextToken("");
    setError("");
    setLoading(true);
    void (async () => {
      try {
        const r = await mailApi<{ folders: MailFolder[] }>(`/mailboxes/${mailbox.id}/folders`);
        if (cancelled) return;
        setFolders(r.folders ?? []);
        const inbox = (r.folders ?? []).find((f) => f.kind === "inbox" || f.id === "INBOX");
        setFolder(inbox?.id ?? "");
        const q = new URLSearchParams({ limit: "25" });
        if (inbox?.id) q.set("folder", inbox.id);
        const page = await mailApi<MailPage>(`/mailboxes/${mailbox.id}/messages?${q.toString()}`);
        if (cancelled) return;
        setMessages(page.messages ?? []);
        setNextToken(page.next_token ?? "");
      } catch (e) {
        if (!cancelled) setError(mailErr(e));
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [open, mailbox]);

  const openMessage = async (id: string) => {
    if (!mailbox) return;
    setSelected(null);
    try {
      const message = await mailApi<MailMessage>(`/mailboxes/${mailbox.id}/messages/${encodeURIComponent(id)}`);
      setSelected(message);
    } catch (e) {
      toast.error(mailErr(e));
    }
  };

  const download = async (messageID: string, attachmentID: string, filename: string) => {
    if (!mailbox) return;
    try {
      const { apiFetch } = await import("@/lib/api-fetch");
      const res = await apiFetch(
        `/mailboxes/${mailbox.id}/messages/${encodeURIComponent(messageID)}/attachments/${encodeURIComponent(attachmentID)}`,
      );
      if (!res.ok) throw new Error(`Download failed (${res.status})`);
      const blob = await res.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = filename || "attachment.bin";
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
    } catch (e) {
      toast.error(mailErr(e));
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-hidden sm:max-w-6xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <MailIcon className="size-4" />
            {mailbox?.email_address}
          </DialogTitle>
          <DialogDescription>
            {mailbox ? `${providerLabel(mailbox.provider)} · ${mailbox.workspace}` : ""}
          </DialogDescription>
        </DialogHeader>
        <div className="grid min-h-0 gap-3 md:grid-cols-[14rem_1fr_1.4fr]">
          <div className="flex max-h-[70vh] flex-col gap-2 overflow-auto border-e pe-2">
            <Button
              variant="ghost"
              className="justify-start"
              onClick={() => {
                setFolder("");
                setSelected(null);
                void loadMessages(false, "");
              }}
            >
              <InboxIcon className="size-4" /> All / default
            </Button>
            {folders.map((f) => (
              <Button
                key={f.id}
                variant={folder === f.id ? "secondary" : "ghost"}
                className="justify-start"
                onClick={() => {
                  setFolder(f.id);
                  setSelected(null);
                  void loadMessages(false, f.id);
                }}
              >
                <span className="truncate">{f.name}</span>
                {typeof f.unread === "number" && f.unread > 0 ? (
                  <Badge variant="secondary" className="ms-auto">
                    {f.unread}
                  </Badge>
                ) : null}
              </Button>
            ))}
          </div>
          <div className="flex min-h-0 flex-col gap-2">
            <form
              className="flex gap-2"
              onSubmit={(e) => {
                e.preventDefault();
                setSelected(null);
                void loadMessages();
              }}
            >
              <Input
                placeholder="Search mail…"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                className="h-8"
              />
              <Button type="submit" size="sm" variant="outline">
                Search
              </Button>
            </form>
            {error ? <p className="text-destructive text-xs">{error}</p> : null}
            <div className="min-h-[16rem] flex-1 overflow-auto rounded-md border">
              {loading && <p className="p-3 text-muted-foreground text-sm">Loading messages…</p>}
              {!loading && messages.length === 0 && <p className="p-3 text-muted-foreground text-sm">No messages.</p>}
              {!loading && messages.length > 0 && (
                <div className="divide-y">
                  {messages.map((m) => (
                    <button
                      type="button"
                      key={m.id}
                      onClick={() => void openMessage(m.id)}
                      className={`w-full p-2.5 text-start hover:bg-accent ${selected?.id === m.id ? "bg-accent" : ""}`}
                    >
                      <div className="flex items-center gap-2">
                        {m.unread ? <span className="size-1.5 rounded-full bg-primary" /> : null}
                        <span className={m.unread ? "truncate font-medium text-sm" : "truncate text-sm"}>
                          {m.from || "(no sender)"}
                        </span>
                        <span className="ms-auto shrink-0 text-muted-foreground text-xs">{fmtTime(m.date)}</span>
                      </div>
                      <p className="truncate text-sm">{m.subject || "(no subject)"}</p>
                      <p className="line-clamp-1 text-muted-foreground text-xs">{m.snippet}</p>
                    </button>
                  ))}
                </div>
              )}
            </div>
            {nextToken ? (
              <Button variant="outline" size="sm" disabled={loadingMore} onClick={() => void loadMessages(true)}>
                {loadingMore ? "Loading…" : "Load more"}
              </Button>
            ) : null}
          </div>
          <div className="min-h-[16rem] overflow-auto rounded-md border p-3">
            {!selected ? (
              <p className="text-muted-foreground text-sm">Select a message to read it.</p>
            ) : (
              <div className="flex flex-col gap-3">
                <div>
                  <h3 className="font-semibold text-base">{selected.subject || "(no subject)"}</h3>
                  <p className="mt-1 text-muted-foreground text-xs">{selected.from}</p>
                  <p className="text-muted-foreground text-xs">
                    To {selected.to?.join(", ") || "—"} · {fmtTime(selected.date)}
                  </p>
                </div>
                {selected.web_link ? (
                  <a
                    href={selected.web_link}
                    target="_blank"
                    rel="noreferrer"
                    className="text-primary text-xs underline"
                  >
                    Open in provider
                  </a>
                ) : null}
                <pre className="whitespace-pre-wrap break-words font-sans text-sm">
                  {selected.text || "(no text body)"}
                </pre>
                {selected.attachments?.length ? (
                  <div className="flex flex-col gap-1 border-t pt-2">
                    <p className="font-medium text-xs">Attachments</p>
                    {selected.attachments.map((a) => (
                      <Button
                        key={a.id}
                        variant="outline"
                        size="sm"
                        className="justify-start"
                        onClick={() => void download(selected.id, a.id, a.filename)}
                      >
                        <DownloadIcon className="size-3.5" />
                        <span className="truncate">{a.filename}</span>
                        <span className="ms-auto text-muted-foreground text-xs">{a.size} B</span>
                      </Button>
                    ))}
                  </div>
                ) : null}
              </div>
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}

function ComposeDialog({
  mailbox,
  open,
  onOpenChange,
}: {
  mailbox: Mailbox | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const [to, setTo] = React.useState("");
  const [cc, setCc] = React.useState("");
  const [bcc, setBcc] = React.useState("");
  const [subject, setSubject] = React.useState("");
  const [body, setBody] = React.useState("");
  const [busy, setBusy] = React.useState(false);

  React.useEffect(() => {
    if (!open) {
      setTo("");
      setCc("");
      setBcc("");
      setSubject("");
      setBody("");
    }
  }, [open]);

  const send = async () => {
    if (!mailbox) return;
    setBusy(true);
    try {
      await mailApi(`/mailboxes/${mailbox.id}/send`, {
        method: "POST",
        body: JSON.stringify({
          to: to
            .split(",")
            .map((s) => s.trim())
            .filter(Boolean),
          cc: cc
            .split(",")
            .map((s) => s.trim())
            .filter(Boolean),
          bcc: bcc
            .split(",")
            .map((s) => s.trim())
            .filter(Boolean),
          subject,
          body,
        }),
      });
      toast.success("Message sent");
      onOpenChange(false);
    } catch (e) {
      toast.error(mailErr(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>New message</DialogTitle>
          <DialogDescription>
            Sending from {mailbox?.email_address}. Operator-composed messages are not queued for approval.
          </DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-3">
          <Input placeholder="To (comma separated)" value={to} onChange={(e) => setTo(e.target.value)} />
          <div className="grid gap-2 sm:grid-cols-2">
            <Input placeholder="Cc" value={cc} onChange={(e) => setCc(e.target.value)} />
            <Input placeholder="Bcc" value={bcc} onChange={(e) => setBcc(e.target.value)} />
          </div>
          <Input placeholder="Subject" value={subject} onChange={(e) => setSubject(e.target.value)} />
          <Textarea placeholder="Message" rows={10} value={body} onChange={(e) => setBody(e.target.value)} />
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button onClick={() => void send()} disabled={busy || !to.trim()}>
            <SendIcon className="size-4" />
            Send
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function MailboxesPage({ workspace }: { workspace: MailWorkspace }) {
  const [mailboxes, setMailboxes] = React.useState<Mailbox[]>([]);
  const [config, setConfig] = React.useState<MailConfig | null>(null);
  const [outbox, setOutbox] = React.useState<MailOutbox[]>([]);
  const [projects, setProjects] = React.useState<ProjectOption[]>([]);
  const [selectedProject, setSelectedProject] = React.useState("");
  const [grants, setGrants] = React.useState<MailboxAccess[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [busy, setBusy] = React.useState("");
  const [connectOpen, setConnectOpen] = React.useState(false);
  const [connectAccount, setConnectAccount] = React.useState<Mailbox | null>(null);
  const [browse, setBrowse] = React.useState<Mailbox | null>(null);
  const [compose, setCompose] = React.useState<Mailbox | null>(null);

  const configured = React.useMemo(() => {
    const out: Record<MailProvider, boolean> = { gmail: false, outlook: false };
    for (const p of config?.providers ?? []) out[p.provider] = p.configured;
    return out;
  }, [config]);

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const [box, cfg, pending] = await Promise.all([
        mailApi<{ mailboxes: Mailbox[] }>(`/mailboxes?workspace=${workspace}`),
        mailApi<MailConfig>("/mail/config"),
        mailApi<{ outbox: MailOutbox[] }>(`/mail/outbox?workspace=${workspace}&status=pending`),
      ]);
      setMailboxes(box.mailboxes ?? []);
      setConfig(cfg);
      setOutbox(pending.outbox ?? []);
      if (workspace === "pentest") {
        const r = await mailApi<{ projects: ProjectOption[] }>("/projects");
        setProjects((r.projects ?? []).filter((p) => (p.kind ?? "pentest") === "pentest"));
      } else {
        const r = await mailApi<{ items: Array<{ program?: { project_id: number; name: string } }> }>(
          "/bounty/programs",
        );
        setProjects(
          (r.items ?? [])
            .map((item) => item.program)
            .filter((p): p is { project_id: number; name: string } => Boolean(p))
            .map((p) => ({ id: p.project_id, name: p.name, kind: "bounty" })),
        );
      }
    } catch (e) {
      toast.error(mailErr(e));
    } finally {
      setLoading(false);
    }
  }, [workspace]);

  React.useEffect(() => {
    void load();
  }, [load]);

  const loadGrants = React.useCallback(async (projectID: string) => {
    if (!projectID) {
      setGrants([]);
      return;
    }
    try {
      const r = await mailApi<{ mailboxes: MailboxAccess[] }>(`/projects/${projectID}/mailboxes`);
      setGrants(r.mailboxes ?? []);
    } catch (e) {
      toast.error(mailErr(e));
    }
  }, []);

  React.useEffect(() => {
    void loadGrants(selectedProject);
  }, [loadGrants, selectedProject]);

  const test = async (mailbox: Mailbox) => {
    setBusy(`test-${mailbox.id}`);
    try {
      await mailApi(`/mailboxes/${mailbox.id}/test`, { method: "POST", body: "{}" });
      toast.success("Mailbox connection works");
      await load();
    } catch (e) {
      toast.error(mailErr(e));
    } finally {
      setBusy("");
    }
  };

  const remove = async (mailbox: Mailbox) => {
    if (!window.confirm(`Disconnect ${mailbox.email_address}? Message data is not stored by Zephyr.`)) return;
    setBusy(`del-${mailbox.id}`);
    try {
      await mailApi(`/mailboxes/${mailbox.id}`, { method: "DELETE" });
      toast.success("Mailbox disconnected");
      await load();
    } catch (e) {
      toast.error(mailErr(e));
    } finally {
      setBusy("");
    }
  };

  const approve = async (item: MailOutbox) => {
    setBusy(`approve-${item.id}`);
    try {
      await mailApi(`/mail/outbox/${item.id}/approve`, { method: "POST", body: "{}" });
      toast.success("Message approved and sent");
      await load();
    } catch (e) {
      toast.error(mailErr(e));
      await load();
    } finally {
      setBusy("");
    }
  };

  const deny = async (item: MailOutbox) => {
    setBusy(`deny-${item.id}`);
    try {
      await mailApi(`/mail/outbox/${item.id}/deny`, { method: "POST", body: "{}" });
      toast.success("Message request denied");
      await load();
    } catch (e) {
      toast.error(mailErr(e));
    } finally {
      setBusy("");
    }
  };

  const saveGrants = async () => {
    if (!selectedProject) return;
    setBusy("grants");
    try {
      await mailApi(`/projects/${selectedProject}/mailboxes`, {
        method: "PUT",
        body: JSON.stringify({
          mailboxes: grants.map((g) => ({ mailbox_id: g.id, allow_send: g.allow_send })),
        }),
      });
      toast.success("Mailbox assignment saved");
      await loadGrants(selectedProject);
    } catch (e) {
      toast.error(mailErr(e));
    } finally {
      setBusy("");
    }
  };

  const toggleGrant = (mailbox: Mailbox) => {
    setGrants((old) => {
      const found = old.find((g) => g.id === mailbox.id);
      if (found) return old.filter((g) => g.id !== mailbox.id);
      return [...old, { ...mailbox, allow_send: false }];
    });
  };

  const toggleSend = (mailbox: Mailbox, value: boolean) => {
    setGrants((old) => old.map((g) => (g.id === mailbox.id ? { ...g, allow_send: value } : g)));
  };

  return (
    <div className="flex flex-1 flex-col gap-4 pb-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="font-semibold text-2xl tracking-tight">
            {workspace === "pentest" ? "Pentest" : "Bounty"} mailboxes
          </h1>
          <p className="mt-1 max-w-3xl text-muted-foreground text-sm">
            Gmail and Outlook accounts available to this workspace only. Agents can read and search a mailbox after it
            is assigned to their project or program; agent sends are queued for explicit approval.
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" asChild>
            <Link href="/system/mail">OAuth setup</Link>
          </Button>
          <Button
            size="sm"
            onClick={() => {
              setConnectAccount(null);
              setConnectOpen(true);
            }}
          >
            <MailIcon className="size-4" />
            Connect mailbox
          </Button>
        </div>
      </div>

      {!configured.gmail && !configured.outlook ? (
        <Card className="border-amber-500/40">
          <CardContent className="p-3 text-sm">
            No mail provider is configured yet. Register a Gmail or Outlook OAuth client in{" "}
            <Link href="/system/mail" className="text-primary underline">
              Settings → Mail
            </Link>{" "}
            before connecting a mailbox.
          </CardContent>
        </Card>
      ) : null}

      <Card>
        <CardHeader className="py-3">
          <CardTitle className="text-sm">Accounts</CardTitle>
          <CardDescription>Tokens stay sealed on the server and are never returned by the API.</CardDescription>
        </CardHeader>
        <CardContent>
          {loading && mailboxes.length === 0 && (
            <p className="py-3 text-muted-foreground text-sm">Loading mailboxes…</p>
          )}
          {!loading && mailboxes.length === 0 && (
            <p className="py-4 text-muted-foreground text-sm">No mailbox connected in this workspace.</p>
          )}
          {mailboxes.length > 0 && (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Mailbox</TableHead>
                  <TableHead>Provider</TableHead>
                  <TableHead>Access</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead className="text-end">Actions</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {mailboxes.map((m) => (
                  <TableRow key={m.id}>
                    <TableCell>
                      <p className="font-medium">{m.label || m.email_address}</p>
                      <p className="text-muted-foreground text-xs">{m.email_address}</p>
                      {m.last_error ? <p className="max-w-md text-destructive text-xs">{m.last_error}</p> : null}
                    </TableCell>
                    <TableCell>{providerLabel(m.provider)}</TableCell>
                    <TableCell className="flex flex-wrap gap-1">
                      <Badge variant="outline">Read</Badge>
                      {m.capabilities.includes("send") ? <Badge variant="outline">Send</Badge> : null}
                    </TableCell>
                    <TableCell>
                      <StatusBadge mailbox={m} />
                    </TableCell>
                    <TableCell>
                      <div className="flex flex-wrap justify-end gap-1">
                        <Button variant="outline" size="sm" onClick={() => setBrowse(m)}>
                          Browse
                        </Button>
                        {m.capabilities.includes("send") ? (
                          <Button variant="outline" size="sm" onClick={() => setCompose(m)}>
                            Compose
                          </Button>
                        ) : (
                          <Button
                            variant="outline"
                            size="sm"
                            onClick={() => {
                              setConnectAccount(m);
                              setConnectOpen(true);
                            }}
                          >
                            Send access
                          </Button>
                        )}
                        {m.status === "needs_reauth" ? (
                          <Button
                            variant="outline"
                            size="sm"
                            onClick={() => {
                              setConnectAccount(m);
                              setConnectOpen(true);
                            }}
                          >
                            Reconnect
                          </Button>
                        ) : null}
                        <Button
                          variant="ghost"
                          size="sm"
                          disabled={busy === `test-${m.id}`}
                          onClick={() => void test(m)}
                        >
                          Test
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          disabled={busy === `del-${m.id}`}
                          onClick={() => void remove(m)}
                        >
                          <Trash2Icon className="size-3.5" />
                          Remove
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="py-3">
          <CardTitle className="text-sm">Pending agent sends</CardTitle>
          <CardDescription>
            An agent can only queue a message. Review the final recipients and body here before approving; nothing is
            sent until you decide.
          </CardDescription>
        </CardHeader>
        <CardContent>
          {outbox.length === 0 ? (
            <p className="py-3 text-muted-foreground text-sm">No pending send requests.</p>
          ) : (
            <div className="flex flex-col gap-3">
              {outbox.map((item) => (
                <div key={item.id} className="rounded-md border p-3">
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <div>
                      <p className="font-medium text-sm">{item.subject || "(no subject)"}</p>
                      <p className="text-muted-foreground text-xs">
                        {item.mailbox_email} → {item.to.join(", ")}
                        {item.cc.length ? ` · cc ${item.cc.join(", ")}` : ""}
                      </p>
                      <p className="text-muted-foreground text-xs">{fmtTime(item.created_at)}</p>
                    </div>
                    <div className="flex gap-1">
                      <Button size="sm" disabled={busy === `approve-${item.id}`} onClick={() => void approve(item)}>
                        <CheckIcon className="size-3.5" /> Approve and send
                      </Button>
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={busy === `deny-${item.id}`}
                        onClick={() => void deny(item)}
                      >
                        Deny
                      </Button>
                    </div>
                  </div>
                  <pre className="mt-2 max-h-48 overflow-auto whitespace-pre-wrap break-words font-sans text-sm">
                    {item.body}
                  </pre>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="py-3">
          <CardTitle className="text-sm">Assign to a {workspace === "pentest" ? "project" : "program"}</CardTitle>
          <CardDescription>
            Tasks inherit these mailboxes. A task can have its own later selection; agents only see the assigned
            accounts. Allow agent send is off by default and still requires approval.
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          <div className="flex flex-wrap items-end gap-2">
            <div className="grid min-w-64 gap-2">
              <Label htmlFor="mail-project">{workspace === "pentest" ? "Project" : "Program"}</Label>
              <NativeSelect
                id="mail-project"
                value={selectedProject}
                onChange={(e) => setSelectedProject(e.target.value)}
              >
                <NativeSelectOption value="">Select…</NativeSelectOption>
                {projects.map((p) => (
                  <NativeSelectOption key={p.id} value={String(p.id)}>
                    {p.name}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </div>
            <Button
              variant="outline"
              size="sm"
              disabled={!selectedProject || busy === "grants"}
              onClick={() => void saveGrants()}
            >
              Save assignment
            </Button>
          </div>
          {selectedProject && mailboxes.length === 0 && (
            <p className="text-muted-foreground text-sm">Connect a mailbox first.</p>
          )}
          {selectedProject && mailboxes.length > 0 && (
            <div className="flex flex-col gap-2">
              {mailboxes.map((m) => {
                const grant = grants.find((g) => g.id === m.id);
                return (
                  <div key={m.id} className="flex flex-wrap items-center gap-3 rounded-md border px-3 py-2">
                    <input
                      type="checkbox"
                      id={`grant-${m.id}`}
                      checked={Boolean(grant)}
                      onChange={() => toggleGrant(m)}
                    />
                    <label htmlFor={`grant-${m.id}`} className="min-w-40 cursor-pointer text-sm">
                      {m.email_address}
                      <span className="ms-2 text-muted-foreground text-xs">{providerLabel(m.provider)}</span>
                    </label>
                    {grant ? (
                      <label className="ms-auto flex items-center gap-2 text-xs">
                        <input
                          type="checkbox"
                          checked={grant.allow_send}
                          disabled={!m.capabilities.includes("send")}
                          onChange={(e) => toggleSend(m, e.target.checked)}
                        />
                        Allow agent send (queued)
                      </label>
                    ) : null}
                  </div>
                );
              })}
              <p className="text-muted-foreground text-xs">
                To enable agent sending, first select the mailbox, then tick “Allow agent send (queued)”. The mailbox
                must be connected with send permission.
              </p>
            </div>
          )}
        </CardContent>
      </Card>

      <ConnectDialog
        open={connectOpen}
        onOpenChange={(open) => {
          setConnectOpen(open);
          if (!open) setConnectAccount(null);
        }}
        workspace={workspace}
        configured={configured}
        account={connectAccount}
        onConnected={() => void load()}
      />
      <MailboxBrowser
        mailbox={browse}
        open={Boolean(browse)}
        onOpenChange={(open) => {
          if (!open) setBrowse(null);
        }}
      />
      <ComposeDialog
        mailbox={compose}
        open={Boolean(compose)}
        onOpenChange={(open) => {
          if (!open) setCompose(null);
        }}
      />
    </div>
  );
}
