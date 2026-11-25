import { create } from "zustand";

/** Estado compartilhado dos editores abertos (indicador de não salvo nas abas). */
interface EditorsState {
  dirty: Record<string, boolean>;
  setDirty: (tabId: string, dirty: boolean) => void;
  isDirty: (tabId: string) => boolean;
}

export const useEditors = create<EditorsState>((set, get) => ({
  dirty: {},
  setDirty: (tabId, dirty) =>
    set((s) => {
      if (!!s.dirty[tabId] === dirty) return s;
      const next = { ...s.dirty };
      if (dirty) next[tabId] = true;
      else delete next[tabId];
      return { dirty: next };
    }),
  isDirty: (tabId) => !!get().dirty[tabId],
}));
