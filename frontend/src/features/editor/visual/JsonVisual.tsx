import { useMemo, useRef, useState, type KeyboardEvent } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { AlertTriangle, ArrowDown, ArrowUp, ChevronDown, ChevronRight, CircleAlert, Plus, Trash2 } from "lucide-react";
import type { Issue } from "@bindings/schema/models";
import { cn } from "@/lib/utils";
import { useT } from "@/stores/settings";
import { issueText } from "@/features/schemas/text";
import {
  NUMBER_RE,
  appendEntry,
  duplicateKeys,
  entries,
  literalOf,
  parseJson,
  pointerOf,
  removeEntry,
  renameKey,
  setValue,
  swapEntries,
  type JsonNode,
  type Kind,
  type Member,
  type TextChange,
} from "./jsonast";

/** Acima disso o modo visual não abre (a árvore inteira fica em memória). */
export const VISUAL_MAX_BYTES = 2 << 20;
const ROW = 30;
const KINDS: Kind[] = ["object", "array", "string", "number", "boolean", "null"];

interface Props {
  text: string;
  readOnly: boolean;
  /** Problemas de schema (por ponteiro). */
  issues: Issue[];
  onChange: (changes: TextChange[]) => void;
  onUndo: () => void;
  onRedo: () => void;
  onSave: () => void;
}

type Row =
  | { type: "node"; ptr: string; depth: number; node: JsonNode; label: string; member?: Member; parent?: JsonNode; parentPtr: string; index: number; count: number; dup: boolean }
  | { type: "add"; ptr: string; depth: number; node: JsonNode };

/**
 * Modo visual do JSON: árvore editável sobre o mesmo documento do editor.
 * Cada edição troca só o trecho do nó no texto (o resto da formatação fica)
 * e entra no desfazer do editor.
 */
export function JsonVisual({ text, readOnly, issues, onChange, onUndo, onRedo, onSave }: Props) {
  const t = useT();
  const parsed = useMemo(() => (text.length > VISUAL_MAX_BYTES ? null : parseJson(text)), [text]);
  const [toggled, setToggled] = useState<Set<string>>(new Set());
  const [editing, setEditing] = useState<{ ptr: string; field: "key" | "value"; draft: string } | null>(null);
  const scroller = useRef<HTMLDivElement>(null);

  const byPtr = useMemo(() => {
    const m = new Map<string, Issue[]>();
    for (const is of issues) m.set(is.pointer, [...(m.get(is.pointer) ?? []), is]);
    return m;
  }, [issues]);

  const isOpen = (ptr: string, depth: number) => (depth < 3) !== toggled.has(ptr);
  const toggle = (ptr: string) =>
    setToggled((s) => {
      const n = new Set(s);
      if (n.has(ptr)) n.delete(ptr);
      else n.add(ptr);
      return n;
    });

  const rows = useMemo(() => {
    const out: Row[] = [];
    const root = parsed?.root;
    if (!root) return out;
    const walk = (node: JsonNode, path: (string | number)[], depth: number, label: string, parent: JsonNode | undefined, index: number, count: number, member?: Member, dup = false) => {
      const ptr = pointerOf(path);
      out.push({ type: "node", ptr, depth, node, label, member, parent, parentPtr: pointerOf(path.slice(0, -1)), index, count, dup });
      if ((node.kind === "object" || node.kind === "array") && isOpen(ptr, depth)) {
        if (node.kind === "object") {
          const dups = duplicateKeys(node);
          node.members.forEach((m, i) => walk(m.value, [...path, m.key], depth + 1, m.key, node, i, node.members.length, m, dups.has(m.key)));
        } else {
          node.items.forEach((x, i) => walk(x, [...path, i], depth + 1, String(i), node, i, node.items.length));
        }
        if (!readOnly) out.push({ type: "add", ptr, depth: depth + 1, node });
      }
    };
    walk(root, [], 0, "", undefined, 0, 1);
    return out;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [parsed, toggled, readOnly]);

  const virt = useVirtualizer({ count: rows.length, getScrollElement: () => scroller.current, estimateSize: () => ROW, overscan: 12 });

  if (!parsed) return <Message text={t("visual.tooLarge", { mb: VISUAL_MAX_BYTES >> 20 })} />;
  if (parsed.error) {
    const line = text.slice(0, parsed.error.offset).split("\n").length;
    return <Message text={t("visual.invalid", { line, message: parsed.error.message })} />;
  }

  const commit = (c: TextChange | TextChange[]) => {
    setEditing(null);
    onChange(Array.isArray(c) ? c : [c]);
  };

  const addTo = (node: JsonNode, ptr: string) => {
    if (node.kind === "object") {
      const used = new Set(node.members.map((m) => m.key));
      let key = t("visual.newKey");
      for (let n = 2; used.has(key); n++) key = `${t("visual.newKey")}${n}`;
      commit(appendEntry(text, node, `${JSON.stringify(key)}: ""`));
      setToggled((s) => openIn(s, ptr, rows));
      setEditing({ ptr: pointerOf([...splitPtr(ptr), key]), field: "key", draft: key });
    } else if (node.kind === "array") {
      const last = node.items.at(-1);
      commit(appendEntry(text, node, last ? literalOf(last.kind) : '""'));
      setToggled((s) => openIn(s, ptr, rows));
    }
  };

  const onKey = (e: KeyboardEvent) => {
    const mod = e.ctrlKey || e.metaKey;
    if (!mod || (e.target as HTMLElement).tagName === "INPUT" || (e.target as HTMLElement).tagName === "TEXTAREA") return;
    const k = e.key.toLowerCase();
    if (k === "s") (e.preventDefault(), onSave());
    else if (k === "z" && e.shiftKey) (e.preventDefault(), onRedo());
    else if (k === "z" || k === "y") (e.preventDefault(), k === "y" ? onRedo() : onUndo());
  };

  return (
    <div ref={scroller} className="h-full overflow-auto font-mono text-xs" onKeyDown={onKey} tabIndex={-1} data-visual>
      <div style={{ height: virt.getTotalSize(), position: "relative" }}>
        {virt.getVirtualItems().map((vi) => {
          const r = rows[vi.index];
          return (
            <div key={vi.key} style={{ position: "absolute", top: 0, left: 0, right: 0, height: ROW, transform: `translateY(${vi.start}px)` }}>
              {r.type === "add" ? (
                <div className="flex h-full items-center" style={{ paddingLeft: 8 + r.depth * 16 + 18 }}>
                  <button type="button" className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-2xs text-muted hover:bg-surface-hover hover:text-fg" onClick={() => addTo(r.node, r.ptr)} data-add={r.ptr}>
                    <Plus className="h-3 w-3" />
                    {r.node.kind === "object" ? t("visual.addProperty") : t("visual.addItem")}
                  </button>
                </div>
              ) : (
                <NodeRow
                  row={r}
                  text={text}
                  readOnly={readOnly}
                  open={isOpen(r.ptr, r.depth)}
                  issues={byPtr.get(r.ptr) ?? []}
                  editing={editing && editing.ptr === r.ptr ? editing : null}
                  setEditing={setEditing}
                  onToggle={() => toggle(r.ptr)}
                  commit={commit}
                  onAdd={() => addTo(r.node, r.ptr)}
                />
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

function splitPtr(ptr: string): string[] {
  return ptr === "" ? [] : ptr.slice(1).split("/").map((s) => s.replace(/~1/g, "/").replace(/~0/g, "~"));
}

/** Garante o contêiner aberto depois de acrescentar um filho. */
function openIn(s: Set<string>, ptr: string, rows: Row[]): Set<string> {
  const r = rows.find((x) => x.type === "node" && x.ptr === ptr);
  const depth = r?.depth ?? 0;
  const open = (depth < 3) !== s.has(ptr);
  if (open) return s;
  const n = new Set(s);
  if (n.has(ptr)) n.delete(ptr);
  else n.add(ptr);
  return n;
}

function Message({ text }: { text: string }) {
  return <div className="flex h-full items-center justify-center p-6 text-center text-sm text-muted select-text">{text}</div>;
}

interface RowProps {
  row: Extract<Row, { type: "node" }>;
  text: string;
  readOnly: boolean;
  open: boolean;
  issues: Issue[];
  editing: { ptr: string; field: "key" | "value"; draft: string } | null;
  setEditing: (e: { ptr: string; field: "key" | "value"; draft: string } | null) => void;
  onToggle: () => void;
  commit: (c: TextChange | TextChange[]) => void;
  onAdd: () => void;
}

function NodeRow({ row, text, readOnly, open, issues, editing, setEditing, onToggle, commit, onAdd }: RowProps) {
  const t = useT();
  const { node, member, parent, index, count, depth, ptr } = row;
  const container = node.kind === "object" || node.kind === "array";
  const blocked = issues.some((i) => i.mode === "block");

  const keyEdit = editing?.field === "key";
  const valueEdit = editing?.field === "value";
  const keyTaken = keyEdit && parent?.kind === "object" && parent.members.some((m, i) => i !== index && m.key === editing!.draft);
  const numberBad = valueEdit && node.kind === "number" && !NUMBER_RE.test(editing!.draft.trim());

  const commitKey = () => {
    if (!editing || !member) return setEditing(null);
    if (keyTaken) return;
    if (editing.draft === member.key) return setEditing(null);
    commit(renameKey(member, editing.draft));
  };
  const commitValue = () => {
    if (!editing) return;
    if (node.kind === "string") {
      if (editing.draft === node.value) return setEditing(null);
      commit(setValue(node, JSON.stringify(editing.draft)));
    } else if (node.kind === "number") {
      const v = editing.draft.trim();
      if (!NUMBER_RE.test(v)) return;
      if (v === node.raw) return setEditing(null);
      commit(setValue(node, v));
    }
  };
  const inputKeys = (e: KeyboardEvent<HTMLInputElement | HTMLTextAreaElement>, done: () => void) => {
    if (e.key === "Escape") (e.preventDefault(), setEditing(null));
    if (e.key === "Enter" && !(e.currentTarget.tagName === "TEXTAREA" && e.shiftKey)) (e.preventDefault(), done());
  };

  return (
    <div
      className={cn("group flex h-full items-center gap-1.5 pr-2 hover:bg-surface-hover/50", issues.length && (blocked ? "bg-danger/5" : "bg-warning/5"))}
      style={{ paddingLeft: 8 + depth * 16 }}
      data-node={ptr}
    >
      {container ? (
        <button type="button" className="flex h-4 w-4 shrink-0 items-center justify-center text-muted hover:text-fg" onClick={onToggle} aria-label={open ? t("visual.collapse") : t("visual.expand")}>
          {open ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
        </button>
      ) : (
        <span className="w-4 shrink-0" />
      )}

      {/* chave (membro de objeto), índice (item de array) ou raiz */}
      {member ? (
        keyEdit ? (
          <input
            autoFocus
            value={editing!.draft}
            onChange={(e) => setEditing({ ...editing!, draft: e.target.value })}
            onBlur={commitKey}
            onKeyDown={(e) => inputKeys(e, commitKey)}
            title={keyTaken ? t("visual.keyTaken") : undefined}
            aria-label={t("visual.key")}
            className={cn("h-6 w-40 rounded border bg-bg px-1.5 text-accent outline-none", keyTaken ? "border-danger" : "border-accent")}
            data-key-input
          />
        ) : (
          <button
            type="button"
            className={cn("max-w-[40%] shrink-0 truncate rounded px-0.5 text-left text-accent", !readOnly && "hover:bg-surface-hover")}
            onClick={() => !readOnly && setEditing({ ptr, field: "key", draft: member.key })}
            title={member.key}
            disabled={readOnly}
          >
            {member.key === "" ? <span className="text-faint italic">{t("visual.emptyKey")}</span> : member.key}
          </button>
        )
      ) : parent ? (
        <span className="shrink-0 text-faint">{row.label}</span>
      ) : (
        <span className="shrink-0 text-faint">{t("schema.root")}</span>
      )}
      {row.dup && (
        <span title={t("visual.duplicateKey")} className="shrink-0 text-warning">
          <AlertTriangle className="h-3.5 w-3.5" />
        </span>
      )}
      <span className="shrink-0 text-faint">:</span>

      <select
        value={node.kind}
        disabled={readOnly}
        onChange={(e) => commit(setValue(node, literalOf(e.target.value as Kind, node)))}
        aria-label={t("visual.type")}
        className="h-6 shrink-0 rounded border border-line bg-surface/60 px-1 text-2xs text-muted outline-none focus:border-accent"
      >
        {KINDS.map((k) => (
          <option key={k} value={k}>{t(`visual.kind.${k}`)}</option>
        ))}
      </select>

      <div className="min-w-0 flex-1">
        {node.kind === "object" || node.kind === "array" ? (
          <button type="button" onClick={onToggle} className="text-faint hover:text-fg">
            {node.kind === "object" ? `{ ${node.members.length} }` : `[ ${node.items.length} ]`}
          </button>
        ) : node.kind === "boolean" ? (
          <button
            type="button"
            disabled={readOnly}
            onClick={() => commit(setValue(node, String(!node.value)))}
            className={cn("rounded px-1.5 py-0.5", node.value ? "bg-success/15 text-success" : "bg-surface-hover text-muted")}
            data-bool
          >
            {String(node.value)}
          </button>
        ) : node.kind === "null" ? (
          <span className="text-faint">null</span>
        ) : valueEdit ? (
          node.kind === "string" && (editing!.draft.includes("\n") || editing!.draft.length > 120) ? (
            <textarea
              autoFocus
              value={editing!.draft}
              onChange={(e) => setEditing({ ...editing!, draft: e.target.value })}
              onBlur={commitValue}
              onKeyDown={(e) => inputKeys(e, commitValue)}
              rows={1}
              aria-label={t("visual.value")}
              className="h-6 w-full resize-none rounded border border-accent bg-bg px-1.5 text-fg outline-none"
            />
          ) : (
            <input
              autoFocus
              value={editing!.draft}
              onChange={(e) => setEditing({ ...editing!, draft: e.target.value })}
              onBlur={commitValue}
              onKeyDown={(e) => inputKeys(e, commitValue)}
              title={numberBad ? t("visual.badNumber") : undefined}
              aria-label={t("visual.value")}
              className={cn("h-6 w-full rounded border bg-bg px-1.5 outline-none", numberBad ? "border-danger text-danger" : "border-accent text-fg")}
              data-value-input
            />
          )
        ) : (
          <button
            type="button"
            disabled={readOnly}
            onClick={() => setEditing({ ptr, field: "value", draft: node.kind === "string" ? node.value : node.raw })}
            className={cn("block max-w-full truncate rounded px-0.5 text-left", node.kind === "string" ? "text-success" : "text-accent-2-light", !readOnly && "hover:bg-surface-hover")}
            title={node.kind === "string" ? node.value : node.raw}
            data-value
          >
            {node.kind === "string" ? JSON.stringify(node.value) : node.raw}
          </button>
        )}
      </div>

      {issues.length > 0 && (
        <span
          className={cn("flex shrink-0 items-center gap-1 text-2xs", blocked ? "text-danger" : "text-warning")}
          title={issues.map((i) => `${i.schema}: ${issueText(i)}`).join("\n")}
          data-issue={ptr}
        >
          <CircleAlert className="h-3.5 w-3.5" />
          <span className="max-w-64 truncate">{issueText(issues[0])}</span>
        </span>
      )}

      {!readOnly && (
        <span className="flex shrink-0 items-center gap-0.5 opacity-0 transition-opacity group-hover:opacity-100 focus-within:opacity-100">
          {container && <IconBtn label={node.kind === "object" ? t("visual.addProperty") : t("visual.addItem")} onClick={onAdd}><Plus className="h-3.5 w-3.5" /></IconBtn>}
          {parent && index > 0 && <IconBtn label={t("visual.moveUp")} onClick={() => commit(swapEntries(text, parent, index, index - 1))}><ArrowUp className="h-3.5 w-3.5" /></IconBtn>}
          {parent && index < count - 1 && <IconBtn label={t("visual.moveDown")} onClick={() => commit(swapEntries(text, parent, index, index + 1))}><ArrowDown className="h-3.5 w-3.5" /></IconBtn>}
          {parent && entries(parent).length > 0 && (
            <IconBtn label={t("visual.remove")} onClick={() => commit(removeEntry(parent, index))} danger>
              <Trash2 className="h-3.5 w-3.5" />
            </IconBtn>
          )}
        </span>
      )}
    </div>
  );
}

function IconBtn({ label, onClick, danger, children }: { label: string; onClick: () => void; danger?: boolean; children: React.ReactNode }) {
  return (
    <button type="button" title={label} aria-label={label} onClick={onClick} className={cn("rounded p-1 text-muted hover:bg-surface-hover", danger ? "hover:text-danger" : "hover:text-fg")}>
      {children}
    </button>
  );
}
