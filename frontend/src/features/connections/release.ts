import * as WindowService from "@bindings/service/windowservice";
import { useWindows } from "@/features/windows/detach";
import { useConnections } from "@/stores/connections";
import { useEditors } from "@/stores/editors";
import { useExplorer } from "@/stores/explorer";
import { useTabs } from "@/stores/tabs";
import { t } from "@/stores/settings";

/** O que se perde ao tirar a conexão daqui: abas com edição não salva e janelas destacadas. */
export function openWork(connId: string): { dirty: number; detached: number } {
  const editors = useEditors.getState();
  return {
    dirty: useTabs.getState().tabs.filter((x) => x.connId === connId && editors.isDirty(x.id)).length,
    detached: useWindows.getState().detached.filter((d) => d.tab.connId === connId).length,
  };
}

/** Aviso para a confirmação (vazio se não há nada aberto). */
export function openWorkWarning(connId: string): string {
  const w = openWork(connId);
  return [w.dirty > 0 && t("conn.release.dirty", { n: w.dirty }), w.detached > 0 && t("conn.release.detached", { n: w.detached })].filter(Boolean).join(" ");
}

/**
 * Tira a conexão da interface (excluída ou movida para outro workspace):
 * fecha as janelas destacadas dela e as abas (já confirmado), limpa a árvore
 * e a conexão ativa.
 */
export function releaseConnection(connId: string) {
  for (const d of useWindows.getState().detached.filter((x) => x.tab.connId === connId)) {
    void WindowService.ConfirmClose(d.name).catch(() => {});
  }
  const editors = useEditors.getState();
  for (const tab of useTabs.getState().tabs.filter((x) => x.connId === connId)) editors.setDirty(tab.id, false);
  useTabs.getState().closeConnection(connId);
  useExplorer.getState().reset(connId);
  if (useConnections.getState().activeId === connId) useConnections.setState({ activeId: null });
}
