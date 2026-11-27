import { useEffect, useMemo, useRef, type KeyboardEvent } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { AlertTriangle, CheckCircle2, Download, History, Loader2, Search as SearchIcon, Square, Star, Trash2, X } from "lucide-react";
import type { Result } from "@bindings/search/models";
import type { SavedSearch } from "@bindings/store/models";
import { Button } from "@/components/ui/button";
import { EnvBadge } from "@/components/ui/env-badge";
import { DropdownMenu } from "@/components/ui/menu";
import { cn } from "@/lib/utils";
import { errorCodes } from "@/lib/errors";
import { connState, useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { flatResults, useSearch, type Field, type Match } from "@/stores/search";
import { currentLocale, useT } from "@/stores/settings";
import { useContributeCommands } from "@/stores/commands";
import type { MessageKey } from "@/lib/i18n";

const ENVS = ["dev", "hml", "qa", "prod"];
const ROW = 30;

/** Busca em uma ou mais conexões (backlog 4.x). */
export function SearchTab() {
  const t = useT();
  const { form, setForm, start, cancel, groups, order, searchId, saved, loadSaved, exportAs } = useSearch();
  const connections = useConnections((s) => s.connections);
  const statuses = useConnections((s) => s.statuses);
  const activeConn = useConnections((s) => s.activeId);
  const connected = connections.filter((c) => connState(statuses[c.id]) === "connected" || connState(statuses[c.id]) === "reconnecting");
  const running = order.some((id) => groups[id]?.state === "running");
  const textRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    void loadSaved();
    textRef.current?.focus();
    // Sem conexões escolhidas: a ativa, se conectada.
    if (form.connIds.length === 0 && activeConn && connected.some((c) => c.id === activeConn)) setForm({ connIds: [activeConn] });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Estado atual do store (não o da última renderização): cliques seguidos
  // não podem desfazer um ao outro.
  const toggleConn = (id: string) => {
    const f = useSearch.getState().form;
    setForm({ connIds: f.connIds.includes(id) ? f.connIds.filter((x) => x !== id) : [...f.connIds, id] });
  };
  // Filtro por ambiente: marca/desmarca todas as conexões conectadas desse ambiente.
  const toggleEnv = (env: string) => {
    const f = useSearch.getState().form;
    const ids = connected.filter((c) => c.environment === env).map((c) => c.id);
    const on = !f.envs.includes(env);
    setForm({
      envs: on ? [...f.envs, env] : f.envs.filter((e) => e !== env),
      connIds: on ? [...new Set([...f.connIds, ...ids])] : f.connIds.filter((id) => !ids.includes(id)),
    });
  };

  const field = (value: Field, label: MessageKey) => ({ value, label: t(label) });
  const total = order.reduce((n, id) => n + (groups[id]?.results.length ?? 0), 0);
  // Command Palette: exportar resultados (menu "Exportar") enquanto a aba está aberta
  useContributeCommands("search", true, () => [
    { id: "search.exportJson", title: `${t("search.export")}: JSON`, category: t("cmd.cat.search"), disabled: !searchId || total === 0, run: () => void exportAs("json") },
    { id: "search.exportCsv", title: `${t("search.export")}: CSV`, category: t("cmd.cat.search"), disabled: !searchId || total === 0, run: () => void exportAs("csv") },
  ]);

  return (
    <div className="flex h-full min-h-0" data-search-tab>
      <div className="flex w-80 shrink-0 flex-col gap-4 overflow-auto border-r border-line p-4">
        <form className="flex flex-col gap-3" onSubmit={(e) => { e.preventDefault(); void start(); }}>
          <div className="relative">
            <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 h-4 w-4 -translate-y-1/2 text-faint" />
            <input
              ref={textRef}
              value={form.text}
              onChange={(e) => setForm({ text: e.target.value })}
              placeholder={t("search.placeholder")}
              aria-label={t("search.placeholder")}
              spellCheck={false}
              className="h-9 w-full rounded-lg border border-line-strong bg-bg/60 pr-2 pl-8 font-mono text-sm text-fg placeholder:font-sans placeholder:text-faint focus:border-accent focus:outline-none"
            />
          </div>
          <Select label={t("search.field")} value={form.field} onChange={(v) => setForm({ field: v as Field })}
            options={[field("key", "search.field.key"), field("name", "search.field.name"), field("value", "search.field.value"), field("any", "search.field.any")]} />
          <Select label={t("search.match")} value={form.match} onChange={(v) => setForm({ match: v as Match })}
            options={(["contains", "exact", "startsWith", "regex"] as Match[]).map((m) => ({ value: m, label: t(`search.match.${m}` as MessageKey) }))} />
          <label className="flex items-center gap-2 text-xs text-muted">
            <input type="checkbox" checked={form.caseSensitive} onChange={(e) => setForm({ caseSensitive: e.target.checked })} className="accent-[var(--accent)]" />
            {t("search.caseSensitive")}
          </label>
          <label className="flex flex-col gap-1 text-xs text-muted">
            {t("search.scope")}
            <input value={form.scope} onChange={(e) => setForm({ scope: e.target.value })} placeholder={t("search.scopeAll")} spellCheck={false}
              className="h-7 rounded-lg border border-line bg-bg/60 px-2 font-mono text-xs text-fg placeholder:font-sans placeholder:text-faint focus:border-accent-2 focus:outline-none" />
          </label>

          <fieldset className="flex flex-col gap-1.5">
            <legend className="mb-1 text-xs text-muted">{t("search.connections")}</legend>
            <div className="flex flex-wrap gap-1">
              {ENVS.map((env) => (
                <button type="button" key={env} onClick={() => toggleEnv(env)}
                  disabled={!connected.some((c) => c.environment === env)}
                  className={cn("rounded-full border px-2 py-0.5 text-2xs uppercase transition-ui disabled:opacity-30",
                    form.envs.includes(env) ? "border-accent bg-accent/15 text-fg" : "border-line text-muted hover:text-fg")}>
                  {env}
                </button>
              ))}
            </div>
            {connected.length === 0 && <p className="text-xs text-warning">{t("search.noConnected")}</p>}
            {connected.map((c) => (
              <label key={c.id} className="flex items-center gap-2 text-xs text-fg">
                <input type="checkbox" checked={form.connIds.includes(c.id)} onChange={() => toggleConn(c.id)} className="accent-[var(--accent)]" />
                <span className="min-w-0 flex-1 truncate">{c.name}</span>
                <EnvBadge env={c.environment} />
              </label>
            ))}
          </fieldset>

          <details className="text-xs text-muted">
            <summary className="cursor-pointer">{t("search.limits")}</summary>
            <div className="mt-2 grid grid-cols-2 gap-2">
              <NumberField label={t("search.maxScanned")} value={form.maxScanned} onChange={(maxScanned) => setForm({ maxScanned })} />
              <NumberField label={t("search.maxResults")} value={form.maxResults} onChange={(maxResults) => setForm({ maxResults })} />
            </div>
          </details>

          <div className="flex gap-2">
            {running ? (
              <Button type="button" variant="danger" className="flex-1" onClick={cancel}>
                <Square className="h-3.5 w-3.5" />
                {t("search.cancel")}
              </Button>
            ) : (
              <Button type="submit" variant="selected" className="flex-1" disabled={!form.text || form.connIds.length === 0}>
                <SearchIcon className="h-3.5 w-3.5" />
                {t("search.run")}
              </Button>
            )}
            <Button type="button" size="icon" variant="ghost" aria-label={t("search.saveFavorite")} title={t("search.saveFavorite")} disabled={!form.text}
              onClick={() => useDialogs.getState().askPrompt({ title: t("search.saveFavorite"), label: t("search.favoriteName"), initial: form.text, confirmLabel: t("common.save"), onSubmit: (n) => useSearch.getState().saveFavorite(n) })}>
              <Star className="h-4 w-4" />
            </Button>
          </div>
        </form>

        <SavedList title={t("search.favorites")} icon={<Star className="h-3.5 w-3.5 text-warning" />} items={saved.favorites ?? []} />
        <SavedList title={t("search.recent")} icon={<History className="h-3.5 w-3.5 text-faint" />} items={saved.recent ?? []} clearable />
      </div>

      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex h-10 shrink-0 items-center gap-3 border-b border-line px-4 text-xs">
          {order.length === 0 ? (
            <span className="text-muted">{t("search.hint")}</span>
          ) : (
            <span className="text-muted">{t("search.summary", { n: total, conns: order.length })}</span>
          )}
          <div className="flex-1" />
          <span className="text-faint">{t("search.navHint")}</span>
          <DropdownMenu
            trigger={
              <Button size="sm" variant="ghost" disabled={!searchId || total === 0}>
                <Download className="h-3.5 w-3.5" />
                {t("search.export")}
              </Button>
            }
            items={[
              { label: "JSON", onSelect: () => void exportAs("json") },
              { label: "CSV", onSelect: () => void exportAs("csv") },
            ]}
          />
        </div>
        <ResultsList />
      </div>
    </div>
  );
}

function Select({ label, value, onChange, options }: { label: string; value: string; onChange: (v: string) => void; options: { value: string; label: string }[] }) {
  return (
    <label className="flex flex-col gap-1 text-xs text-muted">
      {label}
      <select value={value} onChange={(e) => onChange(e.target.value)}
        className="h-7 rounded-lg border border-line-strong bg-surface/60 px-2 text-xs text-fg outline-none focus:border-accent">
        {options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
      </select>
    </label>
  );
}

function NumberField({ label, value, onChange }: { label: string; value: number; onChange: (n: number) => void }) {
  return (
    <label className="flex flex-col gap-1">
      {label}
      <input type="number" min={1} value={value} onChange={(e) => onChange(Math.max(1, Number(e.target.value) || 1))}
        className="h-7 rounded-lg border border-line bg-bg/60 px-2 font-mono text-xs text-fg focus:border-accent-2 focus:outline-none" />
    </label>
  );
}

function SavedList({ title, icon, items, clearable }: { title: string; icon: React.ReactNode; items: SavedSearch[]; clearable?: boolean }) {
  const t = useT();
  const { apply, start, removeSaved, clearHistory } = useSearch();
  if (items.length === 0) return null;
  return (
    <section className="flex flex-col gap-1">
      <div className="flex items-center gap-1.5 text-2xs font-semibold tracking-wider text-faint uppercase">
        {icon}
        {title}
        <div className="flex-1" />
        {clearable && (
          <button className="font-normal tracking-normal normal-case hover:text-fg" onClick={() => void clearHistory()}>{t("search.clearHistory")}</button>
        )}
      </div>
      {items.map((s) => (
        <div key={s.id} className="group flex items-center gap-1 rounded-md hover:bg-surface/60">
          <button className="min-w-0 flex-1 truncate px-2 py-1 text-left text-xs" title={`${s.query.field} · ${s.query.match} · ${s.query.text}`}
            onClick={() => { apply(s); void start(); }}>
            <span className="text-fg">{s.name || s.query.text}</span>
            {s.name && s.name !== s.query.text && <span className="ml-1.5 font-mono text-faint">{s.query.text}</span>}
          </button>
          <button aria-label={t("search.remove")} className="p-1 text-faint opacity-0 group-hover:opacity-100 hover:text-fg" onClick={() => void removeSaved(s.id)}>
            {clearable ? <X className="h-3 w-3" /> : <Trash2 className="h-3 w-3" />}
          </button>
        </div>
      ))}
    </section>
  );
}

type Row = { kind: "group"; connId: string } | { kind: "result"; connId: string; result: Result; index: number };

function ResultsList() {
  const t = useT();
  const locale = currentLocale();
  const { groups, order, cursor, setCursor } = useSearch();
  const connections = useConnections((s) => s.connections);
  const ref = useRef<HTMLDivElement>(null);
  const flat = useMemo(() => flatResults({ groups, order }), [groups, order]);
  const rows = useMemo(() => {
    const out: Row[] = [];
    let i = 0;
    for (const id of order) {
      out.push({ kind: "group", connId: id });
      for (const r of groups[id]?.results ?? []) out.push({ kind: "result", connId: id, result: r, index: i++ });
    }
    return out;
  }, [groups, order]);
  const v = useVirtualizer({ count: rows.length, getScrollElement: () => ref.current, estimateSize: (i) => (rows[i].kind === "group" ? 36 : rows[i].kind === "result" && (rows[i] as Extract<Row, { kind: "result" }>).result.snippet ? 46 : ROW), overscan: 15 });

  const open = (i: number) => useSearch.getState().openResult(i);
  const go = (i: number) => {
    const n = Math.max(0, Math.min(flat.length - 1, i));
    setCursor(n);
    const ri = rows.findIndex((r) => r.kind === "result" && r.index === n);
    if (ri >= 0) v.scrollToIndex(ri, { align: "auto" });
  };
  // Mantém o resultado em foco visível quando o F3 (global) anda pela lista.
  useEffect(() => {
    const ri = rows.findIndex((r) => r.kind === "result" && r.index === cursor);
    if (ri >= 0) v.scrollToIndex(ri, { align: "auto" });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [cursor]);

  const onKey = (e: KeyboardEvent) => {
    if (e.key === "ArrowDown") { e.preventDefault(); go(cursor + 1); }
    if (e.key === "ArrowUp") { e.preventDefault(); go(cursor - 1); }
    if (e.key === "Enter" && cursor >= 0) open(cursor);
  };

  return (
    <div ref={ref} tabIndex={0} onKeyDown={onKey} role="listbox" aria-label={t("search.results")} className="min-h-0 flex-1 overflow-auto outline-none">
      <div style={{ height: v.getTotalSize(), position: "relative" }}>
        {v.getVirtualItems().map((it) => {
          const r = rows[it.index];
          const style = { position: "absolute" as const, top: 0, left: 0, right: 0, height: it.size, transform: `translateY(${it.start}px)` };
          if (r.kind === "group") {
            const g = groups[r.connId];
            const c = connections.find((x) => x.id === r.connId);
            return (
              <div key={it.key} style={style} className="flex items-center gap-2 border-b border-line bg-surface/40 px-4 text-xs">
                <span className="font-medium text-fg">{c?.name ?? r.connId}</span>
                <EnvBadge env={c?.environment ?? ""} />
                {g?.state === "running" && <Loader2 className="h-3.5 w-3.5 animate-spin text-accent" />}
                {g?.state === "done" && <CheckCircle2 className="h-3.5 w-3.5 text-success" />}
                {g?.state === "error" && <AlertTriangle className="h-3.5 w-3.5 text-danger" />}
                <span className="text-muted">
                  {g?.state === "error"
                    ? (errorCodes as readonly string[]).includes(g.error ?? "") ? t(`error.${g.error}` as MessageKey) : g.message
                    : t("search.groupStatus", { found: (g?.results.length ?? 0).toLocaleString(locale), scanned: (g?.progress.scanned ?? 0).toLocaleString(locale) })}
                </span>
                {g?.state === "canceled" && <span className="text-faint">{t("search.canceled")}</span>}
                {g?.progress.truncated && <span className="text-warning" title={t("search.truncatedHint")}>{t("search.truncated")}</span>}
              </div>
            );
          }
          const res = r.result;
          return (
            <div key={it.key} style={style} role="option" aria-selected={cursor === r.index}
              onClick={() => setCursor(r.index)} onDoubleClick={() => open(r.index)}
              className={cn("flex cursor-default flex-col justify-center px-6 text-xs", cursor === r.index ? "bg-accent-2/20" : "hover:bg-surface/50")}>
              <span className="truncate font-mono text-fg" title={res.key}>
                {res.matchIn === "key" ? <Highlight text={res.key} start={res.start} end={res.end} /> : res.key}
              </span>
              {res.snippet && (
                <span className="truncate font-mono text-2xs text-muted">
                  <Highlight text={res.snippet} start={res.start} end={res.end} />
                </span>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

/** Destaca o trecho encontrado (posições em caracteres, vindas do backend). */
function Highlight({ text, start, end }: { text: string; start: number; end: number }) {
  if (end <= start) return <>{text}</>;
  const chars = Array.from(text);
  return (
    <>
      {chars.slice(0, start).join("")}
      <mark className="rounded-sm bg-warning/30 text-fg">{chars.slice(start, end).join("")}</mark>
      {chars.slice(end).join("")}
    </>
  );
}
