import { useMemo, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { AlertTriangle, ArrowRight, CheckCircle2, CircleSlash, FileCheck2, Loader2, MinusCircle, PlusCircle, RefreshCw, XCircle } from "lucide-react";
import type { Change, Result, SchemaMark } from "@bindings/batch/models";
import { issueText, pointerText } from "@/features/schemas/text";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { Field, Input } from "@/components/ui/input";
import { Segmented } from "@/components/ui/segmented";
import { EnvBadge } from "@/components/ui/env-badge";
import { cn } from "@/lib/utils";
import { errorCodes } from "@/lib/errors";
import { useBatch } from "@/stores/batch";
import { useConnections } from "@/stores/connections";
import { useLayout } from "@/stores/layout";
import { useOperations } from "@/stores/operations";
import { currentLocale, useT } from "@/stores/settings";
import type { MessageKey } from "@/lib/i18n";

const ROW = 30;

/**
 * Change Preview (backlog 15.6): lista exata do que será criado, alterado,
 * excluído ou pulado antes de aplicar; depois, o relatório por chave.
 * Reutilizado por todas as operações em lote.
 */
export function ChangePreviewDialog() {
  const req = useBatch((s) => s.req);
  if (!req) return null;
  return <Body key={req.title + req.connId} />;
}

function Body() {
  const t = useT();
  const locale = currentLocale();
  const { req, phase, options, preview, progress, report, error, setOptions, apply, cancel, close } = useBatch();
  const conn = useConnections((s) => s.connections.find((c) => c.id === req?.connId));
  const [typed, setTyped] = useState("");
  const [filter, setFilter] = useState<"problems" | "all">("problems");
  const prod = conn?.environment === "prod";
  const nothing = !!preview && preview.counts.total === preview.counts.skip;
  // sincronizar pede o nome sempre (escreve em outro ambiente); o resto, só em PROD
  const mustType = prod || !!req?.confirmName;
  const canApply = phase === "preview" && !!preview && !nothing && (!mustType || typed === conn?.name);

  const results = useMemo(
    () => (report?.results ?? []).filter((r) => filter === "all" || r.status !== "done"),
    [report, filter],
  );

  const footer = (
    <>
      {phase === "report" && report?.operationId ? (
        <Button variant="ghost" onClick={() => { useOperations.getState().show(report.operationId); useLayout.getState().openPanel(); close(); }}>
          {t("batch.openAudit")}
        </Button>
      ) : null}
      {phase === "error" && (
        <Button variant="ghost" onClick={() => { useOperations.getState().setTab("operations"); useLayout.getState().openPanel(); close(); }}>
          {t("batch.openAudit")}
        </Button>
      )}
      <div className="flex-1" />
      {phase === "applying" ? (
        <Button variant="ghost" onClick={cancel}>{t("batch.cancelApply")}</Button>
      ) : phase === "report" || phase === "error" ? (
        <Button variant="selected" onClick={close}>{t("common.close")}</Button>
      ) : (
        <>
          <Button variant="ghost" onClick={close}>{t("common.cancel")}</Button>
          <Button variant={preview && preview.counts.delete > 0 ? "danger" : "selected"} onClick={() => void apply(typed)} disabled={!canApply}>
            {t("batch.apply", { n: (preview?.counts.total ?? 0) - (preview?.counts.skip ?? 0) })}
          </Button>
        </>
      )}
    </>
  );

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && close()}
      title={req!.title}
      description={preview?.summary}
      closeLabel={t("common.close")}
      className="h-[min(760px,90vh)] w-[min(1000px,94vw)]"
      footer={footer}
    >
      <div className="flex h-full min-h-[48vh] flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <span className="text-muted">{conn?.name}</span>
          <EnvBadge env={conn?.environment ?? ""} />
          {preview && phase !== "report" && (
            <span className="ml-auto text-faint">{t("batch.revision", { rev: preview.revision.toLocaleString(locale) })}</span>
          )}
        </div>

        {phase === "loading" && (
          <p className="flex items-center gap-2 text-sm text-muted">
            <Loader2 className="h-4 w-4 animate-spin" />
            {t("batch.building")}
          </p>
        )}
        {phase === "error" && <p className="flex items-start gap-2 text-sm text-danger select-text"><XCircle className="mt-0.5 h-4 w-4 shrink-0" />{error}</p>}

        {preview && (phase === "preview" || phase === "applying") && (
          <>
            <div className="flex flex-wrap gap-2">
              <Count icon={<PlusCircle className="h-3.5 w-3.5 text-success" />} label={t("batch.create")} n={preview.counts.create} />
              <Count icon={<RefreshCw className="h-3.5 w-3.5 text-warning" />} label={t("batch.update")} n={preview.counts.update} />
              <Count icon={<MinusCircle className="h-3.5 w-3.5 text-danger" />} label={t("batch.delete")} n={preview.counts.delete} />
              <Count icon={<CircleSlash className="h-3.5 w-3.5 text-faint" />} label={t("batch.skip")} n={preview.counts.skip} />
            </div>
            <p className="text-xs text-muted">{preview.atomic ? t("batch.atomic") : t("batch.notAtomic")}</p>
            {preview.kind === "batch-delete" && preview.counts.delete > 0 && <p className="text-xs text-muted">{t("batch.deleteHistory")}</p>}
            {req!.hasOptions && phase === "preview" && (
              <div className="flex flex-wrap gap-6 rounded-xl border border-line bg-surface/40 px-3 py-2">
                <Switch label={t("batch.overwrite")} checked={options.overwrite} onCheckedChange={(overwrite) => void setOptions({ ...options, overwrite })} />
                <span className="text-xs text-muted">{t("batch.overwrite")}</span>
                <Switch label={t("batch.preserveLease")} checked={options.preserveLease} onCheckedChange={(preserveLease) => void setOptions({ ...options, preserveLease })} />
                <span className="text-xs text-muted">{t("batch.preserveLease")}</span>
              </div>
            )}
            {req!.syncOptions && phase === "preview" && (
              <div className="flex flex-wrap items-center gap-3 rounded-xl border border-line bg-surface/40 px-3 py-2">
                <Switch label={t("batch.deleteExtra")} checked={options.deleteExtra} onCheckedChange={(deleteExtra) => void setOptions({ ...options, deleteExtra })} />
                <span className="text-xs text-muted">{t("batch.deleteExtra")}</span>
              </div>
            )}
            {preview.kind === "sync" && <p className="text-xs text-muted">{t("batch.syncNote")}</p>}
            {(preview.schemaBlocked > 0 || preview.schemaWarnings > 0) && (
              <p className={cn("flex items-center gap-2 text-xs", preview.schemaBlocked ? "text-danger" : "text-warning")} data-schema-summary>
                <FileCheck2 className="h-3.5 w-3.5 shrink-0" />
                {[
                  preview.schemaBlocked ? t("batch.schemaBlocked", { n: preview.schemaBlocked }) : "",
                  preview.schemaWarnings ? t("batch.schemaWarnings", { n: preview.schemaWarnings }) : "",
                ]
                  .filter(Boolean)
                  .join(" · ")}
              </p>
            )}
            <ChangeList rows={preview.changes ?? []} />
            {preview.truncated && <p className="text-xs text-faint">{t("batch.truncated", { shown: preview.changes?.length ?? 0, total: preview.counts.total })}</p>}
            {nothing && <p className="text-xs text-warning">{t("batch.nothing")}</p>}
            {mustType && phase === "preview" && !nothing && (
              <Field label={t("confirm.typeToConfirm", { text: conn?.name ?? "" })} htmlFor="bp-type">
                <Input id="bp-type" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" />
              </Field>
            )}
            {phase === "applying" && (
              <div className="flex flex-col gap-1.5">
                <div className="h-1.5 overflow-hidden rounded-full bg-track">
                  <div className="h-full bg-accent transition-all" style={{ width: `${progress.total ? (progress.done / progress.total) * 100 : 0}%` }} />
                </div>
                <p className="flex items-center gap-2 text-xs text-muted">
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  {t("batch.applying", { done: progress.done, total: progress.total })}
                </p>
              </div>
            )}
          </>
        )}

        {phase === "report" && report && (
          <>
            <div className="flex flex-wrap items-center gap-2">
              <Count icon={<CheckCircle2 className="h-3.5 w-3.5 text-success" />} label={t("batch.done")} n={report.done} />
              <Count icon={<XCircle className="h-3.5 w-3.5 text-danger" />} label={t("batch.failed")} n={report.failed} />
              <Count icon={<CircleSlash className="h-3.5 w-3.5 text-faint" />} label={t("batch.skipped")} n={report.skipped} />
              <span className="text-xs text-faint">{(report.durationMs / 1000).toLocaleString(locale, { maximumFractionDigits: 1 })} s</span>
              <div className="flex-1" />
              <Segmented<"problems" | "all">
                label={t("batch.filter")}
                value={filter}
                onChange={setFilter}
                options={[
                  { value: "problems", label: t("batch.filterProblems") },
                  { value: "all", label: t("batch.filterAll") },
                ]}
              />
            </div>
            <p className={cn("flex items-center gap-2 text-sm", report.failed || report.canceled ? "text-warning" : "text-success")}>
              {report.failed || report.canceled ? <AlertTriangle className="h-4 w-4" /> : <CheckCircle2 className="h-4 w-4" />}
              {report.canceled ? t("batch.reportCanceled") : report.failed ? t("batch.reportPartial", { n: report.failed }) : t("batch.reportOk")}
            </p>
            {report.valuesNotKept > 0 && <p className="text-xs text-warning">{t("batch.valuesNotKept", { n: report.valuesNotKept })}</p>}
            <ResultList rows={results} />
            {report.truncated && filter === "all" && <p className="text-xs text-faint">{t("batch.reportTruncated")}</p>}
          </>
        )}
      </div>
    </Dialog>
  );
}

function Count({ icon, label, n }: { icon: React.ReactNode; label: string; n: number }) {
  return (
    <span className={cn("flex items-center gap-1.5 rounded-full border border-line px-2.5 py-1 text-xs", n === 0 && "opacity-50")}>
      {icon}
      <span className="font-mono text-fg">{n.toLocaleString()}</span>
      <span className="text-muted">{label}</span>
    </span>
  );
}

const actionStyle: Record<string, string> = {
  create: "text-success",
  update: "text-warning",
  delete: "text-danger",
  skip: "text-faint",
};

function Path({ c }: { c: Change }) {
  return (
    <span className="flex min-w-0 flex-1 items-center gap-1.5 font-mono">
      {(c.from || c.source) && (
        <>
          <span className="truncate text-muted" title={c.from || c.source}>{c.from || c.source}</span>
          <ArrowRight className="h-3 w-3 shrink-0 text-faint" />
        </>
      )}
      <span className="truncate text-fg" title={c.key}>{c.key}</span>
    </span>
  );
}

function useList<T>(rows: T[]) {
  const ref = useRef<HTMLDivElement>(null);
  const v = useVirtualizer({ count: rows.length, getScrollElement: () => ref.current, estimateSize: () => ROW, overscan: 12 });
  return { ref, v };
}

function ChangeList({ rows }: { rows: Change[] }) {
  const t = useT();
  const { ref, v } = useList(rows);
  return (
    <div ref={ref} className="min-h-0 flex-1 overflow-auto rounded-xl border border-line bg-bg/60">
      <div style={{ height: v.getTotalSize(), position: "relative" }}>
        {v.getVirtualItems().map((it) => {
          const c = rows[it.index];
          const label = c.action === "skip" ? t(`batch.reason.${c.reason}` as MessageKey) : t(`batch.action.${c.action}${c.from ? "Move" : ""}` as MessageKey);
          return (
            <div key={it.key} className="absolute inset-x-0 flex items-center gap-3 px-3 text-xs" style={{ top: it.start, height: ROW }}>
              <span className={cn("w-32 shrink-0 font-medium", actionStyle[c.action])}>{label}</span>
              <Path c={c} />
              {c.schema && <SchemaMarkView m={c.schema} />}
            </div>
          );
        })}
      </div>
    </div>
  );
}

function SchemaMarkView({ m }: { m: SchemaMark }) {
  const t = useT();
  const first = m.first ? `${pointerText(m.first.pointer)} — ${issueText(m.first)}` : (m.parseError ?? "");
  return (
    <span
      className={cn("flex max-w-[45%] shrink-0 items-center gap-1 truncate", m.block ? "text-danger" : "text-warning")}
      title={`${(m.schemas ?? []).join(", ")}\n${first}${m.issues > 1 ? `\n${t("batch.schemaMore", { n: m.issues - 1 })}` : ""}`}
      data-schema-mark
    >
      <FileCheck2 className="h-3 w-3 shrink-0" />
      <span className="truncate">{first}</span>
    </span>
  );
}

function ResultList({ rows }: { rows: Result[] }) {
  const t = useT();
  const { ref, v } = useList(rows);
  if (rows.length === 0) return <p className="text-xs text-muted">{t("batch.noProblems")}</p>;
  return (
    <div ref={ref} className="min-h-0 flex-1 overflow-auto rounded-xl border border-line bg-bg/60">
      <div style={{ height: v.getTotalSize(), position: "relative" }}>
        {v.getVirtualItems().map((it) => {
          const r = rows[it.index];
          return (
            <div key={it.key} className="absolute inset-x-0 flex items-center gap-3 px-3 text-xs" style={{ top: it.start, height: ROW }}>
              <span className={cn("w-20 shrink-0 font-medium", r.status === "done" ? "text-success" : r.status === "failed" ? "text-danger" : "text-faint")}>
                {t(`batch.status.${r.status}` as MessageKey)}
              </span>
              <Path c={r} />
              {r.errorCode && (
                <span className="max-w-[45%] shrink-0 truncate text-muted" title={r.error}>
                  {reasonText(t, r.errorCode)}
                </span>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

/** Motivo legível: código de erro do backend ou motivo de pulo da prévia. */
export function reasonText(t: ReturnType<typeof useT>, code: string): string {
  if ((errorCodes as readonly string[]).includes(code)) return t(`error.${code}` as MessageKey);
  return t(`batch.reason.${code}` as MessageKey);
}
