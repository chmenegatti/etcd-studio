import { create } from "zustand";

/** Tipos de aba. Cada etapa acrescenta os seus (chave, diretório, diff…). */
export type TabKind = "welcome" | "settings" | "connection";

export interface Tab {
  id: string;
  kind: TabKind;
  /** Conexão dona da aba (abas por conexão). */
  connId?: string;
}

interface TabsState {
  tabs: Tab[];
  activeId: string | null;
  /** Abre (ou ativa, se já aberta) a aba. Abas por conexão são únicas por conexão. */
  open: (kind: TabKind, connId?: string) => void;
  close: (id: string) => void;
  /** Fecha todas as abas de uma conexão (ex.: conexão excluída). */
  closeConnection: (connId: string) => void;
  activate: (id: string) => void;
}

export function tabId(kind: TabKind, connId?: string) {
  return connId ? `${kind}:${connId}` : kind;
}

export const useTabs = create<TabsState>((set, get) => ({
  tabs: [{ id: "welcome", kind: "welcome" }],
  activeId: "welcome",
  open: (kind, connId) => {
    const id = tabId(kind, connId);
    if (get().tabs.some((t) => t.id === id)) return set({ activeId: id });
    set((s) => ({ tabs: [...s.tabs, { id, kind, connId }], activeId: id }));
  },
  close: (id) =>
    set((s) => {
      const idx = s.tabs.findIndex((t) => t.id === id);
      if (idx < 0) return s;
      const tabs = s.tabs.filter((t) => t.id !== id);
      const activeId = s.activeId === id ? ((tabs[idx] ?? tabs[idx - 1])?.id ?? null) : s.activeId;
      return { tabs, activeId };
    }),
  closeConnection: (connId) => {
    for (const t of get().tabs.filter((t) => t.connId === connId)) get().close(t.id);
  },
  activate: (id) => set({ activeId: id }),
}));
