import { create } from "zustand";
import { Events } from "@wailsio/runtime";
import * as MonitorService from "@bindings/service/monitorservice";
import type { Alert } from "@bindings/monitor/models";
import type { MonitorUpdate } from "@bindings/service/models";
import { alertKey, alertText } from "@/features/monitor/alerts";
import { useActivity } from "./activity";
import { useConnections } from "./connections";
import { t } from "./settings";

interface MonitorState {
  /** Alertas atuais por conexão (só as que estão em coleta). */
  alerts: Record<string, Alert[]>;
  /** Última coleta de cada conexão (o painel aberto relê quando muda). */
  at: Record<string, number>;
  load: () => Promise<void>;
}

export const useMonitor = create<MonitorState>((set) => ({
  alerts: {},
  at: {},
  load: async () => {
    const a = await MonitorService.Alerts();
    set({ alerts: Object.fromEntries(Object.entries(a ?? {}).map(([k, v]) => [k, v ?? []])) });
  },
}));

type Listener = (u: MonitorUpdate, before: Alert[]) => void;
const listeners = new Set<Listener>();

Events.On("monitor:update", (ev: { data: MonitorUpdate }) => {
  const u = ev.data;
  const before = useMonitor.getState().alerts[u.connId] ?? [];
  useMonitor.setState((s) => {
    const alerts = { ...s.alerts };
    // coleta manual (automática desligada): alertas só no painel, sem selo
    if (u.stopped || u.manual) delete alerts[u.connId];
    else alerts[u.connId] = u.alerts ?? [];
    return { alerts, at: { ...s.at, [u.connId]: u.at } };
  });
  for (const l of listeners) l(u, before);
});

/**
 * Aviso (toast + painel de atividade) quando aparece um alerta grave — só
 * na transição, não a cada coleta. Chamado só pela janela principal.
 */
export function listenMonitorAlerts(): () => void {
  const l: Listener = (u, before) => {
    if (u.stopped || u.manual) return;
    const seen = new Set(before.map(alertKey));
    const name = useConnections.getState().connections.find((c) => c.id === u.connId)?.name ?? u.connId;
    for (const a of u.alerts ?? []) {
      if (a.severity === "danger" && !seen.has(alertKey(a))) {
        useActivity.getState().notify("error", t("monitor.toast", { conn: name }), alertText(a));
      }
    }
  };
  listeners.add(l);
  return () => listeners.delete(l);
}
