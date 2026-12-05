import { useEffect, useMemo, useState } from "react";
import { Eye } from "lucide-react";
import * as TemplateService from "@bindings/service/templateservice";
import type { Rendered } from "@bindings/tmpl/models";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { EnvBadge } from "@/components/ui/env-badge";
import { Field, Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { connState, useConnections } from "@/stores/connections";
import { useBatch } from "@/stores/batch";
import { useTemplates } from "@/stores/templates";
import { useT } from "@/stores/settings";
import { BUILTINS, templateErrorText, usedVars } from "./TemplatesTab";

const RENDER_DELAY_MS = 250;
const PREVIEW_ROWS = 100;

/**
 * Aplicar um template: escolher conexão e template, preencher as variáveis
 * e ver as chaves que sairiam. "Ver prévia" monta o plano no backend e abre
 * o Change Preview (schemas, PROD digitado, audit trail).
 */
export function ApplyTemplateDialog() {
  const t = useT();
  const req = useTemplates((s) => s.apply);
  const list = useTemplates((s) => s.list);
  const conns = useConnections((s) => s.connections);
  const statuses = useConnections((s) => s.statuses);
  const connected = conns.filter((c) => connState(statuses[c.id]) === "connected");
  const [tplId, setTplId] = useState("");
  const [connId, setConnId] = useState("");
  const [vals, setVals] = useState<Record<string, string>>({});
  const [overwrite, setOverwrite] = useState(false);
  const [rendered, setRendered] = useState<Rendered[] | null>(null);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!req) return;
    setTplId(req.templateId || useTemplates.getState().list[0]?.id || "");
    setConnId(req.connId);
    setVals(req.values ?? {});
    setOverwrite(false);
    setErr("");
  }, [req]);
  useEffect(() => {
    if (req && !tplId && list.length) setTplId(list[0].id);
  }, [req, tplId, list]);

  const tpl = list.find((x) => x.id === tplId);
  const conn = conns.find((c) => c.id === connId);
  const used = useMemo(() => (tpl ? usedVars({ entries: tpl.entries ?? [] }) : []), [tpl]);
  const builtinsUsed = BUILTINS.filter((b) => used.includes(b) && !(tpl?.variables ?? []).some((v) => v.name === b));
  // só os valores das variáveis do template (a "base" sugerida some se ele não tem)
  const given = useMemo(() => {
    const out: Record<string, string> = {};
    for (const v of tpl?.variables ?? []) if (vals[v.name] !== undefined) out[v.name] = vals[v.name];
    return out;
  }, [tpl, vals]);

  useEffect(() => {
    if (!req || !tpl || !connId) {
      setRendered(null);
      return;
    }
    let live = true;
    const h = setTimeout(() => {
      TemplateService.Render(connId, tpl, given)
        .then((r) => live && (setRendered(r ?? []), setErr("")))
        .catch((e) => live && (setRendered(null), setErr(templateErrorText(e))));
    }, RENDER_DELAY_MS);
    return () => {
      live = false;
      clearTimeout(h);
    };
  }, [req, tpl, connId, given]);

  if (!req) return null;
  const close = () => useTemplates.getState().askApply(null);
  const preview = () => {
    if (!tpl || !conn) return;
    const id = tpl.id;
    const cid = conn.id;
    const v = given;
    const ow = overwrite;
    close();
    void useBatch.getState().open({
      connId: cid,
      title: t("tpl.applyTitleN", { name: tpl.name, conn: conn.name }),
      build: () => TemplateService.Plan(cid, id, v, ow),
    });
  };

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && close()}
      title={t("tpl.applyTitle")}
      description={t("tpl.applyHint")}
      closeLabel={t("common.close")}
      className="w-[min(760px,94vw)]"
      footer={
        <>
          <p className="min-w-0 flex-1 truncate text-xs text-danger" role="alert">
            {err}
          </p>
          <Button variant="ghost" onClick={close}>{t("common.cancel")}</Button>
          <Button onClick={preview} disabled={!tpl || !conn || !rendered || !!err} data-template-preview>
            <Eye className="h-3.5 w-3.5" />
            {t("tpl.preview")}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
          <Field label={t("tpl.template")} htmlFor="ta-tpl">
            <select id="ta-tpl" value={tplId} onChange={(e) => setTplId(e.target.value)} className="h-8 rounded-lg border border-line-strong bg-bg/60 px-2 text-ui text-fg">
              {list.length === 0 && <option value="">{t("tpl.emptyList")}</option>}
              {list.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.name}
                </option>
              ))}
            </select>
          </Field>
          <Field label={t("tpl.connection")} htmlFor="ta-conn" hint={connected.length === 0 ? t("tpl.needConnection") : undefined}>
            <div className="flex items-center gap-2">
              <select id="ta-conn" value={connId} onChange={(e) => setConnId(e.target.value)} className="h-8 min-w-0 flex-1 rounded-lg border border-line-strong bg-bg/60 px-2 text-ui text-fg">
                {!connected.some((c) => c.id === connId) && <option value="">—</option>}
                {connected.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
              {conn && <EnvBadge env={conn.environment} />}
            </div>
          </Field>
        </div>

        {tpl && (
          <div className="flex flex-col gap-3" data-template-values>
            {(tpl.variables ?? []).map((v) => (
              <Field key={v.name} label={`${v.label || v.name}${v.required ? " *" : ""}`} htmlFor={`ta-v-${v.name}`} hint={`{{${v.name}}}${v.pattern ? ` · ${v.pattern}` : ""}`}>
                <Input id={`ta-v-${v.name}`} value={vals[v.name] ?? ""} placeholder={v.default} onChange={(e) => setVals({ ...vals, [v.name]: e.target.value })} className="font-mono text-xs" data-template-var={v.name} />
              </Field>
            ))}
            {builtinsUsed.length > 0 && conn && (
              <p className="text-xs text-faint">
                {builtinsUsed.map((b) => `{{${b}}} = ${b === "env" ? conn.environment || "—" : conn.name}`).join(" · ")}
              </p>
            )}
            <label className="flex items-center gap-3 text-xs text-muted">
              <Switch checked={overwrite} onCheckedChange={setOverwrite} label={t("tpl.overwrite")} />
              {t("tpl.overwrite")}
            </label>
          </div>
        )}

        {rendered && (
          <div className="flex flex-col gap-1.5">
            <span className="text-xs font-medium text-muted">{t("tpl.willCreate", { n: rendered.length })}</span>
            <ul className="max-h-60 overflow-auto rounded-xl border border-line bg-bg/60 p-2 font-mono text-xs" data-template-rendered>
              {rendered.slice(0, PREVIEW_ROWS).map((r, i) => (
                <li key={i} className="flex gap-3 py-0.5">
                  <span className="shrink-0 text-fg">{r.key}</span>
                  <span className="truncate text-faint">{r.value.replace(/\s+/g, " ")}</span>
                </li>
              ))}
              {rendered.length > PREVIEW_ROWS && <li className="pt-1 text-faint">{t("tpl.andMore", { n: rendered.length - PREVIEW_ROWS })}</li>}
            </ul>
          </div>
        )}
      </div>
    </Dialog>
  );
}
