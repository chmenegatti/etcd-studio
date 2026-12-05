import { EditorState, type Extension } from "@codemirror/state";
import {
  EditorView,
  crosshairCursor,
  drawSelection,
  dropCursor,
  highlightActiveLine,
  highlightActiveLineGutter,
  highlightSpecialChars,
  keymap,
  lineNumbers,
  rectangularSelection,
} from "@codemirror/view";
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
import { highlightSelectionMatches, search, searchKeymap } from "@codemirror/search";
import {
  HighlightStyle,
  StreamLanguage,
  bracketMatching,
  foldGutter,
  foldKeymap,
  indentOnInput,
  indentUnit,
  syntaxHighlighting,
} from "@codemirror/language";
import { lintGutter, type Diagnostic } from "@codemirror/lint";
import { json } from "@codemirror/lang-json";
import { yaml } from "@codemirror/lang-yaml";
import { xml } from "@codemirror/lang-xml";
import { toml } from "@codemirror/legacy-modes/mode/toml";
import { tags } from "@lezer/highlight";
import type { Format, Issue } from "@bindings/format/models";

/** Formatos que o editor sabe destacar e validar. */
export type EditFormat = "json" | "yaml" | "xml" | "toml" | "text";
export const EDIT_FORMATS: EditFormat[] = ["json", "yaml", "xml", "toml", "text"];

/** Formato de edição → enum do backend (mesmos valores). */
export const backendFormat = (f: EditFormat) => f as unknown as Format;

/** Formato detectado pelo backend → formato de edição. */
export function editFormatOf(detected: string): EditFormat {
  return (EDIT_FORMATS as string[]).includes(detected) ? (detected as EditFormat) : "text";
}

/** Quebra de linha que o editor deve preservar: CRLF só se todas as quebras forem CRLF. */
export function lineSeparatorOf(text: string): "\r\n" | undefined {
  return text.includes("\r\n") && !/(^|[^\r])\n/.test(text) ? "\r\n" : undefined;
}

/** Mesma divisão de linhas que o CodeMirror faz (para comparar documentos). */
export function splitLines(text: string, sep: string | undefined): string[] {
  return text.split(sep ?? /\r\n?|\n/);
}

/** Indentação das preferências ("2" | "4" | "tab"). */
export function indentOf(pref: string): { unit: string; size: number; backend: number } {
  if (pref === "tab") return { unit: "\t", size: 4, backend: 0 };
  const n = pref === "4" ? 4 : 2;
  return { unit: " ".repeat(n), size: n, backend: n };
}

export function languageOf(f: EditFormat): Extension {
  switch (f) {
    case "json":
      return json();
    case "yaml":
      return yaml();
    case "xml":
      return xml();
    case "toml":
      return StreamLanguage.define(toml);
    default:
      return [];
  }
}

/** Cores do realce pelos tokens do tema (um tema novo não precisa mexer aqui). */
const highlight = HighlightStyle.define([
  { tag: [tags.propertyName, tags.attributeName], color: "var(--accent)" },
  { tag: [tags.string, tags.special(tags.string)], color: "var(--success)" },
  { tag: [tags.number, tags.bool, tags.null, tags.atom], color: "var(--warning)" },
  { tag: [tags.keyword, tags.tagName, tags.definition(tags.propertyName)], color: "var(--accent-2-light)" },
  { tag: [tags.comment, tags.meta, tags.processingInstruction], color: "var(--text-faint)", fontStyle: "italic" },
  { tag: [tags.bracket, tags.punctuation, tags.separator, tags.angleBracket], color: "var(--text-muted)" },
  { tag: tags.invalid, color: "var(--danger)" },
  { tag: tags.heading, color: "var(--accent)", fontWeight: "600" },
]);

const theme = EditorView.theme({
  "&": { height: "100%", fontSize: "var(--editor-font-size)", color: "var(--text)", backgroundColor: "transparent" },
  "&.cm-focused": { outline: "none" },
  ".cm-scroller": { fontFamily: "var(--font-mono)", lineHeight: "var(--editor-line-height)" },
  ".cm-content": { caretColor: "var(--accent)" },
  ".cm-cursor, .cm-dropCursor": { borderLeftColor: "var(--accent)" },
  "&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection": {
    backgroundColor: "color-mix(in oklab, var(--accent) 28%, transparent) !important",
  },
  ".cm-gutters": { backgroundColor: "transparent", color: "var(--text-faint)", border: "none" },
  ".cm-activeLine": { backgroundColor: "color-mix(in oklab, var(--surface-hover) 55%, transparent)" },
  ".cm-activeLineGutter": { backgroundColor: "transparent", color: "var(--text-muted)" },
  ".cm-matchingBracket": { backgroundColor: "color-mix(in oklab, var(--accent) 22%, transparent)", outline: "none" },
  ".cm-selectionMatch": { backgroundColor: "color-mix(in oklab, var(--accent-2) 22%, transparent)" },
  ".cm-searchMatch": { backgroundColor: "color-mix(in oklab, var(--warning) 30%, transparent)" },
  ".cm-searchMatch-selected": { backgroundColor: "color-mix(in oklab, var(--warning) 55%, transparent)" },
  ".cm-panels": { backgroundColor: "var(--bg-elevated)", color: "var(--text)", borderColor: "var(--border)" },
  ".cm-panels.cm-panels-top": { borderBottom: "1px solid var(--border)" },
  ".cm-panel.cm-search": { padding: "6px 8px", fontFamily: "var(--font-sans)", fontSize: "12px" },
  ".cm-panel.cm-search input, .cm-panel.cm-search button": {
    background: "var(--surface)",
    color: "var(--text)",
    border: "1px solid var(--border)",
    borderRadius: "6px",
    padding: "2px 6px",
    fontSize: "12px",
  },
  ".cm-panel.cm-search label": { fontSize: "12px", color: "var(--text-muted)" },
  ".cm-tooltip": { backgroundColor: "var(--bg-elevated)", border: "1px solid var(--border-strong)", borderRadius: "8px" },
  ".cm-diagnostic-error": { borderLeftColor: "var(--danger)" },
  ".cm-lintRange-error": { backgroundImage: "none", textDecoration: "underline wavy var(--danger)" },
  ".cm-foldPlaceholder": { backgroundColor: "var(--surface)", border: "1px solid var(--border)", color: "var(--text-muted)" },
  // MergeView (diff)
  ".cm-changedLine": { backgroundColor: "color-mix(in oklab, var(--warning) 10%, transparent) !important" },
  ".cm-deletedChunk": { backgroundColor: "color-mix(in oklab, var(--danger) 14%, transparent)" },
  "&.cm-merge-a .cm-changedText, .cm-deletedChunk .cm-deletedText": {
    background: "color-mix(in oklab, var(--danger) 35%, transparent)",
  },
  "&.cm-merge-b .cm-changedText": { background: "color-mix(in oklab, var(--success) 35%, transparent)" },
});

/** Extensões comuns do editor (sem linguagem, tamanho de tab nem somente leitura). */
export function baseExtensions(): Extension[] {
  return [
    lineNumbers(),
    highlightActiveLineGutter(),
    highlightSpecialChars(),
    history(),
    foldGutter(),
    drawSelection(),
    dropCursor(),
    EditorState.allowMultipleSelections.of(true),
    indentOnInput(),
    syntaxHighlighting(highlight),
    bracketMatching(),
    rectangularSelection(),
    crosshairCursor(),
    highlightActiveLine(),
    highlightSelectionMatches(),
    search({ top: true }),
    lintGutter(),
    keymap.of([...defaultKeymap, ...searchKeymap, ...historyKeymap, ...foldKeymap, indentWithTab]),
    theme,
  ];
}

/** Extensões só de leitura (diff, visualização formatada). */
export function readOnlyExtensions(f: EditFormat): Extension[] {
  return [
    lineNumbers(),
    highlightSpecialChars(),
    drawSelection(),
    syntaxHighlighting(highlight),
    bracketMatching(),
    highlightSelectionMatches(),
    search({ top: true }),
    keymap.of([...searchKeymap]),
    EditorState.readOnly.of(true),
    EditorView.editable.of(false),
    languageOf(f),
    theme,
  ];
}

export function tabExtensions(pref: string): Extension[] {
  const ind = indentOf(pref);
  return [indentUnit.of(ind.unit), EditorState.tabSize.of(ind.size)];
}

/** Erros do backend (linha/coluna 1-based) → diagnósticos do CodeMirror. */
export function diagnosticsOf(state: EditorState, issues: (Issue & { severity?: "error" | "warning" })[]): Diagnostic[] {
  const doc = state.doc;
  return issues.map((is) => {
    const line = doc.line(Math.min(Math.max(is.line || doc.lines, 1), doc.lines));
    const from = Math.min(line.from + Math.max((is.column || 1) - 1, 0), line.to);
    const to = Math.min(from + 1, line.to);
    return { from, to: Math.max(to, from), severity: is.severity ?? "error", message: is.message };
  });
}
