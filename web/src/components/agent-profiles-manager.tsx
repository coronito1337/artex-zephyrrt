"use client";

import * as React from "react";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { CheckIcon, PlusIcon, SaveIcon, Trash2Icon, Wand2Icon } from "lucide-react";
import { toast } from "sonner";

import { useAgentProfileCatalog } from "@/components/agent-profile-select";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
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
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { queryKeys } from "@/lib/query/keys";
import type { Agent, AgentProfile } from "@/lib/types";

// A key that is absent from a saved profile is different from an explicitly
// unbound one: it means the agent did not exist when the profile was saved, so
// applying the profile must leave it alone.
const NOT_IN_PROFILE = "__not_in_profile__";

type EditorState = {
  id: number; // 0 = new profile
  name: string;
  description: string;
  bindings: Record<string, string>; // agent key -> "" (unbound) | id | NOT_IN_PROFILE
};

function editorFromProfile(profile: AgentProfile, agents: Agent[]): EditorState {
  const bindings: Record<string, string> = {};
  for (const agent of agents) {
    if (!Object.hasOwn(profile.bindings, agent.key)) {
      bindings[agent.key] = NOT_IN_PROFILE;
      continue;
    }
    const id = profile.bindings[agent.key];
    bindings[agent.key] = id == null ? "" : String(id);
  }
  return {
    id: profile.id,
    name: profile.name,
    description: profile.description,
    bindings,
  };
}

function editorFromAgents(agents: Agent[]): EditorState {
  const bindings: Record<string, string> = {};
  for (const agent of agents) bindings[agent.key] = agent.llm_profile_id ? String(agent.llm_profile_id) : "";
  return { id: 0, name: "", description: "", bindings };
}

// driftCount reports how many agents of a profile no longer match their saved
// binding, so the toolbar can show Applied vs Modified.
function driftCount(profile: AgentProfile, agents: Agent[]): number {
  let drift = 0;
  for (const agent of agents) {
    if (!Object.hasOwn(profile.bindings, agent.key)) continue;
    const wanted = profile.bindings[agent.key] ?? null;
    const current = agent.llm_profile_id ?? null;
    if (wanted !== current) drift++;
  }
  return drift;
}

function profileBindingPayload(editor: EditorState): Record<string, number | null> {
  const out: Record<string, number | null> = {};
  for (const [key, value] of Object.entries(editor.bindings)) {
    if (value === NOT_IN_PROFILE) continue;
    out[key] = value === "" ? null : Number(value);
  }
  return out;
}

function AgentProfilesToolbar({ agents, onAgentsChanged }: { agents: Agent[]; onAgentsChanged: () => void }) {
  const queryClient = useQueryClient();
  const catalog = useAgentProfileCatalog();
  const profiles = catalog.data?.profiles ?? [];
  const llmProfilesQuery = useQuery({
    queryKey: queryKeys.llmProfiles(),
    queryFn: api.llmProfiles,
    staleTime: 30_000,
  });
  const llmProfiles = llmProfilesQuery.data ?? [];
  const defaultsQuery = useQuery({
    queryKey: queryKeys.agentProfileDefaults(),
    queryFn: api.agentProfileDefaults,
    staleTime: 30_000,
  });
  const modules = defaultsQuery.data?.modules ?? catalog.data?.modules ?? [];
  const defaults = defaultsQuery.data?.defaults ?? {};

  const [selectedID, setSelectedID] = React.useState("");
  const [captureOpen, setCaptureOpen] = React.useState(false);
  const [captureName, setCaptureName] = React.useState("");
  const [captureDesc, setCaptureDesc] = React.useState("");
  const [manageOpen, setManageOpen] = React.useState(false);
  const [editor, setEditor] = React.useState<EditorState | null>(null);
  const [busy, setBusy] = React.useState("");

  const selected = profiles.find((profile) => String(profile.id) === selectedID) ?? null;
  const drift = selected ? driftCount(selected, agents) : 0;

  const refreshProfiles = React.useCallback(async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: queryKeys.agentProfiles() }),
      queryClient.invalidateQueries({ queryKey: queryKeys.agentProfileDefaults() }),
    ]);
  }, [queryClient]);

  const applyProfile = async (id: number) => {
    setBusy("apply");
    try {
      await api.applyAgentProfile(id);
      toast.success(t("Agent profile applied to every agent"));
      onAgentsChanged();
    } catch (error) {
      toast.error(t("Apply failed: {error}", { error: (error as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const capture = async () => {
    if (!captureName.trim()) {
      toast.error(t("Name is required"));
      return;
    }
    setBusy("capture");
    try {
      const created = await api.captureAgentProfile(captureName.trim(), captureDesc.trim());
      toast.success(t('Agent profile "{name}" saved from the current setup', { name: created.name }));
      setCaptureOpen(false);
      setCaptureName("");
      setCaptureDesc("");
      setSelectedID(String(created.id));
      await refreshProfiles();
    } catch (error) {
      toast.error(t("Save failed: {error}", { error: (error as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const saveEditor = async () => {
    if (!editor) return;
    if (!editor.name.trim()) {
      toast.error(t("Name is required"));
      return;
    }
    setBusy("save");
    try {
      const payload = {
        name: editor.name.trim(),
        description: editor.description.trim(),
        bindings: profileBindingPayload(editor),
      };
      const saved =
        editor.id === 0 ? await api.createAgentProfile(payload) : await api.updateAgentProfile(editor.id, payload);
      toast.success(
        editor.id === 0
          ? t('Agent profile "{name}" created', { name: saved.name })
          : t('Agent profile "{name}" updated', { name: saved.name }),
      );
      setEditor(editorFromProfile(saved, agents));
      setSelectedID(String(saved.id));
      await refreshProfiles();
    } catch (error) {
      toast.error(t("Save failed: {error}", { error: (error as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const deleteProfile = async (profile: AgentProfile) => {
    if (
      !window.confirm(
        t('Delete agent profile "{name}"? Tasks that already started keep their snapshot.', { name: profile.name }),
      )
    )
      return;
    setBusy("delete");
    try {
      await api.deleteAgentProfile(profile.id);
      toast.success(t("Agent profile deleted"));
      if (String(profile.id) === selectedID) setSelectedID("");
      setEditor((current) => (current && current.id === profile.id ? null : current));
      await refreshProfiles();
    } catch (error) {
      toast.error(t("Delete failed: {error}", { error: (error as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const setModuleDefault = async (module: string, value: string) => {
    setBusy(`default:${module}`);
    try {
      await api.setAgentProfileDefault(module, value === "" ? null : Number(value));
      await queryClient.invalidateQueries({ queryKey: queryKeys.agentProfileDefaults() });
    } catch (error) {
      toast.error(t("Update failed: {error}", { error: (error as Error).message }));
    } finally {
      setBusy("");
    }
  };

  const openEditor = (profile: AgentProfile | null) => {
    setEditor(profile ? editorFromProfile(profile, agents) : editorFromAgents(agents));
  };

  const setAll = (value: string) => {
    setEditor((current) => {
      if (!current) return current;
      const bindings: Record<string, string> = {};
      for (const agent of agents) bindings[agent.key] = value;
      return { ...current, bindings };
    });
  };

  return (
    <>
      <Card>
        <CardContent className="flex flex-col gap-3 pt-4">
          <div className="flex flex-wrap items-end gap-2">
            <div className="grid min-w-64 flex-1 gap-1.5 sm:max-w-md">
              <Label htmlFor="agent-profile-toolbar">{t("Agent profile")}</Label>
              <NativeSelect
                id="agent-profile-toolbar"
                value={selectedID}
                disabled={profiles.length === 0}
                onChange={(event) => setSelectedID(event.target.value)}
              >
                <NativeSelectOption value="">
                  {profiles.length === 0
                    ? t("No saved profiles yet")
                    : t("Select a profile to switch the whole agent list")}
                </NativeSelectOption>
                {profiles.map((profile) => (
                  <NativeSelectOption key={profile.id} value={String(profile.id)}>
                    {profile.name}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </div>
            <Button
              size="sm"
              disabled={!selected || busy === "apply"}
              onClick={() => selected && void applyProfile(selected.id)}
            >
              <CheckIcon /> {busy === "apply" ? t("Applying…") : t("Apply to agents")}
            </Button>
            <Button size="sm" variant="outline" onClick={() => setCaptureOpen(true)}>
              <SaveIcon /> {t("Save current as profile")}
            </Button>
            <Button
              size="sm"
              variant="ghost"
              onClick={() => {
                setManageOpen(true);
                if (!editor) openEditor(selected);
              }}
            >
              <Wand2Icon /> {t("Manage profiles")}
            </Button>
          </div>
          <div className="text-muted-foreground flex flex-wrap items-center gap-2 text-xs">
            {selected ? (
              drift === 0 ? (
                <Badge variant="secondary" className="px-1.5 py-0 text-[10px]">
                  {t("Applied")}
                </Badge>
              ) : (
                <Badge variant="outline" className="px-1.5 py-0 text-[10px]">
                  {t("{count} agents differ from this profile", { count: drift })}
                </Badge>
              )
            ) : null}
            <span>
              {t(
                "A profile stores one model per agent. Apply it to switch the whole list at once, or pick it when starting a task or bounty run to use it for that run only.",
              )}
            </span>
          </div>
        </CardContent>
      </Card>

      <Dialog open={captureOpen} onOpenChange={setCaptureOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("Save current setup as an agent profile")}</DialogTitle>
            <DialogDescription>
              {t("Stores every agent's current model choice. You can edit the profile afterwards.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-3 py-1">
            <div className="grid gap-1.5">
              <Label htmlFor="agent-profile-capture-name">{t("Name")}</Label>
              <Input
                id="agent-profile-capture-name"
                value={captureName}
                onChange={(event) => setCaptureName(event.target.value)}
                placeholder={t("e.g. Local models")}
              />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="agent-profile-capture-desc">{t("Description (optional)")}</Label>
              <Textarea
                id="agent-profile-capture-desc"
                rows={2}
                value={captureDesc}
                onChange={(event) => setCaptureDesc(event.target.value)}
                placeholder={t("When to use this setup")}
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant="ghost" onClick={() => setCaptureOpen(false)}>
              {t("Cancel")}
            </Button>
            <Button onClick={() => void capture()} disabled={busy === "capture" || !captureName.trim()}>
              {busy === "capture" ? t("Saving…") : t("Save profile")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={manageOpen}
        onOpenChange={(open) => {
          setManageOpen(open);
          if (!open) setEditor(null);
        }}
      >
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-5xl">
          <DialogHeader>
            <DialogTitle>{t("Agent profiles")}</DialogTitle>
            <DialogDescription>
              {t(
                "Each profile is a full set of per-agent model choices. Unbound roles follow the run's LLM chain or the global active model.",
              )}
            </DialogDescription>
          </DialogHeader>

          <div className="grid gap-4 md:grid-cols-[16rem_1fr]">
            <div className="flex flex-col gap-1">
              <Button size="sm" variant="outline" className="justify-start" onClick={() => openEditor(null)}>
                <PlusIcon /> {t("New profile")}
              </Button>
              <div className="mt-1 flex max-h-72 flex-col gap-1 overflow-y-auto md:max-h-[22rem]">
                {profiles.map((profile) => (
                  <button
                    key={profile.id}
                    type="button"
                    onClick={() => openEditor(profile)}
                    className={`rounded-md border px-2 py-1.5 text-start text-sm transition-colors hover:border-primary/50 ${
                      editor?.id === profile.id ? "border-primary/60 bg-accent/40" : ""
                    }`}
                  >
                    <div className="flex items-center gap-1.5">
                      <span className="truncate font-medium">{profile.name}</span>
                      {String(profile.id) === selectedID && (
                        <Badge variant="secondary" className="px-1 py-0 text-[10px]">
                          {t("selected")}
                        </Badge>
                      )}
                    </div>
                    {profile.description && (
                      <p className="text-muted-foreground line-clamp-2 text-xs">{profile.description}</p>
                    )}
                  </button>
                ))}
                {profiles.length === 0 && (
                  <p className="text-muted-foreground px-1 py-2 text-xs">{t("No profiles saved yet.")}</p>
                )}
              </div>
            </div>

            {editor ? (
              <div className="flex flex-col gap-3">
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className="grid gap-1.5">
                    <Label htmlFor="agent-profile-name">{t("Name")}</Label>
                    <Input
                      id="agent-profile-name"
                      value={editor.name}
                      onChange={(event) =>
                        setEditor((current) => (current ? { ...current, name: event.target.value } : current))
                      }
                    />
                  </div>
                  <div className="grid gap-1.5">
                    <Label htmlFor="agent-profile-description">{t("Description")}</Label>
                    <Input
                      id="agent-profile-description"
                      value={editor.description}
                      onChange={(event) =>
                        setEditor((current) => (current ? { ...current, description: event.target.value } : current))
                      }
                    />
                  </div>
                </div>

                <div className="grid gap-1">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <Label>{t("Models per agent")}</Label>
                    <div className="flex items-center gap-2">
                      <span className="text-muted-foreground text-xs">{t("Set all agents to")}</span>
                      <NativeSelect
                        size="sm"
                        value=""
                        onChange={(event) => {
                          if (event.target.value === "__pick__") return;
                          setAll(event.target.value);
                        }}
                      >
                        <NativeSelectOption value="__pick__">{t("Pick a model…")}</NativeSelectOption>
                        <NativeSelectOption value="">{t("Unbound (follow run/global)")}</NativeSelectOption>
                        {llmProfiles.map((profile) => (
                          <NativeSelectOption key={profile.id} value={String(profile.id)}>
                            {profile.name} ({profile.model})
                          </NativeSelectOption>
                        ))}
                      </NativeSelect>
                    </div>
                  </div>
                  <div className="overflow-hidden rounded-md border">
                    <table className="w-full text-sm">
                      <thead className="bg-muted/40 text-muted-foreground text-xs">
                        <tr>
                          <th className="px-2 py-1.5 text-start font-medium">{t("Agent")}</th>
                          <th className="px-2 py-1.5 text-start font-medium">{t("LLM profile")}</th>
                        </tr>
                      </thead>
                      <tbody>
                        {agents.map((agent) => (
                          <tr key={agent.key} className="border-t">
                            <td className="px-2 py-1.5">
                              <div className="flex flex-wrap items-center gap-1.5">
                                <span className="font-medium">{agent.name}</span>
                                <span className="text-muted-foreground font-mono text-[10px]">{agent.key}</span>
                              </div>
                            </td>
                            <td className="px-2 py-1.5">
                              <NativeSelect
                                size="sm"
                                className="w-full max-w-xs"
                                value={editor.bindings[agent.key] ?? NOT_IN_PROFILE}
                                onChange={(event) =>
                                  setEditor((current) =>
                                    current
                                      ? {
                                          ...current,
                                          bindings: { ...current.bindings, [agent.key]: event.target.value },
                                        }
                                      : current,
                                  )
                                }
                              >
                                <NativeSelectOption value={NOT_IN_PROFILE}>
                                  {t("Not in profile (leave unchanged)")}
                                </NativeSelectOption>
                                <NativeSelectOption value="">{t("Unbound (follow run/global)")}</NativeSelectOption>
                                {llmProfiles.map((profile) => (
                                  <NativeSelectOption key={profile.id} value={String(profile.id)}>
                                    {profile.name} ({profile.model})
                                  </NativeSelectOption>
                                ))}
                              </NativeSelect>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </div>

                <DialogFooter className="flex-wrap gap-2">
                  {editor.id > 0 && (
                    <>
                      <Button
                        variant="ghost"
                        className="text-destructive me-auto"
                        disabled={busy === "delete"}
                        onClick={() => {
                          const profile = profiles.find((p) => p.id === editor.id);
                          if (profile) void deleteProfile(profile);
                        }}
                      >
                        <Trash2Icon /> {t("Delete")}
                      </Button>
                      <Button
                        variant="outline"
                        disabled={busy === "apply"}
                        onClick={() => void applyProfile(editor.id)}
                      >
                        <CheckIcon /> {t("Apply to agents")}
                      </Button>
                    </>
                  )}
                  <Button onClick={() => void saveEditor()} disabled={busy === "save" || !editor.name.trim()}>
                    {busy === "save" ? t("Saving…") : editor.id === 0 ? t("Create profile") : t("Save changes")}
                  </Button>
                </DialogFooter>
              </div>
            ) : (
              <p className="text-muted-foreground py-6 text-center text-sm">
                {t("Select a profile to edit it, or create a new one from the current agent list.")}
              </p>
            )}
          </div>

          <div className="grid gap-2 rounded-md border p-2">
            <Label>{t("Default profile per module")}</Label>
            <p className="text-muted-foreground text-xs">
              {t("Run forms in these modules start with this profile selected. The selection stays editable per run.")}
            </p>
            <div className="grid gap-2 sm:grid-cols-2">
              {modules.map((module) => (
                <div key={module.key} className="grid gap-1">
                  <span className="text-xs">{module.label}</span>
                  <NativeSelect
                    size="sm"
                    value={defaults[module.key] ? String(defaults[module.key]) : ""}
                    disabled={busy === `default:${module.key}`}
                    onChange={(event) => void setModuleDefault(module.key, event.target.value)}
                  >
                    <NativeSelectOption value="">{t("No default — follow agent bindings")}</NativeSelectOption>
                    {profiles.map((profile) => (
                      <NativeSelectOption key={profile.id} value={String(profile.id)}>
                        {profile.name}
                      </NativeSelectOption>
                    ))}
                  </NativeSelect>
                </div>
              ))}
            </div>
          </div>
        </DialogContent>
      </Dialog>
    </>
  );
}

export { AgentProfilesToolbar };
