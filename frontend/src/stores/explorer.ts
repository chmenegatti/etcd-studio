import { create } from "zustand";
import { Events } from "@wailsio/runtime";
import * as KeysService from "@bindings/service/keysservice";
import type { Node } from "@bindings/explorer/models";
import type { Bookmark, KeyPrefs } from "@bindings/store/models";
import { mergeChildren, nodeKey, type DirState } from "@/features/explorer/rows";
import { ROOT_ID, ancestorPrefixes, idToBytes, startsWith } from "@/lib/keys";
import { errorDetail, errorKey } from "@/lib/errors";
import { t } from "./settings";
import { useActivity } from "./activity";
import { useTabs } from "./tabs";

/** Teto de páginas ao recarregar uma pasta (500 filhos cada). */
const MAX_REFRESH_PAGES = 20;

export interface TreeState {
  dirs: Record<string, DirState>;
  expanded: Record<string, boolean>;
  /** Seleção: chaves de nó (nodeKey). anchor: base do Shift+clique. */
  selected: string[];
  anchor: string | null;
  prefs: KeyPrefs;
  /** Sobe a cada mudança externa numa chave (o visualizador recarrega). */
  keyVersions: Record<string, number>;
  /** Sobe quando houve mudanças demais para listar (todo visualizador recarrega). */
  epoch: number;
  /** Código de erro se a atualização automática parou (ex.: permission_denied). */
  autoRefreshError?: string;
  /**
   * Pastas criadas no app que ainda não têm chaves (o etcd não guarda pastas
   * vazias), por prefixo pai. Somem sozinhas quando a pasta real aparece.
   */
  virtualDirs: Record<string, Node[]>;
}

const emptyTree = (): TreeState => ({
  dirs: {},
  expanded: {},
  selected: [],
  anchor: null,
  prefs: { favorites: [], pinned: [] },
  keyVersions: {},
  epoch: 0,
  virtualDirs: {},
});

interface ExplorerState {
  trees: Record<string, TreeState>;
  tree: (connId: string) => TreeState;
  /** "first": primeira página; "more": próxima; "refresh": recarrega quantas páginas já estavam carregadas. */
  loadDir: (connId: string, prefixId: string, mode?: "first" | "more" | "refresh" | boolean) => Promise<void>;
  toggle: (connId: string, prefixId: string) => void;
  expand: (connId: string, prefixId: string) => Promise<void>;
  collapseAll: (connId: string) => void;
  /**
   * Recarrega pastas carregadas (todas ou as dadas). Só as visíveis (expandidas
   * na árvore ou abertas numa aba) vão ao etcd; as demais ficam marcadas como
   * desatualizadas e recarregam quando forem abertas.
   */
  refresh: (connId: string, prefixes?: string[]) => Promise<void>;
  /** Abre as pastas até mostrar o item (abrir por caminho, favoritos). */
  reveal: (connId: string, id: string, sep: string) => Promise<void>;
  select: (connId: string, keys: string[], anchor?: string | null) => void;
  loadPrefs: (connId: string) => Promise<void>;
  toggleBookmark: (connId: string, kind: "favorite" | "pinned", b: Bookmark) => Promise<void>;
  /** Cria uma pasta só na árvore (nó virtual) e a expande. */
  addVirtualDir: (connId: string, parentId: string, name: string, prefixId: string) => void;
  reset: (connId: string) => void;
}

const inflight = new Map<string, Promise<void>>();

export const useExplorer = create<ExplorerState>((set, get) => {
  const patch = (connId: string, fn: (t: TreeState) => Partial<TreeState>) =>
    set((s) => {
      const cur = s.trees[connId] ?? emptyTree();
      return { trees: { ...s.trees, [connId]: { ...cur, ...fn(cur) } } };
    });
  const patchDir = (connId: string, prefixId: string, fn: (d: DirState) => Partial<DirState>) =>
    patch(connId, (tr) => {
      const d = tr.dirs[prefixId] ?? { children: [], cursor: "", loaded: false, loading: false };
      return { dirs: { ...tr.dirs, [prefixId]: { ...d, ...fn(d) } } };
    });

  return {
    trees: {},
    tree: (connId) => get().trees[connId] ?? emptyTree(),

    loadDir: (connId, prefixId, modeArg = "first") => {
      const mode = modeArg === true ? "more" : modeArg === false ? "first" : modeArg;
      const flightKey = `${connId}|${prefixId}|${mode}`;
      const running = inflight.get(flightKey);
      if (running) return running;
      const cur = get().tree(connId).dirs[prefixId];
      const cursor = mode === "more" ? (cur?.cursor ?? "") : "";
      if (mode === "more" && !cursor) return Promise.resolve();
      // Atualizar mantém o que o usuário já tinha carregado ("carregar mais").
      const want = mode === "refresh" && cur?.loaded ? cur.children.length : 0;
      patchDir(connId, prefixId, () => ({ loading: true, error: undefined }));
      const fetchAll = async () => {
        let page = await KeysService.ListChildren(connId, prefixId, cursor);
        let kids = page.children ?? [];
        for (let i = 0; i < MAX_REFRESH_PAGES && page.cursor && kids.length < want; i++) {
          page = await KeysService.ListChildren(connId, prefixId, page.cursor);
          kids = mergeChildren(kids, page.children ?? []);
        }
        return { kids, cursor: page.cursor };
      };
      const p = fetchAll()
        .then(({ kids, cursor: next }) => {
          const virtual = (get().tree(connId).virtualDirs[prefixId] ?? []).filter((v) => !kids.some((k) => k.isDir && k.name === v.name));
          patchDir(connId, prefixId, (d) => ({
            children: mergeChildren(mode === "more" ? mergeChildren(d.children, kids) : kids, virtual),
            cursor: next,
            loaded: true,
            loading: false,
          }));
        })
        .catch((err) => {
          patchDir(connId, prefixId, () => ({ loading: false, error: `${t(errorKey(err))} — ${errorDetail(err)}` }));
        })
        .finally(() => inflight.delete(flightKey));
      inflight.set(flightKey, p);
      return p;
    },

    toggle: (connId, prefixId) => {
      const tr = get().tree(connId);
      if (tr.expanded[prefixId]) {
        patch(connId, (x) => {
          const expanded = { ...x.expanded };
          delete expanded[prefixId];
          return { expanded };
        });
      } else void get().expand(connId, prefixId);
    },

    expand: async (connId, prefixId) => {
      patch(connId, (x) => ({ expanded: { ...x.expanded, [prefixId]: true } }));
      if (!get().tree(connId).dirs[prefixId]?.loaded) await get().loadDir(connId, prefixId);
    },

    collapseAll: (connId) => patch(connId, () => ({ expanded: {} })),

    refresh: async (connId, prefixes) => {
      const tr = get().tree(connId);
      const openInTabs = new Set(
        useTabs.getState().tabs.filter((x) => x.kind === "dir" && x.connId === connId).map((x) => x.ref ?? ""),
      );
      const targets = (prefixes ?? Object.keys(tr.dirs)).filter((p) => tr.dirs[p]?.loaded || p === ROOT_ID);
      const visible = targets.filter((p) => p === ROOT_ID || tr.expanded[p] || openInTabs.has(p));
      const stale = targets.filter((p) => !visible.includes(p));
      if (stale.length)
        patch(connId, (x) => {
          const dirs = { ...x.dirs };
          for (const p of stale) if (dirs[p]) dirs[p] = { ...dirs[p], loaded: false };
          return { dirs };
        });
      await Promise.all(visible.map((p) => get().loadDir(connId, p, "refresh")));
    },

    reveal: async (connId, id, sep) => {
      for (const p of ancestorPrefixes(id, sep)) await get().expand(connId, p);
    },

    select: (connId, keys, anchor) => patch(connId, (x) => ({ selected: keys, anchor: anchor === undefined ? x.anchor : anchor })),

    loadPrefs: async (connId) => {
      try {
        const p = await KeysService.KeyPrefs(connId);
        patch(connId, () => ({ prefs: { favorites: p.favorites ?? [], pinned: p.pinned ?? [] } }));
      } catch {
        /* marcações são opcionais */
      }
    },

    toggleBookmark: async (connId, kind, b) => {
      try {
        const p = await KeysService.ToggleBookmark(connId, kind, b);
        patch(connId, () => ({ prefs: { favorites: p.favorites ?? [], pinned: p.pinned ?? [] } }));
      } catch (err) {
        useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
      }
    },

    addVirtualDir: (connId, parentId, name, prefixId) => {
      const node: Node = { name, id: "", prefixId, isDir: true, hasValue: false, binary: false, version: 0, createRevision: 0, modRevision: 0, lease: 0 };
      patch(connId, (x) => ({
        virtualDirs: { ...x.virtualDirs, [parentId]: [...(x.virtualDirs[parentId] ?? []).filter((v) => v.prefixId !== prefixId), node] },
        dirs: {
          ...x.dirs,
          ...(x.dirs[parentId] ? { [parentId]: { ...x.dirs[parentId], children: mergeChildren(x.dirs[parentId].children, [node]) } } : {}),
          [prefixId]: x.dirs[prefixId] ?? { children: [], cursor: "", loaded: true, loading: false },
        },
        expanded: { ...x.expanded, [parentId]: true, [prefixId]: true },
      }));
    },

    reset: (connId) =>
      set((s) => {
        const trees = { ...s.trees };
        delete trees[connId];
        return { trees };
      }),
  };
});

/** Marcação correspondente a um nó. */
export function bookmarkOf(n: Node, path: string): Bookmark {
  return n.isDir ? { id: n.prefixId, path, isDir: true } : { id: n.id, path, isDir: false };
}

export function bookmarkKey(b: Bookmark): string {
  return b.isDir ? `d:${b.id}` : `k:${b.id}`;
}

export function isMarked(list: Bookmark[] | null, n: Node): boolean {
  const k = nodeKey(n);
  return (list ?? []).some((b) => bookmarkKey(b) === k);
}

// Mudanças feitas fora do app: recarrega as pastas carregadas que contêm a
// chave (agrupado) e avisa visualizadores abertos.
const pendingRefresh = new Map<string, Set<string> | "all">();
let refreshTimer: ReturnType<typeof setTimeout> | undefined;

Events.On("keys:changed", (ev) => {
  const { connId, keys, overflow, error } = ev.data as { connId: string; keys: string[] | null; overflow: boolean; error?: string };
  const st = useExplorer.getState();
  const tr = st.trees[connId];
  if (!tr) return;
  if (error) {
    useExplorer.setState((s) => ({ trees: { ...s.trees, [connId]: { ...s.trees[connId], autoRefreshError: error } } }));
    useActivity.getState().notify("info", t("tree.autoUnavailable"), t(errorKey({ cause: { code: error } })));
    return;
  }
  if (overflow) {
    pendingRefresh.set(connId, "all");
  } else if (pendingRefresh.get(connId) !== "all") {
    const set = (pendingRefresh.get(connId) as Set<string> | undefined) ?? new Set<string>();
    const loaded = Object.keys(tr.dirs).filter((p) => tr.dirs[p].loaded);
    for (const k of keys ?? []) {
      const kb = idToBytes(k);
      for (const p of loaded) if (startsWith(kb, idToBytes(p))) set.add(p);
    }
    pendingRefresh.set(connId, set);
  }
  useExplorer.setState((s) => {
    const cur = s.trees[connId];
    if (!cur) return s;
    if (overflow) return { trees: { ...s.trees, [connId]: { ...cur, epoch: cur.epoch + 1 } } };
    const keyVersions = { ...cur.keyVersions };
    for (const k of keys ?? []) keyVersions[k] = (keyVersions[k] ?? 0) + 1;
    return { trees: { ...s.trees, [connId]: { ...cur, keyVersions } } };
  });
  clearTimeout(refreshTimer);
  refreshTimer = setTimeout(() => {
    for (const [c, targets] of pendingRefresh) void useExplorer.getState().refresh(c, targets === "all" ? undefined : [...targets]);
    pendingRefresh.clear();
  }, 300);
});
