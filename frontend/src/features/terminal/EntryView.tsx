import { useState } from "react";
import { Ban, ClipboardCopy, Copy, CornerDownLeft, Eye, Loader2, Square, Star } from "lucide-react";
import type { Output } from "@bindings/etcdctl/models";
import type { MessageKey } from "@/lib/i18n";
import { errorKey } from "@/lib/errors";
import { cn } from "@/lib/utils";
import { useT } from "@/stores/settings";
import { useTerminal, type Entry } from "@/stores/terminal";
import { stopWatch, termErrorText } from "./run";

interface Props {
  entry: Entry;
  prompt: string;
  onCopy: (text: string) => void;
  onReuse: (line: string) => void;
  onFavorite: (line: string) => void;
}

/** Uma linha executada: o comando (com copiar, favoritar, reusar) e a saída formatada. */
export function EntryView({ entry, prompt, onCopy, onReuse, onFavorite }: Props) {
  const t = useT();
  const out = entry.result?.output;
  return (
    <div className="group flex flex-col gap-1 py-1.5" data-entry={entry.status}>
      <div className="flex items-start gap-2">
        <span className="shrink-0 text-accent select-none">{prompt} ❯</span>
        <span className="min-w-0 flex-1 break-all whitespace-pre-wrap text-fg select-text" data-line>{entry.line}</span>
        <span className="flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity group-hover:opacity-100 focus-within:opacity-100">
          <IconBtn label={t("term.copyCommand")} onClick={() => onCopy(entry.line)}><Copy className="h-3.5 w-3.5" /></IconBtn>
          <IconBtn label={t("term.reuse")} onClick={() => onReuse(entry.line)}><CornerDownLeft className="h-3.5 w-3.5" /></IconBtn>
          <IconBtn label={t("term.favorite")} onClick={() => onFavorite(entry.line)}><Star className="h-3.5 w-3.5" /></IconBtn>
          {out?.text ? <IconBtn label={t("term.copyOutput")} onClick={() => onCopy(out.text)}><ClipboardCopy className="h-3.5 w-3.5" /></IconBtn> : null}
        </span>
      </div>
      <div className="pl-5">
        <Body entry={entry} />
      </div>
    </div>
  );
}

function IconBtn({ label, onClick, children }: { label: string; onClick: () => void; children: React.ReactNode }) {
  return (
    <button type="button" title={label} aria-label={label} onClick={onClick} className="rounded p-1 text-muted hover:bg-surface-hover hover:text-fg">
      {children}
    </button>
  );
}

function Body({ entry }: { entry: Entry }) {
  const t = useT();
  switch (entry.status) {
    case "running":
      return (
        <span className="inline-flex items-center gap-1.5 text-muted">
          <Loader2 className="h-3.5 w-3.5 animate-spin" />
          {t("term.running")}
        </span>
      );
    case "help":
      return <pre className="overflow-x-auto whitespace-pre text-muted select-text">{(entry.help ?? []).join("\n")}</pre>;
    case "error": {
      const e = termErrorText(entry.error);
      return (
        <div className="text-danger select-text" data-error>
          {e.title}
          {e.detail && <div className="text-xs text-faint">{e.detail}</div>}
        </div>
      );
    }
    case "confirm":
      return <span className="text-warning">{t("term.awaitingConfirm")}</span>;
    case "canceled":
      return (
        <span className="inline-flex items-center gap-1.5 text-muted">
          <Ban className="h-3.5 w-3.5" />
          {t("term.canceled")}
        </span>
      );
    case "batch":
      return entry.batchDone ? (
        <span className={entry.batchDone.failed ? "text-warning" : "text-success"}>{t("term.batchDone", entry.batchDone)}</span>
      ) : (
        <span className="text-muted">{t("term.batchOpen")}</span>
      );
    case "watch":
      return <WatchView id={entry.result!.watchId!} />;
    default:
      return entry.result?.output ? <OutputView out={entry.result.output} ms={entry.result.durationMs} /> : null;
  }
}

/** Saída de um comando: chaves, tabela, JSON ou texto; avisos abaixo. */
export function OutputView({ out, ms }: { out: Output; ms?: number }) {
  const t = useT();
  return (
    <div className="flex flex-col gap-1" data-output={out.kind}>
      {out.kind === "kvs" && <KVList out={out} />}
      {out.kind === "table" && out.table && (
        <div className="max-h-96 overflow-auto rounded border border-line/60">
          <table className="w-full text-xs" data-table>
            <thead className="sticky top-0 bg-surface text-left text-2xs text-muted">
              <tr>{(out.table.columns ?? []).map((c) => <th key={c} className="px-2 py-1 font-medium whitespace-nowrap">{c}</th>)}</tr>
            </thead>
            <tbody>
              {(out.table.rows ?? []).map((r, i) => (
                <tr key={i} className="border-t border-line/40">
                  {(r ?? []).map((c, j) => <td key={j} className="px-2 py-1 whitespace-nowrap select-text">{c}</td>)}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {(out.kind === "json" || out.kind === "text") && out.text && (
        <pre className={cn("max-h-[32rem] overflow-auto whitespace-pre-wrap break-all select-text", out.kind === "json" ? "text-fg" : "text-fg/90")}>{out.text}</pre>
      )}
      {(out.notices ?? []).map((n, i) => (
        <div key={i} className="text-xs text-faint" data-notice={n.code}>
          {t(`term.notice.${n.code}` as MessageKey, { ...n.params, error: n.params?.code ? t(errorKey({ cause: { code: n.params.code } })) : "" })}
        </div>
      ))}
      {ms != null && ms > 200 && <div className="text-2xs text-faint">{t("term.took", { ms })}</div>}
    </div>
  );
}

function KVList({ out }: { out: Output }) {
  const t = useT();
  const kvs = out.kvs ?? [];
  return (
    <div className="flex flex-col gap-1.5" data-kvs>
      {kvs.map((kv, i) => (
        <div key={i} className="flex flex-col">
          {!out.valuesOnly && (
            <div className="flex flex-wrap items-baseline gap-x-2">
              <span className="break-all text-accent select-text">{kv.key}</span>
              {!out.keysOnly && (
                <span className="text-2xs text-faint">
                  {t("term.kvMeta", { mod: kv.modRevision, version: kv.version })}
                  {kv.lease ? ` · lease ${kv.lease.toString(16)}` : ""}
                  {kv.binary ? ` · ${t("term.binary")}` : ""}
                </span>
              )}
            </div>
          )}
          {!out.keysOnly && <Value text={kv.value} binary={kv.binary} truncated={kv.truncated} size={kv.size} />}
        </div>
      ))}
    </div>
  );
}

const CLAMP = 12;

function Value({ text, binary, truncated, size }: { text: string; binary: boolean; truncated: boolean; size: number }) {
  const t = useT();
  const lines = text.split("\n");
  const [open, setOpen] = useState(false);
  const long = lines.length > CLAMP;
  return (
    <div>
      <pre className={cn("whitespace-pre-wrap break-all select-text", binary ? "text-muted" : "text-fg")}>{long && !open ? lines.slice(0, CLAMP).join("\n") : text}</pre>
      {long && (
        <button type="button" className="inline-flex items-center gap-1 text-2xs text-accent hover:underline" onClick={() => setOpen((v) => !v)}>
          <Eye className="h-3 w-3" />
          {open ? t("term.collapse") : t("term.expand", { n: lines.length - CLAMP })}
        </button>
      )}
      {truncated && <div className="text-2xs text-warning">{t("term.valueCut", { size })}</div>}
    </div>
  );
}

function WatchView({ id }: { id: string }) {
  const t = useT();
  const w = useTerminal((s) => s.watches[id]);
  const events = w?.events ?? [];
  return (
    <div className="flex flex-col gap-1" data-watch={w?.done ? "done" : "live"}>
      <div className="flex items-center gap-2 text-xs">
        {w?.done ? (
          <span className={w.reason === "error" ? "text-danger" : "text-muted"}>
            {t(`term.watch.${w.reason ?? "stopped"}` as MessageKey, { n: w.total, error: w.errorCode ? t(errorKey({ cause: { code: w.errorCode } })) : "" })}
          </span>
        ) : (
          <>
            <span className="inline-flex items-center gap-1.5 text-accent">
              <span className="h-2 w-2 animate-pulse rounded-full bg-accent" />
              {t("term.watch.live", { n: w?.total ?? 0 })}
            </span>
            <button type="button" onClick={() => stopWatch(id)} className="inline-flex items-center gap-1 rounded border border-line-strong px-1.5 py-0.5 text-2xs text-muted hover:text-fg" data-stop>
              <Square className="h-3 w-3" />
              {t("term.watch.stop")}
            </button>
          </>
        )}
      </div>
      {events.length > 0 && (
        <div className="max-h-80 overflow-auto">
          {(w?.total ?? 0) > events.length && <div className="text-2xs text-faint">{t("term.watch.older", { n: (w?.total ?? 0) - events.length })}</div>}
          {events.map((e, i) => (
            <div key={i} className="flex gap-2">
              <span className={cn("w-14 shrink-0", e.type === "DELETE" ? "text-danger" : "text-success")}>{e.type}</span>
              <span className="shrink-0 break-all text-accent">{e.key}</span>
              <span className="text-2xs text-faint">rev {e.modRevision}</span>
              {e.type !== "DELETE" && <span className="min-w-0 truncate text-fg" title={e.value}>{e.value}</span>}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
