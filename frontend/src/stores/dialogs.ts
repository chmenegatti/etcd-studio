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

/** Segredos digitados num fluxo de conexão (acumulam entre pedidos). */
export interface ConnectSecrets {
  password?: string;
  sshPassword?: string;
  sshPassphrase?: string;
}

export type SecretKind = "etcd" | "ssh" | "passphrase";

export interface HostKeyRequest {
  host: string;
  keyType: string;
  fingerprint: string;
  key: string;
  /** Depois de confiar: refaz a operação que esbarrou no host desconhecido. */
  onTrusted: () => void;
}

interface DialogsState {
  /** Editor de conexão: null fechado; conexão vazia = nova. */
  editor: { connection: Connection | null } | null;
  passwordFor: { id: string; kind: SecretKind; carry: ConnectSecrets; remember: boolean } | null;
  hostKey: HostKeyRequest | null;
  askHostKey: (req: HostKeyRequest) => void;
  closeHostKey: () => void;
  confirm: ConfirmRequest | null;
  prompt: PromptRequest | null;
  askPrompt: (req: PromptRequest) => void;
  closePrompt: () => void;
  openEditor: (connection: Connection | null) => void;
  closeEditor: () => void;
  askPassword: (connId: string, kind: SecretKind, carry: ConnectSecrets, remember: boolean) => void;
  closePassword: () => void;
  askConfirm: (req: ConfirmRequest) => void;
  closeConfirm: () => void;
}

export const useDialogs = create<DialogsState>((set) => ({
  editor: null,
  passwordFor: null,
  hostKey: null,
  askHostKey: (req) => set({ hostKey: req }),
  closeHostKey: () => set({ hostKey: null }),
  confirm: null,
  prompt: null,
  askPrompt: (req) => set({ prompt: req }),
  closePrompt: () => set({ prompt: null }),
  openEditor: (connection) => set({ editor: { connection } }),
  closeEditor: () => set({ editor: null }),
  askPassword: (id, kind, carry, remember) => set({ passwordFor: { id, kind, carry, remember } }),
  closePassword: () => set({ passwordFor: null }),
  askConfirm: (req) => set({ confirm: req }),
  closeConfirm: () => set({ confirm: null }),
}));
