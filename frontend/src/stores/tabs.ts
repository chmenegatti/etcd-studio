import { create } from "zustand";

/** Tipos de aba. Cada etapa acrescenta os seus (chave, diretório, diff…). */
export type TabKind = "welcome" | "settings";

export interface Tab {
  id: string;
  kind: TabKind;
}

interface TabsState {
  tabs: Tab[];
  activeId: string | null;
  /** Abre (ou ativa, se já aberta) uma aba única do tipo. */
  open: (kind: TabKind) => void;
  close: (id: string) => void;
  activate: (id: string) => void;
}

export const useTabs = create<TabsState>((set, get) => ({
  tabs: [{ id: "welcome", kind: "welcome" }],
  activeId: "welcome",
  open: (kind) => {
    const existing = get().tabs.find((t) => t.kind === kind);
    if (existing) return set({ activeId: existing.id });
    set((s) => ({ tabs: [...s.tabs, { id: kind, kind }], activeId: kind }));
  },
  close: (id) =>
    set((s) => {
      const idx = s.tabs.findIndex((t) => t.id === id);
      if (idx < 0) return s;
      const tabs = s.tabs.filter((t) => t.id !== id);
      const activeId = s.activeId === id ? (tabs[idx] ?? tabs[idx - 1])?.id ?? null : s.activeId;
      return { tabs, activeId };
    }),
  activate: (id) => set({ activeId: id }),
}));
