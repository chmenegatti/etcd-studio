import { useEffect, useImperativeHandle, useRef, type Ref } from "react";
import { Compartment, EditorState, Prec, Text } from "@codemirror/state";
import { EditorView, keymap, type KeyBinding } from "@codemirror/view";
import { openSearchPanel } from "@codemirror/search";
import { redo, undo } from "@codemirror/commands";
import { setDiagnostics } from "@codemirror/lint";
import type { Issue } from "@bindings/format/models";
import { baseExtensions, diagnosticsOf, languageOf, lineSeparatorOf, splitLines, tabExtensions, type EditFormat } from "./codemirror";

export interface CodeEditorHandle {
  getText: () => string;
  /** Substitui o texto como uma edição (desfazível com Ctrl+Z). */
  replaceAll: (text: string) => void;
  /** Recomeça com outro texto (a nova base de "alterado"), sem histórico de desfazer. */
  resetTo: (text: string) => void;
  focus: () => void;
  openSearch: () => void;
  undo: () => void;
  redo: () => void;
  /**
   * Aplica trocas com posições no texto de getText() (modo visual), como
   * uma edição só (desfazível).
   */
  apply: (changes: { from: number; to: number; insert: string }[]) => void;
  /** Leva o cursor para a linha/coluna (1 em diante; coluna em UTF-16). */
  goto: (line: number, column: number) => void;
}

interface Props {
  ref?: Ref<CodeEditorHandle>;
  /** Texto inicial (só na montagem; depois use resetTo). */
  initial: string;
  /** Texto de referência para "alterado": o carregado ou o último salvo. */
  original: string;
  format: EditFormat;
  indent: string;
  readOnly?: boolean;
  issues?: (Issue & { severity?: "error" | "warning" })[];
  /** Atalhos extras (salvar, formatar…), com precedência sobre os padrões. */
  keys?: KeyBinding[];
  onDirtyChange?: (dirty: boolean) => void;
  /** Chamado a cada mudança de texto (validação com atraso fica com quem chama). */
  onDocChange?: () => void;
  className?: string;
}

/** Editor CodeMirror 6 com realce, numeração, busca/substituição, desfazer/refazer. */
export function CodeEditor({ ref, initial, original, format, indent, readOnly, issues, keys, onDirtyChange, onDocChange, className }: Props) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const comp = useRef({ lang: new Compartment(), tabs: new Compartment(), ro: new Compartment(), keys: new Compartment() });
  // Valores com CRLF mantêm CRLF (sem isso o CodeMirror normaliza para LF:
  // a aba abriria "não salva" e salvar trocaria as quebras em silêncio).
  const lineSep = useRef(lineSeparatorOf(initial));
  const originalDoc = useRef(Text.of(splitLines(original, lineSep.current)));
  const dirty = useRef(false);
  // Callbacks mais recentes, sem recriar o editor.
  const cb = useRef({ onDirtyChange, onDocChange });
  cb.current = { onDirtyChange, onDocChange };

  const checkDirty = (doc: Text) => {
    const d = !doc.eq(originalDoc.current);
    if (d !== dirty.current) {
      dirty.current = d;
      cb.current.onDirtyChange?.(d);
    }
  };

  const makeState = (text: string) => {
    lineSep.current = lineSeparatorOf(text);
    return EditorState.create({
      doc: text,
      extensions: [
        lineSep.current ? EditorState.lineSeparator.of(lineSep.current) : [],
        baseExtensions(),
        comp.current.lang.of(languageOf(format)),
        comp.current.tabs.of(tabExtensions(indent)),
        comp.current.ro.of([EditorState.readOnly.of(!!readOnly), EditorView.editable.of(!readOnly)]),
        comp.current.keys.of(Prec.highest(keymap.of(keys ?? []))),
        EditorView.updateListener.of((u) => {
          if (!u.docChanged) return;
          checkDirty(u.state.doc);
          cb.current.onDocChange?.();
        }),
      ],
    });
  };

  useEffect(() => {
    const v = new EditorView({ state: makeState(initial), parent: host.current! });
    view.current = v;
    return () => {
      v.destroy();
      view.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    view.current?.dispatch({ effects: comp.current.lang.reconfigure(languageOf(format)) });
  }, [format]);
  useEffect(() => {
    view.current?.dispatch({ effects: comp.current.tabs.reconfigure(tabExtensions(indent)) });
  }, [indent]);
  useEffect(() => {
    view.current?.dispatch({
      effects: comp.current.ro.reconfigure([EditorState.readOnly.of(!!readOnly), EditorView.editable.of(!readOnly)]),
    });
  }, [readOnly]);
  useEffect(() => {
    view.current?.dispatch({ effects: comp.current.keys.reconfigure(Prec.highest(keymap.of(keys ?? []))) });
  }, [keys]);
  useEffect(() => {
    originalDoc.current = Text.of(splitLines(original, lineSep.current));
    if (view.current) checkDirty(view.current.state.doc);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [original]);
  useEffect(() => {
    const v = view.current;
    if (v) v.dispatch(setDiagnostics(v.state, diagnosticsOf(v.state, issues ?? [])));
  }, [issues]);

  useImperativeHandle(ref, () => ({
    getText: () => view.current?.state.sliceDoc() ?? "", // sliceDoc respeita o separador (CRLF)
    replaceAll: (text) => {
      const v = view.current;
      if (!v) return;
      v.dispatch({ changes: { from: 0, to: v.state.doc.length, insert: text }, userEvent: "input.replace" });
    },
    resetTo: (text) => {
      const v = view.current;
      if (!v) return;
      v.setState(makeState(text));
      originalDoc.current = Text.of(splitLines(text, lineSep.current)); // o texto recarregado é a nova base
      checkDirty(v.state.doc);
    },
    focus: () => view.current?.focus(),
    openSearch: () => {
      if (view.current) openSearchPanel(view.current);
    },
    undo: () => {
      if (view.current) undo(view.current);
    },
    redo: () => {
      if (view.current) redo(view.current);
    },
    apply: (changes) => {
      const v = view.current;
      if (!v || !changes.length) return;
      const sep = lineSep.current;
      // Com CRLF, o texto de getText() tem 2 caracteres por quebra e o
      // documento do CodeMirror tem 1: converte as posições e as quebras.
      const text = sep === "\r\n" ? v.state.sliceDoc() : "";
      const pos = (off: number) => (sep === "\r\n" ? off - (text.slice(0, off).match(/\r\n/g)?.length ?? 0) : off);
      v.dispatch({
        changes: changes.map((c) => ({ from: pos(c.from), to: pos(c.to), insert: sep ? c.insert.replace(/\r?\n/g, sep) : c.insert })),
        userEvent: "input",
      });
    },
    goto: (line, column) => {
      const v = view.current;
      if (!v) return;
      const l = v.state.doc.line(Math.min(Math.max(line, 1), v.state.doc.lines));
      const at = Math.min(l.from + Math.max(column - 1, 0), l.to);
      v.dispatch({ selection: { anchor: at }, scrollIntoView: true });
      v.focus();
    },
  }));

  return <div ref={host} className={className} />;
}
