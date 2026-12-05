import { create } from "zustand";
import * as SchemaService from "@bindings/service/schemaservice";
import type { SchemaView } from "@bindings/service/models";

/** Pedido para a aba de schemas: abrir um schema ou um novo com uma regra pronta. */
export interface SchemaIntent {
  schemaId?: string;
  pattern?: string;
  nonce: number;
}

interface SchemasState {
  list: SchemaView[];
  loaded: boolean;
  intent: SchemaIntent | null;
  load: () => Promise<void>;
  setList: (l: SchemaView[] | null) => void;
  open: (i: Omit<SchemaIntent, "nonce">) => void;
}

let nonce = 0;

export const useSchemas = create<SchemasState>((set) => ({
  list: [],
  loaded: false,
  intent: null,
  load: async () => set({ list: (await SchemaService.List()) ?? [], loaded: true }),
  setList: (l) => set({ list: l ?? [], loaded: true }),
  open: (i) => set({ intent: { ...i, nonce: ++nonce } }),
}));
