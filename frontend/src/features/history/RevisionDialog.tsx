import { useEffect, useState } from "react";
import { Loader2, RotateCcw } from "lucide-react";
import * as MVCCService from "@bindings/service/mvccservice";
import type { SideValue, ValueCompare } from "@bindings/service/models";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Segmented } from "@/components/ui/segmented";
import { errorCode, errorDetail, errorKey } from "@/lib/errors";
import { formatBytes } from "@/lib/format";
import { useActivity } from "@/stores/activity";
import { useOperations } from "@/stores/operations";
import { currentLocale, useT } from "@/stores/settings";
import { DiffView } from "@/features/editor/DiffView";
import { editFormatOf } from "@/features/editor/codemirror";
import { StructuralView } from "@/features/envdiff/DiffTab";

export interface RevisionRequest {
  connId: string;
  keyId: string;
  /** Revisão da esquerda (0 = valor atual). */
  a: number;
  /** Revisão da direita. */
  b: number;
  /** Restaurar b (só quando a = atual e a conexão aceita escrita). */
  canRestore: boolean;
  /** b tem os mesmos bytes da atual (pela linha do tempo): nada a restaurar. */
  sameAsCurrent?: boolean;
  env: string;
  connName: string;
}

/**
 * Compara a chave em duas revisões (texto lado a lado ou estrutural) e, se
 * pedido, restaura a versão da direita. A restauração compara com a revisão
 * atual mostrada aqui: se a chave mudou depois, vira conflito.
 */
export function RevisionDialog({ req, onClose, onRestored }: { req: RevisionRequest; onClose: () => void; onRestored: () => void }) {
  const t = useT();
  const locale = currentLocale();
  const [cmp, setCmp] = useState<ValueCompare | null>(null);
  const [view, setView] = useState<"text" | "structural">("text");
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [reload, setReload] = useState(0);
  const notify = useActivity((s) => s.notify);

  useEffect(() => {
    let alive = true;
    setCmp(null);
    MVCCService.CompareRevisions(req.connId, req.keyId, req.a, req.b)
      .then((c) => alive && setCmp(c))
      .catch((err) => {
        notify("error", t(errorKey(err)), errorDetail(err));
        onClose();
      });
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [req, reload]);

  const [va, vb] = cmp?.values ?? [];
  const label = (rev: number, v?: SideValue) =>
    rev === 0 ? (v?.present ? t("mvcc.currentRev", { rev: v.modRevision }) : t("mvcc.currentMissing")) : t("mvcc.atRev", { rev });
  const shown = (v?: SideValue) =>
    !v?.present ? "" : v.binary ? t("mvcc.binaryValue", { size: formatBytes(v.size, locale) }) : v.text;
  const prod = req.env === "prod";
  const same = !!va && !!vb && va.present && vb.present && !va.binary && !vb.binary && va.text === vb.text && !va.truncated;
  const restorable = req.canRestore && req.a === 0 && !!vb?.present && !same && !req.sameAsCurrent;
  const st = cmp?.structural?.[1];

  const restore = async () => {
    if (!va || !vb) return;
    setBusy(true);
    try {
      const res = await MVCCService.Revert(req.connId, req.keyId, req.b, va.present ? va.modRevision : 0, prod ? typed : "");
      if (!res.ok) {
        // Mudou depois desta comparação: mostra a comparação de novo com o valor atual.
        notify("error", t("mvcc.restoreConflict"), res.conflict?.deleted ? t("mvcc.restoreConflictDeleted") : t("mvcc.restoreConflictRev", { rev: res.conflict?.current?.modRevision ?? 0 }));
        setReload((r) => r + 1);
        return;
      }
      useOperations.getState().bump();
      notify("success", t("mvcc.restored", { rev: req.b }), t("editor.savedRev", { rev: res.modRevision }));
      onRestored();
      onClose();
    } catch (err) {
      notify("error", t(errorKey(err)), errorCode(err) === "confirmation_required" ? t("mvcc.typeName", { name: req.connName }) : errorDetail(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={req.a === 0 ? t("mvcc.versionTitle", { rev: req.b }) : t("mvcc.compareTitle", { a: req.a, b: req.b })}
      description={restorable ? t("mvcc.restoreHint") : undefined}
      closeLabel={t("common.close")}
      className="h-[min(760px,88vh)] w-[min(1200px,94vw)]"
      footer={
        <>
          {restorable && prod && (
            <input
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              placeholder={t("mvcc.typeName", { name: req.connName })}
              aria-label={t("mvcc.typeName", { name: req.connName })}
              className="h-8 w-72 rounded-lg border border-danger/60 bg-bg/60 px-3 text-ui text-fg placeholder:text-faint focus:outline-none"
            />
          )}
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>{t("common.close")}</Button>
          {restorable && (
            <Button variant={prod ? "danger" : "selected"} disabled={busy || (prod && typed !== req.connName)} onClick={() => void restore()}>
              {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <RotateCcw className="h-4 w-4" />}
              {t("mvcc.restore", { rev: req.b })}
            </Button>
          )}
        </>
      }
    >
      <div className="flex h-full min-h-[50vh] flex-col gap-3">
        <div className="flex items-center gap-3">
          <Segmented
            label={t("mvcc.view")}
            value={view}
            onChange={setView}
            options={[
              { value: "text", label: t("mvcc.viewText") },
              { value: "structural", label: t("mvcc.viewStructural") },
            ]}
          />
          {(same || req.sameAsCurrent) && <span className="text-xs text-muted">{t("mvcc.same")}</span>}
          {(va?.truncated || vb?.truncated) && <span className="text-xs text-warning">{t("mvcc.truncated")}</span>}
        </div>
        {!cmp ? (
          <div className="grid flex-1 place-items-center">
            <Loader2 className="h-5 w-5 animate-spin text-muted" />
          </div>
        ) : view === "text" ? (
          <DiffView
            a={shown(va)}
            b={shown(vb)}
            aLabel={label(req.a, va)}
            bLabel={label(req.b, vb)}
            format={editFormatOf((vb?.present ? vb.format : va?.format) || "text")}
            className="flex-1"
          />
        ) : st ? (
          <StructuralView changes={st.changes ?? []} ok={st.ok} truncated={st.truncated} formattingOnly={!!va?.present && !!vb?.present && (va.text !== vb.text || va.size !== vb.size)} scopes={[]} labels={[label(req.a, va), label(req.b, vb)]} />
        ) : null}
      </div>
    </Dialog>
  );
}
