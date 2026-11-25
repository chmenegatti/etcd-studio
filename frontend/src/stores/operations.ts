import { create } from "zustand";

export type PanelTab = "activity" | "operations";

/** Painel inferior: aba ativa e audit trail (operações). */
interface OperationsState {
  tab: PanelTab;
  /** Sobe a cada escrita feita pelo app: a lista de operações recarrega. */
  version: number;
  /** Operação a destacar/abrir na lista. */
  focus: number | null;
  setTab: (tab: PanelTab) => void;
  bump: () => void;
  show: (operationId: number) => void;
}

export const useOperations = create<OperationsState>((set) => ({
  tab: "activity",
  version: 0,
  focus: null,
  setTab: (tab) => set({ tab }),
  bump: () => set((s) => ({ version: s.version + 1 })),
  show: (focus) => set((s) => ({ tab: "operations", focus, version: s.version + 1 })),
}));
