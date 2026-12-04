import { Events, Window } from "@wailsio/runtime";
import * as WindowService from "@bindings/service/windowservice";
import { create } from "zustand";
import { displayOf } from "@/lib/keys";
import { errorDetail, errorKey } from "@/lib/errors";
import { useActivity } from "@/stores/activity";
import { useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useEditors } from "@/stores/editors";
import { t } from "@/stores/settings";
import { tabId, useTabs, type Tab, type TabKind } from "@/stores/tabs";
import { diffSnapshot, useEnvDiff } from "@/stores/envdiff";
import { searchSnapshot, useSearch } from "@/stores/search";
import { useTimeline } from "@/stores/timeline";

/**
 * Descrição da aba que vai para outra janela (e volta). `state` leva o que a
 * aba guarda fora dela (comparação de ambientes: formulário e ID da
 * comparação; busca: formulário, refeita na outra janela); não entra na
 * identidade da aba.
 */
export type TabSpec = Pick<Tab, "kind" | "connId" | "ref" | "back" | "forward"> & { state?: string };

/** Esta é uma janela destacada (`?detached=`)? */
export function isDetachedWindow(): boolean {
  return new URLSearchParams(location.search).has("detached");
}

/** Nome desta janela no Go ("main" ou o `win` da destacada). */
export function windowName(): string {
  return isDetachedWindow() ? (new URLSearchParams(location.search).get("win") ?? "") : "main";
}

const detachable: TabKind[] = ["key", "dir", "search", "diff", "connection", "cluster", "monitor", "settings"];

export function canDetach(tab: Tab): boolean {
  return detachable.includes(tab.kind);
}

export function specOf(tab: Tab): TabSpec {
  const spec: TabSpec = { kind: tab.kind, connId: tab.connId, ref: tab.ref, back: tab.back, forward: tab.forward };
  if (tab.kind === "diff") spec.state = diffSnapshot();
  if (tab.kind === "search") spec.state = searchSnapshot();
  if (tab.kind === "key") spec.state = useTimeline.getState().panels[tab.id];
  return spec;
}

/** A aba chegou de outra janela: retoma o que ela levou. */
export function restoreSpecState(spec: TabSpec) {
  if (!spec.state) return;
  if (spec.kind === "diff") void useEnvDiff.getState().restore(spec.state);
  if (spec.kind === "search") useSearch.getState().restore(spec.state);
  if (spec.kind === "key" && (spec.state === "local" || spec.state === "mvcc")) useTimeline.getState().setPanel(tabId(spec.kind, spec.connId, spec.ref), spec.state);
}

export function tabOf(spec: TabSpec): Tab {
  // id pela origem: a aba de pasta guarda o id de quando foi aberta
  const { state: _state, ...rest } = spec;
  return { id: tabId(spec.kind, spec.connId, spec.ref), ...rest, back: spec.back ?? [], forward: spec.forward ?? [] };
}

export function parseSpec(json: string): TabSpec | null {
  try {
    const s = JSON.parse(json) as TabSpec;
    return detachable.includes(s.kind) ? s : null;
  } catch {
    return null;
  }
}

/** Janelas destacadas abertas por esta janela principal (entram na sessão). */
interface WindowsState {
  detached: { name: string; tab: Tab }[];
}
export const useWindows = create<WindowsState>(() => ({ detached: [] }));

/** Título da janela: conexão + caminho (ou o nome da aba). */
export function windowTitle(spec: TabSpec): string {
  const conn = useConnections.getState().connections.find((c) => c.id === spec.connId);
  const what = spec.ref !== undefined ? displayOf(spec.ref) || "/" : t(`tabs.${spec.kind === "dir" ? "key" : spec.kind}` as never);
  return [conn?.name, what, "ETCD Studio"].filter(Boolean).join(" — ");
}

/** Destaca a aba numa janela própria (pode ir para outro monitor). */
export async function detachTab(tab: Tab) {
  if (!canDetach(tab)) return;
  if (useEditors.getState().isDirty(tab.id)) {
    useActivity.getState().notify("info", t("window.detachDirty"));
    return;
  }
  try {
    const spec = specOf(tab);
    const name = await WindowService.Detach(specJSON(tab), windowTitle(spec));
    useWindows.setState((s) => ({ detached: [...s.detached, { name, tab }] }));
    // sai da principal sem ir para "reabrir aba fechada"
    useTabs.setState((s) => {
      const idx = s.tabs.findIndex((x) => x.id === tab.id);
      const tabs = s.tabs.filter((x) => x.id !== tab.id);
      const activeId = s.activeId === tab.id ? ((tabs[idx] ?? tabs[idx - 1])?.id ?? null) : s.activeId;
      return { tabs, activeId };
    });
  } catch (err) {
    useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
  }
}

/** Descrição da aba em JSON (o que vai e volta entre as janelas). */
export const specJSON = (tab: Tab) => JSON.stringify(specOf(tab));

/**
 * Informa ao Go se esta janela tem edições não salvas: fechar a janela (botão
 * do sistema, ou a principal levando as destacadas) passa a perguntar.
 */
export function trackUnsaved(name: string): () => void {
  let last = false;
  const report = (dirty: Record<string, boolean>) => {
    const has = Object.keys(dirty).length > 0;
    if (has === last) return;
    last = has;
    void WindowService.SetDirty(name, has).catch(() => {});
  };
  report(useEditors.getState().dirty);
  return useEditors.subscribe((s) => report(s.dirty));
}

/** O Go barrou o fechamento desta janela: pergunta e, se confirmar, fecha. */
export function listenCloseRequests(name: string): () => void {
  return Events.On("window:confirm-close", (ev) => {
    const r = ev.data as { name: string; here: boolean; others: number };
    if (r.name !== name) return;
    void Window.Focus();
    const parts = [r.here && t("window.closeDirtyHere"), r.others > 0 && t("window.closeDirtyOthers", { n: r.others })].filter(Boolean);
    useDialogs.getState().askConfirm({
      title: t("window.closeDirtyTitle"),
      message: parts.join(" "),
      confirmLabel: t("window.closeDirtyConfirm"),
      danger: true,
      onConfirm: () => void WindowService.ConfirmClose(name),
    });
  });
}

const forget = (name: string) => useWindows.setState((s) => ({ detached: s.detached.filter((d) => d.name !== name) }));

/** Janela principal: acompanha as destacadas (voltar, fechar, abrir aba aqui). */
export function listenDetachedWindows(): () => void {
  const offs = [
    Events.On("window:reattach", (ev) => {
      const d = ev.data as { name: string; tab: string };
      const spec = parseSpec(d.tab);
      forget(d.name);
      if (!spec) return;
      const tab = tabOf(spec);
      restoreSpecState(spec);
      useTabs.setState((s) => (s.tabs.some((x) => x.id === tab.id) ? { activeId: tab.id } : { tabs: [...s.tabs, tab], activeId: tab.id }));
      void Window.Focus();
    }),
    Events.On("window:detached-closed", (ev) => {
      const d = ev.data as { name: string; tab: string };
      const spec = parseSpec(d.tab);
      forget(d.name);
      // fechar a janela é fechar a aba: dá para reabrir com Ctrl+Shift+T
      if (spec) useTabs.setState((s) => ({ closed: [...s.closed, tabOf(spec)].slice(-20) }));
    }),
    // a aba da destacada navegou: é a atual que entra na sessão
    Events.On("window:tab-changed", (ev) => {
      const d = ev.data as { name: string; tab: string };
      const spec = parseSpec(d.tab);
      if (spec) useWindows.setState((s) => ({ detached: s.detached.map((x) => (x.name === d.name ? { ...x, tab: tabOf(spec) } : x)) }));
    }),
    Events.On("window:open-tab", (ev) => {
      const spec = parseSpec(ev.data as string);
      if (!spec) return;
      useTabs.getState().open(spec.kind, spec.connId, spec.ref);
      void Window.Focus();
    }),
  ];
  return () => offs.forEach((off) => off());
}
