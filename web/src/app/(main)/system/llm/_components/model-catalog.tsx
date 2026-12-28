import { Button } from "@/components/ui/button";
import { intlLocale, t } from "@/i18n";

import { contextLabel, type profileWindow } from "../_state/model-catalog";

/**
 * The context-window line under the model field: the size in effect and where it
 * came from (the endpoint's report, a built-in preset, a manual value or the
 * 200K default), plus a one-click switch to the suggested size.
 */
export function ProfileWindowHint({ info, onUse }: { info: ReturnType<typeof profileWindow>; onUse: () => void }) {
  const source = info.reported ? t("From API") : t("Catalog");
  const configured = Number(info.cw) > 0 ? t("Manual") : t("Default");
  const current = info.automatic ? source : configured;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-muted-foreground text-xs" aria-live="polite">
      <span>
        {t("Context: {size}", { size: contextLabel(info.contextK) })} · {current}
      </span>
      {info.maxOutput != null && (
        <span>{t("Output limit: {tokens}", { tokens: info.maxOutput.toLocaleString(intlLocale) })}</span>
      )}
      {!!info.suggestedK && info.contextK !== info.suggestedK && (
        <Button type="button" variant="link" size="xs" className="h-auto p-0" onClick={onUse}>
          {t("Use {size} ({source})", { size: contextLabel(info.suggestedK), source })}
        </Button>
      )}
    </div>
  );
}
