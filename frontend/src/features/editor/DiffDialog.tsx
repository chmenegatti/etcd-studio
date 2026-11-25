import { useState, type ReactNode } from "react";
import { Loader2 } from "lucide-react";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { errorDetail, errorKey } from "@/lib/errors";
import { useActivity } from "@/stores/activity";
import { useT } from "@/stores/settings";
import { DiffView } from "./DiffView";
import type { EditFormat } from "./codemirror";

export interface DiffAction {
  label: string;
  variant?: "selected" | "danger" | "normal";
  run: () => void | Promise<void>;
}

export interface DiffRequest {
  title: string;
  description?: string;
  a: string;
  b: string;
  aLabel: string;
  bLabel: string;
  format: EditFormat;
  /** Aviso acima do diff (ex.: conteúdo inválido no formato). */
  warning?: ReactNode;
  actions: DiffAction[];
}

/** Mostra um diff antes de aplicar algo (salvar, formatar, restaurar). */
export function DiffDialog({ req, onClose }: { req: DiffRequest; onClose: () => void }) {
  const t = useT();
  const [busy, setBusy] = useState(-1);
  const same = req.a === req.b;
  const run = async (i: number, a: DiffAction) => {
    setBusy(i);
    try {
      await a.run();
      onClose();
    } catch (err) {
      useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
    } finally {
      setBusy(-1);
    }
  };
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={req.title}
      description={req.description}
      closeLabel={t("common.close")}
      className="h-[min(760px,88vh)] w-[min(1200px,94vw)]"
      footer={
        <>
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>{t("common.cancel")}</Button>
          {req.actions.map((a, i) => (
            <Button key={a.label} variant={a.variant ?? "selected"} onClick={() => void run(i, a)} disabled={busy >= 0}>
              {busy === i && <Loader2 className="h-4 w-4 animate-spin" />}
              {a.label}
            </Button>
          ))}
        </>
      }
    >
      <div className="flex h-full min-h-[50vh] flex-col gap-3">
        {req.warning}
        {same && <p className="text-xs text-muted">{t("editor.noChanges")}</p>}
        <DiffView a={req.a} b={req.b} aLabel={req.aLabel} bLabel={req.bLabel} format={req.format} className="flex-1" />
      </div>
    </Dialog>
  );
}
