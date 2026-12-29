"use client";

import * as React from "react";

import { useQuery } from "@tanstack/react-query";

import { Checkbox } from "@/components/ui/checkbox";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { queryKeys } from "@/lib/query/keys";

// useAgentProfileCatalog is the shared list of saved Agent Profiles. React
// Query dedupes it across the Agent page and every run form on screen.
export function useAgentProfileCatalog() {
  return useQuery({
    queryKey: queryKeys.agentProfiles(),
    queryFn: api.agentProfiles,
    staleTime: 30_000,
  });
}

interface AgentProfileSelectProps {
  /** Module key used to prefill the module default ("bounty", "pentest", ...). */
  module?: string;
  /** Selected profile id as a string; "" = no profile. */
  value: string;
  onValueChange: (value: string) => void;
  /** Whether the launch should also write this profile to the global agent bindings. */
  applyGlobal?: boolean;
  onApplyGlobalChange?: (value: boolean) => void;
  disabled?: boolean;
  id?: string;
  /** Prefill the module default once when the form starts with no selection. */
  prefillDefault?: boolean;
}

// AgentProfileSelect attaches a saved Agent Profile to one run. The selection
// is snapshotted onto the task, so it only changes this run; the optional
// checkbox additionally makes it the global agent setup.
export function AgentProfileSelect({
  module,
  value,
  onValueChange,
  applyGlobal = false,
  onApplyGlobalChange,
  disabled = false,
  id,
  prefillDefault = true,
}: AgentProfileSelectProps) {
  const profilesQuery = useAgentProfileCatalog();
  const defaultsQuery = useQuery({
    queryKey: queryKeys.agentProfileDefaults(),
    queryFn: api.agentProfileDefaults,
    staleTime: 30_000,
  });
  const profiles = profilesQuery.data?.profiles ?? [];
  const prefilled = React.useRef(false);

  React.useEffect(() => {
    if (!prefillDefault || prefilled.current || value !== "" || !module) return;
    const fallback = defaultsQuery.data?.defaults?.[module];
    if (!fallback) return;
    if (!profiles.some((profile) => profile.id === fallback)) return;
    prefilled.current = true;
    onValueChange(String(fallback));
  }, [prefillDefault, value, module, defaultsQuery.data, profiles, onValueChange]);

  const selected = profiles.find((profile) => String(profile.id) === value);
  const hasProfiles = profiles.length > 0;
  const selectDisabled = profiles.length === 0 ? true : Boolean(disabled);
  const applyGlobalID = React.useId();

  return (
    <div className="flex flex-col gap-2">
      <NativeSelect
        id={id}
        value={value}
        disabled={selectDisabled}
        onChange={(event) => onValueChange(event.target.value)}
      >
        <NativeSelectOption value="">
          {hasProfiles
            ? t("No profile — follow agent bindings")
            : t("No agent profiles yet — create one on the Agent page")}
        </NativeSelectOption>
        {profiles.map((profile) => (
          <NativeSelectOption key={profile.id} value={String(profile.id)}>
            {profile.name} · {t("{count} agents", { count: Object.keys(profile.bindings).length })}
          </NativeSelectOption>
        ))}
      </NativeSelect>
      {selected && onApplyGlobalChange && (
        <label htmlFor={applyGlobalID} className="flex items-center gap-2 text-xs">
          <Checkbox
            id={applyGlobalID}
            checked={applyGlobal}
            disabled={disabled}
            onCheckedChange={(checked) => onApplyGlobalChange(checked === true)}
          />
          <span>{t("Also make this the global agent setup (every task and chat that follows agent bindings)")}</span>
        </label>
      )}
      {selected && (
        <p className="text-muted-foreground text-xs">
          {t(
            "Applies to this run's planner, workers, goals and main agent only. Triggered chats such as the report writer keep the global bindings unless the global box is ticked.",
          )}
        </p>
      )}
    </div>
  );
}
