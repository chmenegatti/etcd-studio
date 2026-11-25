import { useState } from "react";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Field, Input } from "@/components/ui/input";
import { errorDetail, errorKey } from "@/lib/errors";
import { useDialogs, type PromptRequest } from "@/stores/dialogs";
import { useT } from "@/stores/settings";

/** Pergunta um texto curto (nome de grupo etc.). */
export function PromptDialog() {
  const req = useDialogs((s) => s.prompt);
  const close = useDialogs((s) => s.closePrompt);
  if (!req) return null;
  return <Body key={req.title + (req.initial ?? "")} req={req} onClose={close} />;
}

function Body({ req, onClose }: { req: PromptRequest; onClose: () => void }) {
  const t = useT();
  const [value, setValue] = useState(req.initial ?? "");
  const [error, setError] = useState("");
  const submit = async () => {
    try {
      await req.onSubmit(value.trim());
      onClose();
    } catch (err) {
      setError(`${t(errorKey(err))} — ${errorDetail(err)}`);
    }
  };
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={req.title}
      closeLabel={t("common.close")}
      className="w-[min(420px,92vw)]"
      footer={
        <>
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>{t("common.cancel")}</Button>
          <Button variant="selected" onClick={submit} disabled={!value.trim()}>{req.confirmLabel}</Button>
        </>
      }
    >
      <form onSubmit={(e) => { e.preventDefault(); if (value.trim()) void submit(); }}>
        <Field label={req.label} htmlFor="pr-value" error={error || undefined}>
          <Input id="pr-value" autoFocus value={value} onChange={(e) => setValue(e.target.value)} />
        </Field>
      </form>
    </Dialog>
  );
}
