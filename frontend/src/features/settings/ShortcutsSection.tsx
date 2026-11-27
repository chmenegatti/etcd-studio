import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Keyboard, RotateCcw, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Kbd } from "@/components/ui/kbd";
import { comboFromEvent, isAssignable, reserved } from "@/lib/keycombo";
import { recording } from "@/hooks/useShortcuts";
import { useSettings, useT } from "@/stores/settings";
import { commandDefs, keysOf, type CommandDef } from "@/features/commands/commands";
import { cn } from "@/lib/utils";

type Bindings = Record<string, string>;

/** Atalhos personalizáveis: gravar combinação, remover, restaurar. */
export function ShortcutsSection({ Section }: { Section: (p: { title: string; children: ReactNode }) => ReactNode }) {
  const t = useT();
  const custom = useSettings((s) => (s.settings?.keybindings ?? {}) as Bindings);
  const update = useSettings((s) => s.update);
  const [filter, setFilter] = useState("");
  const [editing, setEditing] = useState<string | null>(null);
  const [problem, setProblem] = useState<{ id: string; text: string; replace?: { combo: string; other: CommandDef } } | null>(null);

  const save = (next: Bindings) => update({ keybindings: next }, { quiet: true });
  const assign = (id: string, combo: string, unbind?: string) => {
    const next = { ...((useSettings.getState().settings?.keybindings ?? {}) as Bindings), [id]: combo };
    if (unbind) next[unbind] = "";
    const def = commandDefs.find((d) => d.id === id)!;
    if (combo === def.keys) delete next[id]; // voltou ao padrão
    save(next);
    setEditing(null);
    setProblem(null);
  };

  // gravação: a próxima combinação vira o atalho do comando
  useEffect(() => {
    if (!editing) return;
    recording.active = true;
    const onKey = (e: KeyboardEvent) => {
      e.preventDefault();
      e.stopPropagation();
      if (e.key === "Escape" && !e.ctrlKey && !e.altKey && !e.shiftKey) {
        setEditing(null);
        return;
      }
      const combo = comboFromEvent(e);
      if (!combo) return; // só modificador: espera a tecla
      if (!isAssignable(combo)) return setProblem({ id: editing, text: t("keys.needModifier") });
      if (reserved.has(combo)) return setProblem({ id: editing, text: t("keys.reserved", { combo }) });
      const other = commandDefs.find((d) => d.id !== editing && keysOf(d, custom) === combo);
      if (other) return setProblem({ id: editing, text: t("keys.conflict", { combo, cmd: t(other.title) }), replace: { combo, other } });
      assign(editing, combo);
    };
    window.addEventListener("keydown", onKey, true);
    return () => {
      recording.active = false;
      window.removeEventListener("keydown", onKey, true);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [editing, custom]);

  const groups = useMemo(() => {
    const q = filter.trim().toLowerCase();
    const out = new Map<string, CommandDef[]>();
    for (const d of commandDefs) {
      const keys = keysOf(d, custom) ?? "";
      if (q && !`${t(d.title)} ${keys}`.toLowerCase().includes(q)) continue;
      const cat = t(d.category);
      out.set(cat, [...(out.get(cat) ?? []), d]);
    }
    return [...out.entries()];
  }, [filter, custom, t]);

  const changed = Object.keys(custom).length;
  return (
    <Section title={t("keys.title")}>
      <div className="flex items-center gap-2">
        <input
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          placeholder={t("keys.filter")}
          aria-label={t("keys.filter")}
          className="h-8 flex-1 rounded-lg border border-line-strong bg-bg/60 px-3 text-ui text-fg placeholder:text-faint focus:border-accent-2 focus:outline-none"
        />
        <Button variant="ghost" disabled={changed === 0} onClick={() => save({})}>
          <RotateCcw className="h-4 w-4" />
          {t("keys.resetAll")}
        </Button>
      </div>
      <div className="text-xs text-muted">{t("keys.hint")}</div>
      <div className="flex flex-col gap-3">
        {groups.map(([cat, defs]) => (
          <div key={cat}>
            <div className="mb-1 text-2xs font-semibold tracking-wider text-faint uppercase">{cat}</div>
            <ul className="flex flex-col">
              {defs.map((d) => {
                const keys = keysOf(d, custom);
                const isCustom = custom[d.id] !== undefined;
                const rec = editing === d.id;
                return (
                  <li key={d.id} data-command={d.id} className="flex flex-col gap-1 border-b border-line/40 py-1.5 last:border-0">
                    <div className="flex items-center gap-2">
                      <span className={cn("min-w-0 flex-1 truncate", isCustom && "font-medium")}>{t(d.title)}</span>
                      {rec ? (
                        <span role="status" className="animate-pulse text-xs text-accent">{t("keys.recording")}</span>
                      ) : keys ? (
                        <Kbd>{keys}</Kbd>
                      ) : (
                        <span className="text-xs text-faint">{t("keys.none")}</span>
                      )}
                      <Button size="sm" variant="ghost" onClick={() => (setProblem(null), setEditing(rec ? null : d.id))}>
                        <Keyboard className="h-3.5 w-3.5" />
                        {rec ? t("common.cancel") : t("keys.change")}
                      </Button>
                      <Button size="icon" variant="ghost" disabled={!keys} title={t("keys.remove")} aria-label={t("keys.remove")} onClick={() => assign(d.id, "")}>
                        <X className="h-3.5 w-3.5" />
                      </Button>
                      <Button size="icon" variant="ghost" disabled={!isCustom} title={t("keys.reset")} aria-label={t("keys.reset")}
                        onClick={() => {
                          const next = { ...custom };
                          delete next[d.id];
                          save(next);
                        }}>
                        <RotateCcw className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                    {problem?.id === d.id && (
                      <div role="alert" className="flex items-center gap-2 rounded-lg border border-warning/50 bg-warning/10 px-2.5 py-1 text-xs">
                        <span className="flex-1">{problem.text}</span>
                        {problem.replace && (
                          <Button size="sm" onClick={() => assign(d.id, problem.replace!.combo, problem.replace!.other.id)}>
                            {t("keys.replace")}
                          </Button>
                        )}
                      </div>
                    )}
                  </li>
                );
              })}
            </ul>
          </div>
        ))}
      </div>
    </Section>
  );
}
