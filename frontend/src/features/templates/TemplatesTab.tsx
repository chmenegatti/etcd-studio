import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, LayoutTemplate, Play, Plus, Save, Trash2, X } from "lucide-react";
import * as TemplateService from "@bindings/service/templateservice";
import type { Entry, Template, Variable } from "@bindings/tmpl/models";
import { Button } from "@/components/ui/button";
import { Field, Input, Textarea } from "@/components/ui/input";
import { cn } from "@/lib/utils";
import { errorCode, errorDetail, errorDetails, errorKey } from "@/lib/errors";
import type { MessageKey } from "@/lib/i18n";
import { connState, useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useActivity } from "@/stores/activity";
import { useTemplates } from "@/stores/templates";
import { t as tr, useT } from "@/stores/settings";

type Draft = Pick<Template, "id" | "name" | "description"> & { variables: Variable[]; entries: Entry[] };

const emptyVar = (): Variable => ({ name: "", label: "", default: "", required: false, pattern: "" });
const emptyEntry = (): Entry => ({ key: "", value: "" });

function draftOf(t?: Template): Draft {
  if (t) return { id: t.id, name: t.name, description: t.description, variables: (t.variables ?? []).map((v) => ({ ...v })), entries: (t.entries ?? []).map((e) => ({ ...e })) };
  return { id: "", name: "", description: "", variables: [{ ...emptyVar(), name: "service", label: tr("tpl.serviceLabel"), required: true }], entries: [{ key: "/services/{{service}}/{{env}}/config", value: "{\n  \"name\": \"{{service}}\"\n}" }] };
}

const same = (a: Draft, b: Draft) => JSON.stringify(a) === JSON.stringify(b);

/** Variáveis usadas (a mesma leitura do backend: `{{nome}}`, `{{nome|json}}`, `\{{` escapado). */
export function usedVars(d: Pick<Draft, "entries">): string[] {
  const out: string[] = [];
  const re = /\\?\{\{\s*([^{}|\s]*)\s*(?:\|\s*([^{}\s]*)\s*)?\}\}/g;
  for (const e of d.entries) {
    for (const s of [e.key, e.value]) {
      for (const m of s.matchAll(re)) {
        if (m[0].startsWith("\\")) continue;
        if (!out.includes(m[1])) out.push(m[1]);
      }
    }
  }
  return out;
}

export const BUILTINS = ["env", "connection"];

/** Erro de template com o motivo traduzido. */
export function templateErrorText(err: unknown): string {
  const d = errorDetails(err);
  if (errorCode(err) === "invalid_argument" && d.reason?.startsWith("template_")) return tr(`tpl.err.${d.reason}` as MessageKey, d);
  return `${tr(errorKey(err))} — ${errorDetail(err)}`;
}

/**
 * Aba "Templates": modelos de configuração com variáveis. Aplicar preenche
 * as variáveis e cria as chaves por um Change Preview (nada é gravado sem
 * a prévia).
 */
export function TemplatesTab() {
  const t = useT();
  const { list, loaded, intent } = useTemplates();
  const [sel, setSel] = useState<string | null>(null); // id, "" = novo
  const [draft, setDraft] = useState<Draft | null>(null);
  const [base, setBase] = useState<Draft | null>(null);
  const [err, setErr] = useState("");
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const dirty = !!draft && !!base && !same(draft, base);
  const anyConnected = useConnections((s) => s.connections.some((c) => connState(s.statuses[c.id]) === "connected"));

  useEffect(() => {
    void useTemplates.getState().load().catch(() => {});
  }, []);

  const select = (id: string | null, from?: Template) => {
    const tp = id ? useTemplates.getState().list.find((x) => x.id === id) : from;
    if (id && !tp) return;
    const d = id === null ? null : draftOf(tp);
    setSel(id);
    setDraft(d);
    setBase(d && (id ? d : { ...draftOf(), name: "", variables: [], entries: [] }));
    setErr("");
    setNote("");
  };

  const guarded = (fn: () => void) => {
    if (!dirty) return fn();
    useDialogs.getState().askConfirm({
      title: t("tpl.discardTitle"),
      message: t("tpl.discardMsg"),
      confirmLabel: t("tpl.discard"),
      danger: true,
      onConfirm: fn,
    });
  };

  useEffect(() => {
    if (!intent || !loaded) return;
    guarded(() => {
      if (intent.draft) {
        select("", intent.draft);
        if (intent.skipped) setNote(t("tpl.skippedBinary", { n: intent.skipped }));
      } else if (intent.templateId) select(intent.templateId);
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [intent?.nonce, loaded]);

  const used = useMemo(() => (draft ? usedVars(draft) : []), [draft]);
  const undeclared = draft ? used.filter((u) => !BUILTINS.includes(u) && !draft.variables.some((v) => v.name === u)) : [];
  const unused = draft ? draft.variables.filter((v) => v.name && !used.includes(v.name)).map((v) => v.name) : [];

  const save = async () => {
    if (!draft) return;
    setBusy(true);
    setErr("");
    try {
      const out = (await TemplateService.Save({ ...draft, updatedAt: 0 })) ?? [];
      useTemplates.getState().setList(out);
      const saved = draft.id ? out.find((x) => x.id === draft.id) : out.find((x) => x.name.toLowerCase() === draft.name.trim().toLowerCase());
      const d = draftOf(saved);
      setSel(saved?.id ?? null);
      setDraft(d);
      setBase(d);
      setNote("");
      useActivity.getState().notify("success", t("tpl.saved"), saved?.name ?? "");
    } catch (e) {
      setErr(templateErrorText(e));
    } finally {
      setBusy(false);
    }
  };

  const remove = () => {
    if (!draft?.id) return;
    useDialogs.getState().askConfirm({
      title: t("tpl.deleteTitle"),
      message: t("tpl.deleteMsg", { name: draft.name }),
      confirmLabel: t("tpl.delete"),
      danger: true,
      onConfirm: async () => {
        useTemplates.getState().setList(await TemplateService.Delete(draft.id));
        select(null);
      },
    });
  };

  const apply = () => {
    if (!draft?.id) return;
    const st = useConnections.getState();
    const connId = st.activeId && connState(st.statuses[st.activeId]) === "connected" ? st.activeId : (st.connections.find((c) => connState(st.statuses[c.id]) === "connected")?.id ?? "");
    useTemplates.getState().askApply({ templateId: draft.id, connId });
  };

  const setVar = (i: number, v: Partial<Variable>) => draft && setDraft({ ...draft, variables: draft.variables.map((x, j) => (j === i ? { ...x, ...v } : x)) });
  const setEntry = (i: number, e: Partial<Entry>) => draft && setDraft({ ...draft, entries: draft.entries.map((x, j) => (j === i ? { ...x, ...e } : x)) });

  return (
    <div className="flex h-full min-h-0">
      <aside className="flex w-72 shrink-0 flex-col border-r border-line">
        <div className="flex items-center gap-2 border-b border-line px-3 py-2">
          <LayoutTemplate className="h-4 w-4 text-accent" />
          <h2 className="flex-1 text-sm font-semibold">{t("tabs.templates")}</h2>
          <Button size="sm" onClick={() => guarded(() => select(""))} data-new-template>
            <Plus className="h-3.5 w-3.5" />
            {t("tpl.new")}
          </Button>
        </div>
        <div className="min-h-0 flex-1 overflow-auto p-2">
          {loaded && list.length === 0 && sel !== "" && <p className="p-3 text-xs text-muted">{t("tpl.emptyList")}</p>}
          {sel === "" && <div className="mb-1 rounded-lg border border-accent/50 bg-accent/10 px-3 py-2 text-xs text-fg">{draft?.name || t("tpl.untitled")}</div>}
          {list.map((x) => (
            <button
              key={x.id}
              type="button"
              onClick={() => guarded(() => select(x.id))}
              className={cn("mb-1 flex w-full flex-col gap-0.5 rounded-lg px-3 py-2 text-left text-xs hover:bg-surface-hover", sel === x.id && "bg-surface-hover ring-1 ring-accent/50")}
              data-template-item={x.name}
            >
              <span className="truncate font-medium text-fg">{x.name}</span>
              <span className="truncate text-2xs text-faint">
                {t("tpl.counts", { keys: (x.entries ?? []).length, vars: (x.variables ?? []).length })}
                {x.description ? ` · ${x.description}` : ""}
              </span>
            </button>
          ))}
        </div>
      </aside>

      {!draft ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center text-sm text-muted">
          <LayoutTemplate className="h-8 w-8 text-faint" />
          <p className="max-w-lg">{t("tpl.intro")}</p>
          <p className="max-w-lg font-mono text-xs text-faint">{t("tpl.syntaxHelp")}</p>
        </div>
      ) : (
        <div className="flex min-w-0 flex-1 flex-col">
          <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-auto p-4">
            {note && (
              <p className="flex items-center gap-2 rounded-lg border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">
                <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                {note}
              </p>
            )}
            <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
              <Field label={t("tpl.name")} htmlFor="tp-name">
                <Input id="tp-name" value={draft.name} onChange={(e) => setDraft({ ...draft, name: e.target.value })} maxLength={100} />
              </Field>
              <Field label={t("tpl.description")} htmlFor="tp-desc">
                <Input id="tp-desc" value={draft.description} onChange={(e) => setDraft({ ...draft, description: e.target.value })} maxLength={1000} />
              </Field>
            </div>

            <section className="flex flex-col gap-2" data-template-vars>
              <div className="flex items-center gap-2">
                <h3 className="flex-1 text-xs font-semibold text-muted">{t("tpl.variables")}</h3>
                <Button size="sm" variant="ghost" onClick={() => setDraft({ ...draft, variables: [...draft.variables, emptyVar()] })}>
                  <Plus className="h-3.5 w-3.5" />
                  {t("tpl.addVar")}
                </Button>
              </div>
              {draft.variables.length > 0 && (
                <div className="grid grid-cols-[minmax(7rem,1fr)_minmax(7rem,1.2fr)_minmax(7rem,1.2fr)_minmax(6rem,1fr)_auto_auto] items-center gap-2 text-2xs text-faint">
                  <span>{t("tpl.varName")}</span>
                  <span>{t("tpl.varLabel")}</span>
                  <span>{t("tpl.varDefault")}</span>
                  <span>{t("tpl.varPattern")}</span>
                  <span>{t("tpl.varRequired")}</span>
                  <span />
                  {draft.variables.map((v, i) => (
                    <VarRow key={i} v={v} onChange={(p) => setVar(i, p)} onRemove={() => setDraft({ ...draft, variables: draft.variables.filter((_, j) => j !== i) })} />
                  ))}
                </div>
              )}
              <p className="text-xs text-faint">{t("tpl.builtinsHint")}</p>
              {undeclared.length > 0 && <p className="text-xs text-danger">{t("tpl.undeclared", { names: undeclared.join(", ") })}</p>}
              {unused.length > 0 && <p className="text-xs text-warning">{t("tpl.unused", { names: unused.join(", ") })}</p>}
            </section>

            <section className="flex flex-col gap-2" data-template-entries>
              <div className="flex items-center gap-2">
                <h3 className="flex-1 text-xs font-semibold text-muted">{t("tpl.entries", { n: draft.entries.length })}</h3>
                <Button size="sm" variant="ghost" onClick={() => setDraft({ ...draft, entries: [...draft.entries, emptyEntry()] })}>
                  <Plus className="h-3.5 w-3.5" />
                  {t("tpl.addEntry")}
                </Button>
              </div>
              {draft.entries.map((e, i) => (
                <div key={i} className="flex gap-2 rounded-xl border border-line p-2" data-template-entry={i}>
                  <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                    <Input aria-label={t("tpl.entryKey")} placeholder={t("tpl.entryKey")} value={e.key} onChange={(ev) => setEntry(i, { key: ev.target.value })} className="font-mono text-xs" />
                    <Textarea aria-label={t("tpl.entryValue")} placeholder={t("tpl.entryValue")} rows={Math.min(8, Math.max(2, e.value.split("\n").length))} value={e.value} onChange={(ev) => setEntry(i, { value: ev.target.value })} />
                  </div>
                  <Button size="icon" variant="ghost" aria-label={t("common.remove")} title={t("common.remove")} onClick={() => setDraft({ ...draft, entries: draft.entries.filter((_, j) => j !== i) })}>
                    <X className="h-3.5 w-3.5" />
                  </Button>
                </div>
              ))}
            </section>
          </div>
          <div className="flex items-center gap-2 border-t border-line px-4 py-2.5">
            {draft.id && (
              <Button variant="ghost" onClick={remove} className="text-danger">
                <Trash2 className="h-3.5 w-3.5" />
                {t("tpl.delete")}
              </Button>
            )}
            <p className="min-w-0 flex-1 truncate text-xs text-danger" role="alert">
              {err}
            </p>
            {dirty && (
              <Button variant="ghost" onClick={() => guarded(() => select(sel ? sel : null))}>
                {t("tpl.discard")}
              </Button>
            )}
            {draft.id && !dirty && (
              <Button variant="ghost" onClick={apply} disabled={!anyConnected} title={anyConnected ? undefined : t("tpl.needConnection")} data-template-apply>
                <Play className="h-3.5 w-3.5" />
                {t("tpl.apply")}
              </Button>
            )}
            <Button onClick={() => void save()} disabled={busy || !dirty} data-template-save>
              <Save className="h-3.5 w-3.5" />
              {t("common.save")}
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}

function VarRow({ v, onChange, onRemove }: { v: Variable; onChange: (p: Partial<Variable>) => void; onRemove: () => void }) {
  const t = useT();
  return (
    <>
      <Input aria-label={t("tpl.varName")} value={v.name} onChange={(e) => onChange({ name: e.target.value })} className="font-mono text-xs" maxLength={64} />
      <Input aria-label={t("tpl.varLabel")} value={v.label} onChange={(e) => onChange({ label: e.target.value })} />
      <Input aria-label={t("tpl.varDefault")} value={v.default} onChange={(e) => onChange({ default: e.target.value })} className="font-mono text-xs" />
      <Input aria-label={t("tpl.varPattern")} value={v.pattern} onChange={(e) => onChange({ pattern: e.target.value })} className="font-mono text-xs" placeholder="[a-z-]+" />
      <input type="checkbox" aria-label={t("tpl.varRequired")} checked={v.required} onChange={(e) => onChange({ required: e.target.checked })} className="h-4 w-4 accent-[var(--accent)]" />
      <Button size="icon" variant="ghost" aria-label={t("common.remove")} title={t("common.remove")} onClick={onRemove}>
        <X className="h-3.5 w-3.5" />
      </Button>
    </>
  );
}
