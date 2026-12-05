import { useEffect, useMemo, useRef, useState } from "react";
import { AlertTriangle, CheckCircle2, FileCheck2, FileUp, Plus, Save, Trash2, X, XCircle } from "lucide-react";
import { Dialogs } from "@wailsio/runtime";
import * as SchemaService from "@bindings/service/schemaservice";
import * as KeysService from "@bindings/service/keysservice";
import type { Result as SchemaResult, Rule, Schema } from "@bindings/schema/models";
import { Button } from "@/components/ui/button";
import { Field, Input, Textarea } from "@/components/ui/input";
import { Segmented } from "@/components/ui/segmented";
import { EnvBadge } from "@/components/ui/env-badge";
import { cn } from "@/lib/utils";
import { errorCode, errorDetail, errorDetails, errorKey } from "@/lib/errors";
import type { MessageKey } from "@/lib/i18n";
import { textToId } from "@/lib/keys";
import { connState, useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useActivity } from "@/stores/activity";
import { useSchemas } from "@/stores/schemas";
import { t as tr, useT } from "@/stores/settings";
import { CodeEditor, type CodeEditorHandle } from "@/features/editor/CodeEditor";
import { issueText, pointerText } from "./text";

const ENVS = ["dev", "hml", "qa", "prod"] as const;

export const NEW_SCHEMA_TEXT = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "properties": {},
  "required": []
}
`;

type Draft = Pick<Schema, "id" | "name" | "description" | "text" | "mode"> & { rules: Rule[] };

const emptyRule = (pattern = ""): Rule => ({ pattern, environments: [], connIds: [] });

function draftOf(s?: Schema, pattern?: string): Draft {
  if (s) return { id: s.id, name: s.name, description: s.description, text: s.text, mode: s.mode || "warn", rules: (s.rules ?? []).map((r) => ({ ...r, environments: r.environments ?? [], connIds: r.connIds ?? [] })) };
  return { id: "", name: "", description: "", text: NEW_SCHEMA_TEXT, mode: "warn", rules: [emptyRule(pattern)] };
}

const same = (a: Draft, b: Draft) => JSON.stringify(a) === JSON.stringify(b);

/** Mensagem de erro de schema (motivo do backend traduzido). */
export { schemaErrorText as schemaErrorTextForTest };
function schemaErrorText(err: unknown): string {
  const d = errorDetails(err);
  if (errorCode(err) === "invalid_argument" && d.reason?.startsWith("schema_")) return tr(`schema.err.${d.reason}` as MessageKey, d);
  return `${tr(errorKey(err))} — ${errorDetail(err)}`;
}

/** Caminho de arquivo para os scripts de teste (ETCD_STUDIO_SCRIPT). */
const testPath = () => (globalThis as { __ETCD_STUDIO_TEST_PATH?: string }).__ETCD_STUDIO_TEST_PATH;

/**
 * Aba "Schemas": JSON Schemas cadastrados no app e as regras que os
 * associam a chaves (padrão, ambiente, conexão). O modo diz se um problema
 * só avisa ou recusa a gravação (editor, terminal, importação, sincronização).
 */
export function SchemasTab() {
  const t = useT();
  const { list, loaded, intent } = useSchemas();
  const conns = useConnections((s) => s.connections);
  const [sel, setSel] = useState<string | null>(null); // id, "" = novo
  const [draft, setDraft] = useState<Draft | null>(null);
  const [base, setBase] = useState<Draft | null>(null);
  const [editorKey, setEditorKey] = useState(0);
  const [saveErr, setSaveErr] = useState("");
  const [busy, setBusy] = useState(false);
  const editor = useRef<CodeEditorHandle>(null);
  const dirty = !!draft && !!base && !same(draft, base);

  useEffect(() => {
    void useSchemas.getState().load().catch(() => {});
  }, []);

  const select = (id: string | null, pattern?: string) => {
    const s = id ? useSchemas.getState().list.find((x) => x.id === id) : undefined;
    if (id && !s) return;
    const d = id === null ? null : draftOf(s, pattern);
    setSel(id);
    setDraft(d);
    setBase(d && (id ? d : { ...d, rules: [emptyRule()], text: NEW_SCHEMA_TEXT }));
    setSaveErr("");
    setEditorKey((k) => k + 1);
  };

  /** Troca de seleção pedindo confirmação se há alterações. */
  const guarded = (fn: () => void) => {
    if (!dirty) return fn();
    useDialogs.getState().askConfirm({
      title: t("schema.discardTitle"),
      message: t("schema.discardMsg"),
      confirmLabel: t("schema.discard"),
      danger: true,
      onConfirm: fn,
    });
  };

  // pedido vindo do editor ("Schemas desta chave") ou do selo
  useEffect(() => {
    if (!intent || !loaded) return;
    guarded(() => (intent.schemaId ? select(intent.schemaId) : select("", intent.pattern)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [intent?.nonce, loaded]);

  const save = async () => {
    if (!draft) return;
    setBusy(true);
    setSaveErr("");
    try {
      const text = editor.current?.getText() ?? draft.text;
      const out = (await SchemaService.Save({ ...draft, text, updatedAt: 0 })) ?? [];
      useSchemas.getState().setList(out);
      const saved = draft.id ? out.find((x) => x.id === draft.id) : out.find((x) => x.name.toLowerCase() === draft.name.trim().toLowerCase());
      const d = draftOf(saved);
      setSel(saved?.id ?? null);
      setDraft(d);
      setBase(d);
      useActivity.getState().notify("success", t("schema.saved"), saved?.name ?? "");
    } catch (e) {
      setSaveErr(schemaErrorText(e));
    } finally {
      setBusy(false);
    }
  };

  const remove = () => {
    if (!draft?.id) return;
    useDialogs.getState().askConfirm({
      title: t("schema.deleteTitle"),
      message: t("schema.deleteMsg", { name: draft.name }),
      confirmLabel: t("schema.delete"),
      danger: true,
      onConfirm: async () => {
        try {
          useSchemas.getState().setList(await SchemaService.Delete(draft.id));
          select(null);
        } catch (e) {
          setSaveErr(schemaErrorText(e));
        }
      },
    });
  };

  const importFile = async () => {
    try {
      const path =
        testPath() ||
        (((await Dialogs.OpenFile({
          Title: t("schema.importTitle"),
          CanChooseFiles: true,
          Filters: [{ DisplayName: "JSON Schema (*.json)", Pattern: "*.json" }],
        })) as string) ?? "");
      if (!path) return;
      const text = await SchemaService.ReadFile(path);
      const name = path.split(/[\\/]/).pop()!.replace(/\.(schema\.)?json$/i, "");
      if (!draft || sel === null) {
        const d = { ...draftOf(), text, name };
        setSel("");
        setDraft(d);
        setBase({ ...draftOf(), name: "" });
      } else {
        setDraft({ ...draft, text, name: draft.name || name });
      }
      setEditorKey((k) => k + 1);
    } catch (e) {
      setSaveErr(schemaErrorText(e));
    }
  };

  return (
    <div className="flex h-full min-h-0">
      <aside className="flex w-72 shrink-0 flex-col border-r border-line">
        <div className="flex items-center gap-2 border-b border-line px-3 py-2">
          <FileCheck2 className="h-4 w-4 text-accent" />
          <h2 className="flex-1 text-sm font-semibold">{t("tabs.schemas")}</h2>
          <Button size="icon" variant="ghost" aria-label={t("schema.import")} title={t("schema.import")} onClick={() => void importFile()}>
            <FileUp className="h-3.5 w-3.5" />
          </Button>
          <Button size="sm" onClick={() => guarded(() => select(""))} data-new-schema>
            <Plus className="h-3.5 w-3.5" />
            {t("schema.new")}
          </Button>
        </div>
        <div className="min-h-0 flex-1 overflow-auto p-2">
          {loaded && list.length === 0 && sel !== "" && <p className="p-3 text-xs text-muted">{t("schema.emptyList")}</p>}
          {sel === "" && (
            <div className="mb-1 rounded-lg border border-accent/50 bg-accent/10 px-3 py-2 text-xs text-fg">{draft?.name || t("schema.untitled")}</div>
          )}
          {list.map((s) => (
            <button
              key={s.id}
              type="button"
              onClick={() => guarded(() => select(s.id))}
              className={cn("mb-1 flex w-full flex-col gap-0.5 rounded-lg px-3 py-2 text-left text-xs hover:bg-surface-hover", sel === s.id && "bg-surface-hover ring-1 ring-accent/50")}
              data-schema-item={s.name}
            >
              <span className="flex items-center gap-1.5">
                {s.error ? <XCircle className="h-3.5 w-3.5 shrink-0 text-danger" /> : null}
                <span className="truncate font-medium text-fg">{s.name}</span>
                <span className={cn("ml-auto shrink-0 rounded px-1.5 py-0.5 text-2xs", s.mode === "block" ? "bg-danger/15 text-danger" : "bg-warning/15 text-warning")}>
                  {t(s.mode === "block" ? "schema.mode.block" : "schema.mode.warn")}
                </span>
              </span>
              <span className="truncate font-mono text-2xs text-faint">{(s.rules ?? []).map((r) => r.pattern).join("  ·  ") || t("schema.noRules")}</span>
            </button>
          ))}
        </div>
      </aside>

      {!draft ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center text-sm text-muted">
          <FileCheck2 className="h-8 w-8 text-faint" />
          <p className="max-w-lg">{t("schema.intro")}</p>
          <p className="max-w-lg font-mono text-xs text-faint">{t("schema.patternHelp")}</p>
        </div>
      ) : (
        <div className="flex min-w-0 flex-1 flex-col">
          <div className="flex min-h-0 flex-1 gap-4 overflow-auto p-4">
            <div className="flex min-w-0 flex-1 flex-col gap-3">
              <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                <Field label={t("schema.name")} htmlFor="sc-name">
                  <Input id="sc-name" value={draft.name} onChange={(e) => setDraft({ ...draft, name: e.target.value })} maxLength={100} />
                </Field>
                <Field label={t("schema.modeLabel")} hint={t(draft.mode === "block" ? "schema.mode.blockHint" : "schema.mode.warnHint")}>
                  <Segmented<string>
                    label={t("schema.modeLabel")}
                    value={draft.mode}
                    onChange={(mode) => setDraft({ ...draft, mode })}
                    options={[
                      { value: "warn", label: t("schema.mode.warn") },
                      { value: "block", label: t("schema.mode.block") },
                    ]}
                  />
                </Field>
              </div>
              <Field label={t("schema.description")} htmlFor="sc-desc">
                <Textarea id="sc-desc" rows={2} value={draft.description} onChange={(e) => setDraft({ ...draft, description: e.target.value })} />
              </Field>
              <RulesEditor rules={draft.rules} onChange={(rules) => setDraft({ ...draft, rules })} conns={conns.map((c) => ({ id: c.id, name: c.name, env: c.environment }))} />
              <div className="flex min-h-[18rem] flex-1 flex-col gap-1.5">
                <span className="text-xs font-medium text-muted">{t("schema.document")}</span>
                <div className="min-h-0 flex-1 overflow-hidden rounded-xl border border-line bg-bg/60">
                  <CodeEditor
                    key={editorKey}
                    ref={editor}
                    initial={draft.text}
                    original={base?.text ?? draft.text}
                    format="json"
                    indent="2"
                    onDocChange={() => setDraft((d) => (d ? { ...d, text: editor.current?.getText() ?? d.text } : d))}
                    className="h-full"
                  />
                </div>
              </div>
            </div>
            <TestPanel draft={draft} />
          </div>
          <div className="flex shrink-0 items-center gap-2 border-t border-line px-4 py-2">
            {saveErr && (
              <p className="flex min-w-0 flex-1 items-start gap-1.5 text-xs text-danger select-text" data-save-error>
                <XCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                <span className="break-words">{saveErr}</span>
              </p>
            )}
            <div className="flex-1" />
            {draft.id && (
              <Button size="sm" variant="ghost" onClick={remove}>
                <Trash2 className="h-3.5 w-3.5" />
                {t("schema.delete")}
              </Button>
            )}
            <Button size="sm" variant="ghost" disabled={!dirty} onClick={() => select(sel, undefined)}>{t("schema.discard")}</Button>
            <Button size="sm" variant="selected" disabled={busy || (!dirty && !!draft.id)} onClick={() => void save()} data-save-schema>
              <Save className="h-3.5 w-3.5" />
              {t("schema.save")}
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}

function RulesEditor({ rules, onChange, conns }: { rules: Rule[]; onChange: (r: Rule[]) => void; conns: { id: string; name: string; env: string }[] }) {
  const t = useT();
  const set = (i: number, r: Partial<Rule>) => onChange(rules.map((x, j) => (j === i ? { ...x, ...r } : x)));
  const flip = (l: string[] | null, v: string) => ((l ?? []).includes(v) ? (l ?? []).filter((x) => x !== v) : [...(l ?? []), v]);
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-xs font-medium text-muted">{t("schema.rules")}</span>
      {rules.map((r, i) => (
        <div key={i} className="flex flex-wrap items-center gap-2 rounded-lg border border-line bg-surface/40 px-2 py-1.5" data-rule={i}>
          <Input
            value={r.pattern}
            onChange={(e) => set(i, { pattern: e.target.value })}
            placeholder="/config/*/app.json"
            aria-label={t("schema.pattern")}
            className="h-7 min-w-56 flex-1 font-mono text-xs"
          />
          <span className="flex items-center gap-1" title={t("schema.envsHint")}>
            {ENVS.map((e) => (
              <button
                key={e}
                type="button"
                onClick={() => set(i, { environments: flip(r.environments, e) })}
                className={cn("rounded opacity-40 transition-opacity hover:opacity-80", (r.environments ?? []).includes(e) && "opacity-100")}
                aria-pressed={(r.environments ?? []).includes(e)}
              >
                <EnvBadge env={e} />
              </button>
            ))}
          </span>
          <select
            value=""
            onChange={(e) => e.target.value && set(i, { connIds: [...(r.connIds ?? []), e.target.value] })}
            aria-label={t("schema.addConn")}
            className="h-7 rounded-lg border border-line-strong bg-surface/60 px-2 text-xs text-muted outline-none"
          >
            <option value="">{(r.connIds ?? []).length ? t("schema.addConn") : t("schema.allConns")}</option>
            {conns.filter((c) => !(r.connIds ?? []).includes(c.id)).map((c) => (
              <option key={c.id} value={c.id}>{c.name}</option>
            ))}
          </select>
          {(r.connIds ?? []).map((id) => (
            <span key={id} className="inline-flex items-center gap-1 rounded-full bg-surface-hover px-2 py-0.5 text-2xs">
              {conns.find((c) => c.id === id)?.name ?? id}
              <button type="button" aria-label={t("common.remove")} onClick={() => set(i, { connIds: (r.connIds ?? []).filter((x) => x !== id) })}>
                <X className="h-3 w-3" />
              </button>
            </span>
          ))}
          <Button size="icon" variant="ghost" aria-label={t("schema.removeRule")} title={t("schema.removeRule")} onClick={() => onChange(rules.filter((_, j) => j !== i))}>
            <Trash2 className="h-3.5 w-3.5" />
          </Button>
        </div>
      ))}
      <div className="flex items-center gap-3">
        <Button size="sm" variant="ghost" onClick={() => onChange([...rules, emptyRule()])}>
          <Plus className="h-3.5 w-3.5" />
          {t("schema.addRule")}
        </Button>
        <span className="font-mono text-2xs text-faint">{t("schema.patternHelp")}</span>
      </div>
    </div>
  );
}

/** Testar o schema (ainda não salvo) com um valor colado ou lido de uma chave. */
function TestPanel({ draft }: { draft: Draft }) {
  const t = useT();
  const all = useConnections((s) => s.connections);
  const statuses = useConnections((s) => s.statuses);
  const conns = useMemo(() => all.filter((c) => connState(statuses[c.id]) === "connected"), [all, statuses]);
  const [value, setValue] = useState("");
  const [format, setFormat] = useState("");
  const [connId, setConnId] = useState("");
  const [path, setPath] = useState("");
  const [res, setRes] = useState<SchemaResult | null>(null);
  const [err, setErr] = useState("");
  const [matches, setMatches] = useState<string | null>(null);
  const conn = connId || conns[0]?.id || "";
  const req = useMemo(() => ({ ...draft, updatedAt: 0 }), [draft]);

  useEffect(() => {
    let stale = false;
    const h = setTimeout(async () => {
      try {
        const r = await SchemaService.Test(req, value, format);
        if (!stale) {
          setRes(value.trim() ? r : null);
          setErr("");
        }
      } catch (e) {
        if (!stale) {
          setRes(null);
          setErr(schemaErrorText(e));
        }
      }
    }, 400);
    return () => {
      stale = true;
      clearTimeout(h);
    };
  }, [req, value, format]);

  const load = async () => {
    if (!conn || !path) return;
    try {
      const kv = await KeysService.GetKey(conn, textToId(path));
      setValue(kv.text);
      const ms = (await SchemaService.Matches(conn, path)) ?? [];
      setMatches(ms.length ? ms.map((m) => m.name).join(", ") : "");
    } catch (e) {
      setErr(`${t(errorKey(e))} — ${errorDetail(e)}`);
    }
  };

  const issues = res?.issues ?? [];
  return (
    <div className="flex w-96 shrink-0 flex-col gap-2" data-test-panel>
      <span className="text-xs font-medium text-muted">{t("schema.test")}</span>
      {err ? (
        <p className="flex items-start gap-1.5 text-xs text-danger select-text" data-compile-error>
          <XCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
          <span className="break-words">{err}</span>
        </p>
      ) : (
        <p className="flex items-center gap-1.5 text-xs text-success">
          <CheckCircle2 className="h-3.5 w-3.5" />
          {t("schema.compiles")}
        </p>
      )}
      <div className="flex items-center gap-1.5">
        <select value={conn} onChange={(e) => setConnId(e.target.value)} aria-label={t("schema.testConn")} className="h-7 max-w-32 rounded-lg border border-line-strong bg-surface/60 px-2 text-xs outline-none">
          {conns.length === 0 && <option value="">{t("schema.noConnected")}</option>}
          {conns.map((c) => (
            <option key={c.id} value={c.id}>{c.name}</option>
          ))}
        </select>
        <Input value={path} onChange={(e) => setPath(e.target.value)} placeholder={t("schema.testKey")} className="h-7 flex-1 font-mono text-xs" onKeyDown={(e) => e.key === "Enter" && void load()} />
        <Button size="sm" onClick={() => void load()} disabled={!conn || !path}>{t("schema.loadKey")}</Button>
      </div>
      {matches !== null && (
        <p className="text-2xs text-muted">{matches ? t("schema.keyUses", { names: matches }) : t("schema.keyUsesNone")}</p>
      )}
      <div className="flex items-center gap-2">
        <span className="text-2xs text-faint">{t("editor.formatLabel")}</span>
        <Segmented<string>
          label={t("editor.formatLabel")}
          value={format}
          onChange={setFormat}
          options={[
            { value: "", label: t("schema.auto") },
            { value: "json", label: "JSON" },
            { value: "yaml", label: "YAML" },
          ]}
        />
      </div>
      <Textarea value={value} onChange={(e) => setValue(e.target.value)} rows={10} placeholder={t("schema.testPlaceholder")} className="font-mono text-xs" data-test-value />
      {res && (
        <div className="flex min-h-0 flex-col gap-1 overflow-auto" data-test-result>
          {res.parseError ? (
            <p className="flex items-center gap-1.5 text-xs text-warning"><AlertTriangle className="h-3.5 w-3.5" />{res.parseError}</p>
          ) : issues.length === 0 ? (
            <p className="flex items-center gap-1.5 text-xs text-success"><CheckCircle2 className="h-3.5 w-3.5" />{t("schema.valueOk")}</p>
          ) : (
            issues.map((i, n) => (
              <p key={n} className={cn("text-xs", draft.mode === "block" ? "text-danger" : "text-warning")}>
                <span className="font-mono text-faint">{t("schema.at", { line: i.line })} · {pointerText(i.pointer)}</span> — {issueText(i)}
              </p>
            ))
          )}
        </div>
      )}
    </div>
  );
}
