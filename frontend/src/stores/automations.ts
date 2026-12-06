import { create } from "zustand";
import * as AutomationService from "@bindings/service/automationservice";
import type { RoutineView } from "@bindings/service/models";
import type { Run } from "@bindings/automation/models";

interface AutomationsState {
  list: RoutineView[];
  loaded: boolean;
  /** Execuções por rotina (carregadas ao abrir a rotina). */
  runs: Record<string, Run[]>;
  /** Rotina pedida de fora (ex.: aviso de pendente) para abrir na aba. */
  focus: { id: string; nonce: number } | null;
  load: () => Promise<void>;
  loadRuns: (id: string) => Promise<void>;
  setFocus: (id: string) => void;
}

let nonce = 0;

export const useAutomations = create<AutomationsState>((set, get) => ({
  list: [],
  loaded: false,
  runs: {},
  focus: null,
  load: async () => {
    const list = (await AutomationService.List()) ?? [];
    set({ list, loaded: true });
  },
  loadRuns: async (id) => {
    const runs = (await AutomationService.Runs(id)) ?? [];
    set({ runs: { ...get().runs, [id]: runs } });
  },
  setFocus: (id) => set({ focus: { id, nonce: ++nonce } }),
}));
