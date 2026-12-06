import type { Node } from "@bindings/explorer/models";
import type { MenuItem } from "@/components/ui/menu";
import type { MessageKey } from "@/lib/i18n";
import { ROOT_ID, displayOf } from "@/lib/keys";
import { themes } from "@/lib/themes";
import { useCommandContext, type PaletteItem } from "@/stores/commands";
import { connState, useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useExplorer } from "@/stores/explorer";
import { useLayout } from "@/stores/layout";
import { useSearch } from "@/stores/search";
import { t, useSettings } from "@/stores/settings";
import { useTabs, type Tab } from "@/stores/tabs";
import { requestCloseTab } from "@/features/editor/close-tab";
import { openSearch } from "@/features/search/open-search";
import { openDiff } from "@/features/envdiff/open-diff";
import { connectionMenu, exportProfiles, importProfiles, newGroup, removeEmptyGroup, renameGroup } from "@/features/connections/actions";
import { menuIcons } from "@/features/connections/icons";
import { nodeMenu, nodePath, openDir, selectionMenu } from "@/features/explorer/actions";
import { treeIcons } from "@/features/explorer/icons";
import { createKey } from "@/features/explorer/write-actions";
import { nodeOfRow, selectedSources } from "@/features/batch/batch-actions";
import { backupConfig, restoreConfig, useImportDialog } from "@/features/transfer/transfer-actions";
import { canDetach, detachTab, isDetachedWindow } from "@/features/windows/detach";
import { openSchemas } from "@/features/schemas/open";
import { openTemplates } from "@/features/templates/open";
import { openAutomations } from "@/features/automations/events";
import { useWorkspaces } from "@/stores/workspaces";

/**
 * Comando global: aparece na palette e pode ter atalho (personalizável).
 * `run` devolve false quando não fez nada (o atalho então não engole a tecla).
 */
export interface CommandDef {
  id: string;
  title: MessageKey;
  category: MessageKey;
  keys?: string;
  run: () => void | boolean;
  enabled?: () => boolean;
  /** Atalho não dispara dentro do editor (ele tem o seu, ex.: F3). */
  skipInEditor?: boolean;
  /** Mostrado na tela de boas-vindas. */
  welcome?: boolean;
  /** Só na janela principal (abas e layout não existem na janela destacada). */
  mainOnly?: boolean;
}

const activeConn = () => {
  const s = useConnections.getState();
  return s.connections.find((c) => c.id === s.activeId);
};
const connected = (id?: string | null) => {
  if (!id) return false;
  const st = connState(useConnections.getState().statuses[id]);
  return st === "connected" || st === "reconnecting";
};
const activeConnected = () => connected(useConnections.getState().activeId);
const writable = () => activeConnected() && !activeConn()?.readOnly;
const activeTab = () => {
  const s = useTabs.getState();
  return s.tabs.find((x) => x.id === s.activeId);
};
/** Pasta da aba ativa (diretório) ou a raiz. */
const currentPrefix = () => {
  const tab = activeTab();
  return tab?.kind === "dir" && tab.connId === useConnections.getState().activeId && tab.ref !== undefined ? tab.ref : ROOT_ID;
};

function closeTabs(keep: (tab: Tab) => boolean) {
  for (const tab of useTabs.getState().tabs.filter((x) => !keep(x))) requestCloseTab(tab.id);
}

function nextTheme() {
  const s = useSettings.getState();
  const cur = s.settings?.theme ?? "system";
  const i = themes.findIndex((x) => x.id === cur);
  s.update({ theme: themes[(i + 1) % themes.length].id }, { quiet: true });
}

export const commandDefs: CommandDef[] = [
  { id: "palette.open", title: "cmd.palette", category: "cmd.cat.general", keys: "Ctrl+Shift+P", welcome: true, run: () => useCommandContext.getState().show() },
  { id: "conn.new", title: "shortcut.newConnection", category: "cmd.cat.connection", keys: "Ctrl+N", welcome: true, run: () => useDialogs.getState().openEditor(null) },
  {
    id: "key.openPath",
    title: "shortcut.openPath",
    category: "cmd.cat.explorer",
    keys: "Ctrl+L",
    welcome: true,
    enabled: activeConnected,
    run: () => {
      const el = document.getElementById("open-path");
      if (!el) return false;
      el.focus();
    },
  },
  { id: "search.open", title: "shortcut.search", category: "cmd.cat.search", keys: "Ctrl+Shift+F", welcome: true, run: () => openSearch() },
  { id: "schemas.open", title: "cmd.schemas", category: "cmd.cat.general", mainOnly: true, run: () => openSchemas() },
  { id: "templates.open", title: "cmd.templates", category: "cmd.cat.general", mainOnly: true, run: () => openTemplates() },
  { id: "automations.open", title: "cmd.automations", category: "cmd.cat.general", mainOnly: true, run: () => openAutomations() },
  {
    id: "deps.open",
    title: "cmd.deps",
    category: "cmd.cat.connection",
    mainOnly: true,
    enabled: () => !!useConnections.getState().activeId,
    run: () => {
      const id = useConnections.getState().activeId;
      if (!id) return false;
      useTabs.getState().open("deps", id, "");
    },
  },
  { id: "workspaces.manage", title: "cmd.workspaces", category: "cmd.cat.general", mainOnly: true, run: () => useWorkspaces.getState().setManage(true) },
  {
    id: "docs.open",
    title: "cmd.docs",
    category: "cmd.cat.connection",
    mainOnly: true,
    enabled: () => !!useConnections.getState().activeId,
    run: () => {
      const id = useConnections.getState().activeId;
      if (!id) return false;
      useTabs.getState().open("docs", id);
    },
  },
  {
    id: "terminal.open",
    title: "cmd.terminal",
    category: "cmd.cat.connection",
    keys: "Ctrl+`",
    welcome: true,
    mainOnly: true,
    enabled: () => !!useConnections.getState().activeId,
    run: () => {
      const id = useConnections.getState().activeId;
      if (!id) return false;
      useTabs.getState().open("terminal", id);
    },
  },
  { id: "diff.open", title: "cmd.diff", category: "cmd.cat.explorer", keys: "Ctrl+Shift+D", welcome: true, run: () => openDiff() },
  { id: "search.next", title: "cmd.searchNext", category: "cmd.cat.search", keys: "F3", skipInEditor: true, run: () => useSearch.getState().step(1) },
  { id: "search.prev", title: "cmd.searchPrev", category: "cmd.cat.search", keys: "Shift+F3", skipInEditor: true, run: () => useSearch.getState().step(-1) },
  { id: "layout.toggleSidebar", mainOnly: true, title: "shortcut.toggleSidebar", category: "cmd.cat.view", keys: "Ctrl+B", welcome: true, run: () => useLayout.getState().toggleSidebar() },
  { id: "layout.togglePanel", mainOnly: true, title: "shortcut.togglePanel", category: "cmd.cat.view", keys: "Ctrl+J", welcome: true, run: () => useLayout.getState().togglePanel() },
  {
    id: "layout.sidebarSide",
    mainOnly: true,
    title: "cmd.sidebarSide",
    category: "cmd.cat.view",
    run: () => {
      const l = useSettings.getState().settings!.layout;
      useSettings.getState().updateLayoutShape({ sidebarSide: l.sidebarSide === "right" ? "left" : "right" });
    },
  },
  {
    id: "layout.panelSide",
    mainOnly: true,
    title: "cmd.panelSide",
    category: "cmd.cat.view",
    run: () => {
      const l = useSettings.getState().settings!.layout;
      useSettings.getState().updateLayoutShape({ panelSide: l.panelSide === "right" ? "bottom" : "right" });
    },
  },
  { id: "layout.reset", mainOnly: true, title: "settings.layout.reset", category: "cmd.cat.view", run: () => void useSettings.getState().resetLayout() },
  { id: "theme.pick", title: "cmd.themePick", category: "cmd.cat.view", run: () => useCommandContext.getState().show(`${t("cmd.cat.theme")}: `) },
  { id: "theme.next", title: "cmd.themeNext", category: "cmd.cat.view", run: nextTheme },
  { id: "settings.open", title: "shortcut.settings", category: "cmd.cat.general", keys: "Ctrl+,", welcome: true, run: () => useTabs.getState().open("settings") },
  { id: "welcome.open", title: "cmd.welcome", category: "cmd.cat.general", run: () => useTabs.getState().open("welcome") },
  {
    id: "tabs.close",
    title: "shortcut.closeTab",
    category: "cmd.cat.tabs",
    keys: "Ctrl+W",
    welcome: true,
    enabled: () => !!useTabs.getState().activeId,
    run: () => {
      const { activeId } = useTabs.getState();
      if (activeId) requestCloseTab(activeId); // pede confirmação se houver alteração não salva
    },
  },
  { id: "tabs.reopen", mainOnly: true, title: "cmd.reopenTab", category: "cmd.cat.tabs", keys: "Ctrl+Shift+T", enabled: () => useTabs.getState().closed.length > 0, run: () => useTabs.getState().reopenClosed() },
  { id: "tabs.next", mainOnly: true, title: "cmd.nextTab", category: "cmd.cat.tabs", keys: "Ctrl+PageDown", run: () => useTabs.getState().cycle(1) },
  { id: "tabs.prev", mainOnly: true, title: "cmd.prevTab", category: "cmd.cat.tabs", keys: "Ctrl+PageUp", run: () => useTabs.getState().cycle(-1) },
  { id: "tabs.closeOthers", mainOnly: true, title: "cmd.closeOthers", category: "cmd.cat.tabs", run: () => closeTabs((x) => x.id === useTabs.getState().activeId) },
  { id: "tabs.closeAll", mainOnly: true, title: "cmd.closeAll", category: "cmd.cat.tabs", run: () => closeTabs(() => false) },
  {
    id: "tabs.detach",
    mainOnly: true,
    title: "cmd.detachTab",
    category: "cmd.cat.tabs",
    enabled: () => !!activeTab() && canDetach(activeTab()!),
    run: () => {
      const tab = activeTab();
      if (tab) void detachTab(tab);
    },
  },
  { id: "conn.newGroup", title: "group.new", category: "cmd.cat.connection", run: newGroup },
  { id: "conn.importProfiles", title: "conn.importProfiles", category: "cmd.cat.connection", run: () => void importProfiles() },
  { id: "conn.exportProfiles", title: "conn.exportProfiles", category: "cmd.cat.connection", enabled: () => useConnections.getState().connections.length > 0, run: () => void exportProfiles() },
  { id: "explorer.newKey", title: "write.newKey", category: "cmd.cat.explorer", enabled: writable, run: () => createKey(useConnections.getState().activeId!, currentPrefix()) },
  { id: "explorer.import", title: "transfer.importTitle", category: "cmd.cat.explorer", enabled: writable, run: () => useImportDialog.getState().open(useConnections.getState().activeId!, displayOf(currentPrefix())) },
  { id: "explorer.openRoot", title: "tree.openRoot", category: "cmd.cat.explorer", enabled: activeConnected, run: () => openDir(useConnections.getState().activeId!, ROOT_ID) },
  { id: "explorer.collapseAll", title: "tree.collapseAll", category: "cmd.cat.explorer", enabled: activeConnected, run: () => useExplorer.getState().collapseAll(useConnections.getState().activeId!) },
  { id: "explorer.refreshAll", title: "tree.refreshAll", category: "cmd.cat.explorer", enabled: activeConnected, run: () => void useExplorer.getState().refresh(useConnections.getState().activeId!) },
  { id: "config.backup", title: "settings.backup.create", category: "cmd.cat.general", run: () => void backupConfig() },
  { id: "config.restore", title: "settings.backup.restore", category: "cmd.cat.general", run: () => void restoreConfig() },
];

/** Comandos que valem nesta janela (a destacada não tem abas nem layout). */
export function availableCommands(): CommandDef[] {
  return isDetachedWindow() ? commandDefs.filter((d) => !d.mainOnly) : commandDefs;
}

/** Atalho efetivo: o personalizado ("" = nenhum) ou o padrão. */
export function keysOf(def: CommandDef, custom: Record<string, string | undefined> | null | undefined): string | undefined {
  const c = custom?.[def.id];
  if (c !== undefined) return c || undefined;
  return def.keys;
}

/** Contexto ao abrir a palette: o foco estava na árvore? */
export interface OpenContext {
  fromTree: boolean;
}

const asItems = (menu: MenuItem[], prefix: string, category: string): PaletteItem[] =>
  menu.map((m, i) => ({
    id: `${prefix}.${i}`,
    title: m.label,
    category,
    keys: m.shortcut,
    icon: m.icon,
    danger: m.danger,
    disabled: m.disabled,
    run: () => m.onSelect?.(),
  }));

/** Item atual: seleção da árvore (com foco nela) ou o da aba ativa. */
function itemCommands(ctx: OpenContext): PaletteItem[] {
  const connId = useConnections.getState().activeId;
  if (!connId || !connected(connId)) return [];
  const ex = useExplorer.getState().tree(connId);
  const selected = ex.selected.map((k) => nodeOfRow(connId, k)).filter((n): n is Node => !!n);
  const tab = activeTab();
  const fromTab: Node | undefined =
    tab && tab.connId === connId && tab.ref !== undefined && (tab.kind === "key" || tab.kind === "dir")
      ? ({ id: tab.ref, prefixId: tab.ref, name: "", isDir: tab.kind === "dir", hasValue: tab.kind === "key" } as Node)
      : undefined;
  const useSelection = selected.length > 0 && (ctx.fromTree || !fromTab);
  if (useSelection && selected.length > 1) {
    const paths = selected.map(nodePath);
    return asItems(selectionMenu(connId, selectedSources(connId), paths, treeIcons), "item", t("cmd.cat.selection", { n: selected.length }));
  }
  const node = useSelection ? selected[0] : fromTab;
  if (!node) return [];
  return asItems(nodeMenu(connId, node, treeIcons), "item", `${t("cmd.cat.item")}: ${nodePath(node)}`);
}

/** Todos os itens da palette no momento. */
export function collectCommands(ctx: OpenContext): PaletteItem[] {
  const custom = useSettings.getState().settings?.keybindings;
  const out: PaletteItem[] = [];
  // contexto primeiro: é o que mais se procura
  for (const fn of Object.values(useCommandContext.getState().sources)) out.push(...fn());
  out.push(...itemCommands(ctx));
  const conn = activeConn();
  if (conn) out.push(...asItems(connectionMenu(conn, menuIcons), `conn.${conn.id}`, `${t("cmd.cat.connection")}: ${conn.name}`));
  for (const def of availableCommands()) {
    if (def.id === "palette.open") continue;
    out.push({
      id: def.id,
      title: t(def.title),
      category: t(def.category),
      keys: keysOf(def, custom),
      disabled: def.enabled ? !def.enabled() : false,
      run: () => void def.run(),
    });
  }
  const st = useConnections.getState();
  for (const c of st.connections) {
    out.push({
      id: `conn.open.${c.id}`,
      title: `${t("cmd.openConnection")}: ${c.name}`,
      category: t("cmd.cat.connection"),
      run: () => (connected(c.id) ? (st.setActive(c.id), useTabs.getState().open("connection", c.id)) : void st.connect(c.id).catch(() => {})),
    });
  }
  for (const g of st.groups) {
    const empty = !st.connections.some((c) => c.group === g);
    out.push({ id: `group.rename.${g}`, title: `${t("group.rename")}: ${g}`, category: t("cmd.cat.connection"), run: () => renameGroup(g) });
    if (empty) out.push({ id: `group.remove.${g}`, title: `${t("group.remove")}: ${g}`, category: t("cmd.cat.connection"), run: () => void removeEmptyGroup(g) });
  }
  const cur = useSettings.getState().settings?.theme;
  for (const th of [{ id: "system" }, ...themes]) {
    out.push({
      id: `theme.${th.id}`,
      title: `${t("cmd.cat.theme")}: ${th.id === "system" ? t("settings.theme.system") : t(`theme.${th.id}` as MessageKey)}`,
      category: t("cmd.cat.theme"),
      disabled: cur === th.id,
      run: () => useSettings.getState().update({ theme: th.id }, { quiet: true }),
    });
  }
  return out;
}

/**
 * Filtro da palette: todas as palavras precisam aparecer (título ou
 * categoria), sem acento e sem caixa. Título que começa com a busca vem antes.
 */
export function filterCommands(items: PaletteItem[], query: string): PaletteItem[] {
  const fold = (s: string) => s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();
  const words = fold(query).split(/\s+/).filter(Boolean);
  // indisponíveis vão para o fim (continuam visíveis, mas o cursor começa num que funciona)
  const byEnabled = (list: PaletteItem[]) => [...list.filter((i) => !i.disabled), ...list.filter((i) => i.disabled)];
  if (!words.length) return byEnabled(items);
  const scored: { it: PaletteItem; score: number; i: number }[] = [];
  items.forEach((it, i) => {
    const title = fold(it.title);
    const hay = `${title} ${fold(it.category)}`;
    if (!words.every((w) => hay.includes(w))) return;
    const score = (title.startsWith(words[0]) ? 0 : 2) + (words.every((w) => title.includes(w)) ? 0 : 1);
    scored.push({ it, score, i });
  });
  return byEnabled(scored.sort((a, b) => a.score - b.score || a.i - b.i).map((x) => x.it));
}
