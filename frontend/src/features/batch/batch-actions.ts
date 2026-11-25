import * as BatchService from "@bindings/service/batchservice";
import type { Source } from "@bindings/batch/models";
import type { Node } from "@bindings/explorer/models";
import { displayOf, parentPrefix, textToId } from "@/lib/keys";
import { useBatch } from "@/stores/batch";
import { useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useExplorer } from "@/stores/explorer";
import { t } from "@/stores/settings";

const sepOf = (connId: string) => useConnections.getState().connections.find((c) => c.id === connId)?.separator || "/";

/** Itens de um nó: pasta inteira (prefixo) e/ou a chave com o mesmo nome. */
export function sourcesOf(n: Node): Source[] {
  const out: Source[] = [];
  if (n.isDir) out.push({ id: n.prefixId, isDir: true });
  if (n.hasValue) out.push({ id: n.id, isDir: false });
  return out;
}

/** Nó de uma linha da árvore ("<pai>|d:<prefixo>" ou "<pai>|k:<chave>"). */
export function nodeOfRow(connId: string, rowKey: string): Node | undefined {
  const bar = rowKey.indexOf("|");
  const parent = rowKey.slice(0, bar);
  const nk = rowKey.slice(bar + 1);
  const children = useExplorer.getState().tree(connId).dirs[parent]?.children ?? [];
  return children.find((n) => (n.isDir ? `d:${n.prefixId}` : `k:${n.id}`) === nk);
}

/** Itens selecionados na árvore (sem repetir). */
export function selectedSources(connId: string): Source[] {
  const seen = new Set<string>();
  const out: Source[] = [];
  for (const rk of useExplorer.getState().tree(connId).selected) {
    const n = nodeOfRow(connId, rk);
    for (const s of n ? sourcesOf(n) : []) {
      const k = `${s.isDir}:${s.id}`;
      if (!seen.has(k)) {
        seen.add(k);
        out.push(s);
      }
    }
  }
  return out;
}

function label(items: Source[]): string {
  if (items.length === 1) return displayOf(items[0].id);
  return t("batch.items", { n: items.length });
}

/** Exclusão em lote (chaves e pastas inteiras) com Change Preview. */
export function deleteItems(connId: string, items: Source[]) {
  if (!items.length) return;
  void useBatch.getState().open({
    connId,
    title: t("batch.titleDelete", { what: label(items) }),
    build: () => BatchService.PlanDelete(connId, items),
  });
}

/** Mover para uma pasta: pergunta o destino (arrastar e soltar já traz). */
export function moveItems(connId: string, items: Source[], dstPrefixId?: string) {
  if (!items.length) return;
  const sep = sepOf(connId);
  const open = (dst: string) =>
    void useBatch.getState().open({
      connId,
      title: t("batch.titleMove", { what: label(items), dst: displayOf(dst) || sep }),
      hasOptions: true,
      build: (opts) => BatchService.PlanMove(connId, items, dst, opts),
    });
  if (dstPrefixId !== undefined) return open(dstPrefixId);
  const first = items[0];
  const parent = parentPrefix(first.id, sep);
  useDialogs.getState().askPrompt({
    title: t("batch.moveTitle"),
    label: t("batch.moveLabel", { what: label(items) }),
    initial: displayOf(parent) || sep,
    confirmLabel: t("batch.preview"),
    onSubmit: (dst) => {
      open(textToId(dst.endsWith(sep) ? dst : dst + sep));
    },
  });
}

/** Renomear chave (novo caminho) ou pasta (novo prefixo; o conteúdo acompanha). */
export function renameItem(connId: string, item: Source) {
  const sep = sepOf(connId);
  const cur = displayOf(item.id);
  useDialogs.getState().askPrompt({
    title: item.isDir ? t("batch.renameDirTitle") : t("batch.renameTitle"),
    label: t("batch.renameLabel", { what: cur }),
    initial: item.isDir ? cur.replace(new RegExp(`\\${sep}$`), "") : cur,
    confirmLabel: t("batch.preview"),
    onSubmit: (dst) => {
      if (!dst || dst === cur) return;
      void useBatch.getState().open({
        connId,
        title: t("batch.titleRename", { what: cur, dst }),
        hasOptions: true,
        build: (opts) => BatchService.PlanRename(connId, item, dst, opts),
      });
    },
  });
}
