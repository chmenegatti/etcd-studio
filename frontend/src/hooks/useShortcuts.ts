import { useEffect } from "react";
import { comboFromEvent } from "@/lib/keycombo";
import { useSettings } from "@/stores/settings";
import { availableCommands, keysOf, type CommandDef } from "@/features/commands/commands";

/** Enquanto a tela de atalhos grava uma combinação, os atalhos globais param. */
export const recording = { active: false };

/** Mapa combinação → comando, com os atalhos personalizados. */
export function bindingMap(custom: Record<string, string | undefined> | null | undefined) {
  const map = new Map<string, CommandDef>();
  for (const def of availableCommands()) {
    const k = keysOf(def, custom);
    if (k && !map.has(k)) map.set(k, def);
  }
  return map;
}

/** Atalhos globais: saem dos comandos (features/commands) e das preferências. */
export function useShortcuts() {
  const custom = useSettings((s) => s.settings?.keybindings);
  useEffect(() => {
    const map = bindingMap(custom);
    const onKey = (e: KeyboardEvent) => {
      if (recording.active || e.defaultPrevented) return;
      const combo = comboFromEvent(e);
      if (!combo) return;
      const def = map.get(combo);
      if (!def) return;
      if (def.skipInEditor && (e.target as HTMLElement)?.closest?.(".cm-editor")) return;
      if (def.enabled && !def.enabled()) return;
      if (def.run() === false) return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [custom]);
}
