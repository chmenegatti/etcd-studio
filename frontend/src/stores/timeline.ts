import { create } from "zustand";
import { Dialogs } from "@wailsio/runtime";
import * as MVCCService from "@bindings/service/mvccservice";
import { errorDetail, errorKey } from "@/lib/errors";
import { displayOf } from "@/lib/keys";
import { useActivity } from "./activity";
import { t } from "./settings";

/** Painel lateral aberto numa aba de chave: histórico local ou linha do tempo do etcd. */
export type KeyPanel = "local" | "mvcc" | "docs";

interface TimelineState {
  /** Painel aberto por aba de chave (tabId). */
  panels: Record<string, KeyPanel | undefined>;
  setPanel: (tabId: string, panel: KeyPanel | null) => void;
  togglePanel: (tabId: string, panel: KeyPanel) => void;
  /** Alterações recentes de uma pasta (diálogo). */
  changes: { connId: string; prefixId: string } | null;
  openChanges: (connId: string, prefixId: string) => void;
  closeChanges: () => void;
}

export const useTimeline = create<TimelineState>((set) => ({
  panels: {},
  setPanel: (tabId, panel) =>
    set((s) => {
      const panels = { ...s.panels };
      if (panel) panels[tabId] = panel;
      else delete panels[tabId];
      return { panels };
    }),
  togglePanel: (tabId, panel) => set((s) => ({ panels: { ...s.panels, [tabId]: s.panels[tabId] === panel ? undefined : panel } })),
  changes: null,
  openChanges: (connId, prefixId) => set({ changes: { connId, prefixId } }),
  closeChanges: () => set({ changes: null }),
}));

/** Gancho de verificação (como em transfer-actions): arquivo sem o diálogo nativo. */
function testPath(): string | undefined {
  return (globalThis as { __ETCD_STUDIO_TEST_PATH?: string }).__ETCD_STUDIO_TEST_PATH;
}

/** Exporta as versões guardadas pelo etcd (com valores) para um JSON. */
export async function exportVersions(connId: string, keyId: string) {
  const name = displayOf(keyId).split("/").filter(Boolean).pop() || "chave";
  try {
    const path = testPath() ?? ((await Dialogs.SaveFile({ Title: t("mvcc.exportTitle"), Filename: `${name}-versoes.json` })) as string);
    if (!path) return;
    const n = await MVCCService.ExportVersions(connId, keyId, path);
    useActivity.getState().notify("success", t("mvcc.exported", { n }), path);
  } catch (err) {
    if ((err as Error)?.name === "CancelError") return;
    useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
  }
}
