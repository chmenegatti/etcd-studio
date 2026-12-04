import { useState } from "react";
import { AlertTriangle, Loader2 } from "lucide-react";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Field, Input } from "@/components/ui/input";
import { errorDetail, errorKey } from "@/lib/errors";
import { useActivity } from "@/stores/activity";
import { useDialogs } from "@/stores/dialogs";
import { useT } from "@/stores/settings";

/** Confirmação de operações destrutivas, com digitação opcional do nome. */
export function ConfirmDialog() {
  const req = useDialogs((s) => s.confirm);
  const close = useDialogs((s) => s.closeConfirm);
  const t = useT();
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  if (!req) return null;
  const ok = !req.typeToConfirm || typed === req.typeToConfirm;
  const run = async () => {
    setBusy(true);
    try {
      await req.onConfirm();
      close();
      setTyped("");
    } catch (err) {
      useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onOpenChange={(o) => { if (!o) { req.onCancel?.(); close(); setTyped(""); } }}
      title={req.title}
      closeLabel={t("common.close")}
      className="w-[min(480px,92vw)]"
      footer={
        <>
          <div className="flex-1" />
          <Button variant="ghost" onClick={() => { req.onCancel?.(); close(); setTyped(""); }}>{t("common.cancel")}</Button>
          <Button variant={req.danger ? "danger" : "selected"} onClick={run} disabled={!ok || busy}>
            {busy && <Loader2 className="h-4 w-4 animate-spin" />}
            {req.confirmLabel}
          </Button>
        </>
      }
    >
      <div className="flex gap-3">
        {req.danger && <AlertTriangle className="mt-0.5 h-5 w-5 shrink-0 text-danger" />}
        <p className="whitespace-pre-line text-muted select-text">{req.message}</p>
      </div>
      {req.typeToConfirm && (
        <Field label={t("confirm.typeToConfirm", { text: req.typeToConfirm })} htmlFor="cf-type" className="mt-4">
          <Input id="cf-type" autoFocus value={typed} onChange={(e) => setTyped(e.target.value)} />
        </Field>
      )}
    </Dialog>
  );
}
