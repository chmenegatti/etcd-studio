import { useEffect, useMemo, useState } from "react";
import { BookText, Folder, File, MessageSquare, Pencil } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { relativeTime } from "@/lib/format";
import { cn } from "@/lib/utils";
import { useConnections } from "@/stores/connections";
import { useKeyDocs } from "@/stores/keydocs";
import { currentLocale, useT } from "@/stores/settings";
import { openDir, openKey } from "@/features/explorer/actions";

/**
 * Aba "Documentação" da conexão: as chaves e pastas documentadas, com busca
 * por texto, dono ou tag. A documentação é local (workspace), nunca no etcd.
 */
export function DocsTab({ connId }: { connId: string }) {
  const t = useT();
  const docs = useKeyDocs((s) => s.byConn[connId]);
  const sep = useConnections((s) => s.connections.find((c) => c.id === connId)?.separator || "/");
  const [q, setQ] = useState("");
  const [tag, setTag] = useState("");

  useEffect(() => {
    void useKeyDocs.getState().load(connId).catch(() => {});
  }, [connId]);

  const all = useMemo(() => Object.values(docs ?? {}).sort((a, b) => a.key.localeCompare(b.key)), [docs]);
  const tags = useMemo(() => [...new Set(all.flatMap((d) => d.tags ?? []))].sort((a, b) => a.localeCompare(b)), [all]);
  const needle = q.trim().toLowerCase();
  const rows = all.filter(
    (d) =>
      (!tag || (d.tags ?? []).includes(tag)) &&
      (!needle || d.key.toLowerCase().includes(needle) || d.summary.toLowerCase().includes(needle) || d.owner.toLowerCase().includes(needle) || (d.tags ?? []).some((x) => x.toLowerCase().includes(needle))),
  );
  const locale = currentLocale();

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-2">
        <BookText className="h-4 w-4 text-accent" />
        <h2 className="text-sm font-semibold">{t("tabs.docs")}</h2>
        <span className="text-xs text-faint">{t("doc.count", { n: all.length })}</span>
        <div className="flex-1" />
        <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("doc.filter")} aria-label={t("doc.filter")} className="w-64" data-doc-filter />
        {tags.length > 0 && (
          <select value={tag} onChange={(e) => setTag(e.target.value)} aria-label={t("doc.tags")} className="h-8 rounded-lg border border-line-strong bg-bg/60 px-2 text-ui text-fg">
            <option value="">{t("doc.allTags")}</option>
            {tags.map((x) => (
              <option key={x} value={x}>
                {x}
              </option>
            ))}
          </select>
        )}
      </div>
      <div className="min-h-0 flex-1 overflow-auto p-2">
        {all.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-3 p-10 text-center text-sm text-muted">
            <BookText className="h-8 w-8 text-faint" />
            <p className="max-w-lg">{t("doc.intro")}</p>
          </div>
        ) : rows.length === 0 ? (
          <p className="p-6 text-center text-xs text-muted">{t("doc.noMatch")}</p>
        ) : (
          <ul className="flex flex-col gap-1" data-doc-list>
            {rows.map((d) => {
              const isDir = d.key.endsWith(sep);
              return (
                <li key={d.keyId} className="group flex items-start gap-3 rounded-lg px-3 py-2 hover:bg-surface-hover" data-doc-row={d.key}>
                  {isDir ? <Folder className="mt-0.5 h-4 w-4 shrink-0 text-accent-2-light" /> : <File className="mt-0.5 h-4 w-4 shrink-0 text-faint" />}
                  <button type="button" className="min-w-0 flex-1 text-left" onClick={() => (isDir ? openDir(connId, d.keyId) : openKey(connId, d.keyId))}>
                    <span className="block truncate font-mono text-xs text-fg">{d.key}</span>
                    {d.summary && <span className="block truncate text-xs text-muted">{d.summary}</span>}
                    <span className="mt-0.5 flex flex-wrap items-center gap-1.5 text-2xs text-faint">
                      {d.owner && <span>{t("doc.owner")}: {d.owner}</span>}
                      {(d.tags ?? []).map((x) => (
                        <span key={x} className={cn("rounded-full px-1.5 py-0.5", x === tag ? "bg-accent/30 text-accent" : "bg-accent/10 text-accent")}>
                          {x}
                        </span>
                      ))}
                      {d.comments > 0 && (
                        <span className="flex items-center gap-1">
                          <MessageSquare className="h-3 w-3" />
                          {d.comments}
                        </span>
                      )}
                      {d.updatedAt > 0 && <span>{relativeTime(d.updatedAt, locale)}</span>}
                    </span>
                  </button>
                  <Button size="icon" variant="ghost" aria-label={t("doc.edit")} title={t("doc.edit")} onClick={() => useKeyDocs.getState().openDialog({ connId, keyId: d.keyId })}>
                    <Pencil className="h-3.5 w-3.5" />
                  </Button>
                </li>
              );
            })}
          </ul>
        )}
      </div>
    </div>
  );
}
