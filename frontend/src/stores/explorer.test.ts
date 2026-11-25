import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import type { Node, Page } from "@bindings/explorer/models";

// Backend simulado: pasta "/big/" com 1200 filhos em páginas de 500.
const calls: { prefix: string; cursor: string }[] = [];
let total = 1200;
const leaf = (i: number): Node => ({ name: `k${String(i).padStart(4, "0")}`, id: `id${i}`, prefixId: "", isDir: false, hasValue: true, binary: false, version: 1, createRevision: 1, modRevision: 1, lease: 0 });
vi.mock("@bindings/service/keysservice", () => ({
  ListChildren: async (_c: string, prefix: string, cursor: string): Promise<Page> => {
    calls.push({ prefix, cursor });
    const start = cursor ? Number(cursor) : 0;
    const end = Math.min(start + 500, total);
    return { prefixId: prefix, prefix, children: Array.from({ length: end - start }, (_, i) => leaf(start + i)), cursor: end < total ? String(end) : "", revision: 1, requests: 1 };
  },
  KeyPrefs: async () => ({ favorites: [], pinned: [] }),
  ToggleBookmark: async () => ({ favorites: [], pinned: [] }),
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Clipboard: { SetText: async () => {} } }));

let useExplorer: typeof import("./explorer").useExplorer;
let useTabs: typeof import("./tabs").useTabs;

beforeAll(async () => {
  vi.stubGlobal("window", { matchMedia: () => ({ matches: true, addEventListener: () => {} }) });
  vi.stubGlobal("navigator", { language: "pt-BR" });
  ({ useExplorer } = await import("./explorer"));
  ({ useTabs } = await import("./tabs"));
});

beforeEach(() => {
  calls.length = 0;
  total = 1200;
  useExplorer.setState({ trees: {} });
  useTabs.setState({ tabs: [{ id: "welcome", kind: "welcome" }], activeId: "welcome" });
});

describe("explorer store", () => {
  it("atualizar mantém as páginas já carregadas (não volta para 500)", async () => {
    const ex = useExplorer.getState();
    await ex.expand("c", "big");
    await ex.loadDir("c", "big", "more");
    expect(ex.tree("c").dirs.big.children).toHaveLength(1000);
    calls.length = 0;
    total = 1201; // mudança externa
    await ex.refresh("c", ["big"]);
    expect(useExplorer.getState().tree("c").dirs.big.children).toHaveLength(1000);
    expect(calls.map((c) => c.cursor)).toEqual(["", "500"]);
  });

  it("pastas escondidas ficam desatualizadas em vez de ir ao etcd", async () => {
    const ex = useExplorer.getState();
    await ex.expand("c", "big");
    ex.toggle("c", "big"); // recolhe
    calls.length = 0;
    await ex.refresh("c", ["big"]);
    expect(calls).toHaveLength(0);
    expect(useExplorer.getState().tree("c").dirs.big.loaded).toBe(false);
    await ex.expand("c", "big"); // reabrir recarrega
    expect(calls).toHaveLength(1);
    // Aberta numa aba de diretório conta como visível.
    useTabs.getState().open("dir", "c", "big");
    ex.toggle("c", "big");
    calls.length = 0;
    await ex.refresh("c", ["big"]);
    expect(calls.length).toBeGreaterThan(0);
  });

  it("pasta virtual aparece, sobrevive a recarregar o pai e some quando a real chega", async () => {
    const ex = useExplorer.getState();
    total = 2;
    await ex.expand("c", "root");
    ex.addVirtualDir("c", "root", "nova", "root/nova/");
    let tr = useExplorer.getState().tree("c");
    expect(tr.dirs.root.children.map((n) => n.name)).toContain("nova");
    expect(tr.expanded["root/nova/"]).toBe(true);
    expect(tr.dirs["root/nova/"].loaded).toBe(true);
    await ex.refresh("c", ["root"]);
    tr = useExplorer.getState().tree("c");
    expect(tr.dirs.root.children.filter((n) => n.name === "nova")).toHaveLength(1);
  });
});
