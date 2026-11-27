import { useEffect, useMemo, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { ArrowLeft, ArrowRight, ArrowUp, File, FilePlus2, FileWarning, Folder, FolderPlus, Pin, RefreshCw, Search, Star } from "lucide-react";
import { Button } from "@/components/ui/button";
import { ContextMenu } from "@/components/ui/menu";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";
import { ROOT_ID, ancestorPrefixes } from "@/lib/keys";
import { connState, useConnections } from "@/stores/connections";
import { bookmarkKey, useExplorer } from "@/stores/explorer";
import { useSettings, currentLocale, useT } from "@/stores/settings";
import { useTabs } from "@/stores/tabs";
import { nodeKey, sortChildren } from "./rows";
import { Breadcrumb } from "./Breadcrumb";
import { nodeMenu, openKey } from "./actions";
import { createKey, createPrefix } from "./write-actions";
import { treeIcons } from "./icons";
import type { Node } from "@bindings/explorer/models";

const ROW = 30;

/** Conteúdo de uma pasta como tabela, com voltar/avançar/subir. */
export function DirView({ tabId, connId, prefixId }: { tabId: string; connId: string; prefixId: string }) {
  const t = useT();
  const sep = useConnections((s) => s.connections.find((c) => c.id === connId)?.separator || "/");
  const tab = useTabs((s) => s.tabs.find((x) => x.id === tabId));
  const { navigate, back, forward } = useTabs();
  const dir = useExplorer((s) => s.trees[connId]?.dirs[prefixId]);
  const prefs = useExplorer((s) => s.trees[connId]?.prefs);
  const loadDir = useExplorer((s) => s.loadDir);
  const sort = useSettings((s) => (s.settings?.treeSort ?? "type") as "type" | "name");
  const [filter, setFilter] = useState("");
  const scrollRef = useRef<HTMLDivElement>(null);
  const locale = currentLocale();

  useEffect(() => {
    if (!dir?.loaded && !dir?.loading) void loadDir(connId, prefixId);
    setFilter("");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connId, prefixId]);

  // aberta antes de conectar (sessão reaberta, reconexão): recarrega quando a conexão voltar
  const online = useConnections((s) => connState(s.statuses[connId]) === "connected");
  useEffect(() => {
    if (online && dir?.error) void loadDir(connId, prefixId, true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [online]);

  const pinned = useMemo(() => new Set((prefs?.pinned ?? []).map(bookmarkKey)), [prefs?.pinned]);
  const favorites = useMemo(() => new Set((prefs?.favorites ?? []).map(bookmarkKey)), [prefs?.favorites]);
  const items = useMemo(() => {
    const q = filter.trim().toLowerCase();
    const all = sortChildren(dir?.children ?? [], sort, pinned);
    return q ? all.filter((n) => n.name.toLowerCase().includes(q)) : all;
  }, [dir?.children, sort, pinned, filter]);
  const v = useVirtualizer({ count: items.length, getScrollElement: () => scrollRef.current, estimateSize: () => ROW, overscan: 15 });

  const readOnly = useConnections((s) => !!s.connections.find((c) => c.id === connId)?.readOnly);
  const go = (p: string) => navigate(tabId, p);
  const up = () => {
    const anc = ancestorPrefixes(prefixId, sep);
    if (prefixId !== ROOT_ID) go(anc[anc.length - 1] ?? ROOT_ID);
  };
  const open = (n: Node) => (n.isDir ? go(n.prefixId) : openKey(connId, n.id));

  return (
    <div className="flex h-full flex-col">
      <div className="flex shrink-0 items-center gap-1 border-b border-line px-3 py-2">
        <Button size="icon" variant="ghost" aria-label={t("dir.back")} title={`${t("dir.back")} (Alt+←)`} disabled={!tab?.back?.length} onClick={() => back(tabId)}>
          <ArrowLeft className="h-4 w-4" />
        </Button>
        <Button size="icon" variant="ghost" aria-label={t("dir.forward")} title={`${t("dir.forward")} (Alt+→)`} disabled={!tab?.forward?.length} onClick={() => forward(tabId)}>
          <ArrowRight className="h-4 w-4" />
        </Button>
        <Button size="icon" variant="ghost" aria-label={t("dir.up")} title={`${t("dir.up")} (Alt+↑)`} disabled={prefixId === ROOT_ID} onClick={up}>
          <ArrowUp className="h-4 w-4" />
        </Button>
        <div className="mx-2 min-w-0 flex-1">
          <Breadcrumb id={prefixId} sep={sep} onDir={go} isDir />
        </div>
        <div className="relative">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-faint" />
          <input
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            placeholder={t("dir.filter")}
            aria-label={t("dir.filter")}
            className="h-7 w-48 rounded-lg border border-line bg-bg/60 pr-2 pl-8 text-xs text-fg placeholder:text-faint focus:border-accent-2 focus:outline-none"
          />
        </div>
        {!readOnly && (
          <>
            <Button size="icon" variant="ghost" aria-label={t("write.newKeyHere")} title={t("write.newKeyHere")} onClick={() => createKey(connId, prefixId)}>
              <FilePlus2 className="h-4 w-4" />
            </Button>
            <Button size="icon" variant="ghost" aria-label={t("write.newPrefix")} title={t("write.newPrefix")} onClick={() => createPrefix(connId, prefixId)}>
              <FolderPlus className="h-4 w-4" />
            </Button>
          </>
        )}
        <Button size="icon" variant="ghost" aria-label={t("tree.refresh")} title={t("tree.refresh")} onClick={() => void loadDir(connId, prefixId)}>
          <RefreshCw className={cn("h-4 w-4", dir?.loading && "animate-spin")} />
        </Button>
      </div>

      <div className="grid shrink-0 grid-cols-[minmax(0,1fr)_110px_90px_110px_90px] gap-2 border-b border-line px-4 py-1.5 text-2xs font-semibold tracking-wider text-faint uppercase">
        <span>{t("dir.name")}</span>
        <span>{t("dir.type")}</span>
        <span className="text-right">{t("viewer.version")}</span>
        <span className="text-right">{t("dir.modRevision")}</span>
        <span className="text-right">{t("viewer.lease")}</span>
      </div>

      <div
        ref={scrollRef}
        className="min-h-0 flex-1 overflow-auto outline-none"
        tabIndex={0}
        onKeyDown={(e) => {
          if (e.altKey && e.key === "ArrowLeft") back(tabId);
          else if (e.altKey && e.key === "ArrowRight") forward(tabId);
          else if (e.altKey && e.key === "ArrowUp") up();
        }}
      >
        {!dir?.loaded ? (
          dir?.error ? (
            <p className="p-6 text-sm text-danger select-text">{dir.error}</p>
          ) : (
            <div className="flex flex-col gap-1.5 p-4">
              {Array.from({ length: 8 }).map((_, i) => (
                <Skeleton key={i} className="h-6" />
              ))}
            </div>
          )
        ) : items.length === 0 ? (
          <p className="p-6 text-sm text-muted">{filter ? t("dir.noMatch") : t("tree.empty")}</p>
        ) : (
          <div style={{ height: v.getTotalSize(), position: "relative" }}>
            {v.getVirtualItems().map((vi) => {
              const n = items[vi.index];
              const Icon = n.isDir ? Folder : n.binary ? FileWarning : File;
              return (
                <ContextMenu key={nodeKey(n)} items={nodeMenu(connId, n, treeIcons)}>
                  <div
                    role="row"
                    tabIndex={-1}
                    onDoubleClick={() => open(n)}
                    onKeyDown={(e) => e.key === "Enter" && open(n)}
                    className="absolute right-0 left-0 grid cursor-default grid-cols-[minmax(0,1fr)_110px_90px_110px_90px] items-center gap-2 border-b border-line/40 px-4 text-ui text-muted hover:bg-surface/70 hover:text-fg focus:bg-accent-2/15 focus:outline-none"
                    style={{ height: ROW, transform: `translateY(${vi.start}px)` }}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      <Icon className={cn("h-4 w-4 shrink-0", n.isDir ? "text-accent-2-light" : n.binary ? "text-warning" : "text-faint")} />
                      <button className="truncate text-left text-fg hover:underline" onClick={() => open(n)}>
                        {n.name === "" ? t("tree.emptyName") : n.name}
                      </button>
                      {pinned.has(nodeKey(n)) && <Pin className="h-3 w-3 shrink-0 text-accent" />}
                      {favorites.has(nodeKey(n)) && <Star className="h-3 w-3 shrink-0 fill-warning text-warning" />}
                    </span>
                    <span className="text-xs">{n.isDir ? (n.hasValue ? t("dir.dirWithValue") : t("dir.folder")) : t("dir.key")}</span>
                    <span className="text-right font-mono text-xs">{n.hasValue ? n.version.toLocaleString(locale) : ""}</span>
                    <span className="text-right font-mono text-xs">{n.hasValue ? n.modRevision.toLocaleString(locale) : ""}</span>
                    <span className="text-right font-mono text-xs">{n.lease ? n.lease.toString(16) : ""}</span>
                  </div>
                </ContextMenu>
              );
            })}
          </div>
        )}
      </div>
      <div className="flex h-8 shrink-0 items-center gap-3 border-t border-line px-4 text-xs text-muted">
        <span>{t("dir.count", { count: items.length })}{dir?.cursor ? "+" : ""}</span>
        {dir?.cursor && (
          <button className="text-accent hover:underline" onClick={() => void loadDir(connId, prefixId, true)}>
            {t("tree.loadMore")}
          </button>
        )}
      </div>
    </div>
  );
}
