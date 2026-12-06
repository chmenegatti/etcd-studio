import { Clipboard } from "@wailsio/runtime";
import * as KeysService from "@bindings/service/keysservice";
import type { Node } from "@bindings/explorer/models";
import type { Source } from "@bindings/batch/models";
import type { MenuItem } from "@/components/ui/menu";
import { displayOf } from "@/lib/keys";
import { errorDetail, errorKey } from "@/lib/errors";
import { useActivity } from "@/stores/activity";
import { bookmarkOf, isMarked, useExplorer } from "@/stores/explorer";
import { tabId, useTabs } from "@/stores/tabs";
import { useConnections } from "@/stores/connections";
import { openSearch } from "@/features/search/open-search";
import { openDiff } from "@/features/envdiff/open-diff";
import { createKey, createPrefix, deleteKey, duplicateKey } from "./write-actions";
import { deleteItems, moveItems, renameItem, sourcesOf } from "@/features/batch/batch-actions";
import { exportItems, useImportDialog } from "@/features/transfer/transfer-actions";
import { t } from "@/stores/settings";
import { useTimeline } from "@/stores/timeline";
import { openTerminal, quoteArg } from "@/features/terminal/open";
import { applyTemplateHere, templateFromFolder } from "@/features/templates/open";
import { useKeyDocs } from "@/stores/keydocs";

export const openKey = (connId: string, id: string) => useTabs.getState().open("key", connId, id);
export const openDir = (connId: string, prefixId: string) => useTabs.getState().open("dir", connId, prefixId);

/** Caminho completo exibível de um nó. */
export function nodePath(n: Node): string {
  return displayOf(n.isDir ? n.prefixId : n.id);
}

export async function copyText(text: string, label = t("common.copied")) {
  await Clipboard.SetText(text);
  useActivity.getState().notify("success", label, text.length > 120 ? text.slice(0, 120) + "…" : text);
}

/** Copia o valor: texto como está; binário como base64 (avisando). */
export async function copyValue(connId: string, id: string) {
  try {
    const kv = await KeysService.GetKey(connId, id);
    if (kv.truncated) {
      useActivity.getState().notify("error", t("viewer.copyTruncated"));
      return;
    }
    if (kv.base64) await copyText(kv.base64, t("viewer.copiedBase64"));
    else await copyText(kv.text, t("viewer.copiedValue"));
  } catch (err) {
    useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
  }
}

/** Exportar (JSON, YAML) e backup (.etcdstudio) dos itens. */
function exportMenu(connId: string, sources: Source[], icons: Record<string, React.ReactNode>): MenuItem[] {
  return [
    { label: t("transfer.exportJson"), icon: icons.export, separatorBefore: true, onSelect: () => void exportItems(connId, sources, "json") },
    { label: t("transfer.exportYaml"), icon: icons.export, onSelect: () => void exportItems(connId, sources, "yaml") },
    { label: t("transfer.exportStudio"), icon: icons.backup, onSelect: () => void exportItems(connId, sources, "etcdstudio") },
  ];
}

/** Menu para vários itens selecionados na árvore. */
export function selectionMenu(connId: string, sources: Source[], paths: string[], icons: Record<string, React.ReactNode>): MenuItem[] {
  const readOnly = !!useConnections.getState().connections.find((c) => c.id === connId)?.readOnly;
  const items: MenuItem[] = [
    { label: t("tree.copyPaths"), icon: icons.copy, shortcut: "Ctrl+C", onSelect: () => void copyText(paths.join("\n")) },
    ...exportMenu(connId, sources, icons),
  ];
  if (!readOnly) {
    items.push(
      { label: t("batch.moveN", { n: paths.length }), icon: icons.move, separatorBefore: true, onSelect: () => moveItems(connId, sources) },
      { label: t("batch.deleteN", { n: paths.length }), icon: icons.delete, danger: true, shortcut: "Del", onSelect: () => deleteItems(connId, sources) },
    );
  }
  return items;
}

/** Menu de contexto de um nó (árvore e tabela de diretório). */
/** Abre a chave com a linha do tempo do etcd à direita. */
export function openTimeline(connId: string, keyId: string) {
  useTimeline.getState().setPanel(tabId("key", connId, keyId), "mvcc");
  openKey(connId, keyId);
}

export function nodeMenu(connId: string, n: Node, icons: Record<string, React.ReactNode>): MenuItem[] {
  const ex = useExplorer.getState();
  const prefs = ex.tree(connId).prefs;
  const path = nodePath(n);
  const items: MenuItem[] = [];
  if (n.hasValue) items.push({ label: t("tree.open"), icon: icons.open, onSelect: () => openKey(connId, n.id) });
  if (n.isDir) {
    items.push({ label: t("tree.openDir"), icon: icons.dir, onSelect: () => openDir(connId, n.prefixId) });
    items.push({ label: t("tree.refresh"), icon: icons.refresh, onSelect: () => void ex.loadDir(connId, n.prefixId) });
    items.push({ label: t("search.inFolder"), icon: icons.search, onSelect: () => openSearch(connId, n.prefixId) });
    items.push({ label: t("diff.compareDir"), icon: icons.compare, onSelect: () => openDiff(connId, n.prefixId, "prefix") });
    items.push({ label: t("mvcc.changesMenu"), icon: icons.changes, onSelect: () => useTimeline.getState().openChanges(connId, n.prefixId) });
    items.push({ label: t("deps.menu"), icon: icons.deps, onSelect: () => useTabs.getState().open("deps", connId, n.prefixId) });
  }
  if (n.hasValue) items.push({ label: t("diff.compareKey"), icon: icons.compare, separatorBefore: !n.isDir, onSelect: () => openDiff(connId, n.id, "keys") });
  if (n.hasValue) items.push({ label: t("mvcc.timelineMenu"), icon: icons.timeline, onSelect: () => openTimeline(connId, n.id) });
  items.push({
    label: t("term.openHere"),
    icon: icons.terminal,
    onSelect: () => openTerminal(connId, n.hasValue && !n.isDir ? `get ${quoteArg(displayOf(n.id))}` : `get ${quoteArg(displayOf(n.prefixId))} --prefix --keys-only`),
  });
  items.push({ label: t("tree.copyPath"), icon: icons.copy, separatorBefore: true, shortcut: "Ctrl+C", onSelect: () => void copyText(path) });
  if (n.hasValue) items.push({ label: t("tree.copyValue"), icon: icons.copy, onSelect: () => void copyValue(connId, n.id) });
  const readOnly = !!useConnections.getState().connections.find((c) => c.id === connId)?.readOnly;
  if (!readOnly) {
    if (n.isDir) {
      items.push(
        { label: t("write.newKeyHere"), icon: icons.add, separatorBefore: true, onSelect: () => createKey(connId, n.prefixId) },
        { label: t("write.newPrefix"), icon: icons.addDir, onSelect: () => createPrefix(connId, n.prefixId) },
      );
    }
    if (n.hasValue) {
      items.push({ label: t("write.duplicate"), icon: icons.duplicate, separatorBefore: !n.isDir, onSelect: () => duplicateKey(connId, n.id) });
    }
    const src = n.isDir ? { id: n.prefixId, isDir: true } : { id: n.id, isDir: false };
    items.push(
      { label: n.isDir ? t("batch.renameDir") : t("batch.rename"), icon: icons.rename, shortcut: "F2", onSelect: () => renameItem(connId, src) },
      { label: t("batch.moveTo"), icon: icons.move, onSelect: () => moveItems(connId, sourcesOf(n)) },
    );
    if (n.isDir) {
      items.push({ label: t("batch.deleteDir"), icon: icons.delete, danger: true, shortcut: "Del", onSelect: () => deleteItems(connId, sourcesOf(n)) });
    } else if (n.hasValue) {
      items.push({ label: t("write.delete"), icon: icons.delete, danger: true, shortcut: "Del", onSelect: () => deleteKey(connId, n.id) });
    }
  }
  items.push(...exportMenu(connId, sourcesOf(n), icons));
  if (!readOnly && n.isDir) {
    items.push({ label: t("transfer.importHere"), icon: icons.import, onSelect: () => useImportDialog.getState().open(connId, displayOf(n.prefixId)) });
  }
  // templates (E16): rascunho com as chaves da pasta; aplicar com base = a pasta
  if (n.isDir) {
    items.push({ label: t("tpl.fromFolder"), icon: icons.template, separatorBefore: true, onSelect: () => void templateFromFolder(connId, n.prefixId) });
    if (!readOnly) items.push({ label: t("tpl.applyHere"), icon: icons.template, onSelect: () => applyTemplateHere(connId, displayOf(n.prefixId)) });
  }
  items.push(
    {
      label: t("doc.menu"),
      icon: icons.doc,
      separatorBefore: true,
      onSelect: () => useKeyDocs.getState().openDialog({ connId, keyId: n.isDir ? n.prefixId : n.id }),
    },
    {
      label: isMarked(prefs.favorites, n) ? t("tree.unfavorite") : t("tree.favorite"),
      icon: icons.star,
      onSelect: () => void ex.toggleBookmark(connId, "favorite", bookmarkOf(n, path)),
    },
    {
      label: isMarked(prefs.pinned, n) ? t("tree.unpin") : t("tree.pin"),
      icon: icons.pin,
      onSelect: () => void ex.toggleBookmark(connId, "pinned", bookmarkOf(n, path)),
    },
  );
  return items;
}
