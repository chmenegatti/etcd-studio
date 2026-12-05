import { create } from "zustand";
import * as KeyDocsService from "@bindings/service/keydocsservice";
import type { KeyDocSummary } from "@bindings/service/models";

/** Documentação de pasta aberta no diálogo. */
export interface DocTarget {
  connId: string;
  keyId: string;
}

interface KeyDocsState {
  /** Resumos por conexão → ID da chave (marcadores na árvore e aba). */
  byConn: Record<string, Record<string, KeyDocSummary>>;
  dialog: DocTarget | null;
  load: (connId: string) => Promise<void>;
  openDialog: (t: DocTarget | null) => void;
}

export const useKeyDocs = create<KeyDocsState>((set) => ({
  byConn: {},
  dialog: null,
  load: async (connId) => {
    const list = (await KeyDocsService.List(connId)) ?? [];
    const map: Record<string, KeyDocSummary> = {};
    for (const d of list) map[d.keyId] = d;
    set((s) => ({ byConn: { ...s.byConn, [connId]: map } }));
  },
  openDialog: (dialog) => set({ dialog }),
}));
