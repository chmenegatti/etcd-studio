import { Events, Window } from "@wailsio/runtime";
import * as WindowService from "@bindings/service/windowservice";
import { create } from "zustand";
import { displayOf } from "@/lib/keys";
import { errorDetail, errorKey } from "@/lib/errors";
import { useActivity } from "@/stores/activity";
import { useConnections } from "@/stores/connections";
import { useEditors } from "@/stores/editors";
import { t } from "@/stores/settings";
import { tabId, useTabs, type Tab, type TabKind } from "@/stores/tabs";

/** Descrição da aba que vai para outra janela (e volta). */
export type TabSpec = Pick<Tab, "kind" | "connId" | "ref" | "back" | "forward">;

/** Esta é uma janela destacada (`?detached=`)? */
export function isDetachedWindow(): boolean {
  return new URLSearchParams(location.search).has("detached");
}

const detachable: TabKind[] = ["key", "dir", "search", "connection", "settings"];

export function canDetach(tab: Tab): boolean {
  return detachable.includes(tab.kind);
}

export function specOf(tab: Tab): TabSpec {
  return { kind: tab.kind, connId: tab.connId, ref: tab.ref, back: tab.back, forward: tab.forward };
}

export function tabOf(spec: TabSpec): Tab {
  // id pela origem: a aba de pasta guarda o id de quando foi aberta
  return { id: tabId(spec.kind, spec.connId, spec.ref), ...spec, back: spec.back ?? [], forward: spec.forward ?? [] };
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
    const name = await WindowService.Detach(JSON.stringify(spec), windowTitle(spec));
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
    Events.On("window:open-tab", (ev) => {
      const spec = parseSpec(ev.data as string);
      if (!spec) return;
      useTabs.getState().open(spec.kind, spec.connId, spec.ref);
      void Window.Focus();
    }),
  ];
  return () => offs.forEach((off) => off());
}
