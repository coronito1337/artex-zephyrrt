"use client";

import type * as React from "react";

import { CheckIcon, ChevronDownIcon, Loader2Icon, RefreshCwIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { t } from "@/i18n";
import type { LLMModelLimits } from "@/lib/types";
import { cn } from "@/lib/utils";

import { contextLabel, MODEL_CATALOG, type ModelPreset } from "../_state/model-catalog";

/**
 * One model picker for both sources.
 *
 * The endpoint's own list comes first, because it is the only answer to "what
 * will this route actually accept". The bundled catalogue follows, and only
 * when that list is unusable: a format with no list endpoint (Bedrock gateway),
 * a profile with no credential yet, a failed request or an empty answer. For
 * GitHub Copilot the catalogue is never shown — its entries are not Copilot
 * model IDs — so the picker offers the account's list and manual entry only.
 *
 * The single search box filters both sections.
 */
export function ModelPicker({
  open,
  onOpenChange,
  loading,
  models,
  limits,
  error,
  canFetch,
  fetchBlocked,
  currentModel,
  query,
  onQueryChange,
  onRefresh,
  onPickModel,
  showCatalog,
  onPickPreset,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  loading: boolean;
  /** Models reported by the configured endpoint. */
  models: string[];
  limits?: Record<string, LLMModelLimits>;
  /** The last endpoint-list failure, shown in place of the list. */
  error?: string;
  /** The route can be asked for its list (a key is present, or it is keyless). */
  canFetch: boolean;
  /** The format has no model-list endpoint at all. */
  fetchBlocked: boolean;
  /** The model currently in the form, marked in the list. */
  currentModel: string;
  query: string;
  onQueryChange: (query: string) => void;
  onRefresh: () => void;
  onPickModel: (id: string) => void;
  /** The bundled catalogue is offered as the fallback (never for Copilot). */
  showCatalog: boolean;
  onPickPreset: (preset: ModelPreset) => void;
}) {
  const needle = query.trim().toLowerCase();
  const matches = (id: string) => !needle || id.toLowerCase().includes(needle);
  const visibleModels = models.filter(matches);
  const visiblePresets = MODEL_CATALOG.filter((p) => matches(p.id) || matches(p.name));

  // The endpoint has nothing usable to show: say why, in one line.
  let endpointEmpty: React.ReactNode = null;
  if (!loading && visibleModels.length === 0) {
    let message: string;
    if (needle && models.length > 0) {
      message = t("No model matches “{query}”", { query: query.trim() });
    } else if (fetchBlocked) {
      message = t("This endpoint has no model list; pick a built-in model or type an ID.");
    } else if (!canFetch) {
      message = t("Enter a key or connect an account to load this endpoint's models.");
    } else if (error) {
      message = error;
    } else {
      message = t("no models returned");
    }
    const tone = error && canFetch && !needle ? "text-destructive" : "text-muted-foreground";
    endpointEmpty = <p className={cn("px-2 py-2 text-xs", tone)}>{message}</p>;
  }

  return (
    <Popover open={open} onOpenChange={onOpenChange} modal>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          size="icon"
          className="shrink-0"
          aria-label={t("Choose a model")}
          title={t("Choose a model")}
        >
          <ChevronDownIcon />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[min(26rem,calc(100vw-2rem))] gap-0 p-0">
        <div className="flex items-center gap-1 border-b p-1">
          <Input
            autoFocus
            className="h-8 border-0 shadow-none focus-visible:ring-0 dark:bg-transparent"
            placeholder={t("Search models")}
            value={query}
            onChange={(e) => onQueryChange(e.target.value)}
            spellCheck={false}
            aria-label={t("Search models")}
          />
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="size-8 shrink-0"
            disabled={loading || !canFetch}
            onClick={onRefresh}
            aria-label={t("Load available models from the API")}
            title={t("Load available models from the API")}
          >
            {loading ? <Loader2Icon className="animate-spin" /> : <RefreshCwIcon />}
          </Button>
        </div>
        <div className="max-h-72 overflow-y-auto overscroll-contain p-1">
          <p className="px-2 pt-1 pb-1 font-medium text-muted-foreground text-xs">{t("From the endpoint")}</p>
          {loading && models.length === 0 ? (
            <p className="flex items-center gap-2 px-2 py-2 text-muted-foreground text-xs">
              <Loader2Icon className="size-3 animate-spin" />
              {t("Loading")}
            </p>
          ) : (
            <>
              {endpointEmpty}
              {visibleModels.map((m) => {
                const reported = limits?.[m]?.context_window ?? 0;
                // The API reports tokens; the picker labels K, capped like the form.
                const contextK = reported > 0 ? Math.max(1, Math.min(1000, Math.round(reported / 1000))) : 0;
                return (
                  <button
                    key={m}
                    type="button"
                    className="flex w-full shrink-0 items-center gap-2 rounded-md px-2 py-1.5 text-start font-mono text-xs hover:bg-accent hover:text-accent-foreground"
                    onClick={() => onPickModel(m)}
                  >
                    <CheckIcon className={cn("size-3 shrink-0", currentModel === m ? "opacity-100" : "opacity-0")} />
                    <span className="truncate">{m}</span>
                    {contextK > 0 && (
                      <span className="ms-auto shrink-0 text-muted-foreground">
                        {t("Context: {size}", { size: contextLabel(contextK) })}
                      </span>
                    )}
                  </button>
                );
              })}
            </>
          )}

          {showCatalog && (
            <>
              <p className="mt-1 border-t px-2 pt-2 pb-1 font-medium text-muted-foreground text-xs">
                {t("Built-in catalog")}
              </p>
              {visiblePresets.length === 0 ? (
                <p className="px-2 py-2 text-muted-foreground text-xs">
                  {t("No model matches “{query}”", { query: query.trim() })}
                </p>
              ) : (
                visiblePresets.map((preset) => (
                  <button
                    key={preset.id}
                    type="button"
                    className="flex w-full shrink-0 items-center gap-2 rounded-md px-2 py-1.5 text-start text-xs hover:bg-accent hover:text-accent-foreground"
                    onClick={() => onPickPreset(preset)}
                  >
                    <CheckIcon
                      className={cn("size-3 shrink-0", currentModel === preset.id ? "opacity-100" : "opacity-0")}
                    />
                    <span className="min-w-0">
                      <span className="block truncate font-medium">
                        {preset.name}
                        {preset.deprecated && (
                          <span className="ms-1 text-muted-foreground text-xs">({t("Deprecated")})</span>
                        )}
                      </span>
                      <span className="block truncate font-mono text-muted-foreground text-xs">{preset.id}</span>
                    </span>
                    <span className="ms-auto shrink-0 text-muted-foreground">{contextLabel(preset.contextK)}</span>
                  </button>
                ))
              )}
            </>
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}
