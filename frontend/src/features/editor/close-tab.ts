import { displayOf } from "@/lib/keys";
import { useDialogs } from "@/stores/dialogs";
import { useEditors } from "@/stores/editors";
import { useTabs } from "@/stores/tabs";
import { t } from "@/stores/settings";

/** Fecha uma aba; com alteração não salva, pede confirmação (botão, clique do meio e Ctrl+W). */
export function requestCloseTab(id: string) {
  const tab = useTabs.getState().tabs.find((x) => x.id === id);
  if (!tab) return;
  if (!useEditors.getState().isDirty(id)) return useTabs.getState().close(id);
  useDialogs.getState().askConfirm({
    title: t("editor.closeDirtyTitle"),
    message: t("editor.closeDirtyMessage", { key: tab.ref !== undefined ? displayOf(tab.ref) : "" }),
    confirmLabel: t("editor.closeDirtyConfirm"),
    danger: true,
    onConfirm: () => {
      useEditors.getState().setDirty(id, false);
      useTabs.getState().close(id);
    },
  });
}
