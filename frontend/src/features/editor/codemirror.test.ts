import { describe, expect, it } from "vitest";
import { EditorState } from "@codemirror/state";
import { diagnosticsOf, editFormatOf, indentOf } from "./codemirror";

describe("editor helpers", () => {
  it("indentação das preferências", () => {
    expect(indentOf("2")).toEqual({ unit: "  ", size: 2, backend: 2 });
    expect(indentOf("4").backend).toBe(4);
    expect(indentOf("tab")).toEqual({ unit: "\t", size: 4, backend: 0 });
    expect(indentOf("lixo").backend).toBe(2);
  });

  it("formato detectado → formato de edição", () => {
    expect(editFormatOf("json")).toBe("json");
    expect(editFormatOf("empty")).toBe("text");
    expect(editFormatOf("binary")).toBe("text");
  });

  it("erros do backend viram diagnósticos dentro do documento", () => {
    const st = EditorState.create({ doc: "{\n  \"a\": 1,\n}" });
    const [d] = diagnosticsOf(st, [{ line: 3, column: 1, message: "x" }]);
    expect(st.doc.sliceString(d.from, d.to)).toBe("}");
    // linha/coluna fora do documento não quebra (fim do documento)
    const [e] = diagnosticsOf(st, [{ line: 99, column: 99, message: "y" }]);
    expect(e.from).toBeLessThanOrEqual(st.doc.length);
    const [z] = diagnosticsOf(st, [{ line: 0, column: 0, message: "sem posição" }]);
    expect(z.from).toBeGreaterThanOrEqual(0);
  });
});

describe("quebras de linha", () => {
  it("preserva CRLF e não acusa alteração ao abrir", async () => {
    const { EditorState, Text } = await import("@codemirror/state");
    const { lineSeparatorOf, splitLines } = await import("./codemirror");
    const v = "a: 1\r\nb: 2\r\n";
    const sep = lineSeparatorOf(v);
    expect(sep).toBe("\r\n");
    const st = EditorState.create({ doc: v, extensions: EditorState.lineSeparator.of(sep!) });
    expect(st.sliceDoc()).toBe(v);
    expect(st.doc.eq(Text.of(splitLines(v, sep)))).toBe(true);
    // misto ou só LF: divisão padrão, e a comparação usa a mesma divisão
    const mixed = "a\r\nb\nc";
    expect(lineSeparatorOf(mixed)).toBeUndefined();
    expect(lineSeparatorOf("a\nb")).toBeUndefined();
    expect(EditorState.create({ doc: mixed }).doc.eq(Text.of(splitLines(mixed, undefined)))).toBe(true);
  });
});
