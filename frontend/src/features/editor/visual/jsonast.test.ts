import { describe, expect, it } from "vitest";
import { appendEntry, applyChanges, duplicateKeys, indentUnit, literalOf, parseJson, pointerOf, removeEntry, renameKey, setValue, swapEntries, type JsonNode } from "./jsonast";

const doc = `{
    "name": "svc",
    "port": 8080,
    "ratio": 1.50,
    "big": 12345678901234567890,
    "tags": ["a", "b"],
    "nested": {}
}`;

function root(text: string) {
  const r = parseJson(text);
  if (!r.root) throw new Error(r.error?.message);
  return r.root as Extract<JsonNode, { kind: "object" }>;
}

describe("jsonast", () => {
  it("lê com posições e números como escritos", () => {
    const r = root(doc);
    expect(r.members.map((m) => m.key)).toEqual(["name", "port", "ratio", "big", "tags", "nested"]);
    const ratio = r.members[2].value;
    expect(ratio.kind === "number" && ratio.raw).toBe("1.50");
    const big = r.members[3].value;
    expect(big.kind === "number" && big.raw).toBe("12345678901234567890");
    expect(doc.slice(r.members[0].keyStart, r.members[0].keyEnd)).toBe('"name"');
    expect(indentUnit(doc)).toBe("    ");
  });

  it("recusa JSON inválido com a posição", () => {
    expect(parseJson('{"a": 1,}').error?.offset).toBe(8);
    expect(parseJson("[01]").error).not.toBeNull();
    expect(parseJson('{"a": 1} x').error?.message).toContain("depois do fim");
    expect(parseJson('"\\u00e7"').root).toMatchObject({ kind: "string", value: "ç" });
  });

  it("troca valor e chave mexendo só no trecho", () => {
    const r = root(doc);
    const out = applyChanges(doc, [setValue(r.members[1].value, "9090"), renameKey(r.members[0], 'nome "x"')]);
    expect(out).toBe(doc.replace("8080", "9090").replace('"name"', '"nome \\"x\\""'));
    expect(out).toContain("1.50");
    expect(out).toContain("12345678901234567890");
  });

  it("remove entradas acertando as vírgulas", () => {
    const r = root(doc);
    const first = applyChanges(doc, [removeEntry(r, 0)]);
    expect(JSON.parse(first)).not.toHaveProperty("name");
    const last = applyChanges(doc, [removeEntry(r, 5)]);
    expect(Object.keys(JSON.parse(last))).toEqual(["name", "port", "ratio", "big", "tags"]);
    const tags = r.members[4].value;
    const one = applyChanges(doc, [removeEntry(tags, 1)]);
    expect(JSON.parse(one).tags).toEqual(["a"]);
    const only = root('{"a": [1]}');
    expect(applyChanges('{"a": [1]}', [removeEntry(only.members[0].value, 0)])).toBe('{"a": []}');
  });

  it("acrescenta imitando o espaçamento", () => {
    const r = root(doc);
    const added = applyChanges(doc, [appendEntry(doc, r, '"novo": null')]);
    expect(added).toContain(`    "nested": {},\n    "novo": null\n}`);
    const nested = r.members[5].value;
    const inner = applyChanges(doc, [appendEntry(doc, nested, '"x": 1')]);
    expect(inner).toContain(`    "nested": {\n        "x": 1\n    }`);
    const tags = r.members[4].value;
    expect(JSON.parse(applyChanges(doc, [appendEntry(doc, tags, '"c"')])).tags).toEqual(["a", "b", "c"]);
    const mini = '{"a":1}';
    expect(applyChanges(mini, [appendEntry(mini, root(mini), '"b":2')])).toBe('{"a":1,"b":2}');
    expect(applyChanges("{}", [appendEntry("{}", root("{}"), '"b":2')])).toBe('{"b":2}');
  });

  it("troca entradas de lugar e converte tipos", () => {
    const r = root(doc);
    const tags = r.members[4].value;
    expect(JSON.parse(applyChanges(doc, [swapEntries(doc, tags, 0, 1)])).tags).toEqual(["b", "a"]);
    expect(Object.keys(JSON.parse(applyChanges(doc, [swapEntries(doc, r, 1, 0)]))).slice(0, 2)).toEqual(["port", "name"]);
    expect(literalOf("string", r.members[1].value)).toBe('"8080"');
    expect(literalOf("number", r.members[0].value)).toBe("0");
    expect(literalOf("object")).toBe("{}");
    expect(pointerOf(["a/b", "c~d", 0])).toBe("/a~1b/c~0d/0");
    expect([...duplicateKeys(root('{"a":1,"a":2}'))]).toEqual(["a"]);
  });
});
