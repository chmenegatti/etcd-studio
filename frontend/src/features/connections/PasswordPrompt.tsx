import { useState } from "react";
import { KeyRound, Loader2 } from "lucide-react";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Field, Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { errorDetail, errorKey } from "@/lib/errors";
import { useConnections } from "@/stores/connections";
import { useDialogs, type ConnectSecrets, type SecretKind } from "@/stores/dialogs";
import { useT } from "@/stores/settings";
import type { MessageKey } from "@/lib/i18n";

const meta: Record<SecretKind, { field: keyof ConnectSecrets; title: MessageKey; label: MessageKey }> = {
  etcd: { field: "password", title: "password.title", label: "editor.password" },
  ssh: { field: "sshPassword", title: "password.titleSsh", label: "ssh.password" },
  passphrase: { field: "sshPassphrase", title: "password.titlePassphrase", label: "ssh.passphrase" },
};

/** Pede senha do etcd, senha SSH ou passphrase da chave SSH quando faltam. */
export function PasswordPrompt() {
  const req = useDialogs((s) => s.passwordFor);
  const close = useDialogs((s) => s.closePassword);
  if (!req) return null;
  return <Prompt key={req.id + req.kind} {...req} onClose={close} />;
}

function Prompt({ id, kind, carry, remember: initialRemember, onClose }: { id: string; kind: SecretKind; carry: ConnectSecrets; remember: boolean; onClose: () => void }) {
  const t = useT();
  const conn = useConnections((s) => s.connections.find((c) => c.id === id));
  const secretsAvailable = useConnections((s) => s.secretsAvailable);
  const connect = useConnections((s) => s.connect);
  const [value, setValue] = useState("");
  const [remember, setRemember] = useState(secretsAvailable && (initialRemember || Object.keys(carry).length === 0));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const m = meta[kind];
  const user = kind === "etcd" ? conn?.username : conn?.ssh.user;

  const submit = async () => {
    setBusy(true);
    setError("");
    try {
      const info = await connect(id, { ...carry, [m.field]: value }, remember && secretsAvailable);
      // Conectou, ou outro diálogo (outra senha, chave de host) assumiu o fluxo.
      const cur = useDialogs.getState().passwordFor;
      if (info || (cur?.id === id && cur.kind === kind)) onClose();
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
      title={t(m.title, { name: conn?.name ?? "" })}
      description={kind === "passphrase" ? conn?.ssh.keyPath || t("ssh.keyStored") : t("password.description", { user: user ?? "" })}
      closeLabel={t("common.close")}
      className="w-[min(440px,92vw)]"
      footer={
        <>
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>{t("common.cancel")}</Button>
          <Button variant="selected" onClick={submit} disabled={!value || busy}>
            {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <KeyRound className="h-4 w-4" />}
            {t("conn.connect")}
          </Button>
        </>
      }
    >
      <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); if (value) void submit(); }}>
        <Field label={t(m.label)} htmlFor="pp-pass" error={error || undefined}>
          <Input id="pp-pass" type="password" autoFocus value={value} onChange={(e) => setValue(e.target.value)} autoComplete="current-password" />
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
