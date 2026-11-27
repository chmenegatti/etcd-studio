import { create } from "zustand";
import { Events } from "@wailsio/runtime";
import * as ConnectionService from "@bindings/service/connectionservice";
import type { Connection } from "@bindings/domain/models";
import type { ClusterInfo, StatusEvent } from "@bindings/etcd/models";
import type { SecretsInput } from "@bindings/service/models";
import { errorCode, errorDetail, errorDetails, errorKey } from "@/lib/errors";
import { t } from "./settings";
import { useActivity } from "./activity";
import { useDialogs, type ConnectSecrets } from "./dialogs";
import { useTabs } from "./tabs";
import { useExplorer } from "./explorer";

interface ConnectionsState {
  loaded: boolean;
  connections: Connection[];
  groups: string[];
  statuses: Record<string, StatusEvent>;
  secretsAvailable: boolean;
  /** Conexão em foco (barra de status, seletor, ações). */
  activeId: string | null;
  load: () => Promise<void>;
  save: (c: Connection, sec: SecretsInput) => Promise<Connection>;
  remove: (id: string) => Promise<void>;
  duplicate: (id: string) => Promise<void>;
  toggleFavorite: (id: string) => Promise<void>;
  moveToGroup: (id: string, group: string) => Promise<void>;
  connect: (id: string, secrets?: ConnectSecrets, remember?: boolean, opts?: { openTab?: boolean }) => Promise<ClusterInfo | null>;
  /** Conexões abertas pelo usuário nesta sessão (saem ao desconectar); vão para a sessão salva. */
  opened: string[];
  disconnect: (id: string) => Promise<void>;
  setActive: (id: string | null) => void;
  importProfiles: (path: string) => Promise<void>;
  exportProfiles: (path: string, ids?: string[]) => Promise<void>;
}

const notify = (...a: Parameters<ReturnType<typeof useActivity.getState>["notify"]>) => useActivity.getState().notify(...a);

export const useConnections = create<ConnectionsState>((set, get) => ({
  loaded: false,
  connections: [],
  groups: [],
  statuses: {},
  secretsAvailable: true,
  activeId: null,
  opened: [],

  load: async () => {
    const list = await ConnectionService.List();
    const statuses: Record<string, StatusEvent> = {};
    for (const s of list.statuses ?? []) statuses[s.id] = s;
    set({
      loaded: true,
      connections: list.connections ?? [],
      groups: list.groups ?? [],
      statuses,
      secretsAvailable: list.secretsAvailable,
    });
  },

  save: async (c, sec) => {
    const res = await ConnectionService.Save(c, sec);
    await get().load();
    notify("success", t("conn.saved", { name: res.connection.name }));
    if (res.passwordSessionOnly) notify("info", t("conn.passwordSessionOnly"));
    return res.connection;
  },

  remove: async (id) => {
    const c = get().connections.find((x) => x.id === id);
    await ConnectionService.Delete(id);
    useTabs.getState().closeConnection(id);
    useExplorer.getState().reset(id);
    if (get().activeId === id) set({ activeId: null });
    await get().load();
    notify("success", t("conn.deleted", { name: c?.name ?? id }));
  },

  duplicate: async (id) => {
    const c = get().connections.find((x) => x.id === id);
    if (!c) return;
    try {
      const dup = await ConnectionService.Duplicate(id, t("conn.copyName", { name: c.name }));
      await get().load();
      notify("success", t("conn.duplicated", { name: dup.name }));
    } catch (err) {
      notify("error", t(errorKey(err)), errorDetail(err));
    }
  },

  toggleFavorite: async (id) => {
    const c = get().connections.find((x) => x.id === id);
    if (!c) return;
    await ConnectionService.SetFavorite(id, !c.favorite);
    await get().load();
  },

  moveToGroup: async (id, group) => {
    await ConnectionService.MoveToGroup(id, group);
    await get().load();
  },

  connect: async (id, secrets = {}, remember = false, opts = {}) => {
    const c = get().connections.find((x) => x.id === id);
    set({ activeId: id });
    try {
      const info = await ConnectionService.Connect(id, {
        password: secrets.password ?? null,
        sshPassword: secrets.sshPassword ?? null,
        sshPassphrase: secrets.sshPassphrase ?? null,
        remember,
      });
      notify("success", t("conn.connected", { name: c?.name ?? id }), `${info.endpoint} · etcd ${info.version}`);
      set((s) => ({ opened: s.opened.includes(id) ? s.opened : [...s.opened, id] }));
      if (opts.openTab !== false) useTabs.getState().open("connection", id);
      void get().load(); // último uso
      return info;
    } catch (err) {
      // Fluxos interativos: pedem o que falta e tentam de novo com o que já foi digitado.
      const code = errorCode(err);
      const details = errorDetails(err);
      if (code === "password_required") {
        useDialogs.getState().askPassword(id, details.kind === "ssh" ? "ssh" : "etcd", secrets, remember);
        return null;
      }
      if (code === "ssh_passphrase_required") {
        useDialogs.getState().askPassword(id, "passphrase", secrets, remember);
        return null;
      }
      if (code === "ssh_host_unknown") {
        useDialogs.getState().askHostKey({
          host: details.host,
          keyType: details.keyType,
          fingerprint: details.fingerprint,
          key: details.key,
          onTrusted: () => void get().connect(id, secrets, remember).catch(() => {}),
        });
        return null;
      }
      notify("error", t("conn.connectFailed", { name: c?.name ?? id }) + " — " + t(errorKey(err)), errorDetail(err));
      throw err;
    }
  },

  disconnect: async (id) => {
    set((s) => ({ opened: s.opened.filter((x) => x !== id) }));
    await ConnectionService.Disconnect(id);
    const c = get().connections.find((x) => x.id === id);
    notify("info", t("conn.disconnected", { name: c?.name ?? id }));
  },

  setActive: (id) => set({ activeId: id }),

  importProfiles: async (path) => {
    try {
      const imported = (await ConnectionService.ImportProfiles(path)) ?? [];
      await get().load();
      notify("success", t("conn.imported", { count: imported.length }));
    } catch (err) {
      notify("error", t("conn.importFailed") + " — " + t(errorKey(err)), errorDetail(err));
    }
  },

  exportProfiles: async (path, ids) => {
    try {
      const n = await ConnectionService.ExportProfiles(ids ?? [], path);
      notify("success", t("conn.exported", { count: n }), path);
    } catch (err) {
      notify("error", t("conn.exportFailed"), errorDetail(err));
    }
  },
}));

// Estado das sessões chega por evento (conectando, conectado, reconectando…).
Events.On("connection:status", (ev) => {
  const s = ev.data as StatusEvent;
  useConnections.setState((st) => {
    const statuses = { ...st.statuses };
    if (s.state === "disconnected" && !s.errorCode) delete statuses[s.id];
    else statuses[s.id] = s;
    return { statuses };
  });
});

/** Estado visual de uma conexão a partir do último evento. */
export function connState(s: StatusEvent | undefined): "connected" | "connecting" | "reconnecting" | "disconnected" | "error" {
  if (!s) return "disconnected";
  if (s.state === "disconnected") return s.errorCode ? "error" : "disconnected";
  return s.state as "connected" | "connecting" | "reconnecting";
}
