import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { AlertTriangle, CheckCircle2, ChevronDown, ChevronRight, Loader2, Plug, RefreshCw, Trash2, XCircle } from "lucide-react";
import * as MonitorService from "@bindings/service/monitorservice";
import type { MonitorDashboard } from "@bindings/service/models";
import type { Point } from "@bindings/monitor/models";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { EnvBadge } from "@/components/ui/env-badge";
import { Segmented } from "@/components/ui/segmented";
import { Skeleton } from "@/components/ui/skeleton";
import { Stat } from "@/features/admin/ClusterAdmin";
import { MetricsBrowser } from "@/features/admin/MetricsSection";
import { errorDetail, errorKey } from "@/lib/errors";
import { formatBytes, relativeTime } from "@/lib/format";
import type { MessageKey } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import { useActivity } from "@/stores/activity";
import { connState, useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useMonitor } from "@/stores/monitor";
import { currentLocale, useResolvedTheme, useSettings, useT } from "@/stores/settings";
import { alertText, MONITOR_INTERVALS, shortEp } from "./alerts";
import { LineChart, type ChartSeries } from "./LineChart";

/** Cores das séries (uma por endpoint, ordem fixa), validadas para fundo claro e escuro. */
const SERIES_LIGHT = ["#257de0", "#f47230", "#00b894", "#f2a600", "#ee7fac", "#008a17", "#6a4ce2", "#ec4647"];
const SERIES_DARK = ["#338ced", "#e76624", "#00a888", "#d28e05", "#e24d8b", "#0aac23", "#9887ef", "#eb6263"];

/**
 * Monitoramento de uma conexão: alertas, saúde e latência de cada endpoint
 * (medidas pelo app), séries guardadas localmente, quedas e eventos. Taxas
 * e utilização só quando o endpoint serve /metrics. Atualiza a cada coleta.
 */
export function MonitorTab({ connId }: { connId: string }) {
  const t = useT();
  const locale = currentLocale();
  const theme = useResolvedTheme();
  const colors = theme.dark ? SERIES_DARK : SERIES_LIGHT;
  const conn = useConnections((s) => s.connections.find((c) => c.id === connId));
  const state = useConnections((s) => connState(s.statuses[connId]));
  const monitorCfg = useSettings((s) => s.settings!.monitor);
  const update = useSettings((s) => s.update);
  const lastAt = useMonitor((s) => s.at[connId]);
  const [range, setRange] = useState(3600);
  const [raw, setD] = useState<MonitorDashboard | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const [showMetrics, setShowMetrics] = useState(false);
  const seq = useRef(0);

  const reload = useCallback(async () => {
    const my = ++seq.current;
    try {
      const r = await MonitorService.Dashboard(connId, range);
      if (my !== seq.current) return;
      setD(r);
      setErr(null);
    } catch (e) {
      if (my === seq.current) setErr(e);
    }
  }, [connId, range]);

  // relê ao abrir, ao trocar o período, a cada coleta desta conexão e quando a conexão muda de estado
  useEffect(() => {
    void reload();
  }, [reload, lastAt, state]);

  const collectNow = async () => {
    setBusy(true);
    try {
      await MonitorService.CollectNow(connId);
      await reload();
    } catch (e) {
      useActivity.getState().notify("error", t(errorKey(e)), errorDetail(e));
    } finally {
      setBusy(false);
    }
  };
  const clear = () =>
    useDialogs.getState().askConfirm({
      title: t("monitor.clearTitle"),
      message: t("monitor.clearMessage", { name: conn?.name ?? connId }),
      confirmLabel: t("monitor.clear"),
      danger: true,
      onConfirm: async () => {
        try {
          await MonitorService.ClearHistory(connId);
          useActivity.getState().notify("success", t("monitor.cleared"));
        } catch (e) {
          useActivity.getState().notify("error", t(errorKey(e)), errorDetail(e));
        }
        await reload();
      },
    });

  // a preferência vale na hora (o painel só relê na próxima coleta)
  const d = useMemo(() => raw && { ...raw, collecting: raw.connected && monitorCfg.enabled, config: monitorCfg }, [raw, monitorCfg]);
  const eps = useMemo(() => d?.endpoints ?? [], [d]);
  const colorOf = useMemo(() => {
    const m = new Map<string, string>();
    eps.forEach((e, i) => m.set(e.endpoint, colors[i % colors.length]));
    for (const s of d?.series ?? []) if (!m.has(s.endpoint)) m.set(s.endpoint, colors[m.size % colors.length]);
    return m;
  }, [eps, d, colors]);

  const fmtTime = (at: number) =>
    new Date(at).toLocaleString(locale, range > 86400 ? { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" } : { hour: "2-digit", minute: "2-digit", second: range <= 900 ? "2-digit" : undefined });
  const num = (v: number, digits = 1) => v.toLocaleString(locale, { maximumFractionDigits: v < 10 ? digits : 0 });
  const ms = (v: number) => `${num(v)} ms`;
  const rate = (v: number) => `${num(v)}/s`;
  const pct = (v: number) => `${num(v)}%`;
  const bytes = (v: number) => formatBytes(v, locale);

  type Pick = (p: Point) => number | null | undefined;
  const seriesOf = (pick: Pick, pickMax?: Pick): ChartSeries[] =>
    (d?.series ?? []).map((s) => ({
      key: s.endpoint,
      label: shortEp(s.endpoint),
      color: colorOf.get(s.endpoint) ?? colors[0],
      points: (s.points ?? []).map((p) => ({ at: p.at, v: pick(p) ?? null, max: pickMax?.(p) ?? null })),
    }));
  const chart = (title: MessageKey, pick: Pick, fmt: (v: number) => string, minMax = 0, pickMax?: Pick) => (
    <LineChart
      title={t(title)}
      series={seriesOf(pick, pickMax)}
      maxLabel={(v) => t("monitor.max", { v: fmt(v) })}
      from={d!.from}
      to={d!.now}
      step={d!.stepMs}
      fmt={fmt}
      fmtTime={fmtTime}
      minMax={minMax}
      empty={t("monitor.noData")}
    />
  );

  const up = eps.filter((e) => e.up);
  const sum = (f: (e: (typeof eps)[number]) => number | null | undefined) => {
    const vs = up.map(f).filter((v): v is number => v != null);
    return vs.length ? vs.reduce((a, b) => a + b, 0) : null;
  };
  const medians = up.map((e) => e.medianMs || e.latencyMs).sort((a, b) => a - b);
  const latencyNow = medians.length ? medians[Math.floor(medians.length / 2)] : null;
  const biggest = up.reduce<(typeof eps)[number] | null>((b, e) => (!b || e.dbSize > b.dbSize ? e : b), null);
  const leaderChanges = (d?.events ?? []).filter((e) => e.kind === "leader").length;
  const interval = monitorCfg.enabled ? monitorCfg.intervalSec : 0;

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-5 px-8 py-8" data-monitor>
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold tracking-tight">{t("monitor.title")}</h1>
        {conn && (
          <>
            <span className="text-muted">· {conn.name}</span>
            <EnvBadge env={conn.environment} />
          </>
        )}
        {d && <CollectChip d={d} />}
        <div className="flex-1" />
        <Segmented
          label={t("monitor.range")}
          value={String(range)}
          onChange={(v) => setRange(Number(v))}
          options={(d?.ranges ?? [900, 3600, 21600, 86400, 604800]).map((r) => ({ value: String(r), label: t(`monitor.range.${r}` as MessageKey) }))}
        />
        <label className="flex items-center gap-2 text-xs text-muted">
          {t("monitor.autoRefresh")}
          <select
            aria-label={t("monitor.autoRefresh")}
            value={interval}
            onChange={(e) => {
              const v = Number(e.target.value);
              update({ monitor: v ? { ...monitorCfg, enabled: true, intervalSec: v } : { ...monitorCfg, enabled: false } });
            }}
            className="h-8 rounded-lg border border-line-strong bg-bg/60 px-2 text-xs text-fg"
          >
            <option value={0}>{t("monitor.off")}</option>
            {MONITOR_INTERVALS.map((s) => (
              <option key={s} value={s}>{t("monitor.every", { every: everyLabel(s, t) })}</option>
            ))}
          </select>
        </label>
        <Button variant="ghost" size="sm" onClick={() => void collectNow()} disabled={busy || !d?.connected} aria-label={t("monitor.collectNow")}>
          {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <RefreshCw className="h-4 w-4" />}
          {t("monitor.collectNow")}
        </Button>
      </div>

      {err != null && (
        <Card className="border-danger/50 p-4 text-danger">
          <div className="font-medium">{t(errorKey(err))}</div>
          <p className="mt-1 font-mono text-xs text-muted select-text">{errorDetail(err)}</p>
        </Card>
      )}

      {!d ? (
        err == null && (
          <div className="grid grid-cols-4 gap-4">
            {Array.from({ length: 4 }).map((_, i) => (
              <Skeleton key={i} className="h-20" />
            ))}
          </div>
        )
      ) : eps.length === 0 ? (
        <Card className="flex flex-col items-center gap-3 p-10 text-center text-muted">
          <p>{d.connected ? (d.collecting ? t("monitor.firstCollect") : t("monitor.disabledEmpty")) : t("monitor.emptyClosed")}</p>
          {!d.connected && (
            <Button variant="selected" size="sm" onClick={() => void useConnections.getState().connect(connId).catch(() => {})}>
              <Plug className="h-4 w-4" />
              {t("conn.connect")}
            </Button>
          )}
        </Card>
      ) : (
        <>
          <AlertsCard d={d} />

          <div className="grid grid-cols-2 gap-4 md:grid-cols-5" data-stats>
            <Stat label={t("monitor.stat.up")} value={`${up.length}/${eps.length}`} />
            <Stat label={t("monitor.stat.latency")} value={latencyNow != null ? ms(latencyNow) : "—"} />
            <Stat label={t("monitor.stat.reads")} value={sum((e) => e.reads) != null ? rate(sum((e) => e.reads)!) : "—"} />
            <Stat label={t("monitor.stat.writes")} value={sum((e) => e.writes) != null ? rate(sum((e) => e.writes)!) : "—"} />
            <Stat
              label={t("monitor.stat.db")}
              value={biggest ? `${bytes(biggest.dbSize)}${biggest.quota ? ` · ${pct((biggest.dbSize / biggest.quota) * 100)}` : ""}` : "—"}
            />
          </div>

          {!d.hasMetrics && (
            <p className="rounded-lg border border-line-strong px-3 py-2 text-xs text-muted" data-no-metrics>
              {t("monitor.noMetrics")}
              {d.metricsErr && <span className="ml-1 text-faint">({t(errorKey({ cause: { code: d.metricsErr } }))})</span>}
            </p>
          )}

          <EndpointsTable d={d} colorOf={colorOf} fmt={{ ms, rate, pct, bytes, num }} />

          <Card className="flex flex-col gap-5 p-5">
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs" data-legend>
              {[...colorOf].map(([ep, c]) => (
                <span key={ep} className="inline-flex items-center gap-1.5 text-muted">
                  <span className="h-0.5 w-4 rounded-full" style={{ background: c }} />
                  <span className="font-mono">{shortEp(ep)}</span>
                </span>
              ))}
              <span className="flex-1" />
              <span className="text-2xs text-faint">{t("monitor.chartsNote")}</span>
            </div>
            <AvailabilityStrip d={d} colorOf={colorOf} fmtTime={fmtTime} />
            <div className="grid grid-cols-1 gap-x-6 gap-y-5 lg:grid-cols-2">
              {chart("monitor.chart.latency", (p) => p.latencyMs, ms, 0, (p) => p.latencyMaxMs)}
              {chart("monitor.chart.db", (p) => p.dbSize, bytes)}
              {d.hasMetrics && (
                <>
                  {chart("monitor.chart.reads", (p) => p.reads, rate)}
                  {chart("monitor.chart.writes", (p) => p.writes, rate)}
                  {chart("monitor.chart.cpu", (p) => p.cpu, pct)}
                  {chart("monitor.chart.mem", (p) => p.memBytes, bytes)}
                  {chart("monitor.chart.fsync", (p) => p.fsyncMs, ms)}
                  {chart("monitor.chart.commit", (p) => p.commitMs, ms)}
                </>
              )}
            </div>
          </Card>

          <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <OutagesCard d={d} fmtTime={fmtTime} />
            <EventsCard d={d} leaderChanges={leaderChanges} />
          </div>

          {d.connected && (
            <Card className="p-5">
              <button className="flex w-full items-center gap-2 text-left text-sm font-semibold" onClick={() => setShowMetrics((v) => !v)} aria-expanded={showMetrics}>
                {showMetrics ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}
                {t("monitor.prometheus")}
              </button>
              {showMetrics && (
                <div className="mt-4">
                  <MetricsBrowser connId={connId} endpoints={eps.map((e) => e.endpoint)} />
                </div>
              )}
            </Card>
          )}

          <div className="flex items-center gap-3 text-2xs text-faint">
            <span>{t("monitor.retentionNote", { days: d.config.retentionDays })}</span>
            <div className="flex-1" />
            <Button variant="ghost" size="sm" onClick={clear}>
              <Trash2 className="h-3.5 w-3.5" />
              {t("monitor.clear")}
            </Button>
          </div>
        </>
      )}
    </div>
  );
}

function everyLabel(s: number, t: ReturnType<typeof useT>) {
  return s < 60 ? t("monitor.sec", { n: s }) : t("monitor.min", { n: s / 60 });
}

function CollectChip({ d }: { d: MonitorDashboard }) {
  const t = useT();
  const locale = currentLocale();
  const text = !d.connected ? t("monitor.closed") : !d.collecting ? t("monitor.paused") : t("monitor.collecting", { every: everyLabel(d.config.intervalSec, t) });
  return (
    <span className={cn("rounded-full px-2 py-0.5 text-2xs", d.collecting ? "bg-accent/15 text-accent" : "bg-surface-hover text-muted")} data-collect>
      {text}
      {d.at > 0 && <span className="ml-1 text-faint">· {t("monitor.lastAt", { when: relativeTime(d.at, locale, d.now) })}</span>}
    </span>
  );
}

function AlertsCard({ d }: { d: MonitorDashboard }) {
  const t = useT();
  const locale = currentLocale();
  const alerts = d.alerts ?? [];
  if (!d.alertsAt) return null; // sem coleta atual: não há o que afirmar
  // coleta manual com a automática desligada: os alertas valem para aquele momento
  const manual = !d.collecting && <p className="text-2xs text-faint" data-manual>{t("monitor.manualAt", { when: relativeTime(d.alertsAt, locale, d.now) })}</p>;
  if (alerts.length === 0)
    return (
      <div className="flex flex-col gap-0.5">
        <p className="flex items-center gap-2 text-sm text-success" data-alerts="0">
          <CheckCircle2 className="h-4 w-4" />
          {t("monitor.noAlerts")}
        </p>
        {manual}
      </div>
    );
  return (
    <Card className={cn("flex flex-col gap-1.5 p-4", alerts.some((a) => a.severity === "danger") ? "border-danger/50" : "border-warning/50")} data-alerts={alerts.length}>
      {manual}
      {alerts.map((a, i) => (
        <div key={i} className={cn("flex items-center gap-2 text-sm", a.severity === "danger" ? "text-danger" : "text-warning")} data-alert={a.code}>
          {a.severity === "danger" ? <XCircle className="h-4 w-4 shrink-0" /> : <AlertTriangle className="h-4 w-4 shrink-0" />}
          <span className="sr-only">{t(a.severity === "danger" ? "monitor.sev.danger" : "monitor.sev.warning")}</span>
          {alertText(a)}
        </div>
      ))}
    </Card>
  );
}

interface Fmt {
  ms: (v: number) => string;
  rate: (v: number) => string;
  pct: (v: number) => string;
  bytes: (v: number) => string;
  num: (v: number, digits?: number) => string;
}

function EndpointsTable({ d, colorOf, fmt }: { d: MonitorDashboard; colorOf: Map<string, string>; fmt: Fmt }) {
  const t = useT();
  const locale = currentLocale();
  const opt = (v: number | null | undefined, f: (v: number) => string) => (v == null ? "—" : f(v));
  return (
    <Card className="overflow-x-auto p-5">
      <h2 className="mb-3 text-2xs font-semibold tracking-wider text-faint uppercase">{t("monitor.endpoints")}</h2>
      <table className="w-full text-xs" data-endpoints>
        <thead className="text-left text-2xs text-muted">
          <tr>
            <th className="py-1 pr-3 font-medium">{t("overview.endpoint")}</th>
            <th className="py-1 pr-3 font-medium">{t("monitor.col.state")}</th>
            <th className="py-1 pr-3 text-right font-medium">{t("monitor.col.latency")}</th>
            <th className="py-1 pr-3 text-right font-medium">{t("monitor.col.median")}</th>
            <th className="py-1 pr-3 text-right font-medium">{t("monitor.col.uptime")}</th>
            <th className="py-1 pr-3 text-right font-medium">{t("overview.dbSize")}</th>
            <th className="py-1 pr-3 text-right font-medium">{t("monitor.col.reads")}</th>
            <th className="py-1 pr-3 text-right font-medium">{t("monitor.col.writes")}</th>
            <th className="py-1 pr-3 text-right font-medium">{t("monitor.col.cpu")}</th>
            <th className="py-1 text-right font-medium">{t("monitor.col.mem")}</th>
          </tr>
        </thead>
        <tbody>
          {(d.endpoints ?? []).map((e) => (
            <tr key={e.endpoint} className="border-t border-line/40" data-ep={e.endpoint}>
              <td className="py-1.5 pr-3 font-mono break-all">
                <span className="mr-2 inline-block h-0.5 w-3 rounded-full align-middle" style={{ background: colorOf.get(e.endpoint) }} />
                {shortEp(e.endpoint)}
                {e.isLeader && <span className="ml-2 font-sans text-2xs text-warning">{t("overview.leader")}</span>}
              </td>
              <td className="py-1.5 pr-3">
                {e.up ? (
                  <span className="inline-flex items-center gap-1 text-success"><CheckCircle2 className="h-3 w-3" />{t("monitor.up")}</span>
                ) : (
                  <span className="inline-flex items-center gap-1 text-danger" title={e.errorCode}>
                    <XCircle className="h-3 w-3" />
                    {t("monitor.down")}
                  </span>
                )}
              </td>
              <td className="py-1.5 pr-3 text-right font-mono">{e.up ? fmt.ms(e.latencyMs) : "—"}</td>
              <td className="py-1.5 pr-3 text-right font-mono">
                {e.up && e.medianMs ? fmt.ms(e.medianMs) : "—"}
                {e.slow && <span className="ml-1.5 rounded-full bg-warning/15 px-1.5 font-sans text-2xs text-warning" data-slow>{t("monitor.slow")}</span>}
              </td>
              <td className={cn("py-1.5 pr-3 text-right font-mono", e.uptime.samples && e.uptime.pct < 100 && "text-warning")} title={t("monitor.uptimeHint", { n: e.uptime.samples, outages: e.outages })}>
                {e.uptime.samples ? `${e.uptime.pct.toLocaleString(locale, { maximumFractionDigits: 2 })}%` : "—"}
              </td>
              <td className="py-1.5 pr-3 text-right font-mono">
                {e.up ? fmt.bytes(e.dbSize) : "—"}
                {e.up && e.quota > 0 && <span className="ml-1 text-faint">({fmt.pct((e.dbSize / e.quota) * 100)})</span>}
              </td>
              <td className="py-1.5 pr-3 text-right font-mono">{opt(e.reads, fmt.rate)}</td>
              <td className="py-1.5 pr-3 text-right font-mono">{opt(e.writes, fmt.rate)}</td>
              <td className="py-1.5 pr-3 text-right font-mono">{opt(e.cpu, fmt.pct)}</td>
              <td className="py-1.5 text-right font-mono">{opt(e.memBytes, fmt.bytes)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <p className="mt-3 text-2xs text-faint">
        {t("monitor.latencyNote", { factor: d.thresholds?.slowFactor ?? 3, min: d.thresholds?.slowMinMs ?? 50, abs: d.thresholds?.slowAbsMs ?? 1000 })}
      </p>
    </Card>
  );
}

/** Faixa de disponibilidade: uma célula por intervalo, por endpoint. */
function AvailabilityStrip({ d, colorOf, fmtTime }: { d: MonitorDashboard; colorOf: Map<string, string>; fmtTime: (at: number) => string }) {
  const t = useT();
  const locale = currentLocale();
  const n = Math.max(1, Math.ceil((d.now - d.from) / d.stepMs));
  const base = Math.floor(d.from / d.stepMs) * d.stepMs;
  return (
    <div className="flex flex-col gap-1" data-availability>
      <div className="text-xs font-medium text-muted">{t("monitor.chart.availability")}</div>
      {(d.series ?? []).map((s) => {
        const byBucket = new Map((s.points ?? []).map((p) => [p.at, p]));
        return (
          <div key={s.endpoint} className="flex items-center gap-2">
            <span className="w-40 shrink-0 truncate font-mono text-2xs text-muted" title={s.endpoint}>
              <span className="mr-1.5 inline-block h-0.5 w-3 rounded-full align-middle" style={{ background: colorOf.get(s.endpoint) }} />
              {shortEp(s.endpoint)}
            </span>
            <div className="flex h-3 flex-1 gap-px">
              {Array.from({ length: n + 1 }, (_, i) => {
                const at = base + i * d.stepMs;
                const p = byBucket.get(at);
                const cls = !p ? "bg-track/40" : p.up >= 1 ? "bg-success/80" : p.up <= 0 ? "bg-danger" : "bg-warning";
                const label = !p ? t("monitor.cell.none") : p.up >= 1 ? t("monitor.cell.up") : p.up <= 0 ? t("monitor.cell.down") : t("monitor.cell.partial", { pct: Math.round(p.up * 100).toLocaleString(locale) });
                return <span key={i} className={cn("min-w-px flex-1 rounded-[1px]", cls)} title={`${fmtTime(at)} · ${label}`} />;
              })}
            </div>
          </div>
        );
      })}
    </div>
  );
}

function duration(ms: number, locale: string): string {
  const s = Math.round(ms / 1000);
  const fmt = (v: number, unit: "second" | "minute" | "hour" | "day") => new Intl.NumberFormat(locale, { style: "unit", unit, unitDisplay: "short", maximumFractionDigits: 1 }).format(v);
  if (s < 60) return fmt(s, "second");
  if (s < 3600) return fmt(s / 60, "minute");
  if (s < 86400) return fmt(s / 3600, "hour");
  return fmt(s / 86400, "day");
}

function Section({ title, children, empty }: { title: string; children: ReactNode; empty?: string }) {
  return (
    <Card className="p-5">
      <h2 className="mb-3 text-2xs font-semibold tracking-wider text-faint uppercase">{title}</h2>
      {empty ? <p className="text-xs text-faint">{empty}</p> : children}
    </Card>
  );
}

function OutagesCard({ d, fmtTime }: { d: MonitorDashboard; fmtTime: (at: number) => string }) {
  const t = useT();
  const locale = currentLocale();
  const list = d.outages ?? [];
  return (
    <Section title={t("monitor.outages")} empty={list.length ? undefined : t("monitor.noOutages")}>
      <ul className="flex max-h-72 flex-col overflow-y-auto text-xs" data-outages>
        {list.map((o, i) => (
          <li key={i} className="flex items-baseline gap-2 border-t border-line/40 py-1.5 first:border-t-0">
            <span className="font-mono text-muted">{shortEp(o.endpoint)}</span>
            <span className="tabular-nums">{fmtTime(o.start)}</span>
            <span className="flex-1 text-right">
              {o.end === 0 && !o.cut ? (
                <span className="text-danger">{t("monitor.ongoing", { dur: duration(d.now - o.start, locale) })}</span>
              ) : o.cut ? (
                <span className="text-muted" title={t("monitor.cutHint")}>{o.end ? t("monitor.cut", { dur: duration(o.end - o.start, locale) }) : t("monitor.cutUnknown")}</span>
              ) : (
                <span>{duration(o.end - o.start, locale)}</span>
              )}
            </span>
            {o.detail && <span className="text-2xs text-faint">{t(errorKey({ cause: { code: o.detail } }))}</span>}
          </li>
        ))}
      </ul>
    </Section>
  );
}

function EventsCard({ d, leaderChanges }: { d: MonitorDashboard; leaderChanges: number }) {
  const t = useT();
  const locale = currentLocale();
  const list = d.events ?? [];
  return (
    <Section title={`${t("monitor.events")}${leaderChanges ? ` · ${t("monitor.leaderChanges", { n: leaderChanges })}` : ""}`} empty={list.length ? undefined : t("monitor.noEvents")}>
      <ul className="flex max-h-72 flex-col overflow-y-auto text-xs" data-events>
        {list.map((e, i) => (
          <li key={i} className="flex items-baseline gap-2 border-t border-line/40 py-1.5 first:border-t-0">
            <span className="w-36 shrink-0 text-faint tabular-nums">{new Date(e.at).toLocaleString(locale)}</span>
            <span className={cn(e.kind === "down" || e.kind === "alarm" || e.kind === "quorum_lost" ? "text-danger" : e.kind === "leader" ? "text-warning" : "text-fg")}>
              {t(`monitor.event.${e.kind}` as MessageKey, { ep: shortEp(e.endpoint), detail: e.detail })}
            </span>
          </li>
        ))}
      </ul>
    </Section>
  );
}
