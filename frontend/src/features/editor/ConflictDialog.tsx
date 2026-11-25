import { useState } from "react";
import { AlertTriangle, Loader2 } from "lucide-react";
import type { Conflict } from "@bindings/explorer/models";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Segmented } from "@/components/ui/segmented";
import { errorDetail, errorKey } from "@/lib/errors";
import { useActivity } from "@/stores/activity";
import { useT } from "@/stores/settings";
import { DiffView } from "./DiffView";
import type { EditFormat } from "./codemirror";

type Pair = "mine-server" | "orig-mine" | "orig-server";

interface Props {
  original: string;
  originalRev: number;
  mine: string;
  conflict: Conflict;
  format: EditFormat;
  /** Grava o texto sobre o valor atual do servidor (nova comparação). */
  onOverwrite: () => Promise<void>;
  /** Descarta o texto e carrega o valor atual. */
  onReload: () => void;
  onCopyMine: () => void;
  onClose: () => void;
}

/** Conflito ao salvar: diff de três vias (original carregado, seu texto, servidor). */
export function ConflictDialog({ original, originalRev, mine, conflict, format, onOverwrite, onReload, onCopyMine, onClose }: Props) {
  const t = useT();
  const [pair, setPair] = useState<Pair>("mine-server");
  const [busy, setBusy] = useState(false);
  const server = conflict.current?.text ?? "";
  const serverLabel = conflict.deleted
    ? t("conflict.serverDeleted")
    : t("conflict.server", { rev: conflict.current?.modRevision ?? 0 });
  const origLabel = t("conflict.original", { rev: originalRev });
  const mineLabel = t("conflict.mine");
  const sides: Record<Pair, [string, string, string, string]> = {
    "mine-server": [mine, server, mineLabel, serverLabel],
    "orig-mine": [original, mine, origLabel, mineLabel],
    "orig-server": [original, server, origLabel, serverLabel],
  };
  const [a, b, al, bl] = sides[pair];
  const overwrite = async () => {
    setBusy(true);
    try {
      await onOverwrite();
    } catch (err) {
      useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={t("conflict.title")}
      closeLabel={t("common.close")}
      className="h-[min(780px,90vh)] w-[min(1200px,94vw)]"
      footer={
        <>
          <Button variant="ghost" onClick={onCopyMine}>{t("conflict.copyMine")}</Button>
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>{t("conflict.keepEditing")}</Button>
          <Button onClick={onReload}>{t("conflict.reload")}</Button>
          <Button variant="danger" onClick={() => void overwrite()} disabled={busy}>
            {busy && <Loader2 className="h-4 w-4 animate-spin" />}
            {conflict.deleted ? t("conflict.recreate") : t("conflict.overwrite")}
          </Button>
        </>
      }
    >
      <div className="flex h-full min-h-[50vh] flex-col gap-3">
        <p className="flex items-start gap-2 text-sm text-warning">
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
          {conflict.deleted ? t("conflict.explainDeleted") : t("conflict.explain", { rev: conflict.current?.modRevision ?? 0 })}
        </p>
        <Segmented<Pair>
          label={t("conflict.compare")}
          value={pair}
          onChange={setPair}
          options={[
            { value: "mine-server", label: t("conflict.pairMineServer") },
            { value: "orig-mine", label: t("conflict.pairOrigMine") },
            { value: "orig-server", label: t("conflict.pairOrigServer") },
          ]}
        />
        <DiffView a={a} b={b} aLabel={al} bLabel={bl} format={format} className="flex-1" />
      </div>
    </Dialog>
  );
}
