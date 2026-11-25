import { create } from "zustand";

/** Ações de layout registradas pelo AppShell (donos dos painéis). */
interface LayoutState {
  toggleSidebar: () => void;
  togglePanel: () => void;
  /** Abre o painel inferior (sem alternar). */
  openPanel: () => void;
  register: (fns: { toggleSidebar: () => void; togglePanel: () => void; openPanel: () => void }) => void;
}

export const useLayout = create<LayoutState>((set) => ({
  toggleSidebar: () => {},
  togglePanel: () => {},
  openPanel: () => {},
  register: (fns) => set(fns),
}));
