import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  AlertTriangle,
  Binary,
  CheckCircle2,
  Copy,
  CopyPlus,
  Download,
  FileCheck2,
  FileX,
  GitCommitVertical,
  History as HistoryIcon,
  Lock,
  MoreHorizontal,
  Pin,
  Redo2,
  RefreshCw,
  Save,
  Search,
  Star,
  Trash2,
  Undo2,
  Wand2,
  Minimize2,
  XCircle,
  X,
  BookText,
} from "lucide-react";
import type { KeyBinding } from "@codemirror/view";
import * as KeysService from "@bindings/service/keysservice";
import * as EditService from "@bindings/service/editservice";
import * as SchemaService from "@bindings/service/schemaservice";
import type { Result as SchemaResult } from "@bindings/schema/models";
import type { Conflict, KeyValue } from "@bindings/explorer/models";
import type { Issue } from "@bindings/format/models";
import type { Entry } from "@bindings/history/models";
import type { Version } from "@bindings/mvcc/models";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Segmented } from "@/components/ui/segmented";
import { DropdownMenu } from "@/components/ui/menu";
import { cn } from "@/lib/utils";
import { displayOf } from "@/lib/keys";
import { errorCode, errorDetail, errorKey } from "@/lib/errors";
import { formatBytes } from "@/lib/format";
import { connState, useConnections } from "@/stores/connections";
import { useTabs } from "@/stores/tabs";
import { useContributeCommands, type PaletteItem } from "@/stores/commands";
import { useExplorer } from "@/stores/explorer";
import { useActivity } from "@/stores/activity";
import { useEditors } from "@/stores/editors";
import { useOperations } from "@/stores/operations";
import { currentLocale, useSettings, useT } from "@/stores/settings";
import type { MessageKey } from "@/lib/i18n";
import { Breadcrumb } from "@/features/explorer/Breadcrumb";
import { copyText, copyValue, openDir } from "@/features/explorer/actions";
import { deleteKey, duplicateKey } from "@/features/explorer/write-actions";
import { CodeEditor, type CodeEditorHandle } from "./CodeEditor";
import { DiffDialog, type DiffRequest } from "./DiffDialog";
import { ConflictDialog } from "./ConflictDialog";
import { HistoryPanel } from "./HistoryPanel";
import { VersionsPanel } from "@/features/history/VersionsPanel";
import { RevisionDialog, type RevisionRequest } from "@/features/history/RevisionDialog";
import { exportVersions, useTimeline, type KeyPanel } from "@/stores/timeline";
import { useKeyDocs } from "@/stores/keydocs";
import { KeyDocPanel } from "@/features/keydocs/KeyDocPanel";
import { EDIT_FORMATS, backendFormat, editFormatOf, indentOf, type EditFormat } from "./codemirror";
import { JsonVisual } from "./visual/JsonVisual";
import type { TextChange } from "./visual/jsonast";
import { issueText, pointerText } from "@/features/schemas/text";
import { openSchemas } from "@/features/schemas/open";

/** Validação ao digitar só abaixo disso (acima, só ao salvar/formatar). */
const LIVE_VALIDATE_MAX = 512 << 10;
const VALIDATE_DELAY_MS = 350;

type Status = "loading" | "ok" | "missing" | "error";

/** Aba de chave: visualizar e editar o valor, salvar com diff e conflito por revisão. */
export function KeyEditor({ tabId, connId, keyId }: { tabId: string; connId: string; keyId: string }) {
  const t = useT();
  const locale = currentLocale();
  const conn = useConnections((s) => s.connections.find((c) => c.id === connId));
  const sep = conn?.separator || "/";
  const readOnlyConn = !!conn?.readOnly;
  const indent = useSettings((s) => s.settings?.editorIndent ?? "2");
  const extVersion = useExplorer((s) => `${s.trees[connId]?.keyVersions[keyId] ?? 0}:${s.trees[connId]?.epoch ?? 0}`);
  const prefs = useExplorer((s) => s.trees[connId]?.prefs);
  const toggleBookmark = useExplorer((s) => s.toggleBookmark);
  const notify = useActivity((s) => s.notify);
  const setDirtyStore = useEditors((s) => s.setDirty);
  const path = displayOf(keyId);

  const [kv, setKv] = useState<KeyValue | null>(null);
  const [status, setStatus] = useState<Status>("loading");
  const [err, setErr] = useState("");
  // Alterações no editor bruto e na visão formatada (editável) contam juntas.
  const [rawDirty, setRawDirty] = useState(false);
  const [fmtDirty, setFmtDirty] = useState(false);
  const dirty = rawDirty || fmtDirty;
  const [fmtNonce, setFmtNonce] = useState(0);
  const [fmtOverride, setFmtOverride] = useState<EditFormat | null>(null);
  const [issues, setIssues] = useState<Issue[]>([]);
  const [view, setView] = useState<"raw" | "formatted" | "visual">("raw");
  /** Texto mostrado no modo visual (o do editor bruto, a cada mudança). */
  const [visualText, setVisualText] = useState("");
  /** Validação pelos JSON Schemas da chave (null: ainda não validou). */
  const [schemaRes, setSchemaRes] = useState<SchemaResult | null>(null);
  const schemaSeq = useRef(0);
  const schemaRef = useRef<SchemaResult | null>(null);
  const [formatted, setFormatted] = useState<{ text: string } | { error: string } | null>(null);
  const [outside, setOutside] = useState<null | "changed" | "changedDirty" | "deletedDirty">(null);
  const [diff, setDiff] = useState<DiffRequest | null>(null);
  const [conflict, setConflict] = useState<{ c: Conflict; mine: string } | null>(null);
  const panel = useTimeline((s) => s.panels[tabId]);
  const historyOpen = panel === "local";
  const mvccOpen = panel === "mvcc";
  const docsOpen = panel === "docs";
  const hasDoc = useKeyDocs((s) => !!s.byConn[connId]?.[keyId]);
  const togglePanel = (p: KeyPanel) => useTimeline.getState().togglePanel(tabId, p);
  const closePanel = () => useTimeline.getState().setPanel(tabId, null);
  const [revision, setRevision] = useState<RevisionRequest | null>(null);
  const [writes, setWrites] = useState(0);

  const editor = useRef<CodeEditorHandle>(null);
  const fmtEditor = useRef<CodeEditorHandle>(null);
  const viewRef = useRef(view);
  viewRef.current = view;
  const fmtDirtyRef = useRef(false);
  fmtDirtyRef.current = fmtDirty;
  const kvRef = useRef<KeyValue | null>(null);
  kvRef.current = kv;
  const dirtyRef = useRef(false);
  dirtyRef.current = dirty;
  const first = useRef(true);
  const validateTimer = useRef<ReturnType<typeof setTimeout>>(undefined);

  const fmt: EditFormat = fmtOverride ?? editFormatOf(kv?.format ?? "text");
  const binary = kv?.format === "binary" || kv?.format === "kubernetes";
  const editable = status === "ok" && !!kv && !binary && !kv.truncated && !readOnlyConn;
  const lockReason: MessageKey | null = !kv
    ? null
    : binary
      ? null
      : kv.truncated
        ? "editor.lockTruncated"
        : readOnlyConn
          ? "editor.lockReadOnly"
          : null;

  const onDirtyChange = useCallback((d: boolean) => setRawDirty(d), []);
  useEffect(() => setDirtyStore(tabId, dirty), [tabId, dirty, setDirtyStore]);
  useEffect(() => () => setDirtyStore(tabId, false), [tabId, setDirtyStore]);
  // aba fechada (ou levada para outra janela, que leva o painel no TabSpec)
  useEffect(() => () => useTimeline.getState().setPanel(tabId, null), [tabId]);

  /** Texto do editor em uso: a visão formatada, se foi editada; senão o bruto. */
  const activeText = () =>
    viewRef.current === "formatted" && fmtDirtyRef.current && fmtEditor.current ? fmtEditor.current.getText() : (editor.current?.getText() ?? "");
  const activeEditor = () => (viewRef.current === "formatted" && fmtEditor.current ? fmtEditor.current : editor.current);

  /** Aplica um valor lido do servidor como nova base (descarta edições). */
  const adopt = (v: KeyValue) => {
    setKv(v);
    kvRef.current = v;
    setStatus("ok");
    setOutside(null);
    setFormatted(null);
    setFmtDirty(false);
    editor.current?.resetTo(v.text);
  };

  const load = async (mode: "initial" | "external" | "manual") => {
    try {
      const v = await KeysService.GetKey(connId, keyId);
      const cur = kvRef.current;
      // A própria escrita, nada mudou, ou resposta atrasada de uma leitura
      // iniciada antes de salvar (revisões só crescem): mantém a base atual.
      if (mode === "external" && cur && v.modRevision <= cur.modRevision) return;
      if (mode === "external" && cur && dirtyRef.current) {
        setOutside("changedDirty"); // não descarta o que está sendo editado; salvar vai dar conflito
        return;
      }
      adopt(v);
      if (mode === "external" && cur) setOutside("changed");
    } catch (e) {
      if (errorCode(e) === "not_found") {
        if (mode === "external" && dirtyRef.current) {
          setOutside("deletedDirty");
          return;
        }
        setStatus("missing");
        if (mode === "external") notify("info", t("viewer.deletedOutside", { key: path }));
      } else {
        setStatus("error");
        setErr(`${t(errorKey(e))} — ${errorDetail(e)}`);
      }
    }
  };

  useEffect(() => {
    void load(first.current ? "initial" : "external");
    first.current = false;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connId, keyId, extVersion]);

  // aba aberta antes de conectar (sessão reaberta, reconexão): carrega quando a conexão voltar
  const online = useConnections((s) => connState(s.statuses[connId]) === "connected");
  useEffect(() => {
    if (online && status === "error") void load("initial");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [online]);

  // Validação com atraso enquanto digita.
  const validateSchema = useCallback(
    async (text: string, f: EditFormat) => {
      const seq = ++schemaSeq.current;
      try {
        const r = await SchemaService.Validate(connId, keyId, f === "text" ? "" : f, text);
        // uma validação mais nova já foi pedida: esta resposta (lenta) tem
        // posições de um texto antigo
        if (seq !== schemaSeq.current) return;
        schemaRef.current = r;
        setSchemaRes(r);
      } catch {
        /* schema é ajuda; sem sessão, sem validação */
      }
    },
    [connId, keyId],
  );
  const validateNow = useCallback(
    async (text: string, f: EditFormat): Promise<Issue[]> => {
      if (f === "text") {
        setIssues([]);
        await validateSchema(text, f);
        return [];
      }
      const is = (await EditService.Validate(backendFormat(f), text)) ?? [];
      setIssues(is);
      if (!is.length) await validateSchema(text, f);
      else if (schemaRef.current) {
        schemaSeq.current++; // descarta uma validação de schema ainda em voo
        // sintaxe inválida: os problemas de schema antigos já não valem
        const r = { ...schemaRef.current, issues: [], blocked: false, parseError: "syntax" };
        schemaRef.current = r;
        setSchemaRes(r);
      }
      return is;
    },
    [validateSchema],
  );
  const scheduleValidate = useCallback(() => {
    clearTimeout(validateTimer.current);
    validateTimer.current = setTimeout(() => {
      const text = activeText();
      if (text.length <= LIVE_VALIDATE_MAX) void validateNow(text, fmt);
    }, VALIDATE_DELAY_MS);
  }, [fmt, validateNow]);
  useEffect(() => {
    if (status === "ok" && kv && !binary) scheduleValidate();
    return () => clearTimeout(validateTimer.current);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fmt, status, kv?.modRevision]);

  /** JSON guardado numa linha só: editar formatado oferece salvar compacto. */
  const rawIsCompact = () => {
    const raw = editor.current?.getText() ?? "";
    return fmt === "json" && raw.trim() !== "" && !raw.includes("\n");
  };

  /**
   * Leva as edições da visão formatada para o editor bruto, no estilo dele
   * (JSON compacto continua compacto). Chamado ao voltar para o bruto ou
   * antes de reformatar (troca de formato ou de indentação).
   */
  const foldIntoRaw = async () => {
    if (!fmtDirtyRef.current || !fmtEditor.current) return;
    const edited = fmtEditor.current.getText();
    let text = edited;
    if (rawIsCompact()) {
      try {
        text = await EditService.Minify(backendFormat(fmt), edited);
      } catch {
        /* inválido: vai como está */
      }
      // Descartou, salvou ou continuou editando enquanto o backend
      // compactava: o resultado já não vale.
      if (!fmtDirtyRef.current || fmtEditor.current?.getText() !== edited) return;
    }
    editor.current?.replaceAll(text);
    fmtDirtyRef.current = false;
    setFmtDirty(false);
  };

  const changeView = async (v: "raw" | "formatted" | "visual") => {
    if (v !== "formatted") {
      await foldIntoRaw();
      if (fmtDirtyRef.current) return; // a dobra foi interrompida (edição no meio): fica no formatado
    }
    if (v === "visual") setVisualText(editor.current?.getText() ?? "");
    setView(v);
  };
  // o modo visual é só de JSON
  useEffect(() => {
    if (view === "visual" && fmt !== "json") setView("raw");
  }, [view, fmt]);
  const onRawDocChange = useCallback(() => {
    scheduleValidate();
    if (viewRef.current === "visual") setVisualText(editor.current?.getText() ?? "");
  }, [scheduleValidate]);
  const applyVisual = useCallback((changes: TextChange[]) => editor.current?.apply(changes), []);

  // problemas de schema como marcas no editor (vermelho: bloquear; amarelo: avisar)
  const allIssues = useMemo(
    () => [
      ...issues,
      ...(schemaRes?.issues ?? []).map((i) => ({ line: i.line, column: i.column, message: `${i.schema}: ${issueText(i)}`, severity: i.mode === "block" ? ("error" as const) : ("warning" as const) })),
    ],
    [issues, schemaRes],
  );
  const schemaWarning = (): ReactNode => {
    const r = schemaRef.current;
    if (!r || (!(r.issues ?? []).length && !r.parseError) || r.parseError === "syntax") return undefined;
    return (
      <p className={cn("flex items-center gap-2 text-xs", r.blocked ? "text-danger" : "text-warning")}>
        <FileCheck2 className="h-3.5 w-3.5" />
        {r.blocked
          ? t("schema.saveBlocked", { n: (r.issues ?? []).length, schema: (r.issues ?? []).find((i) => i.mode === "block")?.schema ?? r.schemas?.[0]?.name ?? "" })
          : t("schema.saveWarn", { n: (r.issues ?? []).length })}
      </p>
    );
  };

  // Visualização formatada: editável quando a chave é; salvar daqui grava o
  // texto formatado (ou compacto, se o original era).
  useEffect(() => {
    if (view !== "formatted" || !kv) return;
    let stale = false;
    void (async () => {
      await foldIntoRaw();
      const text = editor.current?.getText() ?? kv.text;
      if (fmt === "text") {
        setFormatted({ error: t("editor.noFormatter") });
        return;
      }
      try {
        const out = await EditService.Pretty(backendFormat(fmt), text, indentOf(indent).backend);
        if (!stale) setFormatted({ text: out });
      } catch (e) {
        if (!stale) setFormatted({ error: `${t(errorKey(e))} — ${errorDetail(e)}` });
      }
      if (!stale) setFmtDirty(false);
    })();
    return () => {
      stale = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [view, fmt, indent, kv?.modRevision, fmtNonce]);

  const formatLabel = (f: string) => t(`format.${f}` as MessageKey);

  // ---- ações ----

  const doSave = async (text: string, expect: number) => {
    const res = await EditService.Save(connId, keyId, text, expect);
    if (!res.ok && res.conflict) {
      setConflict({ c: res.conflict, mine: text });
      return false;
    }
    const base = kvRef.current!;
    const next: KeyValue = {
      ...base,
      text,
      size: new TextEncoder().encode(text).length,
      modRevision: res.modRevision,
      version: base.version + 1,
      revision: res.revision,
    };
    setKv(next);
    kvRef.current = next;
    setOutside(null);
    setWrites((w) => w + 1);
    useOperations.getState().bump();
    notify("success", t("editor.saved"), t("editor.savedRev", { rev: res.modRevision }));
    return true;
  };

  /**
   * Salva um texto vindo da visão formatada. Ele vai antes para o editor
   * bruto (que passa a ter exatamente o que será gravado): salvou, o bruto
   * fica igual à nova base; deu conflito, as edições continuam lá, marcadas
   * como não salvas. Sem isso, a reformatação disparada pela nova revisão
   * podia dobrar as edições de volta para o bruto e deixar a aba "não salva".
   */
  const saveText = async (text: string, expect: number) => {
    editor.current?.replaceAll(text);
    fmtDirtyRef.current = false;
    setFmtDirty(false);
    await doSave(text, expect);
  };

  const save = async () => {
    if (!editable || !kv) return;
    if (!dirtyRef.current) return;
    if (viewRef.current === "formatted" && fmtDirtyRef.current && fmtEditor.current && formatted && "text" in formatted) {
      await saveFormatted(fmtEditor.current.getText(), formatted.text);
      return;
    }
    const text = editor.current?.getText() ?? "";
    let is: Issue[] = [];
    try {
      is = await validateNow(text, fmt);
    } catch {
      /* validação é aviso; salvar não depende dela */
    }
    setDiff({
      title: t("editor.saveTitle"),
      description: t("editor.saveDesc", { key: path, rev: kv.modRevision }),
      a: kv.text,
      b: text,
      aLabel: t("editor.diffOriginal", { rev: kv.modRevision }),
      bLabel: t("editor.diffEdited"),
      format: fmt,
      warning: is.length ? (
        <p className="flex items-center gap-2 text-xs text-warning">
          <AlertTriangle className="h-3.5 w-3.5" />
          {t("editor.saveInvalid", { format: formatLabel(fmt), line: is[0].line, message: is[0].message })}
        </p>
      ) : (
        schemaWarning()
      ),
      actions: [{ label: t("editor.save"), run: async () => void (await doSave(text, kv.modRevision)) }],
    });
  };

  /**
   * Salvar a partir da visão formatada. O diff compara com o valor
   * formatado (legível mesmo quando o original é JSON numa linha só). Se o
   * original era compacto, salvar compacto é o padrão e formatado é a opção.
   */
  const saveFormatted = async (edited: string, base: string) => {
    if (!kv) return;
    let is: Issue[] = [];
    try {
      is = await validateNow(edited, fmt);
    } catch {
      /* aviso só */
    }
    let compact: string | null = null;
    if (rawIsCompact() && !is.length) {
      try {
        compact = await EditService.Minify(backendFormat(fmt), edited);
      } catch {
        compact = null;
      }
    }
    const rev = kv.modRevision;
    setDiff({
      title: t("editor.saveTitle"),
      description: compact !== null ? t("editor.saveFormattedDesc", { key: path, rev }) : t("editor.saveDesc", { key: path, rev }),
      a: base,
      b: edited,
      aLabel: t("editor.diffFormattedBase", { rev }),
      bLabel: t("editor.diffEdited"),
      format: fmt,
      warning: is.length ? (
        <p className="flex items-center gap-2 text-xs text-warning">
          <AlertTriangle className="h-3.5 w-3.5" />
          {t("editor.saveInvalid", { format: formatLabel(fmt), line: is[0].line, message: is[0].message })}
        </p>
      ) : (
        schemaWarning()
      ),
      actions:
        compact !== null
          ? [
              { label: t("editor.saveFormatted"), variant: "normal" as const, run: () => saveText(edited, rev) },
              { label: t("editor.saveCompact"), run: () => saveText(compact, rev) },
            ]
          : [{ label: t("editor.save"), run: () => saveText(edited, rev) }],
    });
  };

  const transform = async (kind: "pretty" | "minify") => {
    if (!editable || viewRef.current !== "raw") return;
    const text = editor.current?.getText() ?? "";
    try {
      const out = kind === "pretty" ? await EditService.Pretty(backendFormat(fmt), text, indentOf(indent).backend) : await EditService.Minify(backendFormat(fmt), text);
      if (out === text) {
        notify("info", t("editor.alreadyFormatted"));
        return;
      }
      setDiff({
        title: kind === "pretty" ? t("editor.formatTitle") : t("editor.minifyTitle"),
        a: text,
        b: out,
        aLabel: t("editor.diffCurrent"),
        bLabel: kind === "pretty" ? t("editor.diffFormatted") : t("editor.diffMinified"),
        format: fmt,
        warning: fmt === "toml" && kind === "pretty" ? <p className="text-xs text-warning">{t("editor.tomlWarning")}</p> : undefined,
        actions: [{ label: t("editor.apply"), run: () => editor.current?.replaceAll(out) }],
      });
    } catch (e) {
      notify("error", t(errorKey(e)), errorDetail(e));
    }
  };

  const discard = () => {
    if (!kv) return;
    editor.current?.resetTo(kv.text);
    if (fmtDirtyRef.current) {
      setFmtDirty(false);
      fmtDirtyRef.current = false; // a reformatação abaixo não deve aproveitar as edições
      setFmtNonce((n) => n + 1);
    }
  };

  const openHistoryEntry = async (e: Entry) => {
    try {
      const v = await EditService.HistoryValues(connId, e.id);
      const actions = [];
      if (editable && e.hasAfter) actions.push({ label: t("history.useAfter"), variant: "normal" as const, run: () => editor.current?.replaceAll(v.after) });
      if (editable && e.hasBefore) actions.push({ label: t("history.useBefore"), variant: "normal" as const, run: () => editor.current?.replaceAll(v.before) });
      // Chave excluída (lote ou exclusão simples): recriar com o valor guardado.
      // Revisão 0 = só grava se a chave continuar inexistente.
      if (status === "missing" && !readOnlyConn && e.hasBefore)
        actions.push({
          label: t("history.recreate"),
          variant: "selected" as const,
          run: async () => {
            await EditService.Save(connId, keyId, v.before, 0);
            setWrites((w) => w + 1);
            useOperations.getState().bump();
            notify("success", t("history.recreated"), path);
            await load("manual");
          },
        });
      setDiff({
        title: t(`history.action.${e.action}` as MessageKey),
        description: new Intl.DateTimeFormat(locale, { dateStyle: "full", timeStyle: "medium" }).format(new Date(e.at)),
        a: v.before,
        b: v.after,
        aLabel: e.hasBefore ? t("history.before", { rev: e.revBefore }) : t("history.notExisting"),
        bLabel: e.hasAfter ? t("history.after", { rev: e.revAfter }) : t("history.deleted"),
        format: fmt,
        actions,
      });
    } catch (err2) {
      notify("error", t(errorKey(err2)), errorDetail(err2));
    }
  };

  /** Linha do tempo: uma versão (contra a atual, pode restaurar) ou duas entre si. */
  const openRevision = (a: Version | null, b: Version, sameAsCurrent: boolean) =>
    setRevision({
      sameAsCurrent,
      connId,
      keyId,
      a: a ? a.modRevision : 0,
      b: b.modRevision,
      canRestore: !a && !readOnlyConn,
      env: conn?.environment ?? "",
      connName: conn?.name ?? "",
    });
  const onReverted = () => {
    setWrites((w) => w + 1);
    void load(status === "missing" ? "manual" : "external");
  };

  const keys: KeyBinding[] = useMemo(
    () => [
      { key: "Mod-s", preventDefault: true, run: () => (void save(), true) },
      { key: "Mod-Shift-f", preventDefault: true, run: () => (void transform("pretty"), true) },
    ],
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [kv, fmt, indent, editable, view, fmtDirty, formatted],
  );

  const isFav = (prefs?.favorites ?? []).some((b) => !b.isDir && b.id === keyId);
  const isPinned = (prefs?.pinned ?? []).some((b) => !b.isDir && b.id === keyId);
  const env = conn?.environment ?? "";

  // Command Palette: ações do editor desta aba enquanto ela está ativa
  const isActiveTab = useTabs((s) => s.activeId === tabId);
  useContributeCommands(`editor:${tabId}`, isActiveTab && status === "ok", () => {
    const cat = `${t("cmd.cat.editor")}: ${path}`;
    const item = (id: string, title: string, run: () => void, extra: Partial<PaletteItem> = {}): PaletteItem => ({ id: `editor.${id}`, title, category: cat, run, ...extra });
    return [
      item("save", t("editor.save"), () => void save(), { keys: "Ctrl+S", disabled: !dirty || !editable }),
      item("discard", t("editor.discard"), discard, { disabled: !dirty }),
      item("viewRaw", `${t("editor.view")}: ${t("editor.viewRaw")}`, () => void changeView("raw"), { disabled: view === "raw" }),
      item("viewFormatted", `${t("editor.view")}: ${t("editor.viewFormatted")}`, () => void changeView("formatted"), { disabled: view === "formatted" }),
      item("viewVisual", `${t("editor.view")}: ${t("editor.viewVisual")}`, () => void changeView("visual"), { disabled: view === "visual" || fmt !== "json" }),
      item("schemas", t("schema.forKey"), () => openSchemas(schemaRes?.schemas?.length ? { schemaId: schemaRes.schemas[0].id } : { pattern: path })),
      item("format", t("editor.format"), () => void transform("pretty"), { disabled: !editable || fmt === "text" || view !== "raw" }),
      item("minify", t("editor.minify"), () => void transform("minify"), { disabled: !editable || fmt !== "json" || view !== "raw" }),
      item("undo", t("editor.undo"), () => activeEditor()?.undo(), { keys: "Ctrl+Z", disabled: !editable }),
      item("redo", t("editor.redo"), () => activeEditor()?.redo(), { keys: "Ctrl+Shift+Z", disabled: !editable }),
      item("search", t("editor.search"), () => activeEditor()?.openSearch(), { keys: "Ctrl+F" }),
      item("history", t("history.title"), () => togglePanel("local")),
      item("timeline", t("mvcc.title"), () => togglePanel("mvcc")),
      item("docs", t("doc.title"), () => togglePanel("docs")),
      item("exportVersions", t("mvcc.export"), () => void exportVersions(connId, keyId)),
      item("refresh", t("tree.refresh"), () => void load("manual")),
    ];
  });

  return (
    <div className="flex h-full flex-col">
      <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-line px-4 py-2">
        <Breadcrumb id={keyId} sep={sep} onDir={(p) => openDir(connId, p)} />
        {dirty && <span className="rounded-full bg-warning/15 px-2 py-0.5 text-2xs font-medium text-warning">{t("editor.unsaved")}</span>}
        <div className="flex-1" />
        <Button size="sm" variant="ghost" onClick={() => void copyText(path)}>
          <Copy className="h-3.5 w-3.5" />
          {t("tree.copyPath")}
        </Button>
        <Button size="sm" variant="ghost" onClick={() => void copyValue(connId, keyId)} disabled={status !== "ok"}>
          <Copy className="h-3.5 w-3.5" />
          {kv?.base64 ? t("viewer.copyBase64") : t("tree.copyValue")}
        </Button>
        <Button size="icon" variant="ghost" aria-label={isFav ? t("tree.unfavorite") : t("tree.favorite")} title={isFav ? t("tree.unfavorite") : t("tree.favorite")}
          onClick={() => void toggleBookmark(connId, "favorite", { id: keyId, path, isDir: false })}>
          <Star className={cn("h-3.5 w-3.5", isFav && "fill-warning text-warning")} />
        </Button>
        <Button size="icon" variant="ghost" aria-label={isPinned ? t("tree.unpin") : t("tree.pin")} title={isPinned ? t("tree.unpin") : t("tree.pin")}
          onClick={() => void toggleBookmark(connId, "pinned", { id: keyId, path, isDir: false })}>
          <Pin className={cn("h-3.5 w-3.5", isPinned && "text-accent")} />
        </Button>
        <Button size="icon" variant="ghost" aria-label={t("history.title")} title={t("history.title")} onClick={() => togglePanel("local")}>
          <HistoryIcon className={cn("h-3.5 w-3.5", historyOpen && "text-accent")} />
        </Button>
        <Button size="icon" variant="ghost" aria-label={t("mvcc.title")} title={t("mvcc.title")} onClick={() => togglePanel("mvcc")}>
          <GitCommitVertical className={cn("h-3.5 w-3.5", mvccOpen && "text-accent")} />
        </Button>
        <Button size="icon" variant="ghost" aria-label={t("doc.title")} title={t("doc.title")} onClick={() => togglePanel("docs")} data-doc-toggle>
          <BookText className={cn("h-3.5 w-3.5", (docsOpen || hasDoc) && "text-accent")} />
        </Button>
        <Button size="icon" variant="ghost" aria-label={t("tree.refresh")} title={dirty ? t("editor.reloadDiscards") : t("tree.refresh")}
          onClick={() => void load("manual")}>
          <RefreshCw className="h-3.5 w-3.5" />
        </Button>
        <DropdownMenu
          trigger={
            <Button size="icon" variant="ghost" aria-label={t("editor.more")} title={t("editor.more")}>
              <MoreHorizontal className="h-3.5 w-3.5" />
            </Button>
          }
          items={[
            { label: t("write.duplicate"), icon: <CopyPlus className="h-3.5 w-3.5" />, disabled: readOnlyConn || status !== "ok", onSelect: () => duplicateKey(connId, keyId) },
            { label: t("mvcc.export"), icon: <Download className="h-3.5 w-3.5" />, onSelect: () => void exportVersions(connId, keyId) },
            { label: t("schema.forKey"), icon: <FileCheck2 className="h-3.5 w-3.5" />, onSelect: () => openSchemas(schemaRes?.schemas?.length ? { schemaId: schemaRes.schemas[0].id } : { pattern: path }) },
            {
              label: t("write.delete"),
              icon: <Trash2 className="h-3.5 w-3.5" />,
              danger: true,
              separatorBefore: true,
              disabled: readOnlyConn || status !== "ok",
              onSelect: () => deleteKey(connId, keyId, kv?.modRevision ?? 0, env),
            },
          ]}
        />
      </div>

      {status === "loading" && (
        <div className="flex flex-col gap-3 p-5">
          <Skeleton className="h-16" />
          <Skeleton className="h-64" />
        </div>
      )}
      {status === "missing" && (
        <div className="flex min-h-0 flex-1">
          <div className="flex flex-1 flex-col">
            <Empty icon={<FileX className="h-6 w-6" />} text={t("viewer.missing")} />
            {!panel && (
              <div className="flex justify-center gap-2 pb-8">
                <Button size="sm" onClick={() => useTimeline.getState().setPanel(tabId, "local")}>
                  <HistoryIcon className="h-3.5 w-3.5" />
                  {t("history.title")}
                </Button>
                <Button size="sm" onClick={() => useTimeline.getState().setPanel(tabId, "mvcc")}>
                  <GitCommitVertical className="h-3.5 w-3.5" />
                  {t("mvcc.title")}
                </Button>
              </div>
            )}
          </div>
          {historyOpen && <HistoryPanel connId={connId} keyId={keyId} version={writes} onOpen={(e) => void openHistoryEntry(e)} onClose={closePanel} />}
          {mvccOpen && (
            <VersionsPanel connId={connId} keyId={keyId} version={`${extVersion}:${writes}`} missing={status === "missing"} onCompare={openRevision} onClose={closePanel} />
          )}
          {docsOpen && <DocsSidePanel connId={connId} keyId={keyId} onClose={closePanel} />}
        </div>
      )}
      {status === "error" && <Empty icon={<AlertTriangle className="h-6 w-6 text-danger" />} text={err} />}

      {status === "ok" && kv && (
        <div className="flex min-h-0 flex-1">
          <div className="flex min-w-0 flex-1 flex-col gap-3 p-4">
            {outside && (
              <div className={cn(
                "flex items-center gap-2 rounded-lg border px-3 py-1.5 text-xs",
                outside === "changed" ? "border-accent-2/40 bg-accent-2/10 text-accent-2-light" : "border-warning/40 bg-warning/10 text-warning",
              )}>
                {outside === "changed" ? <RefreshCw className="h-3.5 w-3.5" /> : <AlertTriangle className="h-3.5 w-3.5" />}
                {outside === "changed" && t("viewer.changedOutside", { rev: kv.modRevision })}
                {outside === "changedDirty" && t("editor.changedWhileEditing")}
                {outside === "deletedDirty" && t("editor.deletedWhileEditing")}
                {outside !== "changed" && (
                  <button className="ml-2 underline hover:text-fg" onClick={() => void load("manual")}>{t("editor.reloadDiscard")}</button>
                )}
                <button className="ml-auto text-muted hover:text-fg" onClick={() => setOutside(null)}>{t("common.close")}</button>
              </div>
            )}
            <dl className="grid shrink-0 grid-cols-2 gap-x-6 gap-y-1.5 rounded-xl border border-line bg-surface/50 px-4 py-3 text-xs md:grid-cols-4">
              <Meta k={t("viewer.format")} v={formatLabel(kv.format)} />
              <Meta k={t("viewer.size")} v={`${formatBytes(kv.size, locale)}${kv.size >= 1024 ? ` (${kv.size.toLocaleString(locale)} B)` : ""}`} />
              <Meta k={t("viewer.version")} v={kv.version.toLocaleString(locale)} />
              <Meta k={t("viewer.lease")} v={kv.lease ? `${kv.lease.toString(16)} · ${kv.leaseTtl >= 0 ? t("viewer.ttl", { s: kv.leaseTtl }) : t("viewer.ttlUnknown")}` : t("viewer.noLease")} />
              <Meta k={t("viewer.createRevision")} v={kv.createRevision.toLocaleString(locale)} />
              <Meta k={t("viewer.modRevision")} v={kv.modRevision.toLocaleString(locale)} />
              <Meta k={t("viewer.readAt")} v={kv.revision.toLocaleString(locale)} />
              {kv.binaryKey && <Meta k={t("viewer.keyName")} v={t("viewer.binaryKey")} />}
            </dl>

            {binary ? (
              <div className="flex min-h-0 flex-1 flex-col gap-2">
                <p className="flex items-center gap-2 text-xs text-muted">
                  <Binary className="h-3.5 w-3.5 text-warning" />
                  {kv.format === "kubernetes" ? t("viewer.kubernetes") : t("viewer.binary")}
                </p>
                <pre className="min-h-0 flex-1 overflow-auto rounded-xl border border-line bg-bg/60 p-3 font-mono text-xs leading-5 text-muted select-text">{kv.hex}</pre>
              </div>
            ) : (
              <>
                <div className="flex shrink-0 flex-wrap items-center gap-1.5">
                  <label className="flex items-center gap-1.5 text-xs text-muted">
                    {t("editor.formatLabel")}
                    <select
                      value={fmtOverride ?? "auto"}
                      onChange={(e) => setFmtOverride(e.target.value === "auto" ? null : (e.target.value as EditFormat))}
                      className="h-7 rounded-lg border border-line-strong bg-surface/60 px-2 text-xs text-fg outline-none focus:border-accent"
                    >
                      <option value="auto">{t("editor.formatAuto", { format: formatLabel(editFormatOf(kv.format)) })}</option>
                      {EDIT_FORMATS.map((f) => (
                        <option key={f} value={f}>{formatLabel(f)}</option>
                      ))}
                    </select>
                  </label>
                  <ValidationBadge fmt={fmt} issues={issues} label={formatLabel(fmt)} />
                  <SchemaBadge res={schemaRes} onGoto={(l, c) => activeEditor()?.goto(l, c)} />
                  <div className="mx-1 h-4 w-px bg-line" />
                  <Segmented<"raw" | "formatted" | "visual">
                    label={t("editor.view")}
                    value={view}
                    onChange={(v) => void changeView(v)}
                    options={[
                      { value: "raw", label: t("editor.viewRaw") },
                      { value: "formatted", label: t("editor.viewFormatted") },
                      ...(fmt === "json" ? [{ value: "visual" as const, label: t("editor.viewVisual") }] : []),
                    ]}
                  />
                  <div className="flex-1" />
                  <Tool icon={<Undo2 className="h-3.5 w-3.5" />} label={t("editor.undo")} kbd="Ctrl+Z" disabled={!editable} onClick={() => activeEditor()?.undo()} />
                  <Tool icon={<Redo2 className="h-3.5 w-3.5" />} label={t("editor.redo")} kbd="Ctrl+Shift+Z" disabled={!editable} onClick={() => activeEditor()?.redo()} />
                  <Tool icon={<Search className="h-3.5 w-3.5" />} label={t("editor.search")} kbd="Ctrl+F" onClick={() => activeEditor()?.openSearch()} />
                  <Tool icon={<Wand2 className="h-3.5 w-3.5" />} label={t("editor.format")} kbd="Ctrl+Shift+F" disabled={!editable || fmt === "text" || view !== "raw"} onClick={() => void transform("pretty")} />
                  <Tool icon={<Minimize2 className="h-3.5 w-3.5" />} label={t("editor.minify")} disabled={!editable || fmt !== "json" || view !== "raw"} onClick={() => void transform("minify")} />
                  <div className="mx-1 h-4 w-px bg-line" />
                  <Button size="sm" variant="ghost" onClick={discard} disabled={!dirty}>{t("editor.discard")}</Button>
                  <Button size="sm" variant="selected" onClick={() => void save()} disabled={!dirty || !editable} title={`${t("editor.save")} (Ctrl+S)`}>
                    <Save className="h-3.5 w-3.5" />
                    {t("editor.save")}
                  </Button>
                </div>
                {lockReason && (
                  <p className="flex shrink-0 items-center gap-2 text-xs text-warning">
                    <Lock className="h-3.5 w-3.5" />
                    {t(lockReason, { size: formatBytes(kv.size, locale) })}
                  </p>
                )}
                <div className="relative min-h-0 flex-1 overflow-hidden rounded-xl border border-line bg-bg/60">
                  <CodeEditor
                    ref={editor}
                    initial={kv.text}
                    original={kv.text}
                    format={fmt}
                    indent={indent}
                    readOnly={!editable}
                    issues={allIssues}
                    keys={keys}
                    onDirtyChange={onDirtyChange}
                    onDocChange={onRawDocChange}
                    className={cn("h-full", view !== "raw" && "hidden")}
                  />
                  {view === "visual" && (
                    <div className="absolute inset-0">
                      <JsonVisual
                        text={visualText}
                        readOnly={!editable}
                        issues={schemaRes?.issues ?? []}
                        onChange={applyVisual}
                        onUndo={() => editor.current?.undo()}
                        onRedo={() => editor.current?.redo()}
                        onSave={() => void save()}
                      />
                    </div>
                  )}
                  {view === "formatted" && (
                    <div className="absolute inset-0">
                      {formatted && "text" in formatted ? (
                        <CodeEditor
                          ref={fmtEditor}
                          key={formatted.text}
                          initial={formatted.text}
                          original={formatted.text}
                          format={fmt}
                          indent={indent}
                          readOnly={!editable}
                          issues={allIssues}
                          keys={keys}
                          onDirtyChange={setFmtDirty}
                          onDocChange={scheduleValidate}
                          className="h-full"
                        />
                      ) : formatted ? (
                        <Empty icon={<XCircle className="h-6 w-6 text-warning" />} text={formatted.error} />
                      ) : null}
                    </div>
                  )}
                </div>
              </>
            )}
          </div>
          {historyOpen && <HistoryPanel connId={connId} keyId={keyId} version={writes} onOpen={(e) => void openHistoryEntry(e)} onClose={closePanel} />}
          {mvccOpen && (
            <VersionsPanel connId={connId} keyId={keyId} version={`${extVersion}:${writes}`} missing={false} onCompare={openRevision} onClose={closePanel} />
          )}
          {docsOpen && <DocsSidePanel connId={connId} keyId={keyId} onClose={closePanel} />}
        </div>
      )}

      {diff && <DiffDialog req={diff} onClose={() => setDiff(null)} />}
      {revision && <RevisionDialog req={revision} onClose={() => setRevision(null)} onRestored={onReverted} />}
      {conflict && kv && (
        <ConflictDialog
          original={kv.text}
          originalRev={kv.modRevision}
          mine={conflict.mine}
          conflict={conflict.c}
          format={fmt}
          onClose={() => setConflict(null)}
          onCopyMine={() => void copyText(conflict.mine, t("conflict.copied"))}
          onReload={() => {
            setConflict(null);
            if (conflict.c.current) adopt(conflict.c.current);
            else setStatus("missing");
          }}
          onOverwrite={async () => {
            const mine = conflict.mine;
            if (conflict.c.deleted) {
              // revisão 0 = recriar só se continuar inexistente (pelo ID: nomes não-UTF-8 também)
              await EditService.Save(connId, keyId, mine, 0);
              setConflict(null);
              await load("manual");
              notify("success", t("editor.saved"));
              return;
            }
            const cur = conflict.c.current!;
            // A nova base passa a ser o valor atual; salvar compara com a revisão dele.
            setKv(cur);
            kvRef.current = cur;
            setConflict(null);
            await saveText(mine, cur.modRevision);
          }}
        />
      )}
    </div>
  );
}

function ValidationBadge({ fmt, issues, label }: { fmt: EditFormat; issues: Issue[]; label: string }) {
  const t = useT();
  if (fmt === "text") return null;
  if (!issues.length)
    return (
      <span className="flex items-center gap-1 text-xs text-success">
        <CheckCircle2 className="h-3.5 w-3.5" />
        {t("editor.valid", { format: label })}
      </span>
    );
  const is = issues[0];
  return (
    <span className="flex max-w-[min(420px,40%)] min-w-0 items-center gap-1 text-xs text-danger" title={is.message}>
      <XCircle className="h-3.5 w-3.5 shrink-0" />
      <span className="truncate">{t("editor.invalid", { line: is.line, message: is.message })}</span>
    </span>
  );
}

/** Selo dos schemas da chave: nome, problemas (clicar leva à linha). */
function SchemaBadge({ res, onGoto }: { res: SchemaResult | null; onGoto: (line: number, column: number) => void }) {
  const t = useT();
  const schemas = res?.schemas ?? [];
  if (!res || !schemas.length) return null;
  const issues = res.issues ?? [];
  const names = schemas.map((s) => s.name).join(", ");
  const broken = schemas.filter((s) => s.error);
  const label =
    res.parseError === "syntax"
      ? t("schema.badgeSyntax", { names })
      : res.parseError
        ? t("schema.badgeParse", { names })
        : issues.length
          ? t("schema.badgeIssues", { n: issues.length, names })
          : t("schema.badgeOk", { names });
  const tone = res.parseError === "syntax" ? "text-muted" : res.blocked ? "text-danger" : issues.length || res.parseError ? "text-warning" : "text-success";
  return (
    <DropdownMenu
      trigger={
        <button type="button" className={cn("flex max-w-[min(360px,35%)] min-w-0 items-center gap-1 rounded px-1 text-xs hover:bg-surface-hover", tone)} data-schema-badge>
          <FileCheck2 className="h-3.5 w-3.5 shrink-0" />
          <span className="truncate">{label}</span>
        </button>
      }
      items={[
        ...issues.slice(0, 30).map((i) => ({
          label: `${pointerText(i.pointer)} — ${issueText(i)}`,
          icon: i.mode === "block" ? <XCircle className="h-3.5 w-3.5 text-danger" /> : <AlertTriangle className="h-3.5 w-3.5 text-warning" />,
          onSelect: () => onGoto(i.line, i.column),
        })),
        ...(res.parseError && res.parseError !== "syntax" ? [{ label: res.parseError, icon: <AlertTriangle className="h-3.5 w-3.5 text-warning" />, disabled: true, onSelect: () => {} }] : []),
        ...broken.map((s) => ({ label: t("schema.broken", { name: s.name }), icon: <XCircle className="h-3.5 w-3.5 text-danger" />, onSelect: () => openSchemas({ schemaId: s.id }) })),
        ...schemas.map((s, i) => ({
          label: t("schema.openOne", { name: s.name, mode: t(s.mode === "block" ? "schema.mode.block" : "schema.mode.warn") }),
          icon: <FileCheck2 className="h-3.5 w-3.5" />,
          separatorBefore: i === 0 && (issues.length > 0 || broken.length > 0 || !!res.parseError),
          onSelect: () => openSchemas({ schemaId: s.id }),
        })),
      ]}
    />
  );
}

function Tool({ icon, label, kbd, onClick, disabled }: { icon: ReactNode; label: string; kbd?: string; onClick: () => void; disabled?: boolean }) {
  return (
    <Button size="icon" variant="ghost" aria-label={label} title={kbd ? `${label} (${kbd})` : label} onClick={onClick} disabled={disabled}>
      {icon}
    </Button>
  );
}

function Meta({ k, v }: { k: string; v: string }) {
  return (
    <div className="flex min-w-0 flex-col">
      <dt className="text-faint">{k}</dt>
      <dd className="truncate font-mono text-fg select-text">{v}</dd>
    </div>
  );
}

function Empty({ icon, text }: { icon: ReactNode; text: string }) {
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-2 p-8 text-center text-muted">
      {icon}
      <p className="max-w-lg text-sm break-words select-text">{text}</p>
    </div>
  );
}

/** Painel lateral da documentação local da chave. */
function DocsSidePanel({ connId, keyId, onClose }: { connId: string; keyId: string; onClose: () => void }) {
  const t = useT();
  return (
    <aside className="flex w-80 shrink-0 flex-col border-l border-line" aria-label={t("doc.title")}>
      <div className="flex items-center justify-end border-b border-line px-2 py-1">
        <Button size="icon" variant="ghost" aria-label={t("common.close")} title={t("common.close")} onClick={onClose}>
          <X className="h-3.5 w-3.5" />
        </Button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto p-3">
        <KeyDocPanel connId={connId} keyId={keyId} compact />
      </div>
    </aside>
  );
}
