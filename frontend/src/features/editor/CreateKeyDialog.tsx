import { useRef, useState } from "react";
import { Loader2 } from "lucide-react";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Field, Input } from "@/components/ui/input";
import { errorDetail, errorKey } from "@/lib/errors";
import { useConnections } from "@/stores/connections";
import { useDialogs, type CreateKeyRequest } from "@/stores/dialogs";
import { useSettings, useT } from "@/stores/settings";
import type { MessageKey } from "@/lib/i18n";
import { submitCreateKey } from "@/features/explorer/write-actions";
import { CodeEditor, type CodeEditorHandle } from "./CodeEditor";
import { EDIT_FORMATS, type EditFormat } from "./codemirror";

/** Nova chave: caminho, formato e valor inicial (criada só se não existir). */
export function CreateKeyDialog() {
  const req = useDialogs((s) => s.createKey);
  const close = useDialogs((s) => s.closeCreateKey);
  if (!req) return null;
  return <Body key={req.connId + req.initialPath} req={req} onClose={close} />;
}

function Body({ req, onClose }: { req: CreateKeyRequest; onClose: () => void }) {
  const t = useT();
  const indent = useSettings((s) => s.settings?.editorIndent ?? "2");
  const conn = useConnections((s) => s.connections.find((c) => c.id === req.connId));
  const sep = conn?.separator || "/";
  const [path, setPath] = useState(req.initialPath);
  const [fmt, setFmt] = useState<EditFormat>("json");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const editor = useRef<CodeEditorHandle>(null);
  const invalidPath = !path.trim() || path.endsWith(sep);

  const submit = async () => {
    setBusy(true);
    setError("");
    try {
      await submitCreateKey(req.connId, path, editor.current?.getText() ?? "");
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
      title={t("write.newKey")}
      description={conn?.name}
      closeLabel={t("common.close")}
      className="w-[min(760px,94vw)]"
      footer={
        <>
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>{t("common.cancel")}</Button>
          <Button variant="selected" onClick={() => void submit()} disabled={invalidPath || busy}>
            {busy && <Loader2 className="h-4 w-4 animate-spin" />}
            {t("write.create")}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label={t("write.path")} htmlFor="ck-path" error={error || (path.trim() && path.endsWith(sep) ? t("write.pathEndsWithSep") : undefined)}>
          <Input id="ck-path" autoFocus value={path} onChange={(e) => setPath(e.target.value)} className="font-mono"
            onKeyDown={(e) => e.key === "Enter" && !invalidPath && void submit()} />
        </Field>
        <label className="flex items-center gap-2 text-xs text-muted">
          {t("editor.formatLabel")}
          <select value={fmt} onChange={(e) => setFmt(e.target.value as EditFormat)}
            className="h-7 rounded-lg border border-line-strong bg-surface/60 px-2 text-xs text-fg outline-none focus:border-accent">
            {EDIT_FORMATS.map((f) => (
              <option key={f} value={f}>{t(`format.${f}` as MessageKey)}</option>
            ))}
          </select>
          <span className="text-faint">{t("write.valueHint")}</span>
        </label>
        <div className="h-64 overflow-hidden rounded-xl border border-line bg-bg/60">
          <CodeEditor ref={editor} initial="" original="" format={fmt} indent={indent} className="h-full"
            keys={[{ key: "Mod-Enter", run: () => (!invalidPath && void submit(), true) }]} />
        </div>
      </div>
    </Dialog>
  );
}
