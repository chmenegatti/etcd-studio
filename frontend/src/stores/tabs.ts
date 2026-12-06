import { create } from "zustand";

/** Tipos de aba. Cada etapa acrescenta os seus. */
export type TabKind = "welcome" | "settings" | "connection" | "key" | "dir" | "search" | "diff" | "cluster" | "monitor" | "terminal" | "schemas" | "templates" | "docs" | "automations" | "deps";

export interface Tab {
  id: string;
  kind: TabKind;
  /** Conexão dona da aba (abas por conexão). */
  connId?: string;
  /** Chave (aba "key") ou prefixo (aba "dir") — ID de chave. */
  ref?: string;
  /** Histórico de navegação da aba de diretório. */
  back?: string[];
  forward?: string[];
}

interface TabsState {
  tabs: Tab[];
  activeId: string | null;
  /** Abas fechadas, mais recente por último (reabrir com Ctrl+Shift+T). */
  closed: Tab[];
  /** Abre (ou ativa, se já aberta) a aba. */
  open: (kind: TabKind, connId?: string, ref?: string) => void;
  close: (id: string) => void;
  /** Fecha todas as abas de uma conexão (ex.: conexão excluída). */
  closeConnection: (connId: string) => void;
  activate: (id: string) => void;
  /** Navega uma aba de diretório para outro prefixo (empilha no histórico). */
  navigate: (id: string, ref: string) => void;
  back: (id: string) => void;
  forward: (id: string) => void;
  /** Reabre a última aba fechada. */
  reopenClosed: () => void;
  /** Ativa a próxima (1) ou a anterior (-1), em círculo. */
  cycle: (dir: 1 | -1) => void;
  /** Troca todas as abas (restaurar a sessão). */
  restore: (tabs: Tab[], activeId: string | null) => void;
}

export function tabId(kind: TabKind, connId?: string, ref?: string) {
  if (ref !== undefined) return `${kind}:${connId}:${ref}`;
  return connId ? `${kind}:${connId}` : kind;
}

const MAX_HISTORY = 50;
const MAX_CLOSED = 20;

export const useTabs = create<TabsState>((set, get) => ({
  tabs: [{ id: "welcome", kind: "welcome" }],
  activeId: "welcome",
  closed: [],
  open: (kind, connId, ref) => {
    // Aba de diretório que já mostra esse prefixo (mesmo tendo navegado até ele).
    const showing = get().tabs.find((t) => t.kind === kind && t.connId === connId && t.ref === ref);
    if (showing) return set({ activeId: showing.id });
    const id = tabId(kind, connId, ref);
    const existing = get().tabs.find((t) => t.id === id);
    if (existing) {
      if (kind === "dir" && ref !== undefined) get().navigate(id, ref);
      return set({ activeId: id });
    }
    set((s) => ({ tabs: [...s.tabs, { id, kind, connId, ref, back: [], forward: [] }], activeId: id }));
  },
  close: (id) =>
    set((s) => {
      const idx = s.tabs.findIndex((t) => t.id === id);
      if (idx < 0) return s;
      const tabs = s.tabs.filter((t) => t.id !== id);
      const activeId = s.activeId === id ? ((tabs[idx] ?? tabs[idx - 1])?.id ?? null) : s.activeId;
      const closed = [...s.closed.filter((t) => t.id !== id), s.tabs[idx]].slice(-MAX_CLOSED);
      return { tabs, activeId, closed };
    }),
  closeConnection: (connId) => {
    for (const t of get().tabs.filter((t) => t.connId === connId)) get().close(t.id);
  },
  activate: (id) => set({ activeId: id }),
  reopenClosed: () =>
    set((s) => {
      const closed = [...s.closed];
      let tab = closed.pop();
      // pula as que já voltaram a estar abertas
      while (tab && s.tabs.some((t) => t.id === tab!.id)) tab = closed.pop();
      if (!tab) return { closed };
      return { tabs: [...s.tabs, tab], activeId: tab.id, closed };
    }),
  cycle: (dir) =>
    set((s) => {
      if (!s.tabs.length) return s;
      const i = s.tabs.findIndex((t) => t.id === s.activeId);
      return { activeId: s.tabs[(i + dir + s.tabs.length) % s.tabs.length].id };
    }),
  restore: (tabs, activeId) => set({ tabs, activeId: tabs.some((t) => t.id === activeId) ? activeId : (tabs[0]?.id ?? null) }),
  navigate: (id, ref) =>
    set((s) => ({
      tabs: s.tabs.map((t) =>
        t.id === id && t.ref !== ref
          ? { ...t, ref, back: [...(t.back ?? []), t.ref ?? ""].slice(-MAX_HISTORY), forward: [] }
          : t,
      ),
    })),
  back: (id) =>
    set((s) => ({
      tabs: s.tabs.map((t) => {
        if (t.id !== id || !t.back?.length) return t;
        const back = [...t.back];
        const ref = back.pop()!;
        return { ...t, ref, back, forward: [t.ref ?? "", ...(t.forward ?? [])] };
      }),
    })),
  forward: (id) =>
    set((s) => ({
      tabs: s.tabs.map((t) => {
        if (t.id !== id || !t.forward?.length) return t;
        const [ref, ...forward] = t.forward;
        return { ...t, ref, forward, back: [...(t.back ?? []), t.ref ?? ""] };
      }),
    })),
}));
