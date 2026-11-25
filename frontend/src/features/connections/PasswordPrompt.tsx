import { useState } from "react";
import { KeyRound, Loader2 } from "lucide-react";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Field, Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { errorDetail, errorKey } from "@/lib/errors";
import { useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useT } from "@/stores/settings";

/** Pede a senha quando a conexão exige e não há senha guardada. */
export function PasswordPrompt() {
  const id = useDialogs((s) => s.passwordFor);
  const close = useDialogs((s) => s.closePassword);
  if (!id) return null;
  return <Prompt key={id} id={id} onClose={close} />;
}

function Prompt({ id, onClose }: { id: string; onClose: () => void }) {
  const t = useT();
  const conn = useConnections((s) => s.connections.find((c) => c.id === id));
  const secretsAvailable = useConnections((s) => s.secretsAvailable);
  const connect = useConnections((s) => s.connect);
  const [password, setPassword] = useState("");
  const [remember, setRemember] = useState(secretsAvailable);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async () => {
    setBusy(true);
    setError("");
    try {
      await connect(id, password, remember && secretsAvailable);
      onClose();
    } catch (err) {
      setError(`${t(errorKey(err))} — ${errorDetail(err)}`);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={t("password.title", { name: conn?.name ?? "" })}
      description={t("password.description", { user: conn?.username ?? "" })}
      closeLabel={t("common.close")}
      className="w-[min(440px,92vw)]"
      footer={
        <>
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>{t("common.cancel")}</Button>
          <Button variant="selected" onClick={submit} disabled={!password || busy}>
            {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <KeyRound className="h-4 w-4" />}
            {t("conn.connect")}
          </Button>
        </>
      }
    >
      <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); if (password) void submit(); }}>
        <Field label={t("editor.password")} htmlFor="pp-pass" error={error || undefined}>
          <Input id="pp-pass" type="password" autoFocus value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" />
        </Field>
        <div className="flex items-center justify-between gap-4">
          <div>
            <div className="font-medium">{t("password.remember")}</div>
            <div className="text-xs text-muted">{secretsAvailable ? t("password.rememberHint") : t("editor.passwordSessionWarn")}</div>
          </div>
          <Switch label={t("password.remember")} checked={remember && secretsAvailable} onCheckedChange={setRemember} />
        </div>
      </form>
    </Dialog>
  );
}
