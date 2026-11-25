import { create } from "zustand";
import * as SettingsService from "@bindings/service/settingsservice";
import type { Layout, Settings } from "@bindings/settings/models";
import { resolveLocale, translate, type Locale, type MessageKey } from "@/lib/i18n";
import { resolveTheme, type ThemeId } from "@/lib/theme";
import { errorDetail } from "@/lib/errors";
import { useActivity } from "./activity";

interface SettingsState {
  settings: Settings | null;
  systemDark: boolean;
  systemLanguage: string;
  /** Muda a cada "restaurar layout": o shell remonta os painéis com os tamanhos padrão. */
  layoutEpoch: number;
  load: () => Promise<void>;
  /** Atualiza e grava. `quiet` não mostra aviso (redimensionar painéis). */
  update: (patch: Partial<Settings>, opts?: { quiet?: boolean }) => void;
  updateLayout: (patch: Partial<Layout>) => void;
  resetLayout: () => Promise<void>;
}

const SAVE_DEBOUNCE_MS = 300;
let saveTimer: ReturnType<typeof setTimeout> | undefined;
/** Sobe a cada alteração local; resposta de um save antigo não sobrescreve estado mais novo. */
let revision = 0;

export const useSettings = create<SettingsState>((set, get) => {
  const persist = (quiet: boolean) => {
    clearTimeout(saveTimer);
    saveTimer = setTimeout(async () => {
      const current = get().settings;
      if (!current) return;
      const sent = revision;
      try {
        const saved = await SettingsService.Save(current);
        if (sent === revision) set({ settings: saved });
        if (!quiet) useActivity.getState().notify("success", t("toast.saved"));
      } catch (err) {
        useActivity.getState().notify("error", t("toast.saveFailed"), errorDetail(err));
      }
    }, SAVE_DEBOUNCE_MS);
  };

  return {
    settings: null,
    systemDark: window.matchMedia?.("(prefers-color-scheme: dark)").matches ?? true,
    systemLanguage: navigator.language || "en",
    layoutEpoch: 0,
    load: async () => {
      const settings = await SettingsService.Get();
      set({ settings });
    },
    update: (patch, opts) => {
      const current = get().settings;
      if (!current) return;
      revision++;
      set({ settings: { ...current, ...patch } });
      persist(!!opts?.quiet);
    },
    updateLayout: (patch) => {
      const current = get().settings;
      if (!current) return;
      revision++;
      set({ settings: { ...current, layout: { ...current.layout, ...patch } } });
      persist(true);
    },
    resetLayout: async () => {
      const defaults = await SettingsService.Defaults();
      const current = get().settings;
      if (!current) return;
      revision++;
      set((s) => ({ settings: { ...current, layout: defaults.layout }, layoutEpoch: s.layoutEpoch + 1 }));
      persist(true);
      useActivity.getState().notify("success", t("toast.layoutReset"));
    },
  };
});

// Acompanha mudanças do tema do sistema enquanto o app está aberto.
window.matchMedia?.("(prefers-color-scheme: dark)").addEventListener("change", (e) =>
  useSettings.setState({ systemDark: e.matches }),
);

export function currentLocale(): Locale {
  const s = useSettings.getState();
  return resolveLocale(s.settings?.language ?? "system", s.systemLanguage);
}

/** Tradução fora de componentes React (stores, handlers). */
export function t(key: MessageKey, params?: Record<string, string | number>) {
  return translate(currentLocale(), key, params);
}

/** Hook de tradução: re-renderiza quando o idioma muda. */
export function useT() {
  const locale = useSettings((s) => resolveLocale(s.settings?.language ?? "system", s.systemLanguage));
  return (key: MessageKey, params?: Record<string, string | number>) => translate(locale, key, params);
}

export function useResolvedTheme(): ThemeId {
  return useSettings((s) => resolveTheme(s.settings?.theme ?? "system", s.systemDark));
}
