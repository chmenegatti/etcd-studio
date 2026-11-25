import { create } from "zustand";

/** Ações de layout registradas pelo AppShell (donos dos painéis). */
interface LayoutState {
  toggleSidebar: () => void;
  togglePanel: () => void;
  register: (fns: { toggleSidebar: () => void; togglePanel: () => void }) => void;
}

export const useLayout = create<LayoutState>((set) => ({
  toggleSidebar: () => {},
  togglePanel: () => {},
  register: (fns) => set(fns),
}));
