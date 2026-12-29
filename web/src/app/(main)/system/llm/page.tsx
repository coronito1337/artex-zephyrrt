"use client";

import * as React from "react";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ChevronRightIcon,
  DownloadIcon,
  Loader2Icon,
  LogInIcon,
  PlugZapIcon,
  PlusIcon,
  RotateCcwIcon,
  SaveIcon,
  StarIcon,
  Trash2Icon,
  ZapIcon,
} from "lucide-react";
import { toast } from "sonner";

import { ReadErrorNotice } from "@/components/read-error-notice";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useQueryState } from "@/hooks/use-query-state";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import {
  OPENAI_COMPATIBLE_BASE_PLACEHOLDER,
  OPENAI_COMPATIBLE_PRESET,
  openAICompatiblePresetMissingBaseURL,
  openAICompatiblePresetSelected,
} from "@/lib/openai-compatible";
import { POLL, refreshQueries } from "@/lib/query/client";
import { queryKeys } from "@/lib/query/keys";
import { useReadState } from "@/lib/query/use-fresh-read";
import type { LLMPoolMember, LLMPoolStatus, LLMProfile, OllamaUser } from "@/lib/types";
import { cn } from "@/lib/utils";

import { CachePolicyPreview } from "./_components/cache-policy-preview";
import { ProfileWindowHint } from "./_components/model-catalog";
import { ModelPicker } from "./_components/model-picker";
import { ProfileRetryFields, RetryPolicyPanel, ZERO_OVERRIDE } from "./_components/retry";
import { copilotPriceFor, copilotPriceStrings, copilotPricesMatch } from "./_state/copilot-pricing";
import { initialLLMPageState, llmPageReducer } from "./_state/llm-page.reducer";
import {
  catalogIsFallback,
  catalogNeedsBaseUrl,
  isOllamaCloudBase,
  ollamaConnectionFor,
  profileWindow,
  suggestedBaseUrlFor,
} from "./_state/model-catalog";
import {
  createProfileSheetState,
  type ProfileForm,
  type ProfileFormat,
  profileAffinityModes,
  profileSheetReducer,
  profileTimeoutConfirmed,
  profileTimeoutInput,
  profileTimeoutSaveStatus,
  profileTimeoutUpdate,
} from "./_state/profile-sheet.reducer";

// Renders a translated string, turning <b>…</b> spans into bold elements, so a sentence with emphasis stays one key.
function rich(s: string): React.ReactNode[] {
  return s.split(/<b>(.*?)<\/b>/).map((part, i) => (i % 2 === 1 ? <b key={i}>{part}</b> : part));
}

// The thinking switch (thinking.type) and the thinking effort (reasoning_effort) are two [independent] fields,
// each set on its own — some APIs have no thinking field and activate thinking via the effort parameter alone, hence the decoupling.
// An empty string in storage = the field is [not sent]; Radix Select rejects an empty value, so the UI uses "none"
// as the sentinel for not sent, converted to and from "" on load and save (NONE / fromStore / toStore).
const NONE = "none";
const fromStore = (v?: string) => (v ? v : NONE);
const toStore = (v: string) => (v === NONE ? "" : v);
const THINKING_TYPES: { value: string; label: string }[] = [
  { value: NONE, label: t("Not sent (default)") },
  { value: "disabled", label: t("Disabled") },
  { value: "enabled", label: t("Enabled") },
];
// Which request field name carries the output cap (only meaningful for the openai format). NONE ↔ "" shares the same sentinel conversion.
const MAX_TOKENS_FIELDS: { value: string; label: string }[] = [
  { value: NONE, label: t("max_tokens (default)") },
  { value: "max_completion_tokens", label: "max_completion_tokens" },
];
// The other formats hard-code their field names, so the option is meaningless for them; the hint texts spell this out.
const MAX_TOKENS_FIELD_HINTS: Record<string, string> = {
  openai: t(
    "Which key carries the cap. max_tokens is the default and the vast majority of compatible gateways only accept it; OpenAI's official reasoning models (the o series / GPT-5) conversely only accept max_completion_tokens and fail outright with unsupported_parameter when they receive max_tokens.",
  ),
  copilot: t(
    "Which key carries the cap for this Copilot model. Leave the default unless the model rejects max_tokens; Copilot's GPT-5-era models follow OpenAI's max_completion_tokens rule.",
  ),
  anthropic: t("Only selectable for the openai format. Anthropic's field name is fixed as max_tokens."),
  "openai-responses": t(
    "Only selectable for the openai format. The Responses API's field name is fixed as max_output_tokens.",
  ),
  ollama: t("Only selectable for the openai format. Ollama's field name is fixed as max_tokens."),
};
const OLLAMA_DEFAULT_BASE_URL = "http://127.0.0.1:11434/v1";
const OLLAMA_DOCKER_BASE_URL = "http://host.docker.internal:11434/v1";
const OLLAMA_CLOUD_BASE_URL = "https://ollama.com/v1";
const EFFORT_LEVELS: { value: string; label: string }[] = [
  { value: NONE, label: t("Not sent (default)") },
  { value: "low", label: "low" },
  { value: "medium", label: "medium" },
  { value: "high", label: "high" },
  { value: "xhigh", label: "xhigh" },
  { value: "max", label: "max" },
];

function cooldownText(secs: number) {
  if (secs <= 0) return "";
  if (secs < 60) return t("{n}s", { n: secs });
  return t("{n}min", { n: Math.ceil(secs / 60) });
}

// The "healthy or not" badge a profile shows on its card. A profile without a Key cannot send any request at all — say that before the breaker;
// the exception is Ollama, a keyless local server that IS callable without a key. The other states come from the pool's breaker
// records (with polling off no new records appear, so "healthy" = no known failure).
type Health = { label: string; cls: string; hint?: string };
function healthOf(p: LLMProfile, m?: LLMPoolMember): Health {
  if (!p.api_key_hint && p.format !== "ollama") {
    return {
      label: t("No Key configured"),
      cls: "border-muted-foreground/40 text-muted-foreground",
      hint: t("No API Key set; cannot be called"),
    };
  }
  if (m?.state === "tripped") {
    return {
      label:
        m.cooldown_secs > 0 ? t("Tripped · {cooldown}", { cooldown: cooldownText(m.cooldown_secs) }) : t("Tripped"),
      cls: "border-destructive/50 text-destructive",
      hint: m.last_error,
    };
  }
  if (m?.state === "degraded") {
    return {
      label: t("Degraded · failed {count} times", { count: m.fails }),
      cls: "border-amber-500/50 text-amber-600 dark:text-amber-400",
      hint: m.last_error,
    };
  }
  return { label: t("Healthy"), cls: "border-emerald-500/50 text-emerald-600 dark:text-emerald-400" };
}

// ─────────────────────────────────────────────────────────────────────────────
// Pool settings drawer
// ─────────────────────────────────────────────────────────────────────────────

function PoolSheet({
  open,
  onOpenChange,
  pool,
  error,
  onReload,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  pool: LLMPoolStatus | null;
  error: Error | null;
  onReload: () => Promise<void>;
}) {
  const [busy, setBusy] = React.useState(false);
  const queryClient = useQueryClient();

  async function toggle(patch: { llm_pool_enabled?: boolean; llm_pool_bind_fallback?: boolean }) {
    if (busy) return;
    setBusy(true);
    try {
      await api.setSettings(patch);
      void refreshQueries(queryClient, { queryKey: queryKeys.settings() });
      await onReload();
      if (patch.llm_pool_enabled !== undefined) {
        toast.success(patch.llm_pool_enabled ? t("LLM pool enabled") : t("LLM pool disabled"));
      } else {
        toast.success(t("Fallback settings updated"));
      }
    } catch (e) {
      toast.error(t("Failed to apply settings: {error}", { error: (e as Error).message }));
    } finally {
      setBusy(false);
    }
  }

  async function recover(id?: string) {
    try {
      await api.resetLLMPool(id);
      await onReload();
      toast.success(id ? t("Profile recovered") : t("All profiles recovered"));
    } catch (e) {
      toast.error(t("Recovery failed: {error}", { error: (e as Error).message }));
    }
  }

  const enabled = pool?.enabled ?? false;
  const chain = pool?.chain ?? [];
  // Members taking part in the pool (excluding those flagged "excluded from pool"), in the exact order the backend tries them.
  const inChain = chain.filter((m) => m.active || !m.excluded);
  const tripped = chain.filter((m) => m.state === "tripped");

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="right" className="flex flex-col gap-0 p-0 data-[side=right]:sm:max-w-lg">
        <SheetHeader className="px-4">
          <SheetTitle className="flex items-center gap-2">
            <ZapIcon className="size-4" /> {t("LLM Pool · Failover")}
          </SheetTitle>
          <SheetDescription>
            {rich(
              t(
                "When enabled, an Agent <b>without a pinned model</b> automatically fails over to the next config when the current one is unusable (insufficient balance / dead Key / rate limiting / service error).",
              ),
            )}
          </SheetDescription>
        </SheetHeader>

        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 pb-6">
          {!pool &&
            (error ? (
              <ReadErrorNotice error={error} onRetry={() => void onReload()} />
            ) : (
              <p className="text-muted-foreground text-sm">{t("Loading…")}</p>
            ))}
          <div className="flex items-center justify-between gap-4 rounded-lg border p-3">
            <div className="grid gap-0.5">
              <Label className="text-sm">{t("Enable pool")}</Label>
              <p className="text-muted-foreground text-xs">
                {t("Off by default. When off, only the active profile is ever used and a failure stays a failure.")}
              </p>
            </div>
            <Switch
              checked={enabled}
              disabled={busy || !pool}
              onCheckedChange={(v) => void toggle({ llm_pool_enabled: v })}
              aria-label={t("LLM pool toggle")}
            />
          </div>

          {enabled && (
            <>
              <div className="flex items-center justify-between gap-4 rounded-lg border p-3">
                <div className="grid gap-0.5">
                  <Label className="text-sm">{t("Also fall back when a pinned config fails")}</Label>
                  <p className="text-muted-foreground text-xs">
                    {t(
                      "Off by default: when an Agent or task pins a config, only that config is used and a failure stays a failure (no silent switch to another model). When enabled, a failing pinned config also falls back to the pool chain below.",
                    )}
                  </p>
                </div>
                <Switch
                  checked={pool?.bind_fallback ?? false}
                  disabled={busy || !pool}
                  onCheckedChange={(v) => void toggle({ llm_pool_bind_fallback: v })}
                  aria-label={t("Bound-config failure fallback toggle")}
                />
              </div>

              <Separator />

              <div className="grid gap-2">
                <div className="flex items-center justify-between">
                  <Label className="text-sm">{t("Pool order")}</Label>
                  {tripped.length > 0 && (
                    <Button size="sm" variant="ghost" onClick={() => void recover()}>
                      <RotateCcwIcon /> {t("Recover all")}
                    </Button>
                  )}
                </div>
                {inChain.length < 2 && (
                  <p className="text-muted-foreground text-xs">
                    {t(
                      "Only {count} usable profile(s) right now, so the pool has no effect — at least 2 usable profiles (API Key set, or Ollama) with pool participation are required.",
                      { count: inChain.length },
                    )}
                  </p>
                )}
                {chain.map((m) => {
                  const excluded = m.excluded && !m.active;
                  const order = excluded ? null : inChain.findIndex((x) => x.profile_id === m.profile_id) + 1;
                  return (
                    <div
                      key={m.profile_id}
                      className={cn(
                        "grid gap-1 rounded-lg border p-2.5 text-sm",
                        excluded && "opacity-55",
                        m.state === "tripped" && "border-destructive/40",
                      )}
                    >
                      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                        <span className="w-5 shrink-0 text-center font-mono text-muted-foreground text-xs">
                          {order ?? "—"}
                        </span>
                        <span className="font-medium">{m.name}</span>
                        {m.active && (
                          <Badge variant="outline" className="border-amber-400/50 text-amber-500">
                            {t("Active")}
                          </Badge>
                        )}
                        {excluded && <Badge variant="outline">{t("Excluded from pool")}</Badge>}
                        <div className="ms-auto flex items-center gap-2">
                          {m.state === "tripped" && m.cooldown_secs > 0 && (
                            <span className="text-muted-foreground text-xs">
                              {t("Cooldown {time}", { time: cooldownText(m.cooldown_secs) })}
                            </span>
                          )}
                          {m.state === "degraded" && (
                            <span className="text-muted-foreground text-xs">
                              {t("{count} consecutive failures", { count: m.fails })}
                            </span>
                          )}
                          {m.state !== "ok" && (
                            <Button
                              size="icon"
                              variant="ghost"
                              className="size-7"
                              aria-label={t("Recover now")}
                              title={t("Recover now: clears the breaker so the next call retries this profile")}
                              onClick={() => void recover(m.profile_id)}
                            >
                              <RotateCcwIcon className="size-3.5" />
                            </Button>
                          )}
                        </div>
                      </div>
                      <div className="flex flex-wrap items-center gap-x-3 ps-7 text-muted-foreground text-xs">
                        <code className="truncate font-mono">{m.model}</code>
                        {!m.active && <span>{t("Priority {priority}", { priority: m.priority })}</span>}
                      </div>
                      {m.last_error && (
                        <p className="truncate ps-7 font-mono text-muted-foreground text-xs" title={m.last_error}>
                          {m.last_error}
                        </p>
                      )}
                    </div>
                  );
                })}
                {pool && chain.length === 0 && (
                  <div className="rounded-lg border border-dashed p-4 text-center text-muted-foreground text-sm">
                    {t("No profiles yet")}
                  </div>
                )}
              </div>

              <div className="rounded-lg border border-dashed p-3 text-muted-foreground text-xs leading-relaxed">
                {t(
                  "The active profile is always first; the rest follow priority from high to low (set per profile). After a failure a profile enters a cooldown (60s → 5min → 30min), is skipped while cooling down, and switches back automatically once recovered. Profiles whose context window cannot fit the current request are skipped. Agents and tasks with a pinned model do not join the pool by default.",
                )}
              </div>
            </>
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}

// ─────────────────────────────────────────────────────────────────────────────
// Model profile drawer (create / edit share the same form)
// ─────────────────────────────────────────────────────────────────────────────

function profileFormOf(profile: LLMProfile | null): ProfileForm {
  const prices = {
    input: String(profile?.price_input_per_m ?? 0),
    output: String(profile?.price_output_per_m ?? 0),
    cacheRead: String(profile?.price_cache_read_per_m ?? 0),
    cacheWrite: String(profile?.price_cache_write_per_m ?? 0),
  };
  const published = profile?.format === "copilot" ? copilotPriceFor(profile.model) : undefined;
  return {
    name: profile?.name ?? "",
    format:
      profile?.format === "openai" ||
      profile?.format === "openai-responses" ||
      profile?.format === "ollama" ||
      profile?.format === "bedrock-gateway" ||
      profile?.format === "copilot"
        ? profile.format
        : "anthropic",
    // UI-only preset, never stored: re-derived from the saved base URL when a profile reopens.
    compatPreset: openAICompatiblePresetSelected(profile?.format, profile?.base_url),
    ollamaConnection: ollamaConnectionFor(profile?.base_url ?? ""),
    model: profile?.model ?? "",
    baseUrl: profile?.base_url ?? "",
    proxy: profile?.proxy ?? "",
    apiKey: "",
    copilotLoginId: "",
    // A saved profile whose prices still equal its model's published row keeps
    // following the model; a discounted or custom price has no source.
    pricesSource: published && copilotPricesMatch(prices, published) ? (profile?.model ?? "").trim() : "",
    rps: String(profile?.rate_per_second ?? 0),
    rpm: String(profile?.rate_per_minute ?? 0),
    cw: String(profile?.context_window_k ?? 0),
    contextMode: profile ? "manual" : "detect",
    prices,
    thinkingType: fromStore(profile?.thinking_type),
    effort: fromStore(profile?.reasoning_effort),
    priority: String(profile?.priority ?? 0),
    poolExclude: profile?.pool_exclude ?? false,
    streaming: profile?.streaming ?? true,
    maxTokens: String(profile?.max_tokens ?? 0),
    maxTokensField: fromStore(profile?.max_tokens_field),
    requestTimeout: profileTimeoutInput(profile),
    ...profileAffinityModes(profile),
    extraBody: profile?.extra_body ?? "{}",
    sessionHeaderKey: profile?.session_header_key ?? "",
    userAgent: profile?.user_agent ?? "",
    customHeaders: "",
    clearCustomHeaders: false,
    retry: profile?.retry ?? ZERO_OVERRIDE,
  };
}

// GitHub Copilot "sign in with GitHub": the OAuth device flow runs server-side,
// so the resulting token never reaches the browser. The sheet only ever holds a
// one-time login handle plus a mask of the token.
function CopilotSignIn({
  loginId,
  hint,
  onAuthorized,
}: {
  loginId: string;
  hint: string;
  onAuthorized: (loginId: string, hint: string) => void;
}) {
  // A custom GitHub application is the exception: by default the sign-in uses
  // GitHub's own Copilot app, so the field stays collapsed and untouched.
  const [clientId, setClientId] = React.useState("");
  const [builtin, setBuiltin] = React.useState(true);
  const [showCustom, setShowCustom] = React.useState(false);
  const [device, setDevice] = React.useState<{ id: string; code: string; uri: string } | null>(null);
  const [pending, setPending] = React.useState(false);
  const [error, setError] = React.useState("");
  // The poll loop must not restart on every render of the parent form.
  const authorizedRef = React.useRef(onAuthorized);
  authorizedRef.current = onAuthorized;

  React.useEffect(() => {
    let cancelled = false;
    api
      .copilotOAuth()
      .then((r) => {
        if (cancelled) return;
        setBuiltin(r.builtin);
        setClientId(r.builtin ? "" : r.client_id);
      })
      .catch(() => {
        if (!cancelled) setBuiltin(true);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  React.useEffect(() => {
    if (!device) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout>;
    const tick = async () => {
      try {
        const r = await api.pollCopilotDevice(device.id);
        if (cancelled) return;
        if (r.status === "authorized" && r.login_id) {
          authorizedRef.current(r.login_id, r.hint ?? "");
          setDevice(null);
          setError("");
          return;
        }
        if (r.status === "expired") {
          setError(t("The code expired; start the sign-in again."));
          setDevice(null);
          return;
        }
        if (r.status === "denied") {
          setError(t("Sign-in was cancelled on GitHub."));
          setDevice(null);
          return;
        }
        if (r.status === "error") {
          setError(r.error || t("Sign-in failed."));
          setDevice(null);
          return;
        }
      } catch (e) {
        if (!cancelled) {
          setError(t("Sign-in failed: {error}", { error: (e as Error).message }));
          setDevice(null);
        }
        return;
      }
      if (!cancelled) timer = setTimeout(tick, 5000);
    };
    timer = setTimeout(tick, 5000);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [device]);

  async function start() {
    setPending(true);
    setError("");
    try {
      // No client ID in the common case: the server uses GitHub's Copilot app.
      const r = await api.startCopilotDevice(clientId.trim() || undefined);
      if (!r.ok || !r.login_id || !r.user_code) {
        setError(r.error || t("Could not start the GitHub sign-in."));
        return;
      }
      setDevice({ id: r.login_id, code: r.user_code, uri: r.verification_uri || "https://github.com/login/device" });
    } catch (e) {
      setError(t("Could not start the GitHub sign-in: {error}", { error: (e as Error).message }));
    } finally {
      setPending(false);
    }
  }

  async function useBuiltinApp() {
    setError("");
    try {
      await api.saveCopilotOAuth("");
      setClientId("");
      setBuiltin(true);
      setShowCustom(false);
    } catch (e) {
      setError(t("Could not reset the GitHub app: {error}", { error: (e as Error).message }));
    }
  }

  return (
    <div className="grid gap-3 rounded-lg border bg-muted/30 p-3">
      <div className="grid gap-0.5">
        <p className="font-medium text-sm">{t("Sign in with GitHub")}</p>
        <p className="text-muted-foreground text-xs">
          {t(
            "Signs in as your own GitHub account and bills Copilot usage to it. The token stays on the server; only a mask is shown here.",
          )}
        </p>
      </div>

      {loginId ? (
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="secondary" className="font-mono">
            {t("Signed in {hint}", { hint: hint || "" })}
          </Badge>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              onAuthorized("", "");
              setError("");
            }}
          >
            {t("Sign in again")}
          </Button>
        </div>
      ) : device ? (
        <div className="grid gap-2">
          <p className="text-xs">{t("Enter this code on GitHub, then keep this dialog open:")}</p>
          <div className="flex flex-wrap items-center gap-2">
            <code className="rounded-md border bg-background px-2 py-1 font-mono text-base tracking-widest">
              {device.code}
            </code>
            <Button asChild variant="outline" size="sm">
              <a href={device.uri} target="_blank" rel="noreferrer">
                {t("Open github.com/login/device")}
              </a>
            </Button>
            <span className="flex items-center gap-1 text-muted-foreground text-xs">
              <Loader2Icon className="size-3 animate-spin" />
              {t("Waiting for authorization…")}
            </span>
          </div>
        </div>
      ) : (
        <div className="grid gap-2">
          {showCustom && (
            <div className="grid gap-1">
              <Label htmlFor="p-copilot-client-id" className="text-xs">
                {t("GitHub OAuth App client ID")}
              </Label>
              <Input
                id="p-copilot-client-id"
                className="font-mono"
                placeholder="Iv1.0123456789abcdef"
                value={clientId}
                onChange={(e) => setClientId(e.target.value)}
                spellCheck={false}
              />
              <p className="text-muted-foreground text-xs">{t("Leave empty to use GitHub's Copilot app.")}</p>
            </div>
          )}
          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" variant="outline" onClick={start} disabled={pending}>
              {pending ? <Loader2Icon className="animate-spin" /> : <LogInIcon />}
              {t("Start sign-in")}
            </Button>
            {builtin ? (
              <Button
                type="button"
                variant="link"
                size="xs"
                className="h-auto p-0"
                onClick={() => setShowCustom((v) => !v)}
              >
                {t("Use a different GitHub app")}
              </Button>
            ) : (
              <Button type="button" variant="link" size="xs" className="h-auto p-0" onClick={useBuiltinApp}>
                {t("Use GitHub's Copilot app")}
              </Button>
            )}
          </div>
        </div>
      )}

      {!loginId && !device && (
        <p className="text-muted-foreground text-xs">
          {t(
            "GitHub's Copilot app is used by default; no OAuth App has to be registered. Leave the API key empty: the sign-in provides it.",
          )}
        </p>
      )}
      {error && <p className="text-destructive text-xs">{error}</p>}
    </div>
  );
}

// Local Ollama sign-in. The local server owns the ollama.com credential; ZephyrRT
// asks /api/me who is signed in. When signed out, the server returns a
// https://ollama.com/connect?... URL that authorizes this server's public key.
// The browser opens that URL and this panel polls until the server reports the
// account. This is what makes community/cloud models usable through a local
// Ollama without passing an API key to ZephyrRT.
function OllamaSignIn({ baseUrl, proxy, profileId }: { baseUrl: string; proxy: string; profileId?: number }) {
  const [user, setUser] = React.useState<OllamaUser | null>(null);
  const [signinUrl, setSigninUrl] = React.useState("");
  const [pending, setPending] = React.useState(false);
  const [waiting, setWaiting] = React.useState(false);
  const [error, setError] = React.useState("");

  // A saved profile that is already signed in should show the account without
  // requiring a click. Failures stay silent here; "Sign in" reports them.
  React.useEffect(() => {
    if (!baseUrl.trim()) return;
    let cancelled = false;
    const timer = setTimeout(async () => {
      try {
        const r = await api.ollamaSession(baseUrl, proxy, profileId);
        if (cancelled || !r.ok) return;
        if (r.signed_in) {
          setUser(r.user ?? {});
          setSigninUrl("");
          return;
        }
        setSigninUrl(r.signin_url ?? "");
      } catch {
        // The server may not be running yet; the button below surfaces it.
      }
    }, 400);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [baseUrl, proxy, profileId]);

  React.useEffect(() => {
    if (!waiting) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout>;
    const tick = async () => {
      try {
        const r = await api.ollamaSession(baseUrl, proxy, profileId);
        if (cancelled) return;
        if (r.ok && r.signed_in) {
          setUser(r.user ?? {});
          setSigninUrl("");
          setWaiting(false);
          setError("");
          return;
        }
        if (!r.ok) {
          setError(r.error || t("Could not check the Ollama sign-in."));
          setWaiting(false);
          return;
        }
      } catch (e) {
        if (!cancelled) {
          setError(t("Could not check the Ollama sign-in: {error}", { error: (e as Error).message }));
          setWaiting(false);
        }
        return;
      }
      if (!cancelled) timer = setTimeout(tick, 2000);
    };
    timer = setTimeout(tick, 1500);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [waiting, baseUrl, proxy, profileId]);

  async function start() {
    setPending(true);
    setError("");
    try {
      let url = signinUrl;
      if (!url) {
        const r = await api.ollamaSession(baseUrl, proxy, profileId);
        if (!r.ok) {
          setError(r.error || t("Could not reach the Ollama server."));
          return;
        }
        if (r.signed_in) {
          setUser(r.user ?? {});
          setSigninUrl("");
          return;
        }
        url = r.signin_url || "";
        setSigninUrl(url);
      }
      if (!url) {
        setError(t("Ollama did not return a sign-in URL. Check that the server is up to date."));
        return;
      }
      if (!url.startsWith("https://ollama.com/")) {
        setError(t("Ollama returned an unexpected sign-in URL."));
        return;
      }
      window.open(url, "_blank", "noopener,noreferrer");
      setWaiting(true);
    } catch (e) {
      setError(t("Could not start the Ollama sign-in: {error}", { error: (e as Error).message }));
    } finally {
      setPending(false);
    }
  }

  async function signOut() {
    setPending(true);
    setError("");
    try {
      const r = await api.ollamaSignout(baseUrl, proxy, profileId);
      if (!r.ok) {
        setError(r.error || t("Could not sign out of Ollama."));
        return;
      }
      setUser(null);
      setSigninUrl("");
      setWaiting(false);
    } catch (e) {
      setError(t("Could not sign out of Ollama: {error}", { error: (e as Error).message }));
    } finally {
      setPending(false);
    }
  }

  return (
    <div className="grid gap-3 rounded-lg border bg-muted/30 p-3">
      <div className="grid gap-0.5">
        <p className="font-medium text-sm">{t("Ollama account")}</p>
        <p className="text-muted-foreground text-xs">
          {t(
            "Sign in to the local Ollama server to use cloud and community models without an API key. The credential stays on the Ollama server; ZephyrRT only asks who is signed in.",
          )}
        </p>
      </div>

      {user ? (
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="secondary">
            {t("Signed in as {name}", { name: user.name || user.email || t("Ollama account") })}
          </Badge>
          {user.plan && <span className="text-muted-foreground text-xs">{t("Plan: {plan}", { plan: user.plan })}</span>}
          <Button type="button" variant="ghost" size="sm" onClick={signOut} disabled={pending}>
            {t("Sign out")}
          </Button>
        </div>
      ) : waiting ? (
        <div className="flex flex-wrap items-center gap-2">
          <Button asChild variant="outline" size="sm">
            <a href={signinUrl} target="_blank" rel="noreferrer">
              {t("Open sign-in page")}
            </a>
          </Button>
          <span className="flex items-center gap-1 text-muted-foreground text-xs">
            <Loader2Icon className="size-3 animate-spin" />
            {t("Waiting for authorization…")}
          </span>
          <Button type="button" variant="link" size="xs" className="h-auto p-0" onClick={() => setWaiting(false)}>
            {t("Cancel")}
          </Button>
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="outline" size="sm" onClick={start} disabled={pending}>
            {pending ? <Loader2Icon className="animate-spin" /> : <LogInIcon />}
            {t("Sign in to Ollama")}
          </Button>
          <span className="text-muted-foreground text-xs">{t("Opens ollama.com to authorize this server.")}</span>
        </div>
      )}

      {error && <p className="text-destructive text-xs">{error}</p>}
    </div>
  );
}

// A local model is listed by its exact tag; a bare publisher/model matches the
// implicit :latest tag the server reports.
function ollamaModelInstalled(models: string[], model: string) {
  const id = model.trim();
  if (!id) return false;
  const bare = id.replace(/:latest$/, "");
  return models.some((m) => m === id || m.replace(/:latest$/, "") === bare);
}

// Pull a model into the local Ollama server. The backend starts the pull and
// returns a job id; this panel polls the progress and refreshes the model list
// when it completes. Large local downloads survive closing the sheet.
function PullOllamaModel({
  baseUrl,
  proxy,
  profileId,
  model,
  installed,
  onPulled,
}: {
  baseUrl: string;
  proxy: string;
  profileId?: number;
  model: string;
  installed: boolean;
  onPulled: () => void;
}) {
  const [pending, setPending] = React.useState(false);
  const [jobId, setJobId] = React.useState("");
  const [status, setStatus] = React.useState("");
  const [completed, setCompleted] = React.useState(0);
  const [total, setTotal] = React.useState(0);
  const [error, setError] = React.useState("");
  const [pulled, setPulled] = React.useState(false);
  const pulledRef = React.useRef(onPulled);
  pulledRef.current = onPulled;

  React.useEffect(() => {
    if (!jobId) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout>;
    const tick = async () => {
      try {
        const r = await api.ollamaPullStatus(jobId);
        if (cancelled) return;
        if (!r.ok) {
          setError(r.error || t("Pull job not found."));
          setJobId("");
          return;
        }
        setStatus(r.status ?? "");
        setCompleted(r.completed ?? 0);
        setTotal(r.total ?? 0);
        if (r.done) {
          setJobId("");
          if (r.error) {
            setError(r.error);
            return;
          }
          setPulled(true);
          pulledRef.current();
          return;
        }
      } catch (e) {
        if (!cancelled) {
          setError(t("Could not check the pull: {error}", { error: (e as Error).message }));
          setJobId("");
        }
        return;
      }
      if (!cancelled) timer = setTimeout(tick, 1000);
    };
    timer = setTimeout(tick, 800);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [jobId]);

  async function start() {
    setPending(true);
    setError("");
    setPulled(false);
    try {
      const r = await api.ollamaPull(baseUrl, model.trim(), proxy, profileId);
      if (!r.ok || !r.job_id) {
        setError(r.error || t("Could not start the pull."));
        return;
      }
      setJobId(r.job_id);
      setStatus(t("Starting pull…"));
    } catch (e) {
      setError(t("Could not start the pull: {error}", { error: (e as Error).message }));
    } finally {
      setPending(false);
    }
  }

  if (!model.trim()) return null;

  const percent = total > 0 ? Math.min(100, Math.floor((completed / total) * 100)) : 0;
  let content: React.ReactNode;
  if (installed || pulled) {
    content = <span className="text-muted-foreground">{t("Installed on the local Ollama server")}</span>;
  } else if (jobId) {
    content = (
      <>
        <Loader2Icon className="size-3 animate-spin text-muted-foreground" />
        <span>{status || t("Pulling…")}</span>
        {total > 0 && (
          <span className="text-muted-foreground">
            {percent}% · {Math.floor(completed / 1e6)} / {Math.floor(total / 1e6)} MB
          </span>
        )}
      </>
    );
  } else {
    content = (
      <>
        <Button type="button" size="sm" variant="outline" onClick={start} disabled={pending}>
          {pending ? <Loader2Icon className="animate-spin" /> : <DownloadIcon />}
          {t("Pull model")}
        </Button>
        <span className="text-muted-foreground">{t("Not installed on the local Ollama server.")}</span>
      </>
    );
  }
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs">
      {content}
      {error && <span className="text-destructive">{error}</span>}
    </div>
  );
}

function warnProfileReload() {
  toast.warning(t("Profile saved, but the active profile could not be reloaded."), {
    duration: 15000,
    action: {
      label: t("Retry"),
      onClick: async () => {
        const result = await api.reloadActiveLLMProfile().catch(() => null);
        if (result?.active_profile_reload === "applied") toast.success(t("Active profile reloaded."));
        else if (result?.active_profile_reload === "inactive") toast.info(t("No active profile."));
        else warnProfileReload();
      },
    },
  });
}

function ProfileSheet({
  profile,
  ready,
  open,
  onOpenChange,
  onSaved,
}: {
  profile: LLMProfile | null; // null = create
  ready: boolean;
  open: boolean;
  onOpenChange: (o: boolean) => void;
  onSaved: (id: string) => void;
}) {
  const isNew = !profile;
  const [state, dispatch] = React.useReducer(profileSheetReducer, null, () =>
    createProfileSheetState(profileFormOf(null), ""),
  );
  const { form, keyHint } = state;
  // Mask of a token obtained in this session through the GitHub sign-in.
  const [loginHint, setLoginHint] = React.useState("");
  // Memory-only: credentials are never persisted to browser storage.
  const draft = React.useRef<ProfileForm | null>(null);
  const {
    name,
    format,
    compatPreset,
    ollamaConnection,
    model,
    baseUrl,
    proxy,
    apiKey,
    copilotLoginId,
    rps,
    rpm,
    prices,
    thinkingType,
    effort,
    priority,
    poolExclude,
    streaming,
    maxTokens,
    maxTokensField,
    requestTimeout,
    extraBody,
    sessionHeaderMode,
    sessionRecoveryMode,
    promptCacheKeyMode,
    sessionHeaderKey,
    userAgent,
    customHeaders,
    clearCustomHeaders,
    retry,
  } = form;
  const { items: models, open: modelsOpen, query: modelQuery } = state.models;
  const windowInfo = profileWindow(form);
  const { cw } = windowInfo;
  const needsBaseUrl = compatPreset || catalogNeedsBaseUrl(form);
  const missingBaseUrl = openAICompatiblePresetMissingBaseURL(needsBaseUrl, baseUrl);
  // Does the profile still bill at GitHub's published Copilot rate for this model?
  const copilotPrice = format === "copilot" ? copilotPriceFor(model) : undefined;
  const copilotPricesAligned = copilotPrice ? copilotPricesMatch(prices, copilotPrice) : false;

  const setField = (patch: Partial<Omit<ProfileForm, "customHeaders" | "clearCustomHeaders">>) =>
    dispatch({ type: "formFieldChanged", patch });

  function extraBodyForRequest(): string | null {
    if (format !== "openai-responses") return "{}";
    const value = extraBody.trim() || "{}";
    try {
      const parsed = JSON.parse(value);
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error("object required");
    } catch {
      toast.error(t("Extra arguments must be a JSON object"));
      return null;
    }
    return value;
  }

  // Copilot prices are published in USD per 1M tokens; the four price fields
  // are exactly that shape, so one click reproduces the credit charge.
  function fillCopilotPrices() {
    const price = copilotPriceFor(model);
    if (!price) {
      toast.error(t("No published Copilot price for this model; enter the four prices manually."));
      return;
    }
    dispatch({ type: "copilotPricesFilled", model, prices: copilotPriceStrings(price) });
    toast.success(t("Filled from GitHub's Copilot price list ({model}).", { model: price.label }));
  }

  // Editing reloads the saved profile; creating resumes the unfinished draft.
  React.useEffect(() => {
    if (!open) return;
    setLoginHint("");
    dispatch({
      type: "opened",
      form: profile ? profileFormOf(profile) : (draft.current ?? profileFormOf(null)),
      keyHint: profile?.api_key_hint ?? "",
    });
  }, [open, profile]);

  const profileId = profile ? Number(profile.id) : undefined;
  // An old endpoint's model list must never supply limits to a new route or a reopened sheet.
  const route = React.useMemo(
    () => ({
      id: Symbol("profile route"),
      open,
      load: () => api.fetchLLMModels(format, baseUrl, apiKey, proxy, profileId, copilotLoginId || undefined, model),
    }),
    [open, profileId, format, baseUrl, apiKey, proxy, copilotLoginId, model],
  );
  const timeoutSeconds = Math.min(86400, Math.max(-1, Math.trunc(Number(requestTimeout) || 0)));
  const activeRoute = React.useRef(route.id);
  const activeTimeout = React.useRef(timeoutSeconds);
  React.useLayoutEffect(() => {
    activeRoute.current = route.id;
    activeTimeout.current = timeoutSeconds;
  }, [route, timeoutSeconds]);

  // Case-insensitive substring filter, so a provider prefix ("deepseek/") or a
  // fragment ("flash") is enough to narrow a 400-entry list.
  const modelsRequest = useMutation({
    gcTime: 0,
    mutationFn: (_: { revision: symbol }) => route.load(),
    // The picker owns its own states: it shows the spinner, the list and any
    // error inline, so a toast on top of that would only repeat it.
    onSuccess: (r, { revision }) => {
      // An answer from a previous route must never describe the current one.
      if (revision !== activeRoute.current) return;
      if (r.ok && r.models && r.models.length > 0) {
        dispatch({ type: "modelsLoaded", models: r.models, limits: r.limits });
      }
    },
  });
  const loadingModels = modelsRequest.isPending && modelsRequest.variables?.revision === route.id;
  // A route without a credential cannot list models, so the picker offers the
  // built-in catalogue instead of a request that is bound to fail. Ollama lists
  // keylessly; the Bedrock gateway has no list endpoint at all.
  const ollamaCloud = format === "ollama" && isOllamaCloudBase(baseUrl);
  const canFetchModels =
    format !== "bedrock-gateway" &&
    (format === "ollama"
      ? !ollamaCloud || apiKey.trim() !== "" || keyHint !== ""
      : apiKey.trim() !== "" || keyHint !== "" || copilotLoginId !== "");
  const currentListAttempt = modelsRequest.variables?.revision === route.id;
  let modelListError: string | undefined;
  if (currentListAttempt) {
    if (modelsRequest.error) modelListError = modelsRequest.error.message;
    else if (modelsRequest.data?.ok === false) modelListError = modelsRequest.data.error;
  }
  // The endpoint's list replaces the catalogue only once it actually delivered one.
  const liveListUsable = currentListAttempt && models.length > 0 && modelListError === undefined;

  function loadModels() {
    if (!route.open || loadingModels || !canFetchModels) return;
    if (missingBaseUrl) return; // the base-URL field explains this one itself
    modelsRequest.mutate({ revision: route.id });
  }

  // Opening the picker asks the endpoint once; the built-in catalogue covers the
  // cases where asking is pointless.
  function openModelPicker() {
    if (!canFetchModels || loadingModels || models.length > 0) return;
    loadModels();
  }

  const testRequest = useMutation({
    mutationFn: ({ requestExtraBody, timeout }: { requestExtraBody: string; revision: symbol; timeout: number }) =>
      // Test with the thinking parameters the profile would actually run, so a model that does not support the field fails here,
      // not when a task is already running. Pass the profile id: with the Key input left empty, the stored Key is used.
      api.testLLM(
        format,
        model,
        baseUrl,
        apiKey,
        proxy,
        toStore(thinkingType),
        toStore(effort),
        profileId,
        streaming,
        sessionHeaderKey.trim(),
        userAgent.trim(),
        customHeaders,
        // Test with the output-cap key the profile would actually send (OpenAI reasoning models reject max_tokens).
        format === "openai" || format === "copilot" ? toStore(maxTokensField) : "",
        {
          session_header_mode: sessionHeaderMode,
          session_recovery_mode: sessionRecoveryMode,
          prompt_cache_key_mode: promptCacheKeyMode,
        },
        requestExtraBody,
        timeout,
        copilotLoginId || undefined,
      ),
    onSuccess: (r, { revision, timeout }) => {
      if (revision !== activeRoute.current || timeout !== activeTimeout.current) return;
      // Some providers support inference but not model discovery. Keep that lookup optional.
      if (r.ok && !models.length) loadModels();
      if (r.ok && !profileTimeoutConfirmed(timeout, r.request_timeout_seconds)) {
        toast.warning(t("Connected, but the server did not confirm the timeout used for this test."));
        return;
      }
      // Show the reply too: only when the model demonstrably spoke is this the same as working inside a session.
      if (r.ok)
        toast.success(
          t("Draft connection succeeded · {latency}ms · {model}", {
            latency: r.latency_ms ?? "?",
            model: r.model ?? model,
          }),
          {
            description: [
              r.reply ? t("Reply: {reply}", { reply: r.reply }) : "",
              r.policy
                ? t("Platform: {platform}; session header: {header}; cache key: {key}; recovery: {recovery}", {
                    platform: r.policy.platform,
                    header: r.policy.session_header || t("none"),
                    key: r.policy.prompt_cache_key ? t("on") : t("off"),
                    recovery: r.policy.recover_session ? t("on") : t("off"),
                  })
                : "",
            ]
              .filter(Boolean)
              .join("\n"),
          },
        );
      else toast.error(t("Connection failed: {error}", { error: r.error ?? t("unknown") }));
    },
    onError: (e, { revision, timeout }) => {
      if (revision === activeRoute.current && timeout === activeTimeout.current)
        toast.error(t("Test error: {error}", { error: e.message }));
    },
  });
  const testing = testRequest.isPending;

  function testConnection() {
    if (testing) return;
    if (missingBaseUrl) {
      toast.error(t("A custom endpoint needs a base URL"));
      return;
    }
    const requestExtraBody = extraBodyForRequest();
    if (requestExtraBody === null) return;
    testRequest.mutate({ requestExtraBody, revision: route.id, timeout: timeoutSeconds });
  }

  const retest = useMutation({
    mutationFn: api.testSavedLLMProfile,
    onSuccess: (r) => {
      if (!r.ok) toast.error(t("Connection failed: {error}", { error: r.error ?? t("unknown") }));
      else if (r.request_timeout_seconds === undefined)
        toast.warning(t("Connected, but the server did not confirm the timeout used for this test."));
      else
        toast.success(t("Connected · {latency}ms · {model}", { latency: r.latency_ms ?? "?", model: r.model ?? "?" }));
    },
    onError: (e) => toast.error(t("Test error: {error}", { error: e.message })),
  });

  const saveRequest = useMutation({
    mutationFn: ({ draftTimeout: _, ...body }: Parameters<typeof api.saveLLMProfile>[0] & { draftTimeout: number }) =>
      api.saveLLMProfile(body),
    gcTime: 0,
    onSettled: () => {
      saveRequest.reset();
    },
    onSuccess: ({ id, request_timeout_seconds: confirmedTimeout, active_profile_reload: reload }, saved) => {
      // Older APIs accept unknown fields and return only the profile ID.
      const status = profileTimeoutSaveStatus(saved.draftTimeout, saved.request_timeout_seconds, confirmedTimeout);
      if (status === "changed")
        toast.warning(t("Profile saved. The timeout was updated in another session."), {
          action: { label: t("Test saved profile"), onClick: () => retest.mutate(id) },
        });
      else if (status === "unconfirmed")
        toast.warning(
          t(
            "Profile saved, but the server did not confirm the timeout. Check the server version and save the timeout again.",
          ),
        );
      if (reload === "failed") warnProfileReload();
      else if (status === "saved") {
        toast.success(
          saved.id === undefined
            ? t('Created: {name} (use "Set as active" on its card to enable it)', { name: saved.name })
            : t("Saved"),
        );
      }
      if (saved.id === undefined) draft.current = null;
      onSaved(String(id));
      onOpenChange(false);
    },
    onError: (e) => toast.error(t("Save failed: {error}", { error: e.message })),
  });
  const saving = saveRequest.isPending;
  const resolvingWindow = form.contextMode !== "manual" && (testing || loadingModels);
  const saveDisabled = saving || resolvingWindow || (!!profile && !ready);

  function save() {
    if (!name.trim() || !model.trim()) {
      toast.error(t("Please fill in a name and a model"));
      return;
    }
    if (missingBaseUrl) {
      toast.error(t("A custom endpoint needs a base URL"));
      return;
    }
    if (saveDisabled) return;
    const requestExtraBody = extraBodyForRequest();
    if (requestExtraBody === null) return;
    saveRequest.mutate({
      draftTimeout: timeoutSeconds,
      ...(profile ? { id: Number(profile.id) } : {}),
      name: name.trim(),
      format,
      model: model.trim(),
      base_url: baseUrl.trim(),
      proxy: proxy.trim(),
      api_key: apiKey,
      ...(format === "copilot" && copilotLoginId ? { copilot_login_id: copilotLoginId } : {}),
      rate_per_second: Number(rps) || 0,
      rate_per_minute: Number(rpm) || 0,
      context_window_k: Number(cw) || 0,
      price_input_per_m: Math.max(0, Number(prices.input) || 0),
      price_output_per_m: Math.max(0, Number(prices.output) || 0),
      price_cache_read_per_m: Math.max(0, Number(prices.cacheRead) || 0),
      price_cache_write_per_m: Math.max(0, Number(prices.cacheWrite) || 0),
      thinking_type: toStore(thinkingType),
      reasoning_effort: toStore(effort),
      priority: Number(priority) || 0,
      pool_exclude: poolExclude,
      streaming,
      max_tokens: Math.max(0, Number(maxTokens) || 0),
      // The field-name switch only matters for the Chat Completions formats (openai, copilot); every other format
      // falls back to the default, and the backend re-applies the same normalization; this just keeps the UI
      // from sending contradictory values.
      max_tokens_field: format === "openai" || format === "copilot" ? toStore(maxTokensField) : "",
      request_timeout_seconds: profileTimeoutUpdate(profile, timeoutSeconds),
      extra_body: requestExtraBody,
      session_header_key: sessionHeaderKey.trim(),
      user_agent: userAgent.trim(),
      custom_headers: format === "bedrock-gateway" ? customHeaders : "",
      clear_custom_headers: clearCustomHeaders,
      session_header_mode: sessionHeaderMode,
      session_recovery_mode: sessionRecoveryMode,
      prompt_cache_key_mode: promptCacheKeyMode,
      retry,
    });
  }

  let keyPlaceholder = "sk-…";
  let keyLabel = "API Key";
  let basePlaceholder = format === "anthropic" ? "https://<host>" : "https://api.openai.com/v1";
  let baseLabel = needsBaseUrl ? t("Base URL (required)") : t("Base URL (optional)");
  if (format === "ollama") {
    keyPlaceholder = ollamaCloud
      ? t("ollama_… (required for Ollama Cloud)")
      : t("optional — a local Ollama server runs keyless");
    keyLabel = ollamaCloud ? t("Ollama API Key") : t("API Key (optional for local Ollama)");
    let presetUrl = OLLAMA_DEFAULT_BASE_URL;
    if (ollamaCloud || ollamaConnection === "cloud") presetUrl = OLLAMA_CLOUD_BASE_URL;
    else if (ollamaConnection === "docker") presetUrl = OLLAMA_DOCKER_BASE_URL;
    basePlaceholder = presetUrl;
  } else if (format === "bedrock-gateway") {
    keyLabel = "Bearer token";
    baseLabel = "Gateway base URL (required)";
    basePlaceholder = "https://gateway.example.com/bedrock";
    if (keyHint) keyPlaceholder = t("Set ({hint}); leave empty to keep it", { hint: keyHint });
  } else if (format === "copilot") {
    keyLabel = t("GitHub token");
    baseLabel = t("Base URL (optional)");
    basePlaceholder = "https://api.githubcopilot.com";
    keyPlaceholder = t("github_pat_… or sign in below");
    if (keyHint) keyPlaceholder = t("Set ({hint}); leave empty to keep it", { hint: keyHint });
  } else if (keyHint) {
    keyPlaceholder = t("Set ({hint}); leave empty to keep it", { hint: keyHint });
  }
  if (needsBaseUrl && format !== "anthropic") basePlaceholder = OPENAI_COMPATIBLE_BASE_PLACEHOLDER;

  let modelPlaceholder = "claude-opus-4-8";
  if (format === "ollama") {
    modelPlaceholder = "llama3.2";
    if (ollamaConnection === "docker") modelPlaceholder = "publisher/model";
    else if (ollamaConnection === "cloud") modelPlaceholder = "gemma4:31b";
  }
  let ollamaHelp = t(
    "Keyless local Ollama. The URL is called by the ZephyrRT server, not by your browser; in Docker use the Docker-host option.",
  );
  if (ollamaConnection === "cloud") {
    ollamaHelp = t(
      "Hosted Ollama Cloud with an Ollama API key. Community/private models are library-only here and return 404; use the Docker-host option for those.",
    );
  } else if (ollamaConnection === "docker") {
    ollamaHelp = t(
      "Run ollama signin on the Docker host, then pull a model here: cloud models use model:cloud; community models use the exact publisher/model name (no :cloud). The server must listen on the host (OLLAMA_HOST=0.0.0.0), and host.docker.internal:11434 must be listed in ARTEX_LLM_PRIVATE_ENDPOINTS.",
    );
  } else if (ollamaConnection === "custom") {
    ollamaHelp = t(
      "Enter the /v1 base URL of an Ollama-compatible server. Local and private addresses must be listed in ARTEX_LLM_PRIVATE_ENDPOINTS.",
    );
  }

  const advancedSettings = (
    <Collapsible className="border-t pt-2">
      <CollapsibleTrigger asChild>
        <Button variant="ghost" className="group w-full justify-start gap-2">
          <ChevronRightIcon className="size-4 text-muted-foreground transition-transform group-data-[state=open]:rotate-90" />
          {t("Advanced settings")}
        </Button>
      </CollapsibleTrigger>
      {/* Keep the retry inputs' local text and the cache preview mounted when collapsed. */}
      <CollapsibleContent forceMount className="data-[state=closed]:hidden">
        <div className="flex flex-col gap-4 pt-4">
          {format === "openai-responses" && (
            <div className="grid gap-2">
              <Label htmlFor="p-extra-body">{t("Extra arguments (JSON)")}</Label>
              <textarea
                id="p-extra-body"
                className="min-h-20 w-full rounded-md border bg-background px-3 py-2 font-mono text-sm"
                value={extraBody}
                onChange={(e) => setField({ extraBody: e.target.value })}
                spellCheck={false}
              />
              <p className="text-muted-foreground text-xs">{t("Merged into each Responses API request.")}</p>
            </div>
          )}

          {format === "bedrock-gateway" && (
            <div className="grid gap-2">
              <Label htmlFor="p-custom-headers">Custom gateway headers (optional)</Label>
              <textarea
                id="p-custom-headers"
                className="min-h-20 w-full rounded-md border bg-background px-3 py-2 font-mono text-sm"
                placeholder="X-Example-Route: demo"
                value={customHeaders}
                onChange={(e) => dispatch({ type: "customHeadersChanged", customHeaders: e.target.value })}
                spellCheck={false}
              />
              <p className="text-muted-foreground text-xs">
                One Name: Value per line. Values are encrypted and cannot be viewed after saving. Leave blank to keep
                saved headers.
              </p>
              {profile?.custom_headers_set && (
                <label className="flex items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    checked={clearCustomHeaders}
                    onChange={(e) => dispatch({ type: "clearCustomHeadersChanged", clear: e.target.checked })}
                  />
                  Clear saved custom headers
                </label>
              )}
            </div>
          )}

          <div className="grid gap-2">
            <Label htmlFor="p-proxy">{t("Proxy (optional)")}</Label>
            <Input
              id="p-proxy"
              className="font-mono"
              placeholder="socks5://user:pass@127.0.0.1:1080 · http://127.0.0.1:8080"
              value={proxy}
              onChange={(e) => dispatch({ type: "formFieldChanged", patch: { proxy: e.target.value } })}
            />
            <p className="text-muted-foreground text-xs">
              {t(
                "Only outbound LLM requests go through this proxy; http/https/socks5 are supported, optionally with credentials (e.g. socks5://user:pass@host:port — URL-encode the password if it contains special characters). Leave empty for no proxy (direct connection).",
              )}
            </p>
          </div>

          <div className="grid gap-2">
            <Label htmlFor="p-session-header-mode">{t("Session routing header")}</Label>
            <Select
              value={sessionHeaderMode}
              onValueChange={(v) =>
                dispatch({ type: "formFieldChanged", patch: { sessionHeaderMode: v as typeof sessionHeaderMode } })
              }
            >
              <SelectTrigger id="p-session-header-mode">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="auto">{t("Automatic")}</SelectItem>
                <SelectItem value="custom">{t("Custom")}</SelectItem>
                <SelectItem value="off">{t("Off")}</SelectItem>
              </SelectContent>
            </Select>
            <p className="text-muted-foreground text-xs">
              {t(
                "Automatic uses verified defaults for the endpoint and API format. Unknown endpoints send no routing header.",
              )}
            </p>
            {sessionHeaderMode === "custom" && (
              <Input
                id="p-session-header"
                className="font-mono"
                placeholder={t("e.g. x-session-id")}
                value={sessionHeaderKey}
                onChange={(e) => dispatch({ type: "formFieldChanged", patch: { sessionHeaderKey: e.target.value } })}
              />
            )}
          </div>

          <div className="grid gap-2">
            <Label htmlFor="p-session-recovery-mode">{t("Expired session recovery")}</Label>
            <Select
              value={sessionRecoveryMode}
              onValueChange={(v) =>
                dispatch({ type: "formFieldChanged", patch: { sessionRecoveryMode: v as typeof sessionRecoveryMode } })
              }
            >
              <SelectTrigger id="p-session-recovery-mode">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="auto">{t("Automatic")}</SelectItem>
                <SelectItem value="off">{t("Off")}</SelectItem>
              </SelectContent>
            </Select>
            <p className="text-muted-foreground text-xs">
              {t("Known expired bindings can recover once per call. Your conversation stays the same.")}
            </p>
          </div>

          <div className="grid gap-2">
            <Label htmlFor="p-prompt-cache-key-mode">{t("Prompt cache key")}</Label>
            <Select
              value={promptCacheKeyMode}
              onValueChange={(v) =>
                dispatch({ type: "formFieldChanged", patch: { promptCacheKeyMode: v as typeof promptCacheKeyMode } })
              }
            >
              <SelectTrigger id="p-prompt-cache-key-mode">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="auto">{t("Automatic")}</SelectItem>
                <SelectItem value="session" disabled={format === "anthropic" || format === "bedrock-gateway"}>
                  {t("Use session key")}
                </SelectItem>
                <SelectItem value="off">{t("Off")}</SelectItem>
              </SelectContent>
            </Select>
            <p className="text-muted-foreground text-xs">
              {t(
                "Automatic sends a stable key only for verified endpoints. Use session key for a compatible Chat or Responses gateway. Off disables this field, not the provider cache.",
              )}
            </p>
          </div>

          <div className="grid gap-2">
            <Label htmlFor="p-user-agent">{t("Custom User-Agent (optional)")}</Label>
            <Input
              id="p-user-agent"
              className="font-mono"
              placeholder={t("e.g. my-app/1.0 (empty = default UA)")}
              value={userAgent}
              onChange={(e) => dispatch({ type: "formFieldChanged", patch: { userAgent: e.target.value } })}
            />
            <p className="text-muted-foreground text-xs">
              {rich(
                t(
                  "Overrides the <b>User-Agent</b> header on every outbound LLM request. Useful for gateways that route or allow-list by User-Agent. Leave empty to keep the default User-Agent unchanged.",
                ),
              )}
            </p>
          </div>

          <CachePolicyPreview
            enabled={open}
            input={{
              provider: format,
              base_url: baseUrl,
              session_header_key: sessionHeaderKey,
              session_header_mode: sessionHeaderMode,
              session_recovery_mode: sessionRecoveryMode,
              prompt_cache_key_mode: promptCacheKeyMode,
            }}
          />

          <div className="grid gap-4 sm:grid-cols-3">
            <div className="grid gap-2">
              <Label htmlFor="p-rps">{t("Rate limit per second")}</Label>
              <Input
                id="p-rps"
                type="number"
                min={0}
                value={rps}
                onChange={(e) => dispatch({ type: "formFieldChanged", patch: { rps: e.target.value } })}
              />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="p-rpm">{t("Rate limit per minute")}</Label>
              <Input
                id="p-rpm"
                type="number"
                min={0}
                value={rpm}
                onChange={(e) => dispatch({ type: "formFieldChanged", patch: { rpm: e.target.value } })}
              />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="p-cw">{t("Context window (K)")}</Label>
              <Input
                id="p-cw"
                type="number"
                min={0}
                max={1000}
                value={cw}
                onChange={(e) => dispatch({ type: "formFieldChanged", patch: { cw: e.target.value } })}
                placeholder="200"
              />
            </div>
          </div>
          <p className="-mt-2 text-muted-foreground text-xs">
            {t(
              "Rate limits of 0 mean unlimited, shared across all agents. The context window is in K (thousand tokens); 0 = the 200K default, capped at 1000 (i.e. 1M). Setting it too high keeps compression from ever triggering.",
            )}
          </p>

          {format === "copilot" && (
            <div className="grid gap-2 rounded-lg border border-dashed p-3">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <p className="max-w-md text-muted-foreground text-xs leading-relaxed">
                  {t(
                    "Copilot bills each call per token in AI credits (1 credit = $0.01). Filling these four prices from GitHub's published Copilot list makes the Costs view match your Copilot bill.",
                  )}
                </p>
                <Button type="button" variant="outline" size="sm" onClick={fillCopilotPrices}>
                  {t("Use Copilot list prices")}
                </Button>
              </div>
              {copilotPrice ? (
                <div className="grid gap-1">
                  <p className={copilotPricesAligned ? "text-muted-foreground text-xs" : "text-amber-500 text-xs"}>
                    {copilotPricesAligned
                      ? t("Prices match GitHub's published rates for {model}.", { model: copilotPrice.label })
                      : t("Prices differ from GitHub's published rates for {model}.", { model: copilotPrice.label })}
                  </p>
                  {copilotPrice.long && copilotPricesAligned && (
                    <p className="text-muted-foreground text-xs">
                      {t(
                        "From {threshold} input tokens GitHub bills this model's long-context rate: {input} in / {output} out per 1M.",
                        {
                          threshold: `${Math.round(copilotPrice.long.threshold / 1000)}K`,
                          input: copilotPrice.long.input,
                          output: copilotPrice.long.output,
                        },
                      )}
                    </p>
                  )}
                </div>
              ) : (
                <p className="text-muted-foreground text-xs">
                  {t("No published Copilot price for this model; enter the four prices manually.")}
                </p>
              )}
            </div>
          )}

          <div className="grid gap-4 sm:grid-cols-4">
            {(
              [
                ["input", t("Input price")],
                ["output", t("Output price")],
                ["cacheRead", t("Cache read price")],
                ["cacheWrite", t("Cache write price")],
              ] as const
            ).map(([key, label]) => (
              <div key={key} className="grid gap-2">
                <Label htmlFor={`p-price-${key}`}>{label}</Label>
                <Input
                  id={`p-price-${key}`}
                  type="number"
                  min={0}
                  step="any"
                  value={prices[key]}
                  onChange={(e) =>
                    dispatch({ type: "formFieldChanged", patch: { prices: { ...prices, [key]: e.target.value } } })
                  }
                />
              </div>
            ))}
          </div>
          <p className="-mt-2 text-muted-foreground text-xs">
            {t("Optional. EUR per 1M tokens, used to compute the cost of this profile's token usage. 0 = not priced.")}
          </p>

          <div className="grid gap-3 rounded-lg border p-3">
            <div className="flex items-center justify-between gap-4">
              <div className="grid gap-0.5">
                <Label htmlFor="p-priority" className="text-sm">
                  {t("Pool priority")}
                </Label>
                <p className="text-muted-foreground text-xs">
                  {t(
                    "Higher numbers are picked first; the active profile is always first regardless of this value. Profiles with equal priority take turns leading, spreading quota naturally.",
                  )}
                </p>
              </div>
              <Input
                id="p-priority"
                type="number"
                className="w-24 shrink-0"
                value={priority}
                onChange={(e) => dispatch({ type: "formFieldChanged", patch: { priority: e.target.value } })}
              />
            </div>
            <div className="flex items-center justify-between gap-4 border-t pt-3">
              <div className="grid gap-0.5">
                <Label className="text-sm">{t("Excluded from pool")}</Label>
                <p className="text-muted-foreground text-xs">
                  {t(
                    "When enabled, this profile is never used as a failover target (Agents / tasks can still pin it explicitly). Suited to expensive profiles reserved for one specific Agent that should not be burned through by other agents' failures.",
                  )}
                </p>
              </div>
              <Switch
                checked={poolExclude}
                onCheckedChange={(v) => dispatch({ type: "formFieldChanged", patch: { poolExclude: v } })}
                aria-label={t("Excluded from pool")}
              />
            </div>
            <div className="flex items-center justify-between gap-4 border-t pt-3">
              <div className="grid gap-0.5">
                <Label className="text-sm">{t("Streaming output")}</Label>
                <p className="text-muted-foreground text-xs">
                  {t(
                    "On (default) streams over SSE, with live in-flight progress and real-time token counting. Off uses true non-streaming (stream:false, returning the full response in one shot) — a way around gateways with broken SSE implementations (empty frames / dropped thinking-field frames), at the cost of losing live in-flight progress.",
                  )}
                </p>
              </div>
              <Switch
                checked={streaming}
                onCheckedChange={(v) => dispatch({ type: "formFieldChanged", patch: { streaming: v } })}
                aria-label={t("Streaming output")}
              />
            </div>
            <div className="flex items-center justify-between gap-4 border-t pt-3">
              <div className="grid gap-0.5">
                <Label htmlFor="p-request-timeout" className="text-sm">
                  {t("Request timeout (seconds)")}
                </Label>
                <p className="text-muted-foreground text-xs">
                  {t(
                    "0 inherits the server settings for response headers and idle reads. A positive value sets each timeout separately to that many seconds (600 = 10 minutes). Use -1 to disable both. Connection tests also have a 30-second cap.",
                  )}
                </p>
              </div>
              <Input
                id="p-request-timeout"
                type="number"
                min={-1}
                max={86400}
                className="w-28 shrink-0"
                value={requestTimeout}
                onChange={(e) => dispatch({ type: "formFieldChanged", patch: { requestTimeout: e.target.value } })}
                placeholder="0"
              />
            </div>
          </div>

          <div className="grid gap-3 rounded-lg border p-3">
            <div className="flex items-center justify-between gap-4">
              <div className="grid gap-0.5">
                <Label htmlFor="p-max-tokens" className="text-sm">
                  {t("Output cap · max tokens")}
                </Label>
                <p className="text-muted-foreground text-xs">
                  {t(
                    'How many tokens a single reply may generate at most; sent with every request. 0 (default) = the field is not sent, leaving it to the server default. This is not the same thing as the "context window" above: that is the model\'s total capacity, used only locally to compute the compression threshold. Set it too low and a reasoning model gets truncated mid-thinking, unable to emit even a one-word answer.',
                  )}
                </p>
              </div>
              <Input
                id="p-max-tokens"
                type="number"
                min={0}
                className="w-28 shrink-0"
                value={maxTokens}
                onChange={(e) => dispatch({ type: "formFieldChanged", patch: { maxTokens: e.target.value } })}
                placeholder="0"
              />
            </div>
            <div className="flex items-center justify-between gap-4 border-t pt-3">
              <div className="grid gap-0.5">
                <Label className="text-sm">{t("Cap field name")}</Label>
                <p className="text-muted-foreground text-xs">{MAX_TOKENS_FIELD_HINTS[format]}</p>
              </div>
              <Select
                value={format === "openai" || format === "copilot" ? maxTokensField : NONE}
                onValueChange={(v) => dispatch({ type: "formFieldChanged", patch: { maxTokensField: v } })}
                disabled={format !== "openai" && format !== "copilot"}
              >
                <SelectTrigger className="w-56 shrink-0">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {MAX_TOKENS_FIELDS.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <div className="grid gap-3 rounded-lg border p-3">
            <div className="flex items-center justify-between gap-4">
              <div className="grid gap-0.5">
                <Label className="text-sm">{t("Thinking switch · thinking.type")}</Label>
                <p className="text-muted-foreground text-xs">
                  {t(
                    "Controls whether the thinking field is sent. Not sent = the field is omitted (compatible with models like MiniMax that lack support); Disabled = send disabled; Enabled = send enabled. Independent of the effort below.",
                  )}
                </p>
              </div>
              <Select
                value={thinkingType}
                onValueChange={(v) => dispatch({ type: "formFieldChanged", patch: { thinkingType: v } })}
              >
                <SelectTrigger className="w-32 shrink-0">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {THINKING_TYPES.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="flex items-center justify-between gap-4 border-t pt-3">
              <div className="grid gap-0.5">
                <Label className="text-sm">{t("Thinking effort · reasoning_effort")}</Label>
                <p className="text-muted-foreground text-xs">
                  {t(
                    "A separate effort knob (OpenAI reasoning_effort / Anthropic output_config.effort). Some APIs have no thinking field and activate thinking via effort alone, so it can be set on its own without sending the thinking switch.",
                  )}
                </p>
              </div>
              <Select
                value={effort}
                onValueChange={(v) => dispatch({ type: "formFieldChanged", patch: { effort: v } })}
              >
                <SelectTrigger className="w-32 shrink-0">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {EFFORT_LEVELS.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <ProfileRetryFields
            value={retry}
            onChange={(r) => dispatch({ type: "formFieldChanged", patch: { retry: r } })}
          />
        </div>
      </CollapsibleContent>
    </Collapsible>
  );

  return (
    <Sheet
      open={open}
      onOpenChange={(next) => {
        if (!next && isNew) draft.current = form;
        onOpenChange(next);
      }}
    >
      <SheetContent
        side="right"
        className="flex flex-col gap-0 p-0 data-[side=right]:w-full data-[side=right]:sm:max-w-xl"
      >
        <SheetHeader className="px-4">
          <SheetTitle className="flex items-center gap-2">
            {isNew ? t("New model profile") : t("Edit: {name}", { name: profile?.name ?? "" })}
            {profile?.is_default && (
              <Badge variant="outline" className="border-amber-400/50 text-amber-500">
                {t("Active")}
              </Badge>
            )}
          </SheetTitle>
          <SheetDescription>
            {isNew
              ? t("New profiles are not activated automatically; use 'Set as active' on its card to enable it.")
              : t("Saving reloads the active profile for new requests.")}
          </SheetDescription>
        </SheetHeader>

        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 pb-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="grid gap-2">
              <Label htmlFor="p-name">{t("Name")}</Label>
              <Input
                id="p-name"
                placeholder={t("e.g. OpenAI production")}
                value={name}
                onChange={(e) => dispatch({ type: "formFieldChanged", patch: { name: e.target.value } })}
              />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="p-format">{t("Format")}</Label>
              <Select
                value={compatPreset ? OPENAI_COMPATIBLE_PRESET : format}
                onValueChange={(v) => {
                  // The preset is not a wire format: it selects openai and is
                  // remembered only for the placeholder and the hint below.
                  const preset = v === OPENAI_COMPATIBLE_PRESET;
                  dispatch({
                    type: "formFieldChanged",
                    patch: { compatPreset: preset, format: preset ? "openai" : (v as ProfileFormat) },
                  });
                }}
              >
                <SelectTrigger id="p-format">
                  <SelectValue placeholder={t("Select a format")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="anthropic">Anthropic</SelectItem>
                  <SelectItem value="openai">OpenAI (Chat Completions)</SelectItem>
                  <SelectItem value="openai-responses">OpenAI (Responses API)</SelectItem>
                  <SelectItem value={OPENAI_COMPATIBLE_PRESET}>Custom OpenAI-compatible</SelectItem>
                  <SelectItem value="ollama">{t("Ollama (local or cloud)")}</SelectItem>
                  <SelectItem value="bedrock-gateway">Bedrock gateway</SelectItem>
                  <SelectItem value="copilot">GitHub Copilot</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          {format === "ollama" && (
            <div className="grid gap-2">
              <Label htmlFor="p-ollama-connection">{t("Ollama connection")}</Label>
              <Select
                value={ollamaConnection}
                onValueChange={(v) => {
                  if (v === "custom") {
                    // Custom starts from an empty field so the operator can type
                    // any /v1 endpoint without inheriting a preset by accident.
                    dispatch({
                      type: "formFieldChanged",
                      patch: { ollamaConnection: "custom", baseUrl: "" },
                    });
                    return;
                  }
                  const preset = v as "local" | "docker" | "cloud";
                  let presetUrl = OLLAMA_DEFAULT_BASE_URL;
                  if (preset === "cloud") presetUrl = OLLAMA_CLOUD_BASE_URL;
                  else if (preset === "docker") presetUrl = OLLAMA_DOCKER_BASE_URL;
                  dispatch({
                    type: "formFieldChanged",
                    patch: { ollamaConnection: preset, baseUrl: presetUrl },
                  });
                }}
              >
                <SelectTrigger id="p-ollama-connection">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="local">{t("Local server (keyless)")}</SelectItem>
                  <SelectItem value="docker">{t("Docker host / signed-in Ollama (community models)")}</SelectItem>
                  <SelectItem value="cloud">{t("Ollama Cloud (API key)")}</SelectItem>
                  <SelectItem value="custom">{t("Custom URL")}</SelectItem>
                </SelectContent>
              </Select>
              <p className="text-muted-foreground text-xs">{ollamaHelp}</p>
            </div>
          )}

          <div className="grid gap-2">
            <Label htmlFor="p-model">{t("Model")}</Label>
            <div className="flex gap-2">
              <Input
                id="p-model"
                className="font-mono"
                placeholder={modelPlaceholder}
                value={model}
                onChange={(e) => dispatch({ type: "formFieldChanged", patch: { model: e.target.value } })}
              />
              {/* One picker: the endpoint's list first, the bundled catalogue only
                  when the endpoint cannot supply one. */}
              <ModelPicker
                open={modelsOpen}
                onOpenChange={(o) => {
                  dispatch({ type: "modelsOpenChanged", open: o });
                  if (o) openModelPicker();
                }}
                loading={loadingModels}
                models={models}
                limits={state.models.limits}
                error={modelListError}
                canFetch={canFetchModels}
                fetchBlocked={format === "bedrock-gateway"}
                currentModel={model}
                query={modelQuery}
                onQueryChange={(q) => dispatch({ type: "modelQueryChanged", query: q })}
                onRefresh={() => loadModels()}
                onPickModel={(m) => dispatch({ type: "modelPicked", model: m })}
                showCatalog={catalogIsFallback(format, liveListUsable)}
                onPickPreset={(preset) => dispatch({ type: "catalogPicked", preset, isNew })}
              />
            </div>
            <ProfileWindowHint info={windowInfo} onUse={() => dispatch({ type: "useSuggestedContext" })} />
            {format === "ollama" && !ollamaCloud && (
              <PullOllamaModel
                key={`${baseUrl}|${proxy}|${model}`}
                baseUrl={baseUrl}
                proxy={proxy}
                profileId={profile?.id ? Number(profile.id) : undefined}
                model={model}
                installed={ollamaModelInstalled(models, model)}
                onPulled={loadModels}
              />
            )}
          </div>

          <div className="grid gap-2">
            <Label htmlFor="p-base-url">{baseLabel}</Label>
            <Input
              id="p-base-url"
              className="font-mono"
              placeholder={basePlaceholder}
              value={baseUrl}
              onChange={(e) => dispatch({ type: "formFieldChanged", patch: { baseUrl: e.target.value } })}
            />
            {(() => {
              const suggestedUrl = suggestedBaseUrlFor(state.form);
              if (!suggestedUrl) return null;
              return (
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-muted-foreground text-xs">
                  <Button
                    type="button"
                    variant="link"
                    size="xs"
                    className="h-auto max-w-full whitespace-normal break-all p-0 text-start font-mono text-xs"
                    onClick={() => dispatch({ type: "formFieldChanged", patch: { baseUrl: suggestedUrl } })}
                  >
                    {t("Use {url}", { url: suggestedUrl })}
                  </Button>
                </div>
              );
            })()}
            {compatPreset && (
              <p className="text-muted-foreground text-xs">
                {t("Enter the OpenAI-compatible base URL from your provider or gateway, usually ending in /v1.")}
              </p>
            )}
          </div>

          <div className="grid gap-2">
            <Label htmlFor="p-api-key">{keyLabel}</Label>
            <Input
              id="p-api-key"
              type="password"
              placeholder={keyPlaceholder}
              value={apiKey}
              onChange={(e) =>
                dispatch({
                  type: "formFieldChanged",
                  // Typing a token supersedes a sign-in made earlier in this sheet.
                  patch: { apiKey: e.target.value, ...(e.target.value ? { copilotLoginId: "" } : {}) },
                })
              }
              // A masked field with no autocomplete hint looks like this site's
              // login password: password managers fill it and Save persists the
              // wrong secret over the stored key. new-password keeps them out.
              autoComplete="new-password"
              spellCheck={false}
              data-1p-ignore="true"
              data-lpignore="true"
            />
          </div>

          {format === "ollama" && !ollamaCloud && (
            <OllamaSignIn baseUrl={baseUrl} proxy={proxy} profileId={profile?.id ? Number(profile.id) : undefined} />
          )}

          {format === "copilot" && (
            <CopilotSignIn
              loginId={copilotLoginId}
              hint={loginHint}
              onAuthorized={(id, hint) => {
                setField({ copilotLoginId: id });
                setLoginHint(hint);
              }}
            />
          )}

          {advancedSettings}
        </div>

        <div className="flex gap-2 border-t px-4 py-3">
          <Button variant="outline" onClick={testConnection} disabled={testing}>
            {testing ? <Loader2Icon className="animate-spin" /> : <PlugZapIcon />}
            {testing ? t("Testing…") : t("Test connection")}
          </Button>
          <Button onClick={save} disabled={saveDisabled} className="flex-1">
            {saving && <Loader2Icon className="animate-spin" />}
            {!saving && (isNew ? <PlusIcon /> : <SaveIcon />)}
            {isNew ? t("Create") : t("Save")}
          </Button>
        </div>
      </SheetContent>
    </Sheet>
  );
}

// ─────────────────────────────────────────────────────────────────────────────

export default function LLMPage() {
  const [tab, setTab] = useQueryState("tab", "profiles", ["profiles", "retry"]);
  const [state, dispatch] = React.useReducer(llmPageReducer, initialLLMPageState);
  const { poolOpen } = state;
  // The drawer's open flag and its content are stored separately (see LLMProfileEditor). editing = null means create.
  const { open: editOpen, profile: editing } = state.editor;
  const openEditor = (p: LLMProfile | null) => {
    if (p && !profilesFresh) return;
    dispatch({ type: "editorOpened", profile: p });
  };
  const setEditOpen = React.useCallback((open: boolean) => dispatch({ type: "editorOpenChanged", open }), []);
  const setPoolOpen = React.useCallback((open: boolean) => dispatch({ type: "poolOpenChanged", open }), []);

  const queryClient = useQueryClient();
  const profilesQuery = useQuery({ queryKey: queryKeys.llmProfiles(), queryFn: api.llmProfiles });
  const profiles = profilesQuery.data ?? [];
  const profilesRead = useReadState(queryKeys.llmProfiles());
  const profilesFresh = profilesRead.fresh;
  // The cooldown countdown is the remaining seconds computed by the backend — fetched on a timer only while the drawer is open and some profile is unhealthy, to keep it ticking.
  const pollPool = (p?: LLMPoolStatus) => poolOpen && !!p?.enabled && p.chain.some((m) => m.state !== "ok");
  const poolQuery = useQuery({
    queryKey: queryKeys.llmPool(),
    queryFn: api.llmPool,
    refetchInterval: (q) => (pollPool(q.state.data) ? 10_000 : false),
    refetchOnWindowFocus: (q) => pollPool(q.state.data) && POLL.refetchOnWindowFocus,
  });
  const pool = poolQuery.data ?? null;

  const loadPool = () => refreshQueries(queryClient, { queryKey: queryKeys.llmPool() });
  const load = () => Promise.all([refreshQueries(queryClient, { queryKey: queryKeys.llmProfiles() }), loadPool()]);

  // The health badge on each card reads pool state by profile id.
  const health = React.useMemo(() => {
    const m = new Map<string, LLMPoolMember>();
    for (const c of pool?.chain ?? []) m.set(c.profile_id, c);
    return m;
  }, [pool]);

  async function activate(id: string, name: string) {
    if (!profilesRead.seen) return;
    try {
      const { active_profile_reload: reload } = await api.activateLLMProfile(id);
      if (reload === "failed") warnProfileReload();
      else if (reload === "inactive") toast.info(t("No active profile."));
      else toast.success(t("Activated: {name}", { name }));
      await load();
    } catch (e) {
      toast.error(t("Activation failed: {error}", { error: (e as Error).message }));
    }
  }

  async function remove(p: LLMProfile) {
    if (!profilesRead.seen) return;
    if (p.is_default) {
      toast.error(t("Cannot delete the active profile"));
      return;
    }
    try {
      await api.deleteLLMProfile(p.id);
      toast.success(t("Deleted: {name}", { name: p.name }));
      await load();
    } catch (e) {
      toast.error(t("Delete failed: {error}", { error: (e as Error).message }));
    }
  }

  const poolOn = pool?.enabled ?? false;

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="font-semibold text-xl tracking-tight">LLM</h1>
          <p className="text-muted-foreground text-sm">
            {t(
              "Format / model / rate-limit settings shared by all agents. Click a card to edit it; the starred card is the active profile.",
            )}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" onClick={() => setPoolOpen(true)}>
            <ZapIcon /> {t("Pool settings")}
            {poolOn && (
              <Badge variant="outline" className="ms-1 border-emerald-500/50 text-emerald-600 dark:text-emerald-400">
                {t("On")}
              </Badge>
            )}
          </Button>
          <Button size="sm" variant="outline" onClick={() => openEditor(null)}>
            <PlusIcon /> {t("Create")}
          </Button>
        </div>
      </div>

      <Tabs value={tab} onValueChange={setTab} className="flex-1">
        <TabsList>
          <TabsTrigger value="profiles">{t("Model profiles")}</TabsTrigger>
          <TabsTrigger value="retry">{t("Retry & backoff")}</TabsTrigger>
        </TabsList>

        <TabsContent value="profiles" className="mt-4">
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
            {profiles.map((p) => {
              const h = healthOf(p, health.get(p.id));
              return (
                // biome-ignore lint/a11y/useSemanticElements: the card contains its own action buttons; a native <button> would nest buttons (invalid HTML)
                <Card
                  key={p.id}
                  role="button"
                  tabIndex={0}
                  onClick={() => openEditor(p)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      openEditor(p);
                    }
                  }}
                  className={cn(
                    "cursor-pointer gap-0 py-4 outline-none transition-colors hover:border-foreground/30",
                    p.is_default && "border-amber-400/50 bg-amber-400/5",
                  )}
                >
                  <CardContent className="grid gap-2 px-4">
                    <div className="flex items-start gap-2">
                      <StarIcon
                        className={cn(
                          "mt-0.5 size-4 shrink-0",
                          p.is_default ? "fill-amber-400 text-amber-400" : "text-muted-foreground",
                        )}
                      />
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="truncate font-medium text-sm">{p.name}</span>
                          <Badge variant="outline" className="uppercase" lang="en">
                            {p.format}
                          </Badge>
                          <Badge variant="outline" className={cn("ms-auto", h.cls)} title={h.hint}>
                            {h.label}
                          </Badge>
                        </div>
                        <code className="mt-1 block truncate font-mono text-muted-foreground text-xs">{p.model}</code>
                      </div>
                    </div>

                    <div className="flex flex-wrap gap-x-3 gap-y-0.5 ps-6 text-muted-foreground text-xs">
                      {p.api_key_hint && <span>{p.api_key_hint}</span>}
                      <span>{t("{rps}/s · {rpm}/min", { rps: p.rate_per_second, rpm: p.rate_per_minute })}</span>
                      {p.proxy && <span className="truncate">{t("Proxy {proxy}", { proxy: p.proxy })}</span>}
                      {p.reasoning_effort && (
                        <span>
                          {t("Thinking {effort}", {
                            effort: p.reasoning_effort === "off" ? t("off") : p.reasoning_effort,
                          })}
                        </span>
                      )}
                      {/* The two pool-related fields only matter when the pool is on; when it is off they take no space */}
                      {poolOn &&
                        !p.is_default &&
                        (p.pool_exclude ? (
                          <span>{t("Excluded from pool")}</span>
                        ) : (
                          <span>{t("Priority {priority}", { priority: p.priority ?? 0 })}</span>
                        ))}
                    </div>

                    <div className="mt-1 flex gap-2">
                      <Button
                        size="sm"
                        variant="outline"
                        className="flex-1"
                        disabled={p.is_default || !profilesRead.seen}
                        onClick={(e) => {
                          e.stopPropagation();
                          void activate(p.id, p.name);
                        }}
                      >
                        {p.is_default ? t("Active") : t("Set as active")}
                      </Button>
                      <Button
                        size="icon"
                        variant="outline"
                        aria-label={t("Delete profile")}
                        disabled={!profilesRead.seen}
                        onClick={(e) => {
                          e.stopPropagation();
                          void remove(p);
                        }}
                      >
                        <Trash2Icon className="text-destructive" />
                      </Button>
                    </div>
                  </CardContent>
                </Card>
              );
            })}
            {!profilesQuery.data &&
              (profilesQuery.isError ? (
                <div className="col-span-full">
                  <ReadErrorNotice error={profilesQuery.error} onRetry={() => void load()} />
                </div>
              ) : (
                <p className="col-span-full p-10 text-center text-muted-foreground text-sm">{t("Loading…")}</p>
              ))}
            {profilesQuery.data && profiles.length === 0 && (
              <div className="col-span-full rounded-lg border border-dashed p-10 text-center text-muted-foreground text-sm">
                {t('No model profiles yet — click "Create" in the top right to add the first one.')}
              </div>
            )}
          </div>
        </TabsContent>

        <TabsContent value="retry" className="mt-4">
          <RetryPolicyPanel />
        </TabsContent>
      </Tabs>

      <ProfileSheet
        profile={editing}
        ready={profilesFresh}
        open={editOpen}
        onOpenChange={setEditOpen}
        onSaved={() => void load()}
      />
      <PoolSheet open={poolOpen} onOpenChange={setPoolOpen} pool={pool} error={poolQuery.error} onReload={loadPool} />
    </div>
  );
}
