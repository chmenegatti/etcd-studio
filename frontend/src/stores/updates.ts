import { create } from "zustand";
import { Events } from "@wailsio/runtime";
import * as UpdateService from "@bindings/service/updateservice";
import type { UpdateInfo, UpdateProgress } from "@bindings/service/models";
import { useActivity } from "@/stores/activity";
import { t } from "@/stores/settings";
import { useTabs } from "@/stores/tabs";

type Busy = "" | "check" | "download" | "install";

interface UpdatesState {
  info: UpdateInfo | null;
  progress: UpdateProgress | null;
  busy: Busy;
  load: () => Promise<void>;
  check: () => Promise<UpdateInfo>;
  download: () => Promise<UpdateInfo>;
  install: (force: boolean) => Promise<void>;
}

/** Estado da verificação de atualizações (E18). */
export const useUpdates = create<UpdatesState>((set) => {
  const run = async <T,>(busy: Busy, f: () => Promise<T>): Promise<T> => {
    set({ busy });
    try {
      return await f();
    } finally {
      set({ busy: "", progress: null });
    }
  };
  return {
    info: null,
    progress: null,
    busy: "",
    load: async () => set({ info: await UpdateService.Info() }),
    check: () =>
      run("check", async () => {
        const info = await UpdateService.Check();
        set({ info });
        return info;
      }),
    download: () =>
      run("download", async () => {
        const info = await UpdateService.Download();
        set({ info });
        return info;
      }),
    install: (force) => run("install", () => UpdateService.Install(force)),
  };
});

/** Progresso do download e aviso de versão nova da verificação automática. */
export function listenUpdates(): () => void {
  const offProgress = Events.On("update:progress", (ev) => useUpdates.setState({ progress: ev.data as UpdateProgress }));
  const offAvail = Events.On("update:available", (ev) => {
    const info = ev.data as UpdateInfo;
    useUpdates.setState({ info });
    useActivity.getState().notify("info", t("upd.toast", { version: info.latest }), t("upd.toastDetail"));
  });
  return () => {
    offProgress();
    offAvail();
  };
}

/** Abre as Preferências (seção de atualizações fica lá). */
export function openUpdates() {
  useTabs.getState().open("settings");
}
