import { useEffect, useRef, useState } from "react";
import { AlertTriangle, FileUp, Loader2, ShieldCheck, ShieldX } from "lucide-react";
import * as TransferService from "@bindings/service/transferservice";
import type { FileInfo } from "@bindings/service/models";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Field, Input } from "@/components/ui/input";
import { Segmented } from "@/components/ui/segmented";
import { EnvBadge } from "@/components/ui/env-badge";
import { errorCodes } from "@/lib/errors";
import { formatBytes } from "@/lib/format";
import { useBatch } from "@/stores/batch";
import { useConnections } from "@/stores/connections";
import { currentLocale, useT } from "@/stores/settings";
import type { MessageKey } from "@/lib/i18n";
import { pickImportFile, useImportDialog } from "./transfer-actions";

type Mapping = "auto" | "keys" | "tree";

/** Importar arquivo ou restaurar backup: inspeção/validação, opções e prévia. */
export function ImportDialog() {
  const req = useImportDialog((s) => s.req);
  if (!req) return null;
  return <Body key={req.connId + req.prefix} connId={req.connId} initialPrefix={req.prefix} />;
}

function Body({ connId, initialPrefix }: { connId: string; initialPrefix: string }) {
  const t = useT();
  const locale = currentLocale();
  const close = useImportDialog((s) => s.close);
  const conn = useConnections((s) => s.connections.find((c) => c.id === connId));
  const sep = conn?.separator || "/";
  const [path, setPath] = useState("");
  const [info, setInfo] = useState<FileInfo | null>(null);
  const [busy, setBusy] = useState(false);
  const [prefix, setPrefix] = useState(initialPrefix);
  const [mapping, setMapping] = useState<Mapping>("auto");
  const [dots, setDots] = useState(true);
  const [overwrite, setOverwrite] = useState(false);
  const [remapFrom, setRemapFrom] = useState("");
  const [remapTo, setRemapTo] = useState("");

  const parse = () => ({ mapping, prefix: withSep(prefix, sep), separator: sep, dotsAsSeparator: dots });
  // Inspeções seguidas (troca de mapeamento, prefixo): só a última vale.
  const seq = useRef(0);
  const inspect = async (p: string) => {
    const my = ++seq.current;
    setBusy(true);
    let next: FileInfo;
    try {
      next = await TransferService.Inspect(p, parse());
    } catch (err) {
      next = { path: p, name: p.split(/[/\\]/).pop() ?? p, kind: "", size: 0, entries: 0, valid: false, errorCode: "not_found", message: String((err as Error)?.message ?? err), sample: [] } as FileInfo;
    }
    if (my !== seq.current) return;
    setInfo(next);
    setBusy(false);
    // "Importar para esta pasta…" com chaves completas: sugere a troca da
    // pasta comum do arquivo pela pasta escolhida (o prefixo de destino só
    // vale para árvore e arquivos de configuração).
    if (next.valid && next.mapping === "keys" && initialPrefix && next.commonPrefix && next.commonPrefix !== initialPrefix) {
      setRemapFrom((v) => v || next.commonPrefix!);
      setRemapTo((v) => v || initialPrefix);
    }
  };
  const choose = async () => {
    const p = await pickImportFile();
    if (!p) return;
    setPath(p);
    void inspect(p);
  };
  useEffect(() => {
    void choose();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  // Opções que mudam a leitura (mapeamento, prefixo da árvore): reinspeciona.
  useEffect(() => {
    if (path) void inspect(path);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mapping, dots]);

  const studio = info?.kind === "etcdstudio";
  // Mapeamento resolvido pelo backend (no "auto", decide se a exportação é
  // um mapa de chaves completas ou uma árvore).
  const keysMode = info?.mapping === "keys";
  const tree = !!info && !keysMode && info.kind !== "";
  const preview = () => {
    if (!info?.valid) return;
    const request = {
      path,
      kind: info.kind,
      parse: parse(),
      overwrite,
      remapFrom: keysMode ? remapFrom : "",
      remapTo: keysMode ? remapTo : "",
    };
    close();
    void useBatch.getState().open({
      connId,
      title: studio ? t("transfer.restoreTitleN", { file: info.name }) : t("transfer.importTitleN", { file: info.name }),
      build: () => TransferService.PlanImport(connId, request),
    });
  };
  const errText = info?.errorCode
    ? (errorCodes as readonly string[]).includes(info.errorCode) ? t(`error.${info.errorCode}` as MessageKey) : info.errorCode
    : "";

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && close()}
      title={t("transfer.importTitle")}
      description={conn?.name}
      closeLabel={t("common.close")}
      className="w-[min(720px,94vw)]"
      footer={
        <>
          <Button variant="ghost" onClick={() => void choose()}>
            <FileUp className="h-4 w-4" />
            {t("transfer.chooseFile")}
          </Button>
          <div className="flex-1" />
          <Button variant="ghost" onClick={close}>{t("common.cancel")}</Button>
          <Button variant="selected" onClick={preview} disabled={!info?.valid || busy || info.entries === 0}>
            {t("batch.preview")}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        {!path && !busy && <p className="text-sm text-muted">{t("transfer.noFile")}</p>}
        {busy && (
          <p className="flex items-center gap-2 text-sm text-muted">
            <Loader2 className="h-4 w-4 animate-spin" />
            {t("transfer.inspecting")}
          </p>
        )}
        {info && !busy && (
          <div className="flex flex-col gap-2 rounded-xl border border-line bg-surface/40 px-4 py-3 text-xs">
            <div className="flex items-center gap-2">
              {info.valid ? <ShieldCheck className="h-4 w-4 text-success" /> : <ShieldX className="h-4 w-4 text-danger" />}
              <span className="font-medium text-fg">{info.name}</span>
              <span className="text-muted">{t(`transfer.kind.${info.kind || "unknown"}` as MessageKey)} · {formatBytes(info.size, locale)}</span>
            </div>
            {info.valid ? (
              <>
                <p className="text-muted">
                  {t("transfer.entries", { n: info.entries.toLocaleString(locale) })}
                  {studio && ` · ${t("transfer.integrityOk")}`}
                </p>
                {info.meta && (
                  <p className="flex flex-wrap items-center gap-1.5 text-muted">
                    {t("transfer.source")}: <span className="text-fg">{info.meta.connection}</span>
                    <EnvBadge env={info.meta.environment} />
                    · {t("batch.revision", { rev: info.meta.revision.toLocaleString(locale) })}
                    · {new Date(info.meta.createdAt).toLocaleString(locale)}
                    {info.meta.prefixes?.length ? ` · ${info.meta.prefixes.join(", ")}` : ""}
                  </p>
                )}
                {info.sha256 && <p className="font-mono text-[11px] text-faint select-text">SHA-256 {info.sha256}</p>}
                {(info.sample ?? []).length > 0 && (
                  <ul className="max-h-28 overflow-auto font-mono text-[11px] text-muted">
                    {(info.sample ?? []).map((k) => <li key={k} className="truncate">{k}</li>)}
                    {info.entries > (info.sample ?? []).length && <li className="text-faint">…</li>}
                  </ul>
                )}
              </>
            ) : (
              <p className="flex items-start gap-2 text-danger select-text">
                <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                <span>
                  {errText}
                  {info.errorKey ? ` — ${info.errorKey}` : ""}
                  {info.message ? <span className="block text-muted">{info.message}</span> : null}
                </span>
              </p>
            )}
          </div>
        )}

        {info?.valid && (
          <>
            {(info.kind === "json" || info.kind === "yaml") && (
              <Field label={t("transfer.mapping")} htmlFor="im-map">
                <Segmented<Mapping>
                  label={t("transfer.mapping")}
                  value={mapping}
                  onChange={setMapping}
                  options={[
                    { value: "auto", label: t("transfer.mapAuto") },
                    { value: "keys", label: t("transfer.mapKeys") },
                    { value: "tree", label: t("transfer.mapTree") },
                  ]}
                />
              </Field>
            )}
            {tree && (
              <Field label={t("transfer.targetPrefix")} htmlFor="im-prefix" hint={t("transfer.targetPrefixHint")}>
                <Input id="im-prefix" value={prefix} onChange={(e) => setPrefix(e.target.value)} onBlur={() => path && void inspect(path)} className="font-mono" placeholder={sep} />
              </Field>
            )}
            {info.kind === "properties" && (
              <label className="flex items-center gap-2 text-xs text-muted">
                <input type="checkbox" checked={dots} onChange={(e) => setDots(e.target.checked)} className="accent-[var(--accent)]" />
                {t("transfer.dotsAsSeparator", { sep })}
              </label>
            )}
            {keysMode && (
              <div className="grid grid-cols-2 gap-3">
                <Field label={t("transfer.remapFrom")} htmlFor="im-from" hint={t("transfer.remapHint")}>
                  <Input id="im-from" value={remapFrom} onChange={(e) => setRemapFrom(e.target.value)} className="font-mono" placeholder={info.commonPrefix || info.meta?.prefixes?.[0] || ""} />
                </Field>
                <Field label={t("transfer.remapTo")} htmlFor="im-to">
                  <Input id="im-to" value={remapTo} onChange={(e) => setRemapTo(e.target.value)} className="font-mono" />
                </Field>
              </div>
            )}
            <Field label={t("transfer.strategy")} htmlFor="im-strategy" hint={overwrite ? t("transfer.strategyOverwriteHint") : t("transfer.strategyNewHint")}>
              <Segmented<"new" | "overwrite">
                label={t("transfer.strategy")}
                value={overwrite ? "overwrite" : "new"}
                onChange={(v) => setOverwrite(v === "overwrite")}
                options={[
                  { value: "new", label: t("transfer.strategyNew") },
                  { value: "overwrite", label: t("transfer.strategyOverwrite") },
                ]}
              />
            </Field>
          </>
        )}
      </div>
    </Dialog>
  );
}

function withSep(p: string, sep: string): string {
  const v = p.trim();
  if (!v) return "";
  return v.endsWith(sep) ? v : v + sep;
}
