import { create } from "zustand";
import * as TemplateService from "@bindings/service/templateservice";
import type { Template } from "@bindings/tmpl/models";

/** Pedido para a aba de templates: abrir um template ou um rascunho pronto. */
export interface TemplateIntent {
  templateId?: string;
  draft?: Template;
  /** Chaves deixadas de fora do rascunho (binárias). */
  skipped?: number;
  nonce: number;
}

/** Aplicar um template numa conexão (diálogo aberto). */
export interface ApplyRequest {
  templateId: string;
  connId: string;
  /** Valores sugeridos (ex.: base = pasta onde foi pedido). */
  values?: Record<string, string>;
}

interface TemplatesState {
  list: Template[];
  loaded: boolean;
  intent: TemplateIntent | null;
  apply: ApplyRequest | null;
  load: () => Promise<void>;
  setList: (l: Template[] | null) => void;
  open: (i: Omit<TemplateIntent, "nonce">) => void;
  askApply: (r: ApplyRequest | null) => void;
}

let nonce = 0;

export const useTemplates = create<TemplatesState>((set) => ({
  list: [],
  loaded: false,
  intent: null,
  apply: null,
  load: async () => set({ list: (await TemplateService.List()) ?? [], loaded: true }),
  setList: (l) => set({ list: l ?? [], loaded: true }),
  open: (i) => set({ intent: { ...i, nonce: ++nonce } }),
  askApply: (apply) => set({ apply }),
}));
