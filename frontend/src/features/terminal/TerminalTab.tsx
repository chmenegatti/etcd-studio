import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Eraser, HelpCircle, History, Lock, Pencil, Play, Plug, Star, Trash2, X } from "lucide-react";
import { Clipboard } from "@wailsio/runtime";
import * as TerminalService from "@bindings/service/terminalservice";
import type { TermCompletion } from "@bindings/service/models";
import { Button } from "@/components/ui/button";
import { EnvBadge } from "@/components/ui/env-badge";
import { Segmented } from "@/components/ui/segmented";
import { errorDetail, errorKey } from "@/lib/errors";
import type { MessageKey } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import { useActivity } from "@/stores/activity";
import { connState, useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useT } from "@/stores/settings";
import { useTerminal } from "@/stores/terminal";
import { EntryView } from "./EntryView";
import { runLine } from "./run";

/**
 * Terminal da conexão: subconjunto do etcdctl interpretado pelo app (nunca
 * shell). A conexão é a da aba; autocomplete com chaves, membros e flags;
 * histórico (↑/↓ e painel), favoritos, copiar comando e saída formatada.
 */
export function TerminalTab({ connId }: { connId: string }) {
  const t = useT();
  const conn = useConnections((s) => s.connections.find((c) => c.id === connId));
  const state = useConnections((s) => connState(s.statuses[connId]));
  const connected = state === "connected" || state === "reconnecting";
  const entries = useTerminal((s) => s.entries[connId]);
  const session = useTerminal((s) => s.session);
  const [line, setLine] = useState("");
  const [comp, setComp] = useState<TermCompletion | null>(null);
  const [sel, setSel] = useState(0);
  const [navigated, setNavigated] = useState(false);
  const [open, setOpen] = useState(false);
  const [side, setSide] = useState<"" | "favorites" | "history">("");
  const histPos = useRef<number | null>(null);
  /** Linha veio do histórico (↑/↓): não abre sugestões sozinha, para ↑/↓ continuarem no histórico. */
  const recalled = useRef(false);
  const draft = useRef("");
  const input = useRef<HTMLInputElement>(null);
  const scroller = useRef<HTMLDivElement>(null);
  const seq = useRef(0);
  const prompt = conn?.name ?? connId;

  useEffect(() => {
    void useTerminal.getState().loadLists().catch(() => {});
    const pre = useTerminal.getState().takePrefill(connId);
    if (pre !== undefined) setLine(pre);
    input.current?.focus();
  }, [connId]);

  // rola para o fim quando chega linha nova (ou a saída dela)
  useLayoutEffect(() => {
    const el = scroller.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [entries]);

  const complete = useCallback(
    async (text: string, cursor: number, show: boolean) => {
      const my = ++seq.current;
      try {
        const c = await TerminalService.Complete(connId, text, cursor);
        if (my !== seq.current) return;
        setComp(c);
        setSel(0);
        setNavigated(false);
        setOpen(show && (c.items ?? []).length > 0);
      } catch {
        /* autocomplete é só ajuda */
      }
    },
    [connId],
  );

  // dica de parâmetros e sugestões enquanto digita (com pausa)
  useEffect(() => {
    const cursor = input.current?.selectionStart ?? line.length;
    const h = setTimeout(() => void complete(line, cursor, !recalled.current && line.trim().length > 0 && !line.endsWith("  ")), 120);
    return () => clearTimeout(h);
  }, [line, complete]);

  const items = comp?.items ?? [];
  const accept = (i: number) => {
    const it = items[i];
    if (!it || !comp) return;
    const next = line.slice(0, comp.from) + it.insert + line.slice(comp.to);
    recalled.current = false;
    setLine(next);
    setOpen(false);
    const pos = comp.from + it.insert.length;
    requestAnimationFrame(() => {
      input.current?.setSelectionRange(pos, pos);
      input.current?.focus();
    });
  };

  const submit = async () => {
    const text = line;
    if (!text.trim()) return;
    setLine("");
    setOpen(false);
    histPos.current = null;
    await runLine(connId, text);
  };

  const recall = (dir: -1 | 1) => {
    if (!session.length) return;
    if (histPos.current === null) {
      if (dir === 1) return;
      draft.current = line;
      histPos.current = session.length;
    }
    const next = histPos.current + dir;
    if (next >= session.length) {
      histPos.current = null;
      recalled.current = false;
      setLine(draft.current);
      return;
    }
    histPos.current = Math.max(0, next);
    recalled.current = true;
    setOpen(false);
    setLine(session[histPos.current]);
  };

  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Tab") {
      e.preventDefault();
      if (open && items.length) accept(sel);
      else void complete(line, input.current?.selectionStart ?? line.length, true).then(() => {});
      return;
    }
    if (open && items.length) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        setNavigated(true);
        setSel((s) => (s + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length);
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        setOpen(false);
        return;
      }
      if (e.key === "Enter" && navigated) {
        e.preventDefault();
        accept(sel);
        return;
      }
    }
    if (e.key === "Enter") {
      e.preventDefault();
      void submit();
      return;
    }
    if (e.key === "ArrowUp") {
      e.preventDefault();
      recall(-1);
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      recall(1);
    } else if (e.key === "l" && e.ctrlKey) {
      e.preventDefault();
      useTerminal.getState().clear(connId);
    } else if (e.key === "c" && e.ctrlKey && !window.getSelection()?.toString()) {
      // Ctrl+C sem seleção: descarta a linha (como num terminal)
      e.preventDefault();
      setLine("");
      setOpen(false);
    }
  };

  const copy = async (text: string) => {
    await Clipboard.SetText(text);
    useActivity.getState().notify("success", t("common.copied"), text.length > 120 ? `${text.slice(0, 120)}…` : text);
  };
  const reuse = (l: string) => {
    setLine(l);
    input.current?.focus();
  };
  const favorite = (l: string) =>
    useDialogs.getState().askPrompt({
      title: t("term.fav.add"),
      label: t("term.fav.name"),
      initial: l,
      confirmLabel: t("term.fav.save"),
      onSubmit: async (name) => {
        try {
          const favorites = await TerminalService.SaveFavorite({ id: "", name, line: l, at: 0 });
          useTerminal.setState({ favorites: favorites ?? [] });
          useActivity.getState().notify("success", t("term.fav.saved"), name || l);
        } catch (err) {
          useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
        }
      },
    });

  return (
    <div className="flex h-full min-h-0" data-terminal>
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex flex-wrap items-center gap-3 border-b border-line px-5 py-3">
          <h1 className="text-base font-semibold tracking-tight">{t("term.title")}</h1>
          {conn && (
            <>
              <span className="text-muted">· {conn.name}</span>
              <EnvBadge env={conn.environment} />
              {conn.readOnly && (
                <span className="inline-flex items-center gap-1 rounded border border-line-strong px-1.5 text-2xs text-muted">
                  <Lock className="h-3 w-3" />
                  {t("conn.readOnly")}
                </span>
              )}
            </>
          )}
          <span className="text-2xs text-faint">{t("term.notShell")}</span>
          <div className="flex-1" />
          <Button variant="ghost" size="sm" onClick={() => void runLine(connId, "help")}>
            <HelpCircle className="h-4 w-4" />
            {t("term.help")}
          </Button>
          <Button variant={side === "favorites" ? "selected" : "ghost"} size="sm" onClick={() => setSide((s) => (s === "favorites" ? "" : "favorites"))} aria-pressed={side === "favorites"}>
            <Star className="h-4 w-4" />
            {t("term.favorites")}
          </Button>
          <Button variant={side === "history" ? "selected" : "ghost"} size="sm" onClick={() => setSide((s) => (s === "history" ? "" : "history"))} aria-pressed={side === "history"}>
            <History className="h-4 w-4" />
            {t("term.history")}
          </Button>
          <Button variant="ghost" size="sm" onClick={() => useTerminal.getState().clear(connId)} aria-label={t("term.clear")} title={`${t("term.clear")} (Ctrl+L)`}>
            <Eraser className="h-4 w-4" />
          </Button>
        </div>

        {!connected && (
          <div className="flex items-center gap-3 border-b border-line bg-surface px-5 py-2 text-xs text-muted">
            {t("term.disconnected")}
            <Button variant="selected" size="sm" onClick={() => void useConnections.getState().connect(connId).catch(() => {})}>
              <Plug className="h-4 w-4" />
              {t("conn.connect")}
            </Button>
          </div>
        )}

        <div ref={scroller} className="min-h-0 flex-1 overflow-auto px-5 py-3 font-mono text-[13px] leading-relaxed" onClick={(e) => {
          if (!window.getSelection()?.toString() && e.target === e.currentTarget) input.current?.focus();
        }}>
          {(entries ?? []).length === 0 && <p className="text-faint">{t("term.empty")}</p>}
          {(entries ?? []).map((e) => (
            <EntryView key={e.id} entry={e} prompt={prompt} onCopy={(x) => void copy(x)} onReuse={reuse} onFavorite={favorite} />
          ))}
        </div>

        <div className="relative border-t border-line px-5 py-2.5 font-mono text-[13px]">
          {open && items.length > 0 && (
            <ul role="listbox" aria-label={t("term.suggestions")} className="absolute bottom-full left-5 z-20 mb-1 max-h-64 w-[min(560px,90%)] overflow-auto rounded-lg border border-line-strong bg-bg-elevated py-1 shadow-lg" data-suggestions>
              {items.map((it, i) => (
                <li
                  key={`${it.kind}:${it.label}`}
                  role="option"
                  aria-selected={i === sel}
                  onMouseDown={(e) => {
                    e.preventDefault();
                    accept(i);
                  }}
                  onMouseEnter={() => setSel(i)}
                  className={cn("flex cursor-pointer items-baseline gap-3 px-3 py-1", i === sel && "bg-surface-hover")}
                >
                  <span className={cn("shrink-0", it.kind === "dir" ? "text-accent" : it.kind === "flag" ? "text-warning" : "text-fg")}>{it.label}</span>
                  <span className="min-w-0 truncate font-sans text-2xs text-faint">{it.detail || (it.desc ? t(it.desc as MessageKey) : kindLabel(it.kind, t))}</span>
                </li>
              ))}
            </ul>
          )}
          <div className="flex items-center gap-2">
            <span className="shrink-0 text-accent select-none">{prompt} ❯</span>
            <input
              ref={input}
              value={line}
              onChange={(e) => {
                setLine(e.target.value);
                histPos.current = null;
                recalled.current = false;
              }}
              onKeyDown={onKeyDown}
              onBlur={() => setOpen(false)}
              spellCheck={false}
              autoComplete="off"
              aria-label={t("term.input")}
              aria-autocomplete="list"
              aria-expanded={open}
              placeholder={t("term.placeholder")}
              className="min-w-0 flex-1 bg-transparent text-fg outline-none placeholder:text-faint"
              data-input
            />
            <Button variant="ghost" size="sm" onClick={() => void submit()} disabled={!line.trim()} aria-label={t("term.run")}>
              <Play className="h-4 w-4" />
            </Button>
          </div>
          <Hint comp={comp} />
        </div>
      </div>
      {side && <SidePanel kind={side} onPick={reuse} onRun={(l) => void runLine(connId, l)} onClose={() => setSide("")} />}
    </div>
  );
}

function kindLabel(kind: string, t: ReturnType<typeof useT>) {
  return t(`term.kind.${kind}` as MessageKey);
}

/** Uso do comando com o argumento atual em destaque e a descrição. */
function Hint({ comp }: { comp: TermCompletion | null }) {
  const t = useT();
  if (!comp?.usage) return <div className="mt-1 h-4 font-sans text-2xs text-faint">{t("term.hintKeys")}</div>;
  const parts = comp.usage.split(" ");
  return (
    <div className="mt-1 flex h-4 items-baseline gap-3 font-sans text-2xs text-faint" data-hint>
      <span className="font-mono">
        {parts.map((p, i) => {
          const bare = p.replace(/[[\]]/g, "");
          const on = (comp.argName && bare === comp.argName) || (comp.flag && p === "[flags]");
          return (
            <span key={i} className={cn(on && "font-semibold text-fg")}>
              {i ? " " : ""}
              {p}
            </span>
          );
        })}
      </span>
      <span className="truncate">{comp.flag ? t(`term.flag.${comp.flag}` as MessageKey) : t(`term.cmd.${comp.command}` as MessageKey)}</span>
    </div>
  );
}

function SidePanel({ kind, onPick, onRun, onClose }: { kind: "favorites" | "history"; onPick: (l: string) => void; onRun: (l: string) => void; onClose: () => void }) {
  const t = useT();
  const [tab, setTab] = useState(kind);
  const [q, setQ] = useState("");
  const favorites = useTerminal((s) => s.favorites);
  const history = useTerminal((s) => s.history);
  useEffect(() => setTab(kind), [kind]);
  const ql = q.toLowerCase();
  const hist = useMemo(() => {
    const seen = new Set<string>();
    const out = [];
    for (let i = history.length - 1; i >= 0; i--) {
      const h = history[i];
      if (seen.has(h.line) || (ql && !h.line.toLowerCase().includes(ql))) continue;
      seen.add(h.line);
      out.push(h);
    }
    return out;
  }, [history, ql]);
  const favs = favorites.filter((f) => !ql || f.name.toLowerCase().includes(ql) || f.line.toLowerCase().includes(ql));

  const rename = (id: string, name: string, line: string) =>
    useDialogs.getState().askPrompt({
      title: t("term.fav.rename"),
      label: t("term.fav.name"),
      initial: name,
      confirmLabel: t("term.fav.save"),
      onSubmit: async (n) => {
        const favorites = await TerminalService.SaveFavorite({ id, name: n, line, at: 0 });
        useTerminal.setState({ favorites: favorites ?? [] });
      },
    });
  const remove = async (id: string) => {
    const favorites = await TerminalService.DeleteFavorite(id);
    useTerminal.setState({ favorites: favorites ?? [] });
  };
  const clearHistory = () =>
    useDialogs.getState().askConfirm({
      title: t("term.historyClearTitle"),
      message: t("term.historyClearMessage"),
      confirmLabel: t("term.historyClear"),
      danger: true,
      onConfirm: async () => {
        await TerminalService.ClearHistory();
        useTerminal.setState({ history: [] });
      },
    });

  return (
    <aside className="flex w-80 shrink-0 flex-col border-l border-line" data-side={tab}>
      <div className="flex items-center gap-2 border-b border-line px-3 py-2">
        <Segmented
          label={t("term.side")}
          value={tab}
          onChange={(v) => setTab(v as typeof tab)}
          options={[{ value: "favorites", label: t("term.favorites") }, { value: "history", label: t("term.history") }]}
        />
        <div className="flex-1" />
        <button type="button" onClick={onClose} aria-label={t("common.close")} className="rounded p-1 text-muted hover:text-fg">
          <X className="h-4 w-4" />
        </button>
      </div>
      <div className="px-3 py-2">
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("term.filter")} aria-label={t("term.filter")} className="h-8 w-full rounded-lg border border-line-strong bg-bg/60 px-2 text-xs outline-none" />
      </div>
      <ul className="min-h-0 flex-1 overflow-auto px-1 pb-2 text-xs">
        {tab === "favorites" &&
          (favs.length === 0 ? (
            <li className="px-2 py-3 text-faint">{t("term.fav.empty")}</li>
          ) : (
            favs.map((f) => (
              <li key={f.id} className="group flex items-start gap-1 rounded px-2 py-1.5 hover:bg-surface-hover" data-fav>
                <button type="button" className="min-w-0 flex-1 text-left" onClick={() => onPick(f.line)} onDoubleClick={() => onRun(f.line)} title={t("term.pickHint")}>
                  <div className="truncate font-medium text-fg">{f.name}</div>
                  {f.name !== f.line && <div className="truncate font-mono text-2xs text-muted">{f.line}</div>}
                </button>
                <span className="flex opacity-0 group-hover:opacity-100">
                  <button type="button" aria-label={t("term.fav.rename")} onClick={() => rename(f.id, f.name, f.line)} className="rounded p-1 text-muted hover:text-fg"><Pencil className="h-3.5 w-3.5" /></button>
                  <button type="button" aria-label={t("term.fav.delete")} onClick={() => void remove(f.id)} className="rounded p-1 text-muted hover:text-danger"><Trash2 className="h-3.5 w-3.5" /></button>
                </span>
              </li>
            ))
          ))}
        {tab === "history" && (
          <>
            {hist.length === 0 && <li className="px-2 py-3 text-faint">{t("term.historyEmpty")}</li>}
            {hist.map((h, i) => (
              <li key={i} className="rounded px-2 py-1 hover:bg-surface-hover" data-hist>
                <button type="button" className="w-full truncate text-left font-mono" onClick={() => onPick(h.line)} onDoubleClick={() => !h.redacted && onRun(h.line)} title={h.redacted ? t("term.redacted") : t("term.pickHint")}>
                  {h.line}
                  {h.redacted && <span className="ml-1 font-sans text-2xs text-faint">{t("term.valueOmitted")}</span>}
                </button>
              </li>
            ))}
            {history.length > 0 && (
              <li className="px-2 pt-2">
                <Button variant="ghost" size="sm" onClick={clearHistory}>
                  <Trash2 className="h-3.5 w-3.5" />
                  {t("term.historyClear")}
                </Button>
              </li>
            )}
          </>
        )}
      </ul>
      <p className="border-t border-line px-3 py-2 text-2xs text-faint">{tab === "history" ? t("term.historyNote") : t("term.fav.note")}</p>
    </aside>
  );
}
