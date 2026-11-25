import { describe, expect, it } from "vitest";
import type { Node } from "@bindings/explorer/models";
import { buildRows, mergeChildren, nodeKey, sortChildren, type DirState } from "./rows";

const leaf = (name: string, id = name): Node => ({ name, id, prefixId: "", isDir: false, hasValue: true, binary: false, version: 1, createRevision: 1, modRevision: 1, lease: 0 });
const dir = (name: string, prefixId = name + "/"): Node => ({ name, id: "", prefixId, isDir: true, hasValue: false, binary: false, version: 0, createRevision: 0, modRevision: 0, lease: 0 });
const loaded = (children: Node[], cursor = ""): DirState => ({ children, cursor, loaded: true, loading: false });

describe("árvore", () => {
  it("ordena: fixadas, pastas primeiro, natural", () => {
    const kids = [leaf("service-10"), dir("zeta"), leaf("service-2"), dir("alpha"), leaf("b")];
    expect(sortChildren(kids, "type", new Set()).map((n) => n.name)).toEqual(["alpha", "zeta", "b", "service-2", "service-10"]);
    expect(sortChildren(kids, "name", new Set()).map((n) => n.name)).toEqual(["alpha", "b", "service-2", "service-10", "zeta"]);
    expect(sortChildren(kids, "type", new Set([nodeKey(kids[0])])).map((n) => n.name)[0]).toBe("service-10");
  });

  it("achata só o que está expandido e marca carregar mais/vazio/carregando", () => {
    const dirs: Record<string, DirState> = {
      "": loaded([dir("a"), dir("b"), leaf("c")], "cur"),
      "a/": loaded([leaf("x", "a/x")]),
      "b/": loaded([]),
    };
    const rows = buildRows(dirs, { "a/": true, "b/": true, "c/": true }, "", "type", new Set());
    expect(rows.map((r) => `${r.kind}:${r.depth}:${r.kind === "node" ? r.node.name : ""}`)).toEqual([
      "node:0:a", "node:1:x", "node:0:b", "empty:1:", "node:0:c", "more:0:",
    ]);
    const collapsed = buildRows(dirs, {}, "", "type", new Set());
    expect(collapsed.filter((r) => r.kind === "node")).toHaveLength(3);
    expect(buildRows({}, {}, "", "type", new Set())[0].kind).toBe("loading");
  });

  it("junta páginas: mesmo nome como chave e pasta vira um nó só", () => {
    const merged = mergeChildren([leaf("app", "app")], [dir("app", "app/"), leaf("z")]);
    expect(merged).toHaveLength(2);
    expect(merged[0]).toMatchObject({ name: "app", isDir: true, hasValue: true, id: "app", prefixId: "app/" });
  });
});
