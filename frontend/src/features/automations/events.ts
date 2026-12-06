import { Events } from "@wailsio/runtime";
import type { Run } from "@bindings/automation/models";
import { useActivity } from "@/stores/activity";
import { useAutomations } from "@/stores/automations";
import { t } from "@/stores/settings";
import { useTabs } from "@/stores/tabs";

const EVENT = "automation:run";

/**
 * Acompanha as execuções: a lista e o histórico se atualizam, e o fim de
 * uma execução agendada vira aviso (a manual já é vista na aba).
 */
export function listenAutomations(): () => void {
  let timer: ReturnType<typeof setTimeout> | undefined;
  return Events.On(EVENT, (ev) => {
    const run = ev.data as Run;
    const st = useAutomations.getState();
    clearTimeout(timer);
    timer = setTimeout(() => void st.load().catch(() => {}), 100);
    if (st.runs[run.routineId]) void st.loadRuns(run.routineId).catch(() => {});
    if (run.status === "running" || run.trigger !== "schedule") return;
    const name = st.list.find((r) => r.id === run.routineId)?.name ?? "";
    const notify = useActivity.getState().notify;
    if (run.status === "pending") {
      notify("info", t("auto.toast.pending", { name }), t("auto.toast.pendingDetail"));
    } else if (run.status === "failed") {
      notify("error", t("auto.toast.failed", { name }), run.error ?? "");
    } else if (run.status === "ok") {
      notify("success", t("auto.toast.ok", { name }), run.file ?? run.summary ?? "");
    }
  });
}

/** Abre a aba de automações (numa rotina, se pedido). */
export function openAutomations(routineId?: string) {
  if (routineId) useAutomations.getState().setFocus(routineId);
  useTabs.getState().open("automations");
}
