"use client";

import * as React from "react";

import { useRouter } from "next/navigation";

import { DownloadIcon, EyeIcon, FolderOpenIcon, Maximize2Icon, Minimize2Icon, PackageSearchIcon, RefreshCwIcon, SearchIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { formatBytes, formatShortDateTime } from "@/lib/format";
import { setVisibleInterval } from "@/lib/polling";
import type { LootEntry, LootListing } from "@/lib/types";
import { cn } from "@/lib/utils";

const KINDS = [
  "all",
  "database",
  "credentials",
  "key",
  "archive",
  "capture",
  "config",
  "script",
  "document",
  "other",
] as const;

const KIND_CLASS: Record<string, string> = {
  database: "border-emerald-500/40 text-emerald-600",
  credentials: "border-rose-500/40 text-rose-600",
  key: "border-amber-500/40 text-amber-600",
  archive: "border-sky-500/40 text-sky-600",
  capture: "border-violet-500/40 text-violet-600",
};

function parentDir(path: string): string {
  const i = path.lastIndexOf("/");
  return i > 0 ? path.slice(0, i) : "";
}

type Preview =
  | { path: string; name: string; state: "loading" }
  | { path: string; name: string; state: "text"; content: string }
  | { path: string; name: string; state: "none"; reason: string };

export function LootView({
  taskId,
  projectId,
  onOpenFile,
}: {
  taskId?: string;
  projectId?: number;
  onOpenFile?: (path: string) => void;
}) {
  const router = useRouter();
  const [listing, setListing] = React.useState<LootListing | null>(null);
  const [error, setError] = React.useState<string | null>(null);
  const [loading, setLoading] = React.useState(true);
  const [query, setQuery] = React.useState("");
  const [kind, setKind] = React.useState<string>("all");
  const [likelyOnly, setLikelyOnly] = React.useState(true);
  const [preview, setPreview] = React.useState<Preview | null>(null);
  const [expanded, setExpanded] = React.useState(false);

  const load = React.useCallback(async () => {
    try {
      const next = taskId ? await api.taskLoot(taskId) : projectId != null ? await api.projectLoot(projectId) : null;
      if (next) {
        setListing(next);
        setError(null);
      }
    } catch (e) {
      setError(String((e as Error)?.message ?? e));
    } finally {
      setLoading(false);
    }
  }, [taskId, projectId]);

  React.useEffect(() => {
    void load();
    const stop = setVisibleInterval(() => void load(), 20000);
    return stop;
  }, [load]);

  const rows = React.useMemo(() => {
    const all = listing?.entries ?? [];
    const q = query.trim().toLowerCase();
    return all.filter((e) => {
      if (likelyOnly && !e.likely) return false;
      if (kind !== "all" && e.kind !== kind) return false;
      if (q && !e.path.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [listing, query, kind, likelyOnly]);

  const openFile = (entry: LootEntry) => {
    if (onOpenFile) {
      onOpenFile(entry.path);
      return;
    }
    router.push(`/function/workspace?path=${encodeURIComponent(parentDir(entry.path))}`);
  };

  const loadPreview = React.useCallback(async (entry: { path: string; name: string }) => {
    setPreview({ path: entry.path, name: entry.name, state: "loading" });
    try {
      const file = await api.workspaceRead(entry.path);
      if (file.binary) {
        setPreview({ path: entry.path, name: entry.name, state: "none", reason: t("Binary file; download to inspect.") });
      } else if (file.too_large) {
        setPreview({
          path: entry.path,
          name: entry.name,
          state: "none",
          reason: t("File is too large to preview; download it."),
        });
      } else {
        setPreview({ path: entry.path, name: entry.name, state: "text", content: file.content ?? "" });
      }
    } catch (e) {
      setPreview({ path: entry.path, name: entry.name, state: "none", reason: String((e as Error)?.message ?? e) });
    }
  }, []);

  const view = (entry: LootEntry) => void loadPreview(entry);

  const download = (entry: LootEntry) => {
    api.workspaceDownload(entry.path).catch((e) => toast.error(String((e as Error)?.message ?? e)));
  };

  const counts = React.useMemo(() => {
    const m = new Map<string, number>();
    for (const e of listing?.entries ?? []) {
      if (e.likely) m.set(e.kind, (m.get(e.kind) ?? 0) + 1);
    }
    return m;
  }, [listing]);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-xs font-semibold">
          <PackageSearchIcon className="size-3.5 text-muted-foreground" />
          {t("Loot")}
          <span className="font-normal text-muted-foreground">
            {t("{count} likely / {total} files", {
              count: (listing?.entries ?? []).filter((e) => e.likely).length,
              total: listing?.entries.length ?? 0,
            })}
          </span>
        </div>
        <Button size="sm" variant="outline" onClick={() => void load()} disabled={loading}>
          <RefreshCwIcon className={`size-3.5 ${loading ? "animate-spin" : ""}`} />
        </Button>
      </div>

      {error && <p className="text-xs text-destructive">{error}</p>}

      <div className="flex flex-wrap items-end gap-2">
        <div className="relative">
          <SearchIcon className="pointer-events-none absolute start-2 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            className="h-8 w-64 ps-7 text-xs"
            placeholder={t("Search path or filename")}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </div>
        <NativeSelect value={kind} onChange={(e) => setKind(e.target.value)} className="h-8 w-40">
          {KINDS.map((k) => (
            <NativeSelectOption key={k} value={k}>
              {k === "all" ? t("All kinds") : `${k}${counts.get(k) ? ` (${counts.get(k)})` : ""}`}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        <label className="flex items-center gap-1 text-xs">
          <input type="checkbox" checked={likelyOnly} onChange={(e) => setLikelyOnly(e.target.checked)} />
          {t("Likely loot only")}
        </label>
      </div>

      {listing?.truncated && (
        <p className="text-xs text-amber-600">
          {t("Scan truncated at the safety limit; narrow the project or inspect the task directly.")}
        </p>
      )}

      {rows.length === 0 ? (
        <p className="text-xs text-muted-foreground">
          {loading ? t("Scanning task files…") : t("No loot matches this filter.")}
        </p>
      ) : (
        <div className="overflow-auto">
          <table className="w-full text-left text-xs">
            <thead>
              <tr className="border-b text-muted-foreground">
                <th className="p-1.5">{t("Kind")}</th>
                <th className="p-1.5">{t("File")}</th>
                {projectId != null && <th className="p-1.5">{t("Task")}</th>}
                <th className="p-1.5 text-right">{t("Size")}</th>
                <th className="p-1.5">{t("Modified")}</th>
                <th className="p-1.5">{t("Actions")}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((e) => (
                <tr key={e.path} className="border-b align-middle">
                  <td className="p-1.5">
                    <Badge variant="outline" className={KIND_CLASS[e.kind] ?? ""}>
                      {e.kind}
                    </Badge>
                  </td>
                  <td className="max-w-[28rem] p-1.5">
                    <div className="truncate font-medium" title={e.name}>
                      {e.name}
                    </div>
                    <div className="truncate font-mono text-[10px] text-muted-foreground" title={e.path}>
                      {e.path}
                    </div>
                  </td>
                  {projectId != null && (
                    <td className="whitespace-nowrap p-1.5">
                      #{e.task_id}
                      {e.task_name ? ` ${e.task_name}` : ""}
                    </td>
                  )}
                  <td className="p-1.5 text-right tabular-nums">{formatBytes(e.size)}</td>
                  <td className="whitespace-nowrap p-1.5 text-muted-foreground">
                    {formatShortDateTime(e.mtime)}
                  </td>
                  <td className="flex flex-wrap gap-1 p-1.5">
                    <Button size="sm" variant="outline" onClick={() => void view(e)}>
                      <EyeIcon className="size-3.5" /> {t("View")}
                    </Button>
                    <Button size="sm" variant="outline" onClick={() => download(e)}>
                      <DownloadIcon className="size-3.5" />
                    </Button>
                    <Button size="sm" variant="outline" onClick={() => openFile(e)}>
                      <FolderOpenIcon className="size-3.5" />
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <Dialog open={preview !== null} onOpenChange={(open) => !open && setPreview(null)}>
        <DialogContent
          className={cn(
            "flex max-h-[92dvh] flex-col gap-0 overflow-hidden p-0",
            expanded
              ? "h-[92dvh] w-[96vw] max-w-[96vw] sm:max-w-[96vw]"
              : "w-[min(96vw,80rem)] max-w-[min(96vw,80rem)] sm:max-w-[min(96vw,80rem)]",
          )}
        >
          <DialogHeader className="min-w-0 gap-0.5 border-b p-4 pe-12">
            <DialogTitle className="break-all font-mono text-sm leading-snug">{preview?.path}</DialogTitle>
            {preview && <span className="text-[11px] text-muted-foreground">{preview.name}</span>}
          </DialogHeader>
          <div className="flex min-h-0 flex-1 flex-col p-3">
            {preview?.state === "loading" && <p className="text-xs text-muted-foreground">{t("Loading…")}</p>}
            {preview?.state === "none" && <p className="text-xs text-muted-foreground">{preview.reason}</p>}
            {preview?.state === "text" && (
              <pre className="min-h-0 max-w-full flex-1 overflow-auto whitespace-pre-wrap break-words rounded-md border bg-muted/30 p-3 font-mono text-[11px] leading-relaxed">
                {preview.content}
              </pre>
            )}
          </div>
          <div className="flex flex-wrap items-center justify-end gap-2 border-t p-3">
            <Button
              size="sm"
              variant="ghost"
              onClick={() => setExpanded((v) => !v)}
              title={expanded ? t("Restore") : t("Fullscreen")}
            >
              {expanded ? <Minimize2Icon className="size-4" /> : <Maximize2Icon className="size-4" />}
              {expanded ? t("Restore") : t("Fullscreen")}
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={!preview || preview.state === "loading"}
              onClick={() => preview && void loadPreview(preview)}
            >
              <RefreshCwIcon className={cn("size-4", preview?.state === "loading" && "animate-spin")} />
              {t("Refresh")}
            </Button>
            {preview && (
              <Button
                size="sm"
                variant="outline"
                onClick={() =>
                  api
                    .workspaceDownload(preview.path)
                    .catch((e) => toast.error(String((e as Error)?.message ?? e)))
                }
              >
                <DownloadIcon className="size-4" /> {t("Download")}
              </Button>
            )}
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
