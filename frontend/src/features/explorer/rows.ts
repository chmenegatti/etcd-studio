import type { Node } from "@bindings/explorer/models";

export interface DirState {
  children: Node[];
  cursor: string;
  loaded: boolean;
  loading: boolean;
  error?: string;
}

export type TreeSort = "type" | "name";

export type Row =
  | { kind: "node"; key: string; node: Node; depth: number; parent: string }
  | { kind: "more" | "loading" | "error" | "empty"; key: string; depth: number; parent: string; message?: string };

/** Identidade de um nó na árvore (pasta+chave usa a pasta). */
export function nodeKey(n: Node): string {
  return n.isDir ? `d:${n.prefixId}` : `k:${n.id}`;
}

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

/** Ordena filhos: fixadas primeiro; depois pastas primeiro ("type") ou só nome. */
export function sortChildren(children: Node[], sort: TreeSort, pinned: Set<string>): Node[] {
  return [...children].sort((a, b) => {
    const pa = pinned.has(nodeKey(a)) ? 0 : 1;
    const pb = pinned.has(nodeKey(b)) ? 0 : 1;
    if (pa !== pb) return pa - pb;
    if (sort === "type" && a.isDir !== b.isDir) return a.isDir ? -1 : 1;
    return collator.compare(a.name, b.name);
  });
}

/** Achata a árvore expandida em linhas para a lista virtualizada. */
export function buildRows(
  dirs: Record<string, DirState>,
  expanded: Record<string, boolean>,
  root: string,
  sort: TreeSort,
  pinned: Set<string>,
): Row[] {
  const rows: Row[] = [];
  const walk = (prefix: string, depth: number) => {
    const d = dirs[prefix];
    // Sem dados ainda (ou desatualizada sem filhos guardados): "carregando".
    if (!d || (!d.loaded && (d.loading || d.children.length === 0) && !d.error)) {
      rows.push({ kind: "loading", key: `loading:${prefix}`, depth, parent: prefix });
      return;
    }
    if (d.error && !d.loaded) {
      rows.push({ kind: "error", key: `error:${prefix}`, depth, parent: prefix, message: d.error });
      return;
    }
    if (d.loaded && d.children.length === 0) {
      rows.push({ kind: "empty", key: `empty:${prefix}`, depth, parent: prefix });
      return;
    }
    for (const n of sortChildren(d.children, sort, pinned)) {
      rows.push({ kind: "node", key: `${prefix}|${nodeKey(n)}`, node: n, depth, parent: prefix });
      if (n.isDir && expanded[n.prefixId]) walk(n.prefixId, depth + 1);
    }
    if (d.cursor) rows.push({ kind: d.loading ? "loading" : "more", key: `more:${prefix}`, depth, parent: prefix });
  };
  walk(root, 0);
  return rows;
}

/** Junta a página nova às já carregadas (um nome pode aparecer como chave numa página e pasta na outra). */
export function mergeChildren(prev: Node[], next: Node[]): Node[] {
  const out = [...prev];
  const byName = new Map(out.map((n, i) => [n.name, i]));
  for (const n of next) {
    const i = byName.get(n.name);
    if (i === undefined) {
      byName.set(n.name, out.length);
      out.push(n);
      continue;
    }
    const cur = out[i];
    out[i] = {
      ...cur,
      ...(n.isDir ? { isDir: true, prefixId: n.prefixId } : {}),
      ...(n.hasValue ? { hasValue: true, id: n.id, version: n.version, createRevision: n.createRevision, modRevision: n.modRevision, lease: n.lease } : {}),
    };
  }
  return out;
}
