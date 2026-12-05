// JSON com posições: o modo visual edita trocando só o trecho do nó no
// texto (o resto da formatação fica como está, e cada edição desfaz com
// Ctrl+Z no editor). Números ficam como foram escritos (sem perder
// precisão nem "1.50" virar "1.5").

export type JsonNode =
  | { kind: "object"; start: number; end: number; members: Member[] }
  | { kind: "array"; start: number; end: number; items: JsonNode[] }
  | { kind: "string"; start: number; end: number; value: string }
  | { kind: "number"; start: number; end: number; raw: string }
  | { kind: "boolean"; start: number; end: number; value: boolean }
  | { kind: "null"; start: number; end: number };

export type Kind = JsonNode["kind"];

export interface Member {
  key: string;
  keyStart: number;
  keyEnd: number;
  value: JsonNode;
}

export interface ParseError {
  offset: number;
  message: string;
}

/** Troca de um trecho do texto (como uma ChangeSpec do CodeMirror). */
export interface TextChange {
  from: number;
  to: number;
  insert: string;
}

export const NUMBER_RE = /^-?(0|[1-9]\d*)(\.\d+)?([eE][+-]?\d+)?$/;

/** Lê JSON estrito (RFC 8259) guardando a posição de cada nó. */
export function parseJson(text: string): { root: JsonNode | null; error: ParseError | null } {
  let i = 0;
  const fail = (message: string): never => {
    throw { offset: i, message } satisfies ParseError;
  };
  const ws = () => {
    while (i < text.length && (text[i] === " " || text[i] === "\t" || text[i] === "\n" || text[i] === "\r")) i++;
  };
  const str = (): { value: string; start: number; end: number } => {
    const start = i;
    if (text[i] !== '"') fail("string esperada");
    i++;
    while (i < text.length) {
      const c = text[i];
      if (c === "\\") {
        i += text[i + 1] === "u" ? 6 : 2;
        continue;
      }
      if (c === '"') {
        i++;
        try {
          return { value: JSON.parse(text.slice(start, i)) as string, start, end: i };
        } catch {
          i = start;
          return fail("string inválida");
        }
      }
      if (c < " ") fail("caractere de controle dentro de string");
      i++;
    }
    return fail("string sem fim");
  };
  const value = (): JsonNode => {
    ws();
    const start = i;
    const c = text[i];
    if (c === "{") {
      i++;
      const members: Member[] = [];
      ws();
      if (text[i] === "}") return (i++, { kind: "object", start, end: i, members });
      for (;;) {
        ws();
        const k = str();
        ws();
        if (text[i] !== ":") fail("':' esperado");
        i++;
        const v = value();
        members.push({ key: k.value, keyStart: k.start, keyEnd: k.end, value: v });
        ws();
        if (text[i] === ",") {
          i++;
          continue;
        }
        if (text[i] === "}") return (i++, { kind: "object", start, end: i, members });
        fail("',' ou '}' esperado");
      }
    }
    if (c === "[") {
      i++;
      const items: JsonNode[] = [];
      ws();
      if (text[i] === "]") return (i++, { kind: "array", start, end: i, items });
      for (;;) {
        items.push(value());
        ws();
        if (text[i] === ",") {
          i++;
          continue;
        }
        if (text[i] === "]") return (i++, { kind: "array", start, end: i, items });
        fail("',' ou ']' esperado");
      }
    }
    if (c === '"') {
      const s = str();
      return { kind: "string", start, end: s.end, value: s.value };
    }
    for (const [lit, node] of [
      ["true", { kind: "boolean", value: true }],
      ["false", { kind: "boolean", value: false }],
      ["null", { kind: "null" }],
    ] as const) {
      if (text.startsWith(lit, i)) {
        i += lit.length;
        return { ...node, start, end: i } as JsonNode;
      }
    }
    const m = /^-?\d[\d.eE+-]*/.exec(text.slice(i, i + 400));
    if (m && NUMBER_RE.test(m[0])) {
      i += m[0].length;
      return { kind: "number", start, end: i, raw: m[0] };
    }
    return fail("valor esperado");
  };
  try {
    const root = value();
    ws();
    if (i < text.length) fail("texto depois do fim do documento");
    return { root, error: null };
  } catch (e) {
    return { root: null, error: e as ParseError };
  }
}

/** Filhos de um contêiner com o trecho de cada entrada (chave inclusa). */
export function entries(n: JsonNode): { start: number; end: number }[] {
  if (n.kind === "object") return n.members.map((m) => ({ start: m.keyStart, end: m.value.end }));
  if (n.kind === "array") return n.items.map((x) => ({ start: x.start, end: x.end }));
  return [];
}

/** Literal JSON de um valor primitivo novo, ou contêiner vazio. */
export function literalOf(kind: Kind, from?: JsonNode): string {
  const text = from && from.kind === "string" ? from.value : from && from.kind === "number" ? from.raw : from && from.kind === "boolean" ? String(from.value) : "";
  switch (kind) {
    case "string":
      return JSON.stringify(text);
    case "number":
      return NUMBER_RE.test(text) ? text : "0";
    case "boolean":
      return text === "true" ? "true" : "false";
    case "null":
      return "null";
    case "object":
      return "{}";
    case "array":
      return "[]";
  }
}

/** Unidade de indentação do documento (padrão: 2 espaços). */
export function indentUnit(text: string): string {
  const m = /[{[][ \t]*\r?\n([ \t]+)\S/.exec(text);
  return m ? m[1] : "  ";
}

/** Indentação da linha onde está a posição. */
export function lineIndent(text: string, pos: number): string {
  const start = text.lastIndexOf("\n", pos - 1) + 1;
  return /^[ \t]*/.exec(text.slice(start))![0];
}

/** Troca o valor de um nó (literal JSON já pronto). */
export function setValue(n: JsonNode, literal: string): TextChange {
  return { from: n.start, to: n.end, insert: literal };
}

/** Renomeia a chave de um membro. */
export function renameKey(m: Member, key: string): TextChange {
  return { from: m.keyStart, to: m.keyEnd, insert: JSON.stringify(key) };
}

/** Remove a entrada i do contêiner (com a vírgula certa). */
export function removeEntry(c: JsonNode, i: number): TextChange {
  const es = entries(c);
  if (es.length === 1) return { from: c.start + 1, to: c.end - 1, insert: "" };
  if (i < es.length - 1) return { from: es[i].start, to: es[i + 1].start, insert: "" };
  return { from: es[i - 1].end, to: es[i].end, insert: "" };
}

/**
 * Acrescenta uma entrada ao fim do contêiner (`"chave": valor` ou `valor`),
 * imitando o espaçamento das entradas que já existem.
 */
export function appendEntry(text: string, c: JsonNode, entry: string): TextChange {
  const es = entries(c);
  if (es.length === 0) {
    if (!text.includes("\n")) return { from: c.start + 1, to: c.end - 1, insert: entry };
    const base = lineIndent(text, c.start);
    return { from: c.start + 1, to: c.end - 1, insert: `\n${base}${indentUnit(text)}${entry}\n${base}` };
  }
  const last = es[es.length - 1];
  // com uma entrada só, copia o espaço depois de "{" / "["; numa linha só,
  // ", " em documento formatado e "," em documento compacto
  const inner = text.slice(c.start + 1, es[0].start);
  const gap = es.length >= 2 ? text.slice(es[es.length - 2].end, last.start) : inner.includes("\n") ? "," + inner : text.includes("\n") ? ", " : ",";
  return { from: last.end, to: last.end, insert: (gap.includes(",") ? gap : "," + gap) + entry };
}

/** Troca de lugar as entradas i e j (vizinhas) do contêiner. */
export function swapEntries(text: string, c: JsonNode, i: number, j: number): TextChange {
  const es = entries(c);
  const [a, b] = i < j ? [es[i], es[j]] : [es[j], es[i]];
  return { from: a.start, to: b.end, insert: text.slice(b.start, b.end) + text.slice(a.end, b.start) + text.slice(a.start, a.end) };
}

/** JSON Pointer (RFC 6901) de um caminho. */
export function pointerOf(path: (string | number)[]): string {
  return path.map((p) => "/" + String(p).replace(/~/g, "~0").replace(/\//g, "~1")).join("");
}

/** Chaves repetidas num objeto (a última vence ao ler; o editor avisa). */
export function duplicateKeys(n: JsonNode): Set<string> {
  const out = new Set<string>();
  if (n.kind !== "object") return out;
  const seen = new Set<string>();
  for (const m of n.members) {
    if (seen.has(m.key)) out.add(m.key);
    seen.add(m.key);
  }
  return out;
}

/** Aplica trocas (não sobrepostas) ao texto — para testes e prévias. */
export function applyChanges(text: string, changes: TextChange[]): string {
  let out = text;
  for (const c of [...changes].sort((a, b) => b.from - a.from)) out = out.slice(0, c.from) + c.insert + out.slice(c.to);
  return out;
}
