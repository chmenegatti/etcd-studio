import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  AlertTriangle,
  Binary,
  CheckCircle2,
  Copy,
  CopyPlus,
  FileX,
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
} from "lucide-react";
import type { KeyBinding } from "@codemirror/view";
import * as KeysService from "@bindings/service/keysservice";
import * as EditService from "@bindings/service/editservice";
import type { Conflict, KeyValue } from "@bindings/explorer/models";
import type { Issue } from "@bindings/format/models";
import type { Entry } from "@bindings/history/models";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Segmented } from "@/components/ui/segmented";
import { DropdownMenu } from "@/components/ui/menu";
import { cn } from "@/lib/utils";
import { displayOf } from "@/lib/keys";
import { errorCode, errorDetail, errorKey } from "@/lib/errors";
import { formatBytes } from "@/lib/format";
import { useConnections } from "@/stores/connections";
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
import { EDIT_FORMATS, backendFormat, editFormatOf, indentOf, type EditFormat } from "./codemirror";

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
  const [dirty, setDirty] = useState(false);
  const [fmtOverride, setFmtOverride] = useState<EditFormat | null>(null);
  const [issues, setIssues] = useState<Issue[]>([]);
  const [view, setView] = useState<"raw" | "formatted">("raw");
  const [formatted, setFormatted] = useState<{ text: string } | { error: string } | null>(null);
  const [outside, setOutside] = useState<null | "changed" | "changedDirty" | "deletedDirty">(null);
  const [diff, setDiff] = useState<DiffRequest | null>(null);
  const [conflict, setConflict] = useState<{ c: Conflict; mine: string } | null>(null);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [writes, setWrites] = useState(0);

  const editor = useRef<CodeEditorHandle>(null);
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

  const onDirtyChange = useCallback(
    (d: boolean) => {
      setDirty(d);
      setDirtyStore(tabId, d);
    },
    [tabId, setDirtyStore],
  );
  useEffect(() => () => setDirtyStore(tabId, false), [tabId, setDirtyStore]);

  /** Aplica um valor lido do servidor como nova base (descarta edições). */
  const adopt = (v: KeyValue) => {
    setKv(v);
    kvRef.current = v;
    setStatus("ok");
    setOutside(null);
    setFormatted(null);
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

  // Validação com atraso enquanto digita.
  const validateNow = useCallback(async (text: string, f: EditFormat): Promise<Issue[]> => {
    if (f === "text") {
      setIssues([]);
      return [];
    }
    const is = (await EditService.Validate(backendFormat(f), text)) ?? [];
    setIssues(is);
    return is;
  }, []);
  const scheduleValidate = useCallback(() => {
    clearTimeout(validateTimer.current);
    validateTimer.current = setTimeout(() => {
      const text = editor.current?.getText() ?? "";
      if (text.length <= LIVE_VALIDATE_MAX) void validateNow(text, fmt);
    }, VALIDATE_DELAY_MS);
  }, [fmt, validateNow]);
  useEffect(() => {
    if (status === "ok" && kv && !binary) scheduleValidate();
    return () => clearTimeout(validateTimer.current);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fmt, status, kv?.modRevision]);

  // Visualização formatada (somente leitura).
  useEffect(() => {
    if (view !== "formatted" || !kv) return;
    const text = editor.current?.getText() ?? kv.text;
    if (fmt === "text") {
      setFormatted({ error: t("editor.noFormatter") });
      return;
    }
    EditService.Pretty(backendFormat(fmt), text, indentOf(indent).backend)
      .then((out) => setFormatted({ text: out }))
      .catch((e) => setFormatted({ error: `${t(errorKey(e))} — ${errorDetail(e)}` }));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [view, fmt, indent, kv?.modRevision]);

  const formatLabel = (f: string) => t(`format.${f}` as MessageKey);

  // ---- ações ----

  const doSave = async (text: string, expect: number) => {
    const res = await EditService.Save(connId, keyId, text, expect);
    if (!res.ok && res.conflict) {
      setConflict({ c: res.conflict, mine: text });
      return;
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
  };

  const save = async () => {
    if (!editable || !kv) return;
    const text = editor.current?.getText() ?? "";
    if (!dirtyRef.current) return;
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
      ) : undefined,
      actions: [{ label: t("editor.save"), run: () => doSave(text, kv.modRevision) }],
    });
  };

  const transform = async (kind: "pretty" | "minify") => {
    if (!editable) return;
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
    if (kv) editor.current?.resetTo(kv.text);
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

  const keys: KeyBinding[] = useMemo(
    () => [
      { key: "Mod-s", preventDefault: true, run: () => (void save(), true) },
      { key: "Mod-Shift-f", preventDefault: true, run: () => (void transform("pretty"), true) },
    ],
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [kv, fmt, indent, editable],
  );

  const isFav = (prefs?.favorites ?? []).some((b) => !b.isDir && b.id === keyId);
  const isPinned = (prefs?.pinned ?? []).some((b) => !b.isDir && b.id === keyId);
  const env = conn?.environment ?? "";

  return (
    <div className="flex h-full flex-col">
      <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-line px-4 py-2">
        <Breadcrumb id={keyId} sep={sep} onDir={(p) => openDir(connId, p)} />
        {dirty && <span className="rounded-full bg-warning/15 px-2 py-0.5 text-[11px] font-medium text-warning">{t("editor.unsaved")}</span>}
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
        <Button size="icon" variant="ghost" aria-label={t("history.title")} title={t("history.title")} onClick={() => setHistoryOpen((o) => !o)}>
          <HistoryIcon className={cn("h-3.5 w-3.5", historyOpen && "text-accent")} />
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
            {!historyOpen && (
              <div className="flex justify-center pb-8">
                <Button size="sm" onClick={() => setHistoryOpen(true)}>
                  <HistoryIcon className="h-3.5 w-3.5" />
                  {t("history.title")}
                </Button>
              </div>
            )}
          </div>
          {historyOpen && <HistoryPanel connId={connId} keyId={keyId} version={writes} onOpen={(e) => void openHistoryEntry(e)} onClose={() => setHistoryOpen(false)} />}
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
                  <div className="mx-1 h-4 w-px bg-line" />
                  <Segmented<"raw" | "formatted">
                    label={t("editor.view")}
                    value={view}
                    onChange={setView}
                    options={[
                      { value: "raw", label: t("editor.viewRaw") },
                      { value: "formatted", label: t("editor.viewFormatted") },
                    ]}
                  />
                  <div className="flex-1" />
                  <Tool icon={<Undo2 className="h-3.5 w-3.5" />} label={t("editor.undo")} kbd="Ctrl+Z" disabled={!editable} onClick={() => editor.current?.undo()} />
                  <Tool icon={<Redo2 className="h-3.5 w-3.5" />} label={t("editor.redo")} kbd="Ctrl+Shift+Z" disabled={!editable} onClick={() => editor.current?.redo()} />
                  <Tool icon={<Search className="h-3.5 w-3.5" />} label={t("editor.search")} kbd="Ctrl+F" disabled={view !== "raw"} onClick={() => editor.current?.openSearch()} />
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
                    issues={issues}
                    keys={keys}
                    onDirtyChange={onDirtyChange}
                    onDocChange={scheduleValidate}
                    className={cn("h-full", view !== "raw" && "hidden")}
                  />
                  {view === "formatted" && (
                    <div className="absolute inset-0">
                      {formatted && "text" in formatted ? (
                        <CodeEditor key={formatted.text} initial={formatted.text} original={formatted.text} format={fmt} indent={indent} readOnly className="h-full" />
                      ) : formatted ? (
                        <Empty icon={<XCircle className="h-6 w-6 text-warning" />} text={formatted.error} />
                      ) : null}
                    </div>
                  )}
                </div>
              </>
            )}
          </div>
          {historyOpen && <HistoryPanel connId={connId} keyId={keyId} version={writes} onOpen={(e) => void openHistoryEntry(e)} onClose={() => setHistoryOpen(false)} />}
        </div>
      )}

      {diff && <DiffDialog req={diff} onClose={() => setDiff(null)} />}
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
            await doSave(mine, cur.modRevision);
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
