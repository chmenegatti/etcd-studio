import { useEffect, useState } from "react";
import { File } from "lucide-react";
import * as SearchService from "@bindings/service/searchservice";
import type { Result } from "@bindings/search/models";
import { errorKey } from "@/lib/errors";
import { cn } from "@/lib/utils";
import { useT } from "@/stores/settings";

/** Espera da digitação antes de buscar. */
const DEBOUNCE_MS = 250;

export interface FindState {
  /** Texto que gerou os resultados abaixo. */
  text: string;
  loading: boolean;
  results: Result[];
  truncated: boolean;
  error?: ReturnType<typeof errorKey>;
}

const idle: FindState = { text: "", loading: false, results: [], truncated: false };

/**
 * Busca no campo da árvore: chaves cujo caminho contém o texto (sem
 * diferenciar maiúsculas), na conexão inteira, no backend. Cada letra nova
 * cancela a varredura anterior.
 */
export function useTreeFind(connId: string, raw: string): FindState {
  const text = raw.trim();
  const [state, setState] = useState<FindState>(idle);
  useEffect(() => {
    if (!text) {
      setState(idle);
      return;
    }
    setState((s) => ({ ...s, loading: true }));
    let call: ReturnType<typeof SearchService.Find> | undefined;
    let alive = true;
    const timer = setTimeout(() => {
      call = SearchService.Find(connId, {
        text,
        field: "key",
        match: "contains",
        caseSensitive: false,
        prefixId: "",
        maxScanned: 0,
        maxResults: 0,
      });
      call.then(
        (r) => alive && setState({ text, loading: false, results: r.results ?? [], truncated: r.truncated }),
        (err) => alive && setState({ text, loading: false, results: [], truncated: false, error: errorKey(err) }),
      );
    }, DEBOUNCE_MS);
    return () => {
      alive = false;
      clearTimeout(timer);
      call?.cancel();
    };
  }, [connId, text]);
  return state;
}

/** Caminho com o trecho encontrado destacado (posições em caracteres). */
function Highlight({ text, start, end }: { text: string; start: number; end: number }) {
  const chars = Array.from(text);
  if (end <= start || start < 0 || end > chars.length) return <>{text}</>;
  return (
    <>
      {chars.slice(0, start).join("")}
      <mark className="rounded-sm bg-accent-2/25 text-fg">{chars.slice(start, end).join("")}</mark>
      {chars.slice(end).join("")}
    </>
  );
}

/** Lista de resultados que ocupa o lugar da árvore enquanto há texto no campo. */
export function TreeFindResults({
  find,
  cursor,
  onOpen,
  onHover,
}: {
  find: FindState;
  cursor: number;
  onOpen: (r: Result) => void;
  onHover: (i: number) => void;
}) {
  const t = useT();
  const { results, loading, truncated, error } = find;
  useEffect(() => {
    document.getElementById(`tree-find-${cursor}`)?.scrollIntoView({ block: "nearest" });
  }, [cursor]);
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div role="listbox" aria-label={t("tree.find.results")} className="min-h-0 flex-1 overflow-auto pb-2">
        {results.map((r, i) => (
          <button
            key={r.keyId}
            id={`tree-find-${i}`}
            role="option"
            aria-selected={i === cursor}
            onClick={() => onOpen(r)}
            onMouseMove={() => i !== cursor && onHover(i)}
            title={r.key}
            className={cn(
              "flex h-6 w-full items-center gap-1.5 px-3 text-left font-mono text-xs text-muted",
              i === cursor ? "bg-surface text-fg" : "hover:bg-surface/70",
            )}
          >
            <File className="h-3.5 w-3.5 shrink-0 text-faint" />
            <span className="truncate">
              <Highlight text={r.key} start={r.start} end={r.end} />
            </span>
          </button>
        ))}
      </div>
      <div className="shrink-0 border-t border-line px-3 py-1 text-2xs text-faint" aria-live="polite">
        {error
          ? t(error)
          : loading && results.length === 0
            ? t("tree.find.searching")
            : results.length === 0
              ? t("tree.find.none")
              : truncated
                ? t("tree.find.truncated", { count: results.length })
                : t("tree.find.count", { count: results.length })}
      </div>
    </div>
  );
}
