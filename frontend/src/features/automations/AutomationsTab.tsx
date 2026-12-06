import { useEffect, useState } from "react";
import { AlertTriangle, ArrowRightLeft, Bot, CheckCircle2, Clock, Download, FolderOpen, GitCompare, History, Loader2, Play, Plus, Save, Square, Trash2, XCircle } from "lucide-react";
import { Dialogs } from "@wailsio/runtime";
import * as AutomationService from "@bindings/service/automationservice";
import * as AppService from "@bindings/service/appservice";
import type { Routine, Run } from "@bindings/automation/models";
import type { RoutineView } from "@bindings/service/models";
import { Button } from "@/components/ui/button";
import { EnvBadge } from "@/components/ui/env-badge";
import { Field, Input } from "@/components/ui/input";
import { Segmented } from "@/components/ui/segmented";
import { Switch } from "@/components/ui/switch";
import { errorDetail, errorDetails, errorKey } from "@/lib/errors";
import { relativeTime } from "@/lib/format";
import type { MessageKey } from "@/lib/i18n";
import { displayOf, textToId } from "@/lib/keys";
import { cn } from "@/lib/utils";
import { useActivity } from "@/stores/activity";
import { useAutomations } from "@/stores/automations";
import { useBatch } from "@/stores/batch";
import { useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { currentLocale, t as tr, useT } from "@/stores/settings";

type Kind = "export" | "compare" | "sync" | "backup";
type Mode = "manual" | "interval" | "daily" | "weekly";

/** Rascunho do formulário: pastas como texto (o backend recebe o ID). */
interface Draft {
  id: string;
  name: string;
  description: string;
  kind: Kind;
  enabled: boolean;
  mode: Mode;
  everyMin: number;
  at: string;
  days: number[];
  connId: string;
  prefix: string;
  targetConnId: string;
  targetPrefix: string;
  format: string;
  folder: string;
  keepFiles: number;
  deleteExtra: boolean;
  noConfirm: boolean;
}

const KIND_ICON: Record<Kind, typeof Bot> = { export: Download, compare: GitCompare, sync: ArrowRightLeft, backup: Save };
const DEFAULT_FORMAT: Record<Kind, string> = { export: "json", compare: "", sync: "", backup: "" };

function draftOf(r?: Routine): Draft {
  if (!r) {
    return {
      id: "", name: "", description: "", kind: "export", enabled: false, mode: "manual", everyMin: 60, at: "02:00", days: [1, 2, 3, 4, 5],
      connId: useConnections.getState().activeId ?? useConnections.getState().connections[0]?.id ?? "", prefix: "/",
      targetConnId: "", targetPrefix: "/", format: "json", folder: "", keepFiles: 10, deleteExtra: false, noConfirm: false,
    };
  }
  const s = r.schedule ?? { mode: "manual" };
  return {
    id: r.id, name: r.name, description: r.description, kind: r.kind as Kind, enabled: r.enabled, mode: (s.mode || "manual") as Mode,
    everyMin: s.everyMin || 60, at: s.at || "02:00", days: s.days ?? [1, 2, 3, 4, 5],
    connId: r.connId ?? "", prefix: displayOf(r.prefixId ?? "") || "/", targetConnId: r.targetConnId ?? "", targetPrefix: displayOf(r.targetPrefixId ?? "") || "/",
    format: r.format ?? "", folder: r.folder ?? "", keepFiles: r.keepFiles ?? 0, deleteExtra: !!r.deleteExtra, noConfirm: !!r.noConfirm,
  };
}

/** A pasta digitada vira o ID do backend ("/" e vazio = tudo). */
const prefixId = (s: string) => (s.trim() === "" || s.trim() === "/" ? "" : textToId(s.trim()));

function routineOf(d: Draft): Routine {
  return {
    id: d.id, name: d.name, description: d.description, kind: d.kind, enabled: d.mode !== "manual" && d.enabled,
    schedule: { mode: d.mode, everyMin: d.mode === "interval" ? d.everyMin : 0, at: d.mode === "daily" || d.mode === "weekly" ? d.at : "", days: d.mode === "weekly" ? d.days : [] },
    connId: d.kind === "backup" ? "" : d.connId, prefixId: d.kind === "backup" ? "" : prefixId(d.prefix),
    targetConnId: d.kind === "compare" || d.kind === "sync" ? d.targetConnId : "", targetPrefixId: d.kind === "compare" || d.kind === "sync" ? prefixId(d.targetPrefix) : "",
    format: d.format, folder: d.folder, keepFiles: d.keepFiles, deleteExtra: d.kind === "sync" && d.deleteExtra, noConfirm: d.kind === "sync" && d.noConfirm, updatedAt: 0,
  };
}

const same = (a: Draft, b: Draft) => JSON.stringify(a) === JSON.stringify(b);

/** Erro de rotina com o motivo traduzido. */
export function autoErrorText(err: unknown): string {
  const d = errorDetails(err);
  if (d.reason?.startsWith("auto_")) return tr(`auto.err.${d.reason}` as MessageKey, d);
  return `${tr(errorKey(err))} — ${errorDetail(err)}`;
}

/** Texto curto da agenda. */
export function scheduleText(s: Routine["schedule"] | undefined, enabled: boolean): string {
  if (!s || s.mode === "manual" || !enabled) return tr("auto.sched.manualShort");
  if (s.mode === "interval") return (s.everyMin ?? 0) % 60 === 0 ? tr("auto.sched.everyH", { n: (s.everyMin ?? 0) / 60 }) : tr("auto.sched.everyM", { n: s.everyMin ?? 0 });
  if (s.mode === "daily") return tr("auto.sched.dailyAt", { at: s.at ?? "" });
  const days = (s.days ?? []).map((d) => tr(`auto.day.${d}` as MessageKey)).join(", ");
  return tr("auto.sched.weeklyAt", { days, at: s.at ?? "" });
}

/** Revisar a sincronização pendente: refaz a comparação e abre o Change Preview. */
export function reviewPending(r: Pick<RoutineView, "name" | "targetConnId">, runId: string) {
  void useBatch.getState().open({
    connId: r.targetConnId ?? "",
    title: tr("auto.reviewTitle", { name: r.name }),
    build: () => AutomationService.PlanSync(runId),
    confirmName: true,
    onApplied: (rep) => void AutomationService.Applied(runId, rep.operationId ?? 0, rep.done, rep.failed, rep.skipped).catch(() => {}),
  });
}

/**
 * Aba "Automações": rotinas de exportar, comparar, sincronizar e backup,
 * sob demanda ou agendadas (só com o app aberto). Sincronizar sempre passa
 * pelo Change Preview, salvo "sem confirmação" fora de PROD.
 */
export function AutomationsTab() {
  const t = useT();
  const { list, loaded, focus } = useAutomations();
  const [sel, setSel] = useState<string | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [base, setBase] = useState<Draft | null>(null);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const dirty = !!draft && !!base && !same(draft, base);
  const current = list.find((x) => x.id === sel);
  const locale = currentLocale();

  useEffect(() => {
    void useAutomations.getState().load().catch(() => {});
  }, []);

  const select = (id: string | null) => {
    const r = id ? useAutomations.getState().list.find((x) => x.id === id) : undefined;
    if (id && !r) return;
    const d = id === null ? null : draftOf(r);
    setSel(id);
    setDraft(d);
    setBase(d && (id ? d : { ...d, name: "\u0000" }));
    setErr("");
    if (id) void useAutomations.getState().loadRuns(id).catch(() => {});
  };

  const guarded = (fn: () => void) => {
    if (!dirty) return fn();
    useDialogs.getState().askConfirm({ title: t("auto.discardTitle"), message: t("auto.discardMsg"), confirmLabel: t("auto.discard"), danger: true, onConfirm: fn });
  };

  useEffect(() => {
    if (focus && loaded) guarded(() => select(focus.id));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focus?.nonce, loaded]);

  const save = async () => {
    if (!draft) return;
    setBusy(true);
    setErr("");
    try {
      const v = await AutomationService.Save(routineOf(draft));
      await useAutomations.getState().load();
      const d = draftOf(v);
      setSel(v.id);
      setDraft(d);
      setBase(d);
      void useAutomations.getState().loadRuns(v.id).catch(() => {});
      useActivity.getState().notify("success", t("auto.saved"), v.name);
    } catch (e) {
      setErr(autoErrorText(e));
    } finally {
      setBusy(false);
    }
  };

  const remove = () => {
    if (!draft?.id) return;
    useDialogs.getState().askConfirm({
      title: t("auto.deleteTitle"),
      message: t("auto.deleteMsg", { name: draft.name }),
      confirmLabel: t("auto.delete"),
      danger: true,
      onConfirm: async () => {
        await AutomationService.Delete(draft.id);
        await useAutomations.getState().load();
        select(null);
      },
    });
  };

  const runNow = async () => {
    if (!draft?.id) return;
    setErr("");
    try {
      await AutomationService.Run(draft.id);
      void useAutomations.getState().load();
    } catch (e) {
      setErr(autoErrorText(e));
    }
  };

  return (
    <div className="flex h-full min-h-0">
      <aside className="flex w-80 shrink-0 flex-col border-r border-line">
        <div className="flex items-center gap-2 border-b border-line px-3 py-2">
          <Bot className="h-4 w-4 text-accent" />
          <h2 className="flex-1 text-sm font-semibold">{t("tabs.automations")}</h2>
          <Button size="sm" onClick={() => guarded(() => select(""))} data-new-routine>
            <Plus className="h-3.5 w-3.5" />
            {t("auto.new")}
          </Button>
        </div>
        <div className="min-h-0 flex-1 overflow-auto p-2" data-routine-list>
          {loaded && list.length === 0 && sel !== "" && <p className="p-3 text-xs text-muted">{t("auto.emptyList")}</p>}
          {sel === "" && <div className="mb-1 rounded-lg border border-accent/50 bg-accent/10 px-3 py-2 text-xs text-fg">{draft?.name || t("auto.untitled")}</div>}
          {list.map((r) => {
            const Icon = KIND_ICON[r.kind as Kind] ?? Bot;
            return (
              <button
                key={r.id}
                type="button"
                onClick={() => guarded(() => select(r.id))}
                className={cn("mb-1 flex w-full items-start gap-2.5 rounded-lg px-3 py-2 text-left text-xs hover:bg-surface-hover", sel === r.id && "bg-surface-hover ring-1 ring-accent/50")}
                data-routine-item={r.name}
              >
                <Icon className="mt-0.5 h-4 w-4 shrink-0 text-accent-2-light" />
                <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className="flex items-center gap-1.5">
                    <span className="truncate font-medium text-fg">{r.name}</span>
                    {r.running && <Loader2 className="h-3 w-3 shrink-0 animate-spin text-accent" aria-label={t("auto.running")} />}
                  </span>
                  <span className="truncate text-2xs text-faint">
                    {t(`auto.kind.${r.kind}` as MessageKey)} · {r.nextAt ? t("auto.nextIn", { when: relativeTime(r.nextAt, locale) }) : scheduleText(r.schedule, r.enabled)}
                  </span>
                  {r.pending ? (
                    <span className="text-2xs text-warning">{t("auto.pendingBadge")}</span>
                  ) : r.last && r.last.status !== "running" ? (
                    <RunStatus run={r.last} compact />
                  ) : null}
                </span>
              </button>
            );
          })}
        </div>
      </aside>

      {!draft ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center text-sm text-muted">
          <Bot className="h-8 w-8 text-faint" />
          <p className="max-w-lg">{t("auto.intro")}</p>
          <p className="max-w-lg text-xs text-faint">{t("auto.introOpen")}</p>
        </div>
      ) : (
        <div className="flex min-w-0 flex-1 flex-col">
          <div className="flex min-h-0 flex-1 flex-col gap-5 overflow-auto p-4">
            <RoutineForm draft={draft} setDraft={setDraft} />
            {current && <RunsPanel routine={current} />}
          </div>
          <div className="flex items-center gap-2 border-t border-line px-4 py-2.5">
            {draft.id && (
              <Button variant="ghost" onClick={remove} className="text-danger">
                <Trash2 className="h-3.5 w-3.5" />
                {t("auto.delete")}
              </Button>
            )}
            <p className="min-w-0 flex-1 truncate text-xs text-danger" role="alert" title={err}>
              {err}
            </p>
            {dirty && (
              <Button variant="ghost" onClick={() => guarded(() => select(sel ? sel : null))}>
                {t("auto.discard")}
              </Button>
            )}
            {current?.running ? (
              <Button variant="ghost" onClick={() => void AutomationService.Cancel(current.id)} data-routine-cancel>
                <Square className="h-3.5 w-3.5" />
                {t("auto.cancel")}
              </Button>
            ) : (
              draft.id &&
              !dirty && (
                <Button variant="ghost" onClick={() => void runNow()} data-routine-run>
                  <Play className="h-3.5 w-3.5" />
                  {t("auto.runNow")}
                </Button>
              )
            )}
            <Button onClick={() => void save()} disabled={busy || !dirty} data-routine-save>
              <Save className="h-3.5 w-3.5" />
              {t("common.save")}
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}

const selectCls = "h-8 min-w-0 rounded-lg border border-line-strong bg-bg/60 px-2 text-ui text-fg";

function RoutineForm({ draft, setDraft }: { draft: Draft; setDraft: (d: Draft) => void }) {
  const t = useT();
  const conns = useConnections((s) => s.connections);
  const set = (p: Partial<Draft>) => setDraft({ ...draft, ...p });
  const target = conns.find((c) => c.id === draft.targetConnId);
  const noConfirmBlocked = !!target && (target.environment === "prod" || target.readOnly);
  const needsFolder = draft.kind === "export" || draft.kind === "backup" || (draft.kind === "compare" && draft.format !== "");
  const pickFolder = async () => {
    const p = (await Dialogs.OpenFile({ Title: t("auto.pickFolder"), CanChooseDirectories: true, CanChooseFiles: false, CanCreateDirectories: true })) as string;
    if (p) set({ folder: p });
  };
  const connSelect = (id: string, value: string, onChange: (v: string) => void) => {
    const c = conns.find((x) => x.id === value);
    return (
      <div className="flex items-center gap-2">
        <select id={id} value={value} onChange={(e) => onChange(e.target.value)} className={cn(selectCls, "flex-1")}>
          {!c && <option value="">—</option>}
          {conns.map((x) => (
            <option key={x.id} value={x.id}>
              {x.name}
            </option>
          ))}
        </select>
        {c && <EnvBadge env={c.environment} />}
      </div>
    );
  };

  return (
    <div className="flex flex-col gap-4" data-routine-form>
      <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
        <Field label={t("auto.name")} htmlFor="au-name">
          <Input id="au-name" value={draft.name} onChange={(e) => set({ name: e.target.value })} maxLength={80} />
        </Field>
        <Field label={t("auto.description")} htmlFor="au-desc">
          <Input id="au-desc" value={draft.description} onChange={(e) => set({ description: e.target.value })} maxLength={500} />
        </Field>
      </div>
      <Field label={t("auto.kindLabel")}>
        <Segmented<Kind>
          label={t("auto.kindLabel")}
          value={draft.kind}
          onChange={(kind) => set({ kind, format: DEFAULT_FORMAT[kind], noConfirm: false, deleteExtra: false })}
          options={(["export", "compare", "sync", "backup"] as const).map((v) => ({ value: v, label: t(`auto.kind.${v}` as MessageKey) }))}
        />
      </Field>
      <p className="-mt-2 text-xs text-faint">{t(`auto.kindHint.${draft.kind}` as MessageKey)}</p>

      {draft.kind !== "backup" && (
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
          <Field label={draft.kind === "export" ? t("auto.connection") : t("auto.source")} htmlFor="au-conn">
            {connSelect("au-conn", draft.connId, (connId) => set({ connId }))}
          </Field>
          <Field label={t("auto.folderEtcd")} htmlFor="au-prefix">
            <Input id="au-prefix" value={draft.prefix} onChange={(e) => set({ prefix: e.target.value })} className="font-mono text-xs" placeholder="/" />
          </Field>
        </div>
      )}
      {(draft.kind === "compare" || draft.kind === "sync") && (
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
          <Field label={t("auto.target")} htmlFor="au-tconn">
            {connSelect("au-tconn", draft.targetConnId, (targetConnId) => set({ targetConnId, noConfirm: false }))}
          </Field>
          <Field label={t("auto.folderEtcd")} htmlFor="au-tprefix">
            <Input id="au-tprefix" value={draft.targetPrefix} onChange={(e) => set({ targetPrefix: e.target.value })} className="font-mono text-xs" placeholder="/" />
          </Field>
        </div>
      )}

      {(draft.kind === "export" || draft.kind === "compare") && (
        <Field label={draft.kind === "export" ? t("auto.format") : t("auto.report")} htmlFor="au-format">
          <select id="au-format" value={draft.format} onChange={(e) => set({ format: e.target.value })} className={cn(selectCls, "w-60")}>
            {(draft.kind === "export" ? ["json", "yaml", "etcdstudio"] : ["", "json", "csv", "html"]).map((f) => (
              <option key={f} value={f}>
                {t(`auto.fmt.${f || "none"}` as MessageKey)}
              </option>
            ))}
          </select>
        </Field>
      )}

      {needsFolder && (
        <div className="grid grid-cols-1 gap-3 md:grid-cols-[1fr_12rem]">
          <Field label={t("auto.folder")} htmlFor="au-folder" hint={t("auto.folderHint")}>
            <div className="flex gap-2">
              <Input id="au-folder" value={draft.folder} onChange={(e) => set({ folder: e.target.value })} className="font-mono text-xs" />
              <Button variant="ghost" onClick={() => void pickFolder()}>
                <FolderOpen className="h-3.5 w-3.5" />
                {t("auto.choose")}
              </Button>
            </div>
          </Field>
          <Field label={t("auto.keep")} htmlFor="au-keep" hint={t("auto.keepHint")}>
            <Input id="au-keep" type="number" min={0} max={1000} value={draft.keepFiles} onChange={(e) => set({ keepFiles: Math.max(0, Number(e.target.value) || 0) })} />
          </Field>
        </div>
      )}

      {draft.kind === "sync" && (
        <div className="flex flex-col gap-3 rounded-xl border border-line p-3">
          <label className="flex items-center gap-3 text-xs text-muted">
            <Switch checked={draft.deleteExtra} onCheckedChange={(deleteExtra) => set({ deleteExtra })} label={t("auto.deleteExtra")} />
            {t("auto.deleteExtra")}
          </label>
          <label className="flex items-center gap-3 text-xs text-muted">
            <Switch checked={draft.noConfirm && !noConfirmBlocked} disabled={noConfirmBlocked} onCheckedChange={(noConfirm) => set({ noConfirm })} label={t("auto.noConfirm")} />
            {t("auto.noConfirm")}
          </label>
          <p className={cn("flex items-start gap-2 text-xs", draft.noConfirm ? "text-warning" : "text-faint")}>
            {draft.noConfirm && <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />}
            {noConfirmBlocked ? t("auto.noConfirmBlocked") : draft.noConfirm ? t("auto.noConfirmOn") : t("auto.noConfirmOff")}
          </p>
        </div>
      )}

      <section className="flex flex-col gap-3 rounded-xl border border-line p-3" data-routine-schedule>
        <div className="flex items-center gap-2">
          <Clock className="h-4 w-4 text-accent" />
          <h3 className="flex-1 text-xs font-semibold text-muted">{t("auto.schedule")}</h3>
          {draft.mode !== "manual" && (
            <label className="flex items-center gap-2 text-xs text-muted">
              <Switch checked={draft.enabled} onCheckedChange={(enabled) => set({ enabled })} label={t("auto.enabled")} />
              {t("auto.enabled")}
            </label>
          )}
        </div>
        <Segmented<Mode>
          label={t("auto.schedule")}
          value={draft.mode}
          onChange={(mode) => set({ mode, enabled: mode !== "manual" ? true : draft.enabled })}
          options={(["manual", "interval", "daily", "weekly"] as const).map((v) => ({ value: v, label: t(`auto.mode.${v}` as MessageKey) }))}
        />
        {draft.mode === "interval" && (
          <Field label={t("auto.everyMin")} htmlFor="au-every" hint={t("auto.everyHint")}>
            <Input id="au-every" type="number" min={5} max={10080} value={draft.everyMin} onChange={(e) => set({ everyMin: Number(e.target.value) || 0 })} className="w-32" />
          </Field>
        )}
        {(draft.mode === "daily" || draft.mode === "weekly") && (
          <Field label={t("auto.at")} htmlFor="au-at">
            <Input id="au-at" type="time" value={draft.at} onChange={(e) => set({ at: e.target.value })} className="w-32" />
          </Field>
        )}
        {draft.mode === "weekly" && (
          <div className="flex flex-wrap gap-1.5" role="group" aria-label={t("auto.days")}>
            {[0, 1, 2, 3, 4, 5, 6].map((d) => {
              const on = draft.days.includes(d);
              return (
                <button
                  key={d}
                  type="button"
                  aria-pressed={on}
                  onClick={() => set({ days: on ? draft.days.filter((x) => x !== d) : [...draft.days, d].sort() })}
                  className={cn("rounded-lg border px-2.5 py-1 text-xs", on ? "border-accent bg-accent/15 text-fg" : "border-line text-muted hover:bg-surface-hover")}
                >
                  {t(`auto.day.${d}` as MessageKey)}
                </button>
              );
            })}
          </div>
        )}
        <p className="text-xs text-faint">{t("auto.whileOpen")}</p>
      </section>
    </div>
  );
}

/** Situação de uma execução (ícone e texto). */
function RunStatus({ run, compact }: { run: Run; compact?: boolean }) {
  const t = useT();
  const locale = currentLocale();
  const map: Record<string, { icon: typeof Bot; cls: string }> = {
    running: { icon: Loader2, cls: "text-accent" },
    ok: { icon: CheckCircle2, cls: "text-success" },
    applied: { icon: CheckCircle2, cls: "text-success" },
    failed: { icon: XCircle, cls: "text-danger" },
    pending: { icon: AlertTriangle, cls: "text-warning" },
    canceled: { icon: XCircle, cls: "text-faint" },
  };
  const m = map[run.status] ?? map.canceled;
  const Icon = m.icon;
  return (
    <span className={cn("flex items-center gap-1 text-2xs", m.cls)}>
      <Icon className={cn("h-3 w-3 shrink-0", run.status === "running" && "animate-spin")} />
      {t(`auto.status.${run.status}` as MessageKey)}
      {compact && <span className="text-faint">· {relativeTime(run.startedAt, locale)}</span>}
    </span>
  );
}

/** O que a execução fez, numa linha. */
function runDetail(run: Run): string {
  const parts: string[] = [];
  if (run.summary) parts.push(run.summary);
  if (run.keys) parts.push(tr("auto.detail.keys", { n: run.keys }));
  if (run.identical || run.different || run.onlySource || run.onlyTarget) {
    parts.push(tr("auto.detail.compare", { same: run.identical ?? 0, diff: run.different ?? 0, src: run.onlySource ?? 0, dst: run.onlyTarget ?? 0 }));
  }
  if (run.status === "pending") parts.push(tr("auto.detail.pending", { n: run.changes ?? 0 }));
  else if (run.done || run.failed) parts.push(tr("auto.detail.applied", { done: run.done ?? 0, failed: run.failed ?? 0, skipped: run.skipped ?? 0 }));
  else if (run.status === "ok" && run.changes === 0 && run.identical !== undefined && run.summary?.includes("→")) parts.push(tr("auto.detail.nothing"));
  return parts.join(" · ");
}

function RunsPanel({ routine }: { routine: RoutineView }) {
  const t = useT();
  const runs = useAutomations((s) => s.runs[routine.id]);
  const locale = currentLocale();
  const reveal = (path: string) => AppService.RevealFile(path).catch((e) => useActivity.getState().notify("error", tr(errorKey(e)), errorDetail(e)));
  const dismiss = (id: string) =>
    useDialogs.getState().askConfirm({
      title: t("auto.dismissTitle"),
      message: t("auto.dismissMsg"),
      confirmLabel: t("auto.dismiss"),
      onConfirm: async () => {
        await AutomationService.Dismiss(id);
      },
    });
  return (
    <section className="flex flex-col gap-2" data-routine-runs>
      <div className="flex items-center gap-2">
        <History className="h-4 w-4 text-accent" />
        <h3 className="flex-1 text-xs font-semibold text-muted">{t("auto.history")}</h3>
        {routine.nextAt ? <span className="text-2xs text-faint">{t("auto.nextAt", { when: new Date(routine.nextAt).toLocaleString(locale) })}</span> : null}
      </div>
      {!runs || runs.length === 0 ? (
        <p className="text-xs text-faint">{t("auto.noRuns")}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-line rounded-xl border border-line">
          {runs.map((run) => (
            <li key={run.id} className="flex flex-col gap-1 px-3 py-2 text-xs" data-run={run.status}>
              <div className="flex items-center gap-2">
                <RunStatus run={run} />
                <span className="text-faint">{t(`auto.trigger.${run.trigger}` as MessageKey)}</span>
                <span className="text-faint" title={new Date(run.startedAt).toLocaleString(locale)}>
                  {relativeTime(run.startedAt, locale)}
                </span>
                {run.endedAt ? <span className="text-faint">· {((run.endedAt - run.startedAt) / 1000).toFixed(1)} s</span> : null}
                <div className="flex-1" />
                {run.status === "pending" && (
                  <>
                    <Button size="sm" variant="ghost" onClick={() => dismiss(run.id)}>
                      {t("auto.dismiss")}
                    </Button>
                    <Button size="sm" onClick={() => reviewPending(routine, run.id)} data-run-review>
                      {t("auto.review")}
                    </Button>
                  </>
                )}
                {run.file && !run.fileMissing && (run.status === "ok" || run.status === "applied") && (
                  <Button size="sm" variant="ghost" onClick={() => void reveal(run.file!)} title={run.file}>
                    <FolderOpen className="h-3.5 w-3.5" />
                    {t("auto.showFile")}
                  </Button>
                )}
              </div>
              {runDetail(run) && <span className="text-muted">{runDetail(run)}</span>}
              {run.file && (
                <span className={cn("truncate font-mono text-2xs text-faint", run.fileMissing && "line-through")} title={run.fileMissing ? t("auto.fileGone") : run.file}>
                  {run.file}
                  {run.fileMissing && <span className="ml-2 font-sans no-underline">({t("auto.fileGone")})</span>}
                </span>
              )}
              {run.status === "failed" && <span className="text-danger">{errText(run)}</span>}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function errText(run: Run): string {
  const code = run.errorCode ?? "";
  if (code.startsWith("auto_")) return tr(`auto.err.${code}` as MessageKey);
  const key = `error.${code}` as MessageKey;
  const msg = tr(key);
  return msg === key ? (run.error ?? code) : `${msg} — ${run.error ?? ""}`;
}
