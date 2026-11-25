import { useEffect, useState } from "react";
import { History as HistoryIcon, Lock, X } from "lucide-react";
import * as EditService from "@bindings/service/editservice";
import type { HistoryList } from "@bindings/service/models";
import type { Entry } from "@bindings/history/models";
import { Button } from "@/components/ui/button";
import { errorDetail, errorKey } from "@/lib/errors";
import { formatBytes } from "@/lib/format";
import { useActivity } from "@/stores/activity";
import { currentLocale, useT } from "@/stores/settings";
import type { MessageKey } from "@/lib/i18n";

interface Props {
  connId: string;
  keyId: string;
  /** Muda depois de cada escrita feita pelo app (recarrega a lista). */
  version: number;
  onOpen: (e: Entry) => void;
  onClose: () => void;
}

/** Histórico local de alterações feitas por este app nesta chave. */
export function HistoryPanel({ connId, keyId, version, onOpen, onClose }: Props) {
  const t = useT();
  const locale = currentLocale();
  const [list, setList] = useState<HistoryList | null>(null);
  useEffect(() => {
    let alive = true;
    EditService.History(connId, keyId)
      .then((l) => alive && setList(l))
      .catch((err) => useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err)));
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connId, keyId, version]);
  const fmt = new Intl.DateTimeFormat(locale, { dateStyle: "short", timeStyle: "medium" });
  return (
    <aside className="flex w-72 shrink-0 flex-col border-l border-line bg-surface/30">
      <div className="flex items-center gap-2 border-b border-line px-3 py-2 text-xs font-medium">
        <HistoryIcon className="h-3.5 w-3.5 text-accent" />
        {t("history.title")}
        <div className="flex-1" />
        <Button size="icon" variant="ghost" aria-label={t("common.close")} onClick={onClose}>
          <X className="h-3.5 w-3.5" />
        </Button>
      </div>
      <p className="border-b border-line px-3 py-2 text-[11px] leading-4 text-faint">{t("history.hint")}</p>
      <div className="min-h-0 flex-1 overflow-auto">
        {list && !list.enabled && (
          <p className="flex items-start gap-2 p-3 text-xs text-muted">
            <Lock className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            {t("history.disabled")}
          </p>
        )}
        {list?.enabled && !list.entries?.length && <p className="p-3 text-xs text-muted">{t("history.empty")}</p>}
        {list?.entries?.map((e) => (
          <button
            key={e.id}
            onClick={() => onOpen(e)}
            className="flex w-full flex-col gap-0.5 border-b border-line/60 px-3 py-2 text-left text-xs hover:bg-surface-hover"
          >
            <span className="flex items-center gap-2">
              <span className="font-medium text-fg">{t(`history.action.${e.action}` as MessageKey)}</span>
              <span className="ml-auto text-faint">{fmt.format(new Date(e.at))}</span>
            </span>
            <span className="font-mono text-[11px] text-muted">
              {e.revBefore ? `rev ${e.revBefore}` : "—"} → {e.revAfter ? `rev ${e.revAfter}` : "—"}
              {" · "}
              {formatBytes(e.hasAfter ? e.sizeAfter : e.sizeBefore, locale)}
            </span>
          </button>
        ))}
      </div>
    </aside>
  );
}
