import { openWorkWarning } from "./release";
import { Clipboard, Dialogs } from "@wailsio/runtime";
import { openDiff } from "@/features/envdiff/open-diff";
import * as ConnectionService from "@bindings/service/connectionservice";
import type { Connection } from "@bindings/domain/models";
import type { MenuItem } from "@/components/ui/menu";
import { errorDetail, errorKey } from "@/lib/errors";
import { connState, useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useActivity } from "@/stores/activity";
import { useTabs } from "@/stores/tabs";
import { useWorkspaces } from "@/stores/workspaces";
import { t } from "@/stores/settings";

/** Ações de uma conexão (menu de contexto da barra lateral e seletor). */
export function connectionMenu(c: Connection, icons: Record<string, React.ReactNode>): MenuItem[] {
  const st = useConnections.getState();
  const connected = connState(st.statuses[c.id]) === "connected" || connState(st.statuses[c.id]) === "reconnecting";
  return [
    connected
      ? { label: t("conn.disconnect"), icon: icons.disconnect, onSelect: () => void st.disconnect(c.id) }
      : { label: t("conn.connect"), icon: icons.connect, onSelect: () => void st.connect(c.id).catch(() => {}) },
    { label: t("conn.overview"), icon: icons.overview, disabled: !connected, onSelect: () => useTabs.getState().open("connection", c.id) },
    { label: t("admin.open"), icon: icons.admin, disabled: !connected, onSelect: () => useTabs.getState().open("cluster", c.id) },
    { label: t("monitor.open"), icon: icons.monitor, onSelect: () => useTabs.getState().open("monitor", c.id) },
    { label: t("term.open"), icon: icons.terminal, onSelect: () => useTabs.getState().open("terminal", c.id) },
    { label: t("diff.compareConn"), icon: icons.compare, disabled: !connected, onSelect: () => openDiff(c.id, "", "prefix") },
    { label: t("doc.openTab"), icon: icons.docs, onSelect: () => useTabs.getState().open("docs", c.id) },
    { label: t("deps.openTab"), icon: icons.deps, onSelect: () => useTabs.getState().open("deps", c.id, "") },
    { label: t("conn.edit"), icon: icons.edit, separatorBefore: true, onSelect: () => useDialogs.getState().openEditor(c) },
    { label: t("conn.duplicate"), icon: icons.duplicate, onSelect: () => void st.duplicate(c.id) },
    { label: c.favorite ? t("conn.unfavorite") : t("conn.favorite"), icon: icons.favorite, onSelect: () => void st.toggleFavorite(c.id) },
    { label: t("conn.copyEndpoint"), icon: icons.copy, onSelect: () => void copy((c.endpoints ?? []).join(",")) },
    { label: t("conn.exportOne"), icon: icons.export, onSelect: () => void exportProfiles([c.id]) },
    { label: t("ws.moveConn"), icon: icons.workspace, onSelect: () => useWorkspaces.getState().setMoveConn(c.id) },
    { label: t("conn.delete"), icon: icons.delete, danger: true, separatorBefore: true, onSelect: () => confirmDelete(c) },
  ];
}

export function confirmDelete(c: Connection) {
  useDialogs.getState().askConfirm({
    title: t("conn.deleteTitle", { name: c.name }),
    message: [t("conn.deleteMessage"), openWorkWarning(c.id)].filter(Boolean).join(" "),
    confirmLabel: t("conn.delete"),
    danger: true,
    typeToConfirm: c.environment === "prod" ? c.name : undefined,
    onConfirm: () => useConnections.getState().remove(c.id),
  });
}

export async function copy(text: string) {
  await Clipboard.SetText(text);
  useActivity.getState().notify("success", t("common.copied"), text);
}

export async function exportProfiles(ids?: string[]) {
  try {
    const path = await Dialogs.SaveFile({ Title: t("conn.exportTitle"), Filename: "etcd-studio-perfis.json" });
    if (path) await useConnections.getState().exportProfiles(path, ids);
  } catch {
    /* cancelado */
  }
}

export async function importProfiles() {
  try {
    const path = (await Dialogs.OpenFile({ Title: t("conn.importTitle"), CanChooseFiles: true, Filters: [{ DisplayName: "JSON", Pattern: "*.json" }] })) as string;
    if (path) await useConnections.getState().importProfiles(path);
  } catch {
    /* cancelado */
  }
}

export function newGroup() {
  useDialogs.getState().askPrompt({
    title: t("group.new"),
    label: t("group.name"),
    confirmLabel: t("common.create"),
    onSubmit: async (name) => {
      await ConnectionService.SetGroups([...useConnections.getState().groups, name]);
      await useConnections.getState().load();
    },
  });
}

export function renameGroup(from: string) {
  useDialogs.getState().askPrompt({
    title: t("group.rename"),
    label: t("group.name"),
    initial: from,
    confirmLabel: t("common.save"),
    onSubmit: async (to) => {
      await ConnectionService.RenameGroup(from, to);
      await useConnections.getState().load();
    },
  });
}

export async function removeEmptyGroup(name: string) {
  try {
    await ConnectionService.SetGroups(useConnections.getState().groups.filter((g) => g !== name));
    await useConnections.getState().load();
  } catch (err) {
    useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
  }
}

/** Atalho da tela inicial: conexão local padrão (localhost:2379). */
export function newLocalConnection() {
  useDialogs.getState().openEditor(null);
}
