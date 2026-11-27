import { useEffect, useRef, type ReactNode } from "react";
import { create } from "zustand";

/** Item da Command Palette (já traduzido). */
export interface PaletteItem {
  id: string;
  title: string;
  category: string;
  keys?: string;
  icon?: ReactNode;
  danger?: boolean;
  disabled?: boolean;
  run: () => void;
}

/**
 * Comandos de contexto oferecidos por componentes montados (editor da aba
 * ativa, busca…). Cada um entrega uma função chamada ao abrir a palette, para
 * refletir o estado do momento.
 */
interface CommandContextState {
  sources: Record<string, () => PaletteItem[]>;
  set: (id: string, fn: (() => PaletteItem[]) | null) => void;
  /** Palette aberta. */
  open: boolean;
  /** Texto inicial ao abrir (ex.: "Tema: " para escolher o tema). */
  query: string;
  /** O foco estava na árvore ao abrir (comandos valem para a seleção dela). */
  fromTree: boolean;
  show: (query?: string) => void;
  hide: () => void;
}

export const useCommandContext = create<CommandContextState>((set) => ({
  sources: {},
  set: (id, fn) =>
    set((s) => {
      const sources = { ...s.sources };
      if (fn) sources[id] = fn;
      else delete sources[id];
      return { sources };
    }),
  open: false,
  query: "",
  fromTree: false,
  show: (query = "") =>
    set({ open: true, query, fromTree: !!(document.activeElement as HTMLElement | null)?.closest?.('[role="tree"]') }),
  hide: () => set({ open: false }),
}));

/** Registra comandos de contexto enquanto `active` (a função é lida na hora). */
export function useContributeCommands(id: string, active: boolean, fn: () => PaletteItem[]) {
  // a função muda a cada render; o registro lê sempre a última
  const ref = useRef(fn);
  useEffect(() => {
    ref.current = fn;
  });
  useEffect(() => {
    if (!active) return;
    useCommandContext.getState().set(id, () => ref.current());
    return () => useCommandContext.getState().set(id, null);
  }, [id, active]);
}
