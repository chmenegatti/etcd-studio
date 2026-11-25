import { create } from "zustand";
import type { Connection } from "@bindings/domain/models";

export interface ConfirmRequest {
  title: string;
  message: string;
  confirmLabel: string;
  danger?: boolean;
  /** Exige digitar este texto para confirmar (operações em PROD). */
  typeToConfirm?: string;
  onConfirm: () => void | Promise<void>;
}

export interface PromptRequest {
  title: string;
  label: string;
  initial?: string;
  confirmLabel: string;
  onSubmit: (value: string) => void | Promise<void>;
}

interface DialogsState {
  /** Editor de conexão: null fechado; conexão vazia = nova. */
  editor: { connection: Connection | null } | null;
  passwordFor: string | null;
  confirm: ConfirmRequest | null;
  prompt: PromptRequest | null;
  askPrompt: (req: PromptRequest) => void;
  closePrompt: () => void;
  openEditor: (connection: Connection | null) => void;
  closeEditor: () => void;
  askPassword: (connId: string) => void;
  closePassword: () => void;
  askConfirm: (req: ConfirmRequest) => void;
  closeConfirm: () => void;
}

export const useDialogs = create<DialogsState>((set) => ({
  editor: null,
  passwordFor: null,
  confirm: null,
  prompt: null,
  askPrompt: (req) => set({ prompt: req }),
  closePrompt: () => set({ prompt: null }),
  openEditor: (connection) => set({ editor: { connection } }),
  closeEditor: () => set({ editor: null }),
  askPassword: (connId) => set({ passwordFor: connId }),
  closePassword: () => set({ passwordFor: null }),
  askConfirm: (req) => set({ confirm: req }),
  closeConfirm: () => set({ confirm: null }),
}));
