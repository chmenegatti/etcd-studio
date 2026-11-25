import { create } from "zustand";

export type Level = "info" | "success" | "error";

export interface Entry {
  id: number;
  at: Date;
  level: Level;
  message: string;
  detail?: string;
}

interface ActivityState {
  entries: Entry[];
  toasts: Entry[];
  /** Registra no painel de atividade e mostra um aviso rápido. */
  notify: (level: Level, message: string, detail?: string) => void;
  dismiss: (id: number) => void;
  clear: () => void;
}

const MAX_ENTRIES = 500;
const TOAST_MS = 3500;
let seq = 0;

export const useActivity = create<ActivityState>((set, get) => ({
  entries: [],
  toasts: [],
  notify: (level, message, detail) => {
    const e: Entry = { id: ++seq, at: new Date(), level, message, detail };
    set((s) => ({ entries: [e, ...s.entries].slice(0, MAX_ENTRIES), toasts: [...s.toasts, e].slice(-4) }));
    setTimeout(() => get().dismiss(e.id), level === "error" ? TOAST_MS * 2 : TOAST_MS);
  },
  dismiss: (id) => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })),
  clear: () => set({ entries: [] }),
}));
