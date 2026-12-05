import { create } from "zustand";
import * as WorkspaceService from "@bindings/service/workspaceservice";
import type { WorkspaceView } from "@bindings/service/models";
import { t } from "./settings";

interface WorkspacesState {
  list: WorkspaceView[];
  active: string;
  loaded: boolean;
  /** Diálogo de gerenciar aberto. */
  manageOpen: boolean;
  /** Conexão a mover para outro workspace (diálogo aberto). */
  moveConn: string | null;
  load: () => Promise<void>;
  setManage: (open: boolean) => void;
  setMoveConn: (id: string | null) => void;
}

export const useWorkspaces = create<WorkspacesState>((set) => ({
  list: [],
  active: "default",
  loaded: false,
  manageOpen: false,
  moveConn: null,
  load: async () => {
    const r = await WorkspaceService.List();
    set({ list: r.workspaces ?? [], active: r.active, loaded: true });
  },
  setManage: (manageOpen) => set({ manageOpen }),
  setMoveConn: (moveConn) => set({ moveConn }),
}));

/** Nome exibido (o padrão sem nome usa o texto traduzido). */
export function workspaceName(w: { id: string; name: string } | undefined): string {
  if (!w) return "";
  return w.name || (w.id === "default" ? t("ws.defaultName") : w.id);
}
