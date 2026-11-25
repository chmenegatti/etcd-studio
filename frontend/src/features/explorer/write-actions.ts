import * as EditService from "@bindings/service/editservice";
import { displayOf, parentPrefix, textToId } from "@/lib/keys";
import { useActivity } from "@/stores/activity";
import { useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useEditors } from "@/stores/editors";
import { useExplorer } from "@/stores/explorer";
import { useOperations } from "@/stores/operations";
import { tabId, useTabs } from "@/stores/tabs";
import { t } from "@/stores/settings";
import { openKey } from "./actions";

const sepOf = (connId: string) => useConnections.getState().connections.find((c) => c.id === connId)?.separator || "/";
const envOf = (connId: string) => useConnections.getState().connections.find((c) => c.id === connId)?.environment ?? "";

/** A árvore recarrega sozinha pelo watch; sem atualização automática, recarrega a pasta pai na hora. */
function refreshParent(connId: string, keyId: string) {
  void useExplorer.getState().refresh(connId, [parentPrefix(keyId, sepOf(connId))]);
  useOperations.getState().bump(); // a escrita entrou no audit trail
}

/** Abre o diálogo de nova chave com o caminho do prefixo. */
export function createKey(connId: string, prefixId: string) {
  useDialogs.getState().askCreateKey({ connId, initialPath: displayOf(prefixId) });
}

/** Grava a chave nova e abre no editor. */
export async function submitCreateKey(connId: string, path: string, text: string) {
  const res = await EditService.Create(connId, path, text);
  refreshParent(connId, res.keyId);
  await useExplorer.getState().reveal(connId, res.keyId, sepOf(connId));
  openKey(connId, res.keyId);
  useActivity.getState().notify("success", t("write.created"), path);
}

/** Pasta nova: só na árvore até a primeira chave (o etcd não guarda pastas vazias). */
export function createPrefix(connId: string, parentId: string) {
  const sep = sepOf(connId);
  useDialogs.getState().askPrompt({
    title: t("write.newPrefix"),
    label: t("write.newPrefixLabel", { parent: displayOf(parentId) || sep }),
    confirmLabel: t("write.create"),
    onSubmit: (name) => {
      const clean = name.replace(new RegExp(`^\\${sep}+|\\${sep}+$`, "g"), "");
      if (!clean) return;
      const prefixId = textToId(displayOf(parentId) + clean + sep);
      // nomes com separador criam várias pastas: a árvore mostra a primeira
      const first = clean.split(sep)[0];
      useExplorer.getState().addVirtualDir(connId, parentId, first, textToId(displayOf(parentId) + first + sep));
      useActivity.getState().notify("info", t("write.prefixVirtual"), displayOf(prefixId));
      createKey(connId, prefixId);
    },
  });
}

/** Exclui com confirmação (em PROD, digitando o nome). expect > 0: só se a chave não mudou. */
export function deleteKey(connId: string, keyId: string, expect = 0, env = envOf(connId)) {
  const path = displayOf(keyId);
  useDialogs.getState().askConfirm({
    title: t("write.deleteTitle"),
    message: t("write.deleteMessage", { key: path }),
    confirmLabel: t("write.delete"),
    danger: true,
    typeToConfirm: env === "prod" ? path : undefined,
    onConfirm: async () => {
      const res = await EditService.Delete(connId, keyId, expect);
      if (!res.ok && res.conflict) {
        useActivity.getState().notify("error", t("write.deleteConflict"), t("write.deleteConflictDetail", { rev: res.conflict.current?.modRevision ?? 0 }));
        return;
      }
      const tid = tabId("key", connId, keyId);
      useEditors.getState().setDirty(tid, false);
      useTabs.getState().close(tid);
      refreshParent(connId, keyId);
      useActivity.getState().notify("success", t("write.deleted"), path);
    },
  });
}

/** Duplica para um caminho novo (pergunta o destino). */
export function duplicateKey(connId: string, keyId: string) {
  const path = displayOf(keyId);
  useDialogs.getState().askPrompt({
    title: t("write.duplicateTitle"),
    label: t("write.duplicateLabel", { key: path }),
    initial: `${path}-copy`,
    confirmLabel: t("write.duplicate"),
    onSubmit: async (dst) => {
      const res = await EditService.Duplicate(connId, keyId, dst);
      refreshParent(connId, res.keyId);
      openKey(connId, res.keyId);
      useActivity.getState().notify("success", t("write.duplicated"), dst);
    },
  });
}
