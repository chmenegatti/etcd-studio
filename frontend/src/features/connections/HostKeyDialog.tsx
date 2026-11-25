import { useState } from "react";
import { Fingerprint, Loader2, ShieldCheck } from "lucide-react";
import * as ConnectionService from "@bindings/service/connectionservice";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { errorDetail, errorKey } from "@/lib/errors";
import { useDialogs } from "@/stores/dialogs";
import { useT } from "@/stores/settings";

/** Primeiro contato com um servidor SSH: o usuário confere a impressão digital. */
export function HostKeyDialog() {
  const req = useDialogs((s) => s.hostKey);
  const close = useDialogs((s) => s.closeHostKey);
  const t = useT();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  if (!req) return null;
  const trust = async () => {
    setBusy(true);
    setError("");
    try {
      await ConnectionService.TrustHostKey(req.host, req.key);
      close();
      req.onTrusted();
    } catch (err) {
      setError(`${t(errorKey(err))} — ${errorDetail(err)}`);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      open
      onOpenChange={(o) => { if (!o) { close(); setError(""); } }}
      title={t("hostkey.title")}
      description={req.host}
      closeLabel={t("common.close")}
      className="w-[min(560px,92vw)]"
      footer={
        <>
          <div className="flex-1" />
          <Button variant="ghost" onClick={close}>{t("common.cancel")}</Button>
          <Button variant="selected" onClick={trust} disabled={busy}>
            {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <ShieldCheck className="h-4 w-4" />}
            {t("hostkey.trust")}
          </Button>
        </>
      }
    >
      <p className="text-muted">{t("hostkey.message")}</p>
      <div className="mt-4 rounded-xl border border-accent-2/50 bg-accent-2/10 p-3">
        <div className="flex items-center gap-2 text-xs text-muted">
          <Fingerprint className="h-4 w-4 text-accent-2-light" />
          {req.keyType}
        </div>
        <p className="mt-1 font-mono text-[13px] break-all text-fg select-text">{req.fingerprint}</p>
      </div>
      <p className="mt-3 text-xs text-faint">{t("hostkey.how")}</p>
      {error && <p className="mt-3 text-xs text-danger">{error}</p>}
    </Dialog>
  );
}
