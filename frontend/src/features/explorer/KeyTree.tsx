import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import {
  ArrowDownAZ, BookText, ChevronRight, Copy, File, FilePlus2, FileWarning, Folder, FolderOpen, FolderTree, ListCollapse, Pin, Plug,
  FolderInput, RefreshCw, Search, Star, Timer, TimerOff, Trash2, Upload,
} from "lucide-react";
import * as KeysService from "@bindings/service/keysservice";
import { Button } from "@/components/ui/button";
import { ContextMenu } from "@/components/ui/menu";
import { useKeyDocs } from "@/stores/keydocs";
import type { KeyDocSummary } from "@bindings/service/models";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";
import { ROOT_ID, ancestorPrefixes, displayOf, idToBytes, parentPrefix, startsWith } from "@/lib/keys";
import { errorDetail, errorKey } from "@/lib/errors";
import { connState, useConnections } from "@/stores/connections";
import { bookmarkKey, useExplorer } from "@/stores/explorer";
import { useActivity } from "@/stores/activity";
import { useSettings, useT } from "@/stores/settings";
import { buildRows, nodeKey, type Row } from "./rows";
import { copyText, nodeMenu, nodePath, openDir, openKey, selectionMenu } from "./actions";
import { createKey, deleteKey } from "./write-actions";
import { useImportDialog } from "@/features/transfer/transfer-actions";
import { deleteItems, moveItems, renameItem, selectedSources, sourcesOf } from "@/features/batch/batch-actions";
import type { Source } from "@bindings/batch/models";
import type { MenuItem } from "@/components/ui/menu";
import { treeIcons } from "./icons";
import { TreeFindResults, useTreeFind } from "./TreeFind";
import type { Result } from "@bindings/search/models";

const ROW = 26;

/** Árvore de chaves da conexão ativa (barra lateral). */
export function KeyTree() {
  const t = useT();
  const conn = useConnections((s) => s.connections.find((c) => c.id === s.activeId));
  const state = useConnections((s) => connState(s.activeId ? s.statuses[s.activeId] : undefined));
  const connect = useConnections((s) => s.connect);
  if (!conn) return <Placeholder text={t("tree.noConnection")} />;
  if (state !== "connected" && state !== "reconnecting")
    return (
      <Placeholder text={t("tree.notConnected", { name: conn.name })}>
        <Button size="sm" variant="selected" onClick={() => void connect(conn.id).catch(() => {})}>
          <Plug className="h-3.5 w-3.5" />
          {t("conn.connect")}
        </Button>
      </Placeholder>
    );
  return <Tree key={conn.id} connId={conn.id} name={conn.name} sep={conn.separator || "/"} />;
}

function Placeholder({ text, children }: { text: string; children?: React.ReactNode }) {
  return (
    <div className="flex h-full flex-col items-center justify-center gap-3 px-6 text-center text-xs text-muted">
      <FolderTree className="h-5 w-5 text-faint" />
      <p>{text}</p>
      {children}
    </div>
  );
}

function Tree({ connId, name, sep }: { connId: string; name: string; sep: string }) {
  const t = useT();
  const ex = useExplorer();
  const tree = useExplorer((s) => s.trees[connId]);
  const autoRefresh = useSettings((s) => s.settings?.autoRefresh ?? true);
  const sort = useSettings((s) => (s.settings?.treeSort ?? "type") as "type" | "name");
  const update = useSettings((s) => s.update);
  const notify = useActivity((s) => s.notify);
  const scrollRef = useRef<HTMLDivElement>(null);
  const [path, setPath] = useState("");
  const find = useTreeFind(connId, path);
  const [findCursor, setFindCursor] = useState(0);
  const filtering = path.trim() !== "";
  useEffect(() => setFindCursor(0), [find.results]);
  const [showFav, setShowFav] = useState(true);
  const readOnly = useConnections((s) => !!s.connections.find((c) => c.id === connId)?.readOnly);
  /** Pasta onde criar: a selecionada, a pasta da chave selecionada, ou a raiz. */
  const selectedPrefix = () => {
    const sel = useExplorer.getState().tree(connId).selected;
    if (sel.length !== 1) return ROOT_ID;
    // chave de linha: "<prefixo pai>|d:<prefixo>" ou "<prefixo pai>|k:<chave>"
    const nk = sel[0].slice(sel[0].indexOf("|") + 1);
    const [kind, id] = [nk.slice(0, 2), nk.slice(2)];
    return kind === "d:" ? id : parentPrefix(id, sep);
  };

  useEffect(() => {
    // Montar de novo (ex.: reconectou) recarrega o que estava aberto.
    if (useExplorer.getState().tree(connId).dirs[ROOT_ID]?.loaded) void ex.refresh(connId);
    else void ex.expand(connId, ROOT_ID);
    void ex.loadPrefs(connId);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connId]);

  useEffect(() => {
    KeysService.SetAutoRefresh(connId, autoRefresh).catch(() => {});
  }, [connId, autoRefresh]);

  const pinned = useMemo(() => new Set((tree?.prefs.pinned ?? []).map(bookmarkKey)), [tree?.prefs.pinned]);
  // documentação local (E16): marcador na linha com o resumo
  const docs = useKeyDocs((s) => s.byConn[connId]);
  useEffect(() => {
    void useKeyDocs.getState().load(connId).catch(() => {});
  }, [connId]);
  const favorites = useMemo(() => new Set((tree?.prefs.favorites ?? []).map(bookmarkKey)), [tree?.prefs.favorites]);
  // Só pastas, expansão, ordenação e fixadas mudam as linhas — seleção e
  // versões de chave não remontam a árvore.
  const dirs = tree?.dirs;
  const expandedMap = tree?.expanded;
  const rows = useMemo(
    () => (dirs && expandedMap ? buildRows(dirs, expandedMap, ROOT_ID, sort, pinned) : []),
    [dirs, expandedMap, sort, pinned],
  );
  const selected = useMemo(() => new Set(tree?.selected ?? []), [tree?.selected]);

  const v = useVirtualizer({ count: rows.length, getScrollElement: () => scrollRef.current, estimateSize: () => ROW, overscan: 12 });

  // Pastas visíveis marcadas como desatualizadas (mudaram enquanto estavam
  // escondidas) recarregam quando reaparecem.
  useEffect(() => {
    if (!dirs || !expandedMap) return;
    for (const r of rows) {
      if (r.kind !== "node" || !r.node.isDir || !expandedMap[r.node.prefixId]) continue;
      const d = dirs[r.node.prefixId];
      if (d && !d.loaded && !d.loading && !d.error) void ex.loadDir(connId, r.node.prefixId, "refresh");
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rows]);

  // Rola até a linha em foco quando ela muda por fora (abrir por caminho, favoritos).
  useEffect(() => {
    const idx = rows.findIndex((r) => r.key === tree?.anchor);
    if (idx >= 0) v.scrollToIndex(idx, { align: "center" });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tree?.anchor, rows.length]);

  /** Revela e seleciona um item (chave ou pasta) na árvore. */
  const revealAndSelect = async (id: string, isDir: boolean) => {
    await ex.reveal(connId, id, sep);
    const anc = ancestorPrefixes(id, sep);
    const rowKey = `${anc[anc.length - 1] ?? ROOT_ID}|${isDir ? "d" : "k"}:${id}`;
    ex.select(connId, [rowKey], rowKey);
  };

  const nodeRows = rows.filter((r): r is Extract<Row, { kind: "node" }> => r.kind === "node");
  const focusIndex = nodeRows.findIndex((r) => r.key === tree?.anchor);

  const activate = (r: Extract<Row, { kind: "node" }>) => {
    if (r.node.isDir) ex.toggle(connId, r.node.prefixId);
    if (r.node.hasValue && !r.node.isDir) openKey(connId, r.node.id);
  };

  const onRowClick = (e: React.MouseEvent, r: Extract<Row, { kind: "node" }>) => {
    // Estado atual do store, não o da última renderização: cliques rápidos
    // seguidos não podem perder seleção.
    const cur = useExplorer.getState().tree(connId);
    if (e.ctrlKey || e.metaKey) {
      const next = new Set(cur.selected);
      if (next.has(r.key)) next.delete(r.key);
      else next.add(r.key);
      ex.select(connId, [...next], r.key);
      return;
    }
    if (e.shiftKey && cur.anchor) {
      const a = nodeRows.findIndex((x) => x.key === cur.anchor);
      const b = nodeRows.findIndex((x) => x.key === r.key);
      if (a >= 0 && b >= 0) {
        const [lo, hi] = a < b ? [a, b] : [b, a];
        ex.select(connId, nodeRows.slice(lo, hi + 1).map((x) => x.key), cur.anchor);
        return;
      }
    }
    ex.select(connId, [r.key], r.key);
    activate(r);
  };

  /** Vários itens selecionados e clique numa linha da seleção: menu do lote. */
  const menuFor = (r: Extract<Row, { kind: "node" }>) => {
    const cur = useExplorer.getState().tree(connId).selected;
    if (cur.length > 1 && cur.includes(r.key)) {
      const paths = nodeRows.filter((x) => cur.includes(x.key)).map((x) => nodePath(x.node));
      return selectionMenu(connId, selectedSources(connId), paths, treeIcons);
    }
    return nodeMenu(connId, r.node, treeIcons);
  };

  const dragging = useRef<Source[] | null>(null);
  const [dropOn, setDropOn] = useState<string | null>(null);
  const canDrop = (r: Extract<Row, { kind: "node" }>) => {
    const items = dragging.current;
    if (!items || !r.node.isDir) return false;
    const target = idToBytes(r.node.prefixId);
    // Pasta para dentro dela mesma (ou de uma subpasta) não.
    return !items.some((s) => s.isDir && startsWith(target, idToBytes(s.id)));
  };
  const dnd: DnD = {
    start: (e, r) => {
      const cur = useExplorer.getState().tree(connId).selected;
      dragging.current = cur.length > 1 && cur.includes(r.key) ? selectedSources(connId) : sourcesOf(r.node);
      e.dataTransfer.effectAllowed = "move";
      e.dataTransfer.setData("text/plain", nodePath(r.node));
    },
    over: (e, r) => {
      if (!canDrop(r)) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = "move";
      if (dropOn !== r.node.prefixId) setDropOn(r.node.prefixId);
    },
    leave: (r) => {
      if (dropOn === r.node.prefixId) setDropOn(null);
    },
    drop: (e, r) => {
      e.preventDefault();
      const items = dragging.current;
      dragging.current = null;
      setDropOn(null);
      if (items && canDropItems(items, r)) moveItems(connId, items, r.node.prefixId);
    },
    end: () => {
      dragging.current = null;
      setDropOn(null);
    },
  };
  const canDropItems = (items: Source[], r: Extract<Row, { kind: "node" }>) => {
    const target = idToBytes(r.node.prefixId);
    return r.node.isDir && !items.some((s) => s.isDir && startsWith(target, idToBytes(s.id)));
  };

  const move = (to: number) => {
    const r = nodeRows[Math.max(0, Math.min(nodeRows.length - 1, to))];
    if (!r) return;
    ex.select(connId, [r.key], r.key);
    v.scrollToIndex(rows.indexOf(r), { align: "auto" });
  };

  const onKey = (e: KeyboardEvent) => {
    const cur = nodeRows[focusIndex];
    switch (e.key) {
      case "ArrowDown":
        e.preventDefault();
        move(focusIndex + 1);
        break;
      case "ArrowUp":
        e.preventDefault();
        move(focusIndex - 1);
        break;
      case "Home":
        e.preventDefault();
        move(0);
        break;
      case "End":
        e.preventDefault();
        move(nodeRows.length - 1);
        break;
      case "ArrowRight":
        if (cur?.node.isDir && !tree?.expanded[cur.node.prefixId]) void ex.expand(connId, cur.node.prefixId);
        else move(focusIndex + 1);
        break;
      case "ArrowLeft":
        if (cur?.node.isDir && tree?.expanded[cur.node.prefixId]) ex.toggle(connId, cur.node.prefixId);
        else if (cur) {
          const parent = nodeRows.find((x) => x.node.isDir && x.node.prefixId === cur.parent);
          if (parent) move(nodeRows.indexOf(parent));
        }
        break;
      case "Enter":
        if (cur) {
          if (cur.node.hasValue) openKey(connId, cur.node.id);
          else activate(cur);
        }
        break;
      case "Delete":
        if (!readOnly && selected.size) {
          e.preventDefault();
          const sel = nodeRows.filter((r) => selected.has(r.key));
          // Uma chave só: exclusão simples com confirmação; pastas ou várias: lote com prévia.
          if (sel.length === 1 && !sel[0].node.isDir) deleteKey(connId, sel[0].node.id);
          else deleteItems(connId, selectedSources(connId));
        }
        break;
      case "F2":
        if (!readOnly && cur && selected.size <= 1) {
          e.preventDefault();
          renameItem(connId, cur.node.isDir ? { id: cur.node.prefixId, isDir: true } : { id: cur.node.id, isDir: false });
        }
        break;
      case "c":
        if ((e.ctrlKey || e.metaKey) && selected.size) {
          e.preventDefault();
          void copyText(nodeRows.filter((r) => selected.has(r.key)).map((r) => nodePath(r.node)).join("\n"));
        }
        break;
    }
  };

  /** Abre um resultado da busca no campo (o texto fica, para abrir outros). */
  const openFound = (r: Result) => {
    openKey(connId, r.keyId);
    void revealAndSelect(r.keyId, false);
  };

  /**
   * Enter no campo: com resultados, abre o selecionado; sem resultados, o
   * texto é um caminho (abre a chave ou a pasta, como antes).
   */
  const onFindSubmit = () => {
    const r = find.text === path.trim() ? find.results[findCursor] : undefined;
    if (r) openFound(r);
    else void openPath();
  };

  const onFindKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Escape" && path) {
      e.preventDefault();
      setPath("");
    } else if ((e.key === "ArrowDown" || e.key === "ArrowUp") && find.results.length > 0) {
      e.preventDefault();
      const n = find.results.length;
      setFindCursor((c) => (c + (e.key === "ArrowDown" ? 1 : n - 1)) % n);
    }
  };

  const openPath = async () => {
    const p = path.trim();
    if (!p) return;
    try {
      const info = await KeysService.ResolvePath(connId, p);
      if (info.exists) {
        await revealAndSelect(info.id, false);
        openKey(connId, info.id);
      } else {
        await revealAndSelect(info.prefixId, true);
        await ex.expand(connId, info.prefixId);
        openDir(connId, info.prefixId);
      }
      setPath("");
    } catch (err) {
      notify("error", t(errorKey(err)), errorDetail(err));
    }
  };

  const favs = tree?.prefs.favorites ?? [];

  return (
    <div className="flex h-full flex-col">
      <div className="flex h-8 shrink-0 items-center gap-0.5 pr-1.5 pl-3">
        <span className="min-w-0 flex-1 truncate text-2xs font-semibold tracking-wider text-faint uppercase" title={name}>
          {t("tree.title")}
        </span>
        {!readOnly && (
          <>
            <Button variant="ghost" size="icon" title={t("write.newKey")} aria-label={t("write.newKey")} onClick={() => createKey(connId, selectedPrefix())}>
              <FilePlus2 className="h-3.5 w-3.5" />
            </Button>
            <Button variant="ghost" size="icon" title={t("transfer.importTitle")} aria-label={t("transfer.importTitle")}
              onClick={() => useImportDialog.getState().open(connId, displayOf(selectedPrefix()))}>
              <Upload className="h-3.5 w-3.5" />
            </Button>
          </>
        )}
        <Button variant="ghost" size="icon" title={t("tree.openRoot")} aria-label={t("tree.openRoot")} onClick={() => openDir(connId, ROOT_ID)}>
          <FolderOpen className="h-3.5 w-3.5" />
        </Button>
        <Button
          variant="ghost"
          size="icon"
          title={sort === "type" ? t("tree.sortType") : t("tree.sortName")}
          aria-label={t("tree.sort")}
          onClick={() => update({ treeSort: sort === "type" ? "name" : "type" }, { quiet: true })}
        >
          {sort === "type" ? <FolderTree className="h-3.5 w-3.5" /> : <ArrowDownAZ className="h-3.5 w-3.5" />}
        </Button>
        <Button
          variant="ghost"
          size="icon"
          title={tree?.autoRefreshError ? `${t("tree.autoUnavailable")} — ${t(errorKey({ cause: { code: tree.autoRefreshError } }))}` : autoRefresh ? t("tree.autoOn") : t("tree.autoOff")}
          aria-label={t("tree.auto")}
          aria-pressed={autoRefresh}
          onClick={() => update({ autoRefresh: !autoRefresh }, { quiet: true })}
          className={tree?.autoRefreshError ? "text-warning" : autoRefresh ? "text-accent" : undefined}
        >
          {autoRefresh && !tree?.autoRefreshError ? <Timer className="h-3.5 w-3.5" /> : <TimerOff className="h-3.5 w-3.5" />}
        </Button>
        <Button variant="ghost" size="icon" title={t("tree.collapseAll")} aria-label={t("tree.collapseAll")} onClick={() => ex.collapseAll(connId)}>
          <ListCollapse className="h-3.5 w-3.5" />
        </Button>
        <Button variant="ghost" size="icon" title={t("tree.refreshAll")} aria-label={t("tree.refreshAll")} onClick={() => void ex.refresh(connId)}>
          <RefreshCw className="h-3.5 w-3.5" />
        </Button>
      </div>

      <form className="px-2 pb-2" onSubmit={(e) => { e.preventDefault(); onFindSubmit(); }}>
        <div className="relative">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-faint" />
          <input
            id="open-path"
            value={path}
            onChange={(e) => setPath(e.target.value)}
            onKeyDown={onFindKey}
            role="combobox"
            aria-expanded={filtering}
            aria-activedescendant={filtering && find.results.length > 0 ? `tree-find-${findCursor}` : undefined}
            placeholder={t("tree.openPath")}
            aria-label={t("tree.openPath")}
            spellCheck={false}
            className="h-7 w-full rounded-lg border border-line bg-bg/60 pr-2 pl-8 font-mono text-xs text-fg placeholder:font-sans placeholder:text-faint focus:border-accent-2 focus:outline-none"
          />
        </div>
      </form>

      {filtering && <TreeFindResults find={find} cursor={findCursor} onOpen={openFound} onHover={setFindCursor} />}

      {!filtering && favs.length > 0 && (
        <div className="shrink-0 border-b border-line pb-1">
          <button onClick={() => setShowFav((x) => !x)} className="flex w-full items-center gap-1 px-2 py-1 text-2xs font-semibold tracking-wide text-faint uppercase hover:text-muted">
            <ChevronRight className={cn("h-3 w-3 transition-ui", showFav && "rotate-90")} />
            <Star className="h-3 w-3 fill-warning text-warning" />
            {t("tree.favorites")}
            <span className="ml-auto font-normal">{favs.length}</span>
          </button>
          {showFav && (
            <ul className="max-h-36 overflow-auto">
              {favs.map((b) => (
                <li key={bookmarkKey(b)}>
                  <button
                    onClick={async () => {
                      if (b.isDir) {
                        await revealAndSelect(b.id, true);
                        await ex.expand(connId, b.id);
                        openDir(connId, b.id);
                      } else {
                        openKey(connId, b.id);
                        void revealAndSelect(b.id, false);
                      }
                    }}
                    className="flex h-6 w-full items-center gap-1.5 px-6 text-left font-mono text-xs text-muted hover:bg-surface/70 hover:text-fg"
                    title={b.path}
                  >
                    {b.isDir ? <Folder className="h-3.5 w-3.5 shrink-0 text-accent-2-light" /> : <File className="h-3.5 w-3.5 shrink-0 text-faint" />}
                    <span className="truncate">{b.path}</span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}

      <div
        ref={scrollRef}
        tabIndex={0}
        hidden={filtering}
        role="tree"
        aria-label={t("tree.title")}
        aria-multiselectable
        onKeyDown={onKey}
        className="min-h-0 flex-1 overflow-auto pb-2 outline-none focus-visible:shadow-[inset_0_0_0_1px_var(--accent-2)]"
      >
        {!tree?.dirs[ROOT_ID]?.loaded && !tree?.dirs[ROOT_ID]?.error ? (
          <div className="flex flex-col gap-1.5 px-3 pt-1">
            {Array.from({ length: 6 }).map((_, i) => (
              <Skeleton key={i} className="h-5" />
            ))}
          </div>
        ) : (
          <div style={{ height: v.getTotalSize(), position: "relative" }}>
            {v.getVirtualItems().map((vi) => {
              const r = rows[vi.index];
              return (
                <div key={r.key} style={{ position: "absolute", top: 0, left: 0, right: 0, height: ROW, transform: `translateY(${vi.start}px)` }}>
                  {r.kind === "node" ? (
                    <NodeRow
                      connId={connId}
                      row={r}
                      expanded={!!tree?.expanded[r.node.prefixId]}
                      selected={selected.has(r.key)}
                      pinned={pinned.has(nodeKey(r.node))}
                      favorite={favorites.has(nodeKey(r.node))}
                      doc={docs?.[r.node.id] ?? (r.node.isDir ? docs?.[r.node.prefixId] : undefined)}
                      onClick={onRowClick}
                      menu={() => menuFor(r)}
                      dnd={readOnly ? undefined : dnd}
                      dropTarget={dropOn === r.node.prefixId && r.node.isDir}
                    />
                  ) : (
                    <AuxRow row={r} onMore={() => void ex.loadDir(connId, r.parent, true)} onRetry={() => void ex.loadDir(connId, r.parent)} />
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>

      {selected.size > 1 && (
        <div className="flex h-8 shrink-0 items-center gap-2 border-t border-line px-3 text-xs text-muted">
          {t("tree.selected", { count: selected.size })}
          <div className="flex-1" />
          <Button size="sm" variant="ghost" onClick={() => void copyText(nodeRows.filter((r) => selected.has(r.key)).map((r) => nodePath(r.node)).join("\n"))}>
            <Copy className="h-3.5 w-3.5" />
            {t("tree.copyPaths")}
          </Button>
          {!readOnly && (
            <>
              <Button size="icon" variant="ghost" aria-label={t("batch.moveN", { n: selected.size })} title={t("batch.moveN", { n: selected.size })}
                onClick={() => moveItems(connId, selectedSources(connId))}>
                <FolderInput className="h-3.5 w-3.5" />
              </Button>
              <Button size="icon" variant="ghost" aria-label={t("batch.deleteN", { n: selected.size })} title={t("batch.deleteN", { n: selected.size })}
                onClick={() => deleteItems(connId, selectedSources(connId))}>
                <Trash2 className="h-3.5 w-3.5 text-danger" />
              </Button>
            </>
          )}
        </div>
      )}
    </div>
  );
}

function NodeRow({ connId, row, expanded, selected, pinned, favorite, doc, onClick, menu, dnd, dropTarget }: {
  connId: string;
  row: Extract<Row, { kind: "node" }>;
  expanded: boolean;
  selected: boolean;
  pinned: boolean;
  favorite: boolean;
  doc?: KeyDocSummary;
  onClick: (e: React.MouseEvent, r: Extract<Row, { kind: "node" }>) => void;
  menu: () => MenuItem[];
  dnd?: DnD;
  dropTarget: boolean;
}) {
  const t = useT();
  const n = row.node;
  const Icon = n.isDir ? (expanded ? FolderOpen : Folder) : n.binary ? FileWarning : File;
  return (
    <ContextMenu items={menu()}>
      <div
        draggable={!!dnd}
        onDragStart={dnd ? (e) => dnd.start(e, row) : undefined}
        onDragOver={dnd ? (e) => dnd.over(e, row) : undefined}
        onDragLeave={dnd ? () => dnd.leave(row) : undefined}
        onDrop={dnd ? (e) => dnd.drop(e, row) : undefined}
        onDragEnd={dnd ? () => dnd.end() : undefined}
        role="treeitem"
        aria-selected={selected}
        aria-expanded={n.isDir ? expanded : undefined}
        onClick={(e) => onClick(e, row)}
        onDoubleClick={() => (n.isDir ? openDir(connId, n.prefixId) : undefined)}
        title={displayOf(n.isDir ? n.prefixId : n.id)}
        className={cn(
          "mx-1 flex h-full cursor-default items-center gap-1 rounded-md pr-2 text-ui transition-ui",
          selected ? "bg-accent-2/20 text-fg" : "text-muted hover:bg-surface/70 hover:text-fg",
          dropTarget && "bg-accent/20 text-fg ring-1 ring-accent",
        )}
        style={{ paddingLeft: 6 + row.depth * 14 }}
      >
        <ChevronRight className={cn("h-3.5 w-3.5 shrink-0 text-faint transition-ui", !n.isDir && "invisible", expanded && "rotate-90")} />
        <Icon className={cn("h-3.5 w-3.5 shrink-0", n.isDir ? "text-accent-2-light" : n.binary ? "text-warning" : "text-faint")} />
        <span className={cn("min-w-0 flex-1 truncate", n.name === "" && "italic text-faint")}>{n.name === "" ? t("tree.emptyName") : n.name}</span>
        {n.isDir && n.hasValue && <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-accent" title={t("tree.dirHasValue")} />}
        {pinned && <Pin className="h-3 w-3 shrink-0 text-accent" aria-label={t("tree.pinned")} />}
        {favorite && <Star className="h-3 w-3 shrink-0 fill-warning text-warning" aria-label={t("tree.favorite")} />}
        {doc && (
          <span title={[doc.summary, doc.owner && `${t("doc.owner")}: ${doc.owner}`, (doc.tags ?? []).join(", ")].filter(Boolean).join("\n") || t("doc.title")} data-doc-marker>
            <BookText className="h-3 w-3 shrink-0 text-accent-2-light" aria-label={t("doc.title")} />
          </span>
        )}
      </div>
    </ContextMenu>
  );
}

/** Arrastar e soltar: linhas arrastam (a seleção inteira, se a linha fizer parte dela); pastas recebem. */
interface DnD {
  start: (e: React.DragEvent, r: Extract<Row, { kind: "node" }>) => void;
  over: (e: React.DragEvent, r: Extract<Row, { kind: "node" }>) => void;
  leave: (r: Extract<Row, { kind: "node" }>) => void;
  drop: (e: React.DragEvent, r: Extract<Row, { kind: "node" }>) => void;
  end: () => void;
}

function AuxRow({ row, onMore, onRetry }: { row: Row; onMore: () => void; onRetry: () => void }) {
  const t = useT();
  const pad = { paddingLeft: 26 + row.depth * 14 };
  if (row.kind === "loading") return <div className="flex h-full items-center text-xs text-faint" style={pad}><Skeleton className="h-3 w-24" /></div>;
  if (row.kind === "empty") return <div className="flex h-full items-center text-xs text-faint italic" style={pad}>{t("tree.empty")}</div>;
  if (row.kind === "more")
    return (
      <button className="flex h-full items-center text-xs text-accent hover:underline" style={pad} onClick={onMore}>
        {t("tree.loadMore")}
      </button>
    );
  return (
    <button className="flex h-full w-full items-center truncate text-xs text-danger" style={pad} onClick={onRetry} title={row.kind === "error" ? row.message : undefined}>
      {t("tree.loadFailed")}
    </button>
  );
}
