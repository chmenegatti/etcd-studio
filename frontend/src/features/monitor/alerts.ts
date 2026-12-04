import type { Alert } from "@bindings/monitor/models";
import type { MessageKey } from "@/lib/i18n";
import { relativeTime } from "@/lib/format";
import { currentLocale, t } from "@/stores/settings";

/** Intervalos de coleta aceitos (segundos; igual a settings.MonitorIntervals). */
export const MONITOR_INTERVALS = [5, 10, 15, 30, 60, 120, 300];

/** Identidade de um alerta (o mesmo alerta em coletas seguidas). */
export const alertKey = (a: Alert) => `${a.code}|${a.endpoint ?? ""}|${a.detail ?? ""}`;

/** Endpoint sem o esquema (rótulo curto nos gráficos e alertas). */
export const shortEp = (ep: string) => ep.replace(/^[a-z]+:\/\//i, "");

/** Texto do alerta no idioma atual. */
export function alertText(a: Alert): string {
  const locale = currentLocale();
  return t(`monitor.alert.${a.code}` as MessageKey, {
    ep: shortEp(a.endpoint ?? ""),
    member: a.endpoint ?? "",
    type: a.detail ?? "",
    pct: (a.value ?? 0).toLocaleString(locale),
    ms: (a.value ?? 0).toLocaleString(locale),
    when: a.since ? relativeTime(a.since, locale) : "",
  });
}
