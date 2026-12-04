import { useMemo, useState } from "react";
import { ChevronDown, ChevronRight, Loader2 } from "lucide-react";
import * as AdminService from "@bindings/service/adminservice";
import type { MetricsResult } from "@bindings/service/models";
import type { Highlight } from "@bindings/admin/models";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { errorDetail, errorKey } from "@/lib/errors";
import { formatBytes } from "@/lib/format";
import type { MessageKey } from "@/lib/i18n";
import { currentLocale, useT } from "@/stores/settings";
import { Stat, type AdminCtx } from "./ClusterAdmin";

/** Seção de métricas da administração: endpoints da conexão e URLs dos membros. */
export function MetricsSection({ connId, ov }: AdminCtx) {
  const endpoints = useMemo(() => {
    const set = new Set<string>((ov.endpoints ?? []).map((e) => e.endpoint));
    for (const m of ov.members ?? []) for (const u of m.clientUrls ?? []) set.add(u);
    return [...set];
  }, [ov]);
  return <MetricsBrowser connId={connId} endpoints={endpoints} />;
}

/** Métricas Prometheus de um endpoint: destaques e a lista completa, filtrável. */
export function MetricsBrowser({ connId, endpoints }: { connId: string; endpoints: string[] }) {
  const t = useT();
  const locale = currentLocale();
  const [ep, setEp] = useState(endpoints[0] ?? "");
  const [res, setRes] = useState<MetricsResult | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const [filter, setFilter] = useState("");
  const [open, setOpen] = useState<string | null>(null);

  const load = async () => {
    setBusy(true);
    try {
      setRes(await AdminService.Metrics(connId, ep));
      setErr(null);
    } catch (e) {
      setErr(e);
      setRes(null);
    } finally {
      setBusy(false);
    }
  };

  const fmt = (h: Highlight) =>
    h.unit === "bytes" ? formatBytes(h.value, locale) : h.unit === "seconds" ? `${(h.value * 1000).toLocaleString(locale, { maximumFractionDigits: 2 })} ms` : h.unit === "bool" ? (h.value ? t("common.yes") : t("common.no")) : h.value.toLocaleString(locale);
  const q = filter.trim().toLowerCase();
  const fams = (res?.families ?? []).filter((f) => !q || f.name.toLowerCase().includes(q) || f.help.toLowerCase().includes(q));

  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center gap-3">
        <label className="flex items-center gap-2 text-xs text-muted">
          {t("overview.endpoint")}
          <select value={ep} onChange={(e) => setEp(e.target.value)} className="h-8 rounded-lg border border-line-strong bg-bg/60 px-2 font-mono text-xs text-fg">
            {endpoints.map((e) => (
              <option key={e} value={e}>{e}</option>
            ))}
          </select>
        </label>
        <Button size="sm" variant="selected" onClick={() => void load()} disabled={busy || !ep}>
          {busy && <Loader2 className="h-4 w-4 animate-spin" />}
          {res ? t("admin.refresh") : t("admin.loadMetrics")}
        </Button>
        <span className="text-xs text-faint">{t("admin.metricsHint")}</span>
      </div>

      {err != null && (
        <Card className="border-warning/50 p-4 text-warning">
          <div className="font-medium">{t(errorKey(err))}</div>
          <p className="mt-1 text-xs text-muted">{t("admin.metricsUnavailable")}</p>
          <p className="mt-1 font-mono text-xs text-faint select-text">{errorDetail(err)}</p>
        </Card>
      )}

      {res && (
        <>
          <div className="grid grid-cols-2 gap-4 md:grid-cols-4" data-highlights>
            {(res.highlights ?? []).map((h) => (
              <Stat key={h.key} label={t(`metric.${h.key}` as MessageKey)} value={fmt(h)} />
            ))}
          </div>
          <Card className="p-5">
            <div className="mb-3 flex items-center gap-3">
              <h2 className="text-2xs font-semibold tracking-wider text-faint uppercase">{t("admin.allMetrics", { n: res.families?.length ?? 0 })}</h2>
              {res.truncated && <span className="text-xs text-warning">{t("admin.metricsTruncated")}</span>}
              <div className="flex-1" />
              <Input value={filter} onChange={(e) => setFilter(e.target.value)} placeholder={t("admin.filterMetrics")} aria-label={t("admin.filterMetrics")} className="w-72" />
            </div>
            <ul className="flex flex-col text-xs" data-families>
              {fams.map((f) => (
                <li key={f.name} className="border-t border-line/40">
                  <button className="flex w-full items-center gap-2 py-1.5 text-left hover:bg-surface-hover" onClick={() => setOpen(open === f.name ? null : f.name)}>
                    {open === f.name ? <ChevronDown className="h-3.5 w-3.5 shrink-0" /> : <ChevronRight className="h-3.5 w-3.5 shrink-0" />}
                    <span className="font-mono text-fg">{f.name}</span>
                    <span className="text-2xs text-faint">{f.type}</span>
                    <span className="min-w-0 flex-1 truncate text-muted">{f.help}</span>
                    <span className="text-2xs text-faint">{f.total}</span>
                  </button>
                  {open === f.name && (
                    <table className="mb-2 ml-6 font-mono text-2xs">
                      <tbody>
                        {(f.samples ?? []).map((s, i) => (
                          <tr key={i}>
                            <td className="pr-3 text-muted">{s.name}{s.labels ? `{${s.labels}}` : ""}</td>
                            <td className="text-right">{s.value.toLocaleString(locale)}</td>
                          </tr>
                        ))}
                        {f.total > (f.samples?.length ?? 0) && (
                          <tr>
                            <td className="pt-1 font-sans text-faint">{t("admin.moreSamples", { n: f.total - (f.samples?.length ?? 0) })}</td>
                          </tr>
                        )}
                      </tbody>
                    </table>
                  )}
                </li>
              ))}
            </ul>
          </Card>
        </>
      )}
    </div>
  );
}
