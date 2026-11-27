import { create } from "zustand";
import { Events } from "@wailsio/runtime";
import * as SettingsService from "@bindings/service/settingsservice";
import type { Layout, Settings } from "@bindings/settings/models";
import { resolveLocale, translate, type Locale, type MessageKey } from "@/lib/i18n";
import { resolveTheme } from "@/lib/theme";
import type { Theme } from "@/lib/themes";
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
  /** Muda a disposição (lado da barra lateral/painel): remonta os painéis. */
  updateLayoutShape: (patch: Partial<Layout>) => void;
  resetLayout: () => Promise<void>;
}

const SAVE_DEBOUNCE_MS = 300;
let saveTimer: ReturnType<typeof setTimeout> | undefined;
/** Sobe a cada alteração local; resposta de um save antigo não sobrescreve estado mais novo. */
let revision = 0;
/** Gravações locais em andamento (o aviso "settings:changed" delas não é de outra janela). */
let inflight = 0;
/** Campos alterados aqui e ainda não confirmados pelo Go (prevalecem sobre os de outra janela). */
const touched = new Set<keyof Settings>();

export const useSettings = create<SettingsState>((set, get) => {
  const persist = (quiet: boolean) => {
    clearTimeout(saveTimer);
    saveTimer = setTimeout(async () => {
      saveTimer = undefined;
      const current = get().settings;
      if (!current) return;
      const sent = revision;
      inflight++;
      try {
        const saved = await SettingsService.Save(current);
        if (sent === revision) {
          set({ settings: saved });
          touched.clear();
        }
        if (!quiet) useActivity.getState().notify("success", t("toast.saved"));
      } catch (err) {
        useActivity.getState().notify("error", t("toast.saveFailed"), errorDetail(err));
      } finally {
        inflight--;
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
      for (const k of Object.keys(patch)) touched.add(k as keyof Settings);
      set({ settings: { ...current, ...patch } });
      persist(!!opts?.quiet);
    },
    updateLayout: (patch) => {
      const current = get().settings;
      if (!current) return;
      revision++;
      touched.add("layout");
      set({ settings: { ...current, layout: { ...current.layout, ...patch } } });
      persist(true);
    },
    updateLayoutShape: (patch) => {
      const current = get().settings;
      if (!current) return;
      revision++;
      touched.add("layout");
      set((s) => ({ settings: { ...current, layout: { ...current.layout, ...patch } }, layoutEpoch: s.layoutEpoch + 1 }));
      persist(true);
    },
    resetLayout: async () => {
      const defaults = await SettingsService.Defaults();
      const current = get().settings;
      if (!current) return;
      revision++;
      touched.add("layout");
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

export function useResolvedTheme(): Theme {
  return useSettings((s) => resolveTheme(s.settings?.theme ?? "system", s.systemDark));
}

/**
 * Preferências gravadas em outra janela (principal ↔ destacadas): aplica sem
 * gravar de novo. Com gravação local pendente ou em andamento, junta: os
 * campos alterados aqui prevalecem, os outros vêm da outra janela, e o
 * resultado é gravado (as duas janelas convergem para a mesma combinação).
 */
export function listenSettingsChanges(): () => void {
  return Events.On("settings:changed", (ev) => {
    const remote = ev.data as Settings;
    const cur = useSettings.getState().settings;
    if (!remote || !cur || JSON.stringify(cur) === JSON.stringify(remote)) return;
    const local = saveTimer !== undefined || inflight > 0;
    const next = { ...remote } as Record<keyof Settings, unknown>;
    if (local) for (const k of touched) next[k] = cur[k];
    const merged = next as unknown as Settings;
    if (local && JSON.stringify(merged) === JSON.stringify(cur)) return; // eco da própria gravação
    // disposição trocada noutra janela: remonta os painéis, como em updateLayoutShape
    const shape = (x: Settings | null) => `${x?.layout?.sidebarSide}|${x?.layout?.panelSide}`;
    if (!local) {
      useSettings.setState((s) => ({ settings: merged, layoutEpoch: s.layoutEpoch + (shape(cur) !== shape(merged) ? 1 : 0) }));
      return;
    }
    // grava a junção (a resposta da gravação em andamento, sem os campos da outra janela, é descartada)
    useSettings.setState((s) => ({ layoutEpoch: s.layoutEpoch + (shape(cur) !== shape(merged) ? 1 : 0) }));
    useSettings.setState({ settings: merged });
    useSettings.getState().update({}, { quiet: true });
  });
}
