import { useEffect } from "react";
import type { MessageKey } from "@/lib/i18n";
import { useLayout } from "@/stores/layout";
import { useTabs } from "@/stores/tabs";
import { useDialogs } from "@/stores/dialogs";
import { requestCloseTab } from "@/features/editor/close-tab";
import { openSearch } from "@/features/search/open-search";

interface Shortcut {
  combo: string;
  label: MessageKey;
  key: string;
  shift?: boolean;
  run: () => void;
}

/** Atalhos globais. A lista é a fonte da tela de boas-vindas. */
export const shortcuts: Shortcut[] = [
  { combo: "Ctrl+N", key: "n", label: "shortcut.newConnection", run: () => useDialogs.getState().openEditor(null) },
  {
    combo: "Ctrl+L",
    key: "l",
    label: "shortcut.openPath",
    run: () => document.getElementById("open-path")?.focus(),
  },
  { combo: "Ctrl+Shift+F", key: "f", shift: true, label: "shortcut.search", run: () => openSearch() },
  { combo: "Ctrl+B", key: "b", label: "shortcut.toggleSidebar", run: () => useLayout.getState().toggleSidebar() },
  { combo: "Ctrl+J", key: "j", label: "shortcut.togglePanel", run: () => useLayout.getState().togglePanel() },
  { combo: "Ctrl+,", key: ",", label: "shortcut.settings", run: () => useTabs.getState().open("settings") },
  {
    combo: "Ctrl+W",
    key: "w",
    label: "shortcut.closeTab",
    run: () => {
      const { activeId } = useTabs.getState();
      if (activeId) requestCloseTab(activeId); // pede confirmação se houver alteração não salva
    },
  },
];

export function useShortcuts() {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey) || e.altKey) return;
      const s = shortcuts.find((x) => x.key === e.key.toLowerCase() && !!x.shift === e.shiftKey);
      if (!s) return;
      e.preventDefault();
      s.run();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
}
