import { beforeAll, describe, expect, it, vi } from "vitest";

let handler: ((ev: { data: unknown }) => void) | null = null;
let resolveStart: (id: string) => void = () => {};
const started: unknown[] = [];
vi.mock("@wailsio/runtime", () => ({
  Events: { On: (_: string, h: (ev: { data: unknown }) => void) => { handler = h; return () => {}; } },
  Dialogs: { SaveFile: async () => "" },
  Clipboard: { SetText: async () => {} },
}));
vi.mock("@bindings/service/searchservice", () => ({
  Start: (req: unknown) => {
    started.push(req);
    return new Promise((r) => (resolveStart = r));
  },
  Cancel: async () => {},
  Saved: async () => ({ recent: [], favorites: [] }),
}));

let useSearch: typeof import("./search").useSearch;
let flatResults: typeof import("./search").flatResults;

beforeAll(async () => {
  vi.stubGlobal("window", { matchMedia: () => ({ matches: true, addEventListener: () => {} }) });
  vi.stubGlobal("navigator", { language: "pt-BR" });
  ({ useSearch, flatResults } = await import("./search"));
});

const res = (key: string) => ({ keyId: key, key, matchIn: "key", start: 0, end: 1, size: 1, modRevision: 1 });
const progress = { scanned: 10, found: 1, revision: 5, truncated: false };

describe("search store", () => {
  it("eventos antes de Start responder não se perdem; resultados ficam agrupados na ordem pedida", async () => {
    useSearch.getState().setForm({ text: "k", connIds: ["b", "a"], scope: "/app", field: "key", match: "contains" });
    const p = useSearch.getState().start();
    // o backend já começou e emitiu antes do ID chegar ao frontend
    handler!({ data: { searchId: "7", connId: "a", results: [res("/app/a1")], progress, state: "running" } });
    handler!({ data: { searchId: "7", connId: "b", results: [], progress, state: "error", error: "not_connected" } });
    resolveStart("7");
    await p;
    handler!({ data: { searchId: "7", connId: "a", results: [res("/app/a2")], progress, state: "done" } });
    handler!({ data: { searchId: "outra", connId: "a", results: [res("/x")], progress, state: "done" } }); // de outra busca: ignora

    const st = useSearch.getState();
    expect(st.groups.a.results.map((r) => r.key)).toEqual(["/app/a1", "/app/a2"]);
    expect(st.groups.a.state).toBe("done");
    expect(st.groups.b.state).toBe("error");
    expect(flatResults(st).map((x) => `${x.connId}:${x.result.key}`)).toEqual(["a:/app/a1", "a:/app/a2"]);
    // escopo ganha o separador final ("/app" → prefixo "/app/")
    const q = (started[0] as { query: { prefixId: string } }).query;
    expect(atob(q.prefixId.replace(/-/g, "+").replace(/_/g, "/"))).toBe("/app/");
  });

  it("F3 anda pelos resultados de qualquer aba (abre a chave da conexão certa)", async () => {
    const { useTabs } = await import("./tabs");
    useSearch.setState({ cursor: -1 });
    expect(useSearch.getState().step(1)).toBe(true);
    expect(useTabs.getState().activeId).toBe(`key:a:${"/app/a1"}`);
    // com a aba da chave ativa (a de busca nem está montada), o próximo F3 continua
    expect(useSearch.getState().step(1)).toBe(true);
    expect(useTabs.getState().activeId).toBe(`key:a:${"/app/a2"}`);
    expect(useSearch.getState().step(1)).toBe(true); // no fim, fica no último
    expect(useSearch.getState().cursor).toBe(1);
    expect(useSearch.getState().step(-1)).toBe(true);
    expect(useSearch.getState().cursor).toBe(0);
  });

  it("aplicar pesquisa salva restaura o formulário", () => {
    useSearch.getState().apply({
      id: "1", name: "n", at: 0, connIds: ["c"], envs: ["prod"],
      query: { text: "^/x", field: "key", match: "regex", caseSensitive: true, prefixId: btoa("/x/").replace(/=+$/, ""), maxScanned: 10, maxResults: 5 },
    });
    const f = useSearch.getState().form;
    expect(f).toMatchObject({ text: "^/x", match: "regex", caseSensitive: true, scope: "/x/", connIds: ["c"], envs: ["prod"], maxScanned: 10, maxResults: 5 });
  });
});
