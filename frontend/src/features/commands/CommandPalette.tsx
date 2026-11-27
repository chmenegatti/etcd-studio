import { useEffect, useMemo, useRef, useState } from "react";
import { Dialog as D } from "radix-ui";
import { Command } from "lucide-react";
import { useCommandContext } from "@/stores/commands";
import { useT } from "@/stores/settings";
import { cn } from "@/lib/utils";
import { collectCommands, filterCommands } from "./commands";

/** Command Palette (Ctrl+Shift+P): todos os comandos, atalhos e ações dos menus. */
export function CommandPalette() {
  const open = useCommandContext((s) => s.open);
  return open ? <PaletteBody /> : null;
}

function PaletteBody() {
  const t = useT();
  const { query: initial, fromTree, hide } = useCommandContext.getState();
  // lido uma vez ao abrir: reflete seleção, aba e conexão do momento
  const [items] = useState(() => collectCommands({ fromTree }));
  const [query, setQuery] = useState(initial);
  const [cursor, setCursor] = useState(0);
  const list = useRef<HTMLUListElement>(null);
  const shown = useMemo(() => filterCommands(items, query), [items, query]);
  const cur = Math.min(cursor, Math.max(0, shown.length - 1));

  useEffect(() => {
    list.current?.querySelector(`[data-index="${cur}"]`)?.scrollIntoView({ block: "nearest" });
  }, [cur]);

  const run = (i: number) => {
    const it = shown[i];
    if (!it || it.disabled) return;
    hide();
    // depois de fechar: diálogos abertos pelo comando recebem o foco
    setTimeout(() => it.run(), 0);
  };

  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown") setCursor((c) => Math.min(shown.length - 1, Math.min(c, shown.length - 1) + 1));
    else if (e.key === "ArrowUp") setCursor((c) => Math.max(0, Math.min(c, shown.length - 1) - 1));
    else if (e.key === "PageDown") setCursor((c) => Math.min(shown.length - 1, c + 10));
    else if (e.key === "PageUp") setCursor((c) => Math.max(0, c - 10));
    else if (e.key === "Enter") run(cur);
    else return;
    e.preventDefault();
  };

  return (
    <D.Root open onOpenChange={(o) => !o && hide()}>
      <D.Portal>
        <D.Overlay className="fixed inset-0 z-40 bg-black/40" />
        <D.Content
          aria-label={t("cmd.palette")}
          className="animate-toast fixed top-[12vh] left-1/2 z-50 flex max-h-[70vh] w-[min(640px,92vw)] -translate-x-1/2 flex-col overflow-hidden rounded-xl border border-line-strong bg-bg-elevated shadow-panel outline-none"
        >
          <D.Title className="sr-only">{t("cmd.palette")}</D.Title>
          <D.Description className="sr-only">{t("cmd.paletteHint")}</D.Description>
          <div className="flex items-center gap-2 border-b border-line px-3">
            <Command className="h-4 w-4 text-faint" />
            <input
              autoFocus
              value={query}
              onChange={(e) => {
                setQuery(e.target.value);
                setCursor(0);
              }}
              onKeyDown={onKey}
              placeholder={t("cmd.placeholder")}
              aria-label={t("cmd.placeholder")}
              role="combobox"
              aria-expanded
              aria-controls="palette-list"
              aria-activedescendant={shown[cur] ? `palette-${cur}` : undefined}
              spellCheck={false}
              className="h-11 flex-1 bg-transparent text-sm text-fg outline-none placeholder:text-faint"
            />
          </div>
          <ul ref={list} id="palette-list" role="listbox" aria-label={t("cmd.palette")} className="min-h-0 flex-1 overflow-auto p-1">
            {shown.length === 0 && <li className="px-3 py-6 text-center text-muted">{t("cmd.empty")}</li>}
            {shown.map((it, i) => (
              <li
                key={it.id}
                id={`palette-${i}`}
                data-index={i}
                role="option"
                aria-selected={i === cur}
                aria-disabled={it.disabled || undefined}
                onMouseMove={() => i !== cur && setCursor(i)}
                onClick={() => run(i)}
                className={cn(
                  "flex h-8 cursor-default items-center gap-2.5 rounded-lg px-2.5",
                  i === cur && "bg-surface-hover",
                  it.disabled && "opacity-45",
                  it.danger && "text-danger",
                )}
              >
                <span className="flex h-4 w-4 shrink-0 items-center justify-center text-muted">{it.icon}</span>
                <span className="min-w-0 flex-1 truncate">{it.title}</span>
                <span className="max-w-56 shrink truncate text-2xs text-faint">{it.category}</span>
                {it.keys && <kbd className="shrink-0 rounded border border-line-strong bg-bg/60 px-1.5 font-mono text-2xs text-muted">{it.keys}</kbd>}
              </li>
            ))}
          </ul>
        </D.Content>
      </D.Portal>
    </D.Root>
  );
}
