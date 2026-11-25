import { useEffect, useState } from "react";
import { ChevronRight, RefreshCw, Search } from "lucide-react";
import * as AuditService from "@bindings/service/auditservice";
import type { Item, Operation } from "@bindings/audit/models";
import { Button } from "@/components/ui/button";
import { EnvBadge } from "@/components/ui/env-badge";
import { cn } from "@/lib/utils";
import { errorDetail, errorKey } from "@/lib/errors";
import { useConnections } from "@/stores/connections";
import { useOperations } from "@/stores/operations";
import { useTabs } from "@/stores/tabs";
import { textToId } from "@/lib/keys";
import { currentLocale, useT } from "@/stores/settings";
import type { MessageKey } from "@/lib/i18n";
import { reasonText } from "@/features/batch/ChangePreviewDialog";

const statusColor: Record<string, string> = {
  ok: "text-success",
  partial: "text-warning",
  failed: "text-danger",
  canceled: "text-faint",
};

/** Audit Trail: operações de escrita feitas pelo app, com resultado por chave. */
export function OperationsPanel() {
  const t = useT();
  const locale = currentLocale();
  const version = useOperations((s) => s.version);
  const focus = useOperations((s) => s.focus);
  const activeConn = useConnections((s) => s.activeId);
  const [onlyActive, setOnlyActive] = useState(false);
  const [query, setQuery] = useState("");
  const [ops, setOps] = useState<Operation[]>([]);
  const [err, setErr] = useState("");
  const [open, setOpen] = useState<number | null>(null);

  const load = () =>
    AuditService.List({ connId: onlyActive && activeConn ? activeConn : "", query, limit: 200 })
      .then((l) => {
        setOps(l ?? []);
        setErr("");
      })
      .catch((e) => setErr(`${t(errorKey(e))} — ${errorDetail(e)}`));

  useEffect(() => {
    const h = setTimeout(() => void load(), query ? 250 : 0);
    return () => clearTimeout(h);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [version, onlyActive, activeConn, query]);
  useEffect(() => {
    if (focus) setOpen(focus);
  }, [focus]);

  const fmt = new Intl.DateTimeFormat(locale, { dateStyle: "short", timeStyle: "medium" });
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex shrink-0 items-center gap-2 border-b border-line px-3 py-1.5">
        <div className="relative">
          <Search className="pointer-events-none absolute top-1/2 left-2 h-3.5 w-3.5 -translate-y-1/2 text-faint" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("ops.search")}
            aria-label={t("ops.search")}
            className="h-6 w-56 rounded-md border border-line bg-bg/60 pr-2 pl-7 text-xs text-fg placeholder:text-faint focus:border-accent-2 focus:outline-none"
          />
        </div>
        <label className="flex items-center gap-1.5 text-xs text-muted">
          <input type="checkbox" checked={onlyActive} onChange={(e) => setOnlyActive(e.target.checked)} className="accent-[var(--accent)]" />
          {t("ops.onlyActive")}
        </label>
        <div className="flex-1" />
        <span className="text-[11px] text-faint">{t("ops.hint")}</span>
        <Button size="icon" variant="ghost" aria-label={t("tree.refresh")} title={t("tree.refresh")} onClick={() => void load()}>
          <RefreshCw className="h-3.5 w-3.5" />
        </Button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto text-xs">
        {err && <p className="p-3 text-danger">{err}</p>}
        {!err && ops.length === 0 && <p className="p-3 text-muted">{t("ops.empty")}</p>}
        {ops.map((o) => (
          <div key={o.id} className={cn("border-b border-line/50", focus === o.id && "bg-accent/5")}>
            <button className="flex w-full items-center gap-3 px-3 py-1.5 text-left hover:bg-surface/50" onClick={() => setOpen(open === o.id ? null : o.id)}>
              <ChevronRight className={cn("h-3.5 w-3.5 shrink-0 text-faint transition-ui", open === o.id && "rotate-90")} />
              <span className="w-36 shrink-0 font-mono text-faint">{fmt.format(new Date(o.at))}</span>
              <span className="w-32 shrink-0 truncate text-muted" title={o.connName}>{o.connName}</span>
              <EnvBadge env={o.environment} />
              <span className="w-28 shrink-0 font-medium text-fg">{t(`ops.kind.${o.kind}` as MessageKey)}</span>
              <span className="min-w-0 flex-1 truncate font-mono text-fg" title={o.summary}>{o.summary}</span>
              <span className={cn("shrink-0 font-medium", statusColor[o.status])}>{t(`ops.status.${o.status}` as MessageKey)}</span>
              <span className="w-40 shrink-0 text-right font-mono text-muted">
                {t("ops.counts", { done: o.done, total: o.total, failed: o.failed, skipped: o.skipped })}
              </span>
            </button>
            {open === o.id && <OperationItems op={o} />}
          </div>
        ))}
      </div>
    </div>
  );
}

function OperationItems({ op }: { op: Operation }) {
  const t = useT();
  const [all, setAll] = useState(op.failed + op.skipped === 0);
  const [items, setItems] = useState<Item[] | null>(null);
  const [err, setErr] = useState("");
  useEffect(() => {
    AuditService.Items(op.id, !all)
      .then((l) => setItems(l ?? []))
      .catch((e) => setErr(`${t(errorKey(e))} — ${errorDetail(e)}`));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [op.id, all]);
  return (
    <div className="bg-bg/40 px-10 pb-2">
      <div className="flex items-center gap-3 py-1">
        <span className="text-muted">{op.durationMs ? `${(op.durationMs / 1000).toFixed(1)} s` : ""}</span>
        {op.failed + op.skipped > 0 && (
          <button className="text-accent hover:underline" onClick={() => setAll(!all)}>
            {all ? t("ops.showProblems") : t("ops.showAll")}
          </button>
        )}
      </div>
      {err && <p className="text-danger">{err}</p>}
      <ul className="max-h-56 overflow-auto font-mono">
        {items?.map((it, i) => (
          <li key={i} className="flex items-center gap-3 py-0.5 select-text">
            <span className={cn("w-20 shrink-0 font-sans", it.status === "done" ? "text-success" : it.status === "failed" ? "text-danger" : "text-faint")}>
              {t(`batch.status.${it.status}` as MessageKey)}
            </span>
            {it.from && <span className="truncate text-muted">{it.from} →</span>}
            <button className="truncate text-left text-fg hover:text-accent hover:underline" title={t("ops.openKey")}
              onClick={() => useTabs.getState().open("key", op.connId, textToId(it.key))}>
              {it.key}
            </button>
            {it.errorCode && <span className="ml-auto shrink-0 truncate font-sans text-muted" title={it.error}>{reasonText(t, it.errorCode)}</span>}
          </li>
        ))}
        {items && items.length === 0 && <li className="font-sans text-muted">{t("batch.noProblems")}</li>}
        {items && items.length >= 5000 && <li className="font-sans text-faint">{t("ops.itemsCapped")}</li>}
      </ul>
    </div>
  );
}
