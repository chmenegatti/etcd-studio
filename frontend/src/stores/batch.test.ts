import { beforeAll, describe, expect, it, vi } from "vitest";

const calls: string[] = [];
let applyImpl: () => Promise<unknown> = async () => ({ done: 2, failed: 1, skipped: 0, total: 3, results: [], operationId: 7 });
vi.mock("@bindings/service/batchservice", () => ({
  PlanDelete: async () => {
    calls.push("plan");
    return { planId: "p1", counts: { create: 0, update: 0, delete: 3, skip: 0, total: 3 }, changes: [], summary: "/a/", revision: 9 };
  },
  Apply: (id: string) => {
    calls.push(`apply:${id}`);
    const p = applyImpl() as Promise<unknown> & { cancel?: () => void };
    p.cancel = () => calls.push("cancel");
    return p;
  },
  Discard: async (id: string) => calls.push(`discard:${id}`),
}));
vi.mock("@bindings/service/keysservice", () => ({ ListChildren: async () => ({ children: [], cursor: "" }) }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Clipboard: { SetText: async () => {} } }));

let useBatch: typeof import("./batch").useBatch;
let BatchService: typeof import("@bindings/service/batchservice");
let useExplorer: typeof import("./explorer").useExplorer;
let selectedSources: typeof import("@/features/batch/batch-actions").selectedSources;

beforeAll(async () => {
  vi.stubGlobal("window", { matchMedia: () => ({ matches: true, addEventListener: () => {} }) });
  vi.stubGlobal("navigator", { language: "pt-BR" });
  ({ useBatch } = await import("./batch"));
  BatchService = await import("@bindings/service/batchservice");
  ({ useExplorer } = await import("./explorer"));
  ({ selectedSources } = await import("@/features/batch/batch-actions"));
});

describe("batch store", () => {
  it("prévia → aplicar → relatório; fechar a prévia descarta o plano", async () => {
    calls.length = 0;
    await useBatch.getState().open({ connId: "c", title: "x", build: () => BatchService.PlanDelete("c", []) });
    expect(useBatch.getState().phase).toBe("preview");
    await useBatch.getState().apply();
    expect(useBatch.getState().phase).toBe("report");
    expect(useBatch.getState().report?.failed).toBe(1);
    expect(calls).toEqual(["plan", "apply:p1"]);
    useBatch.getState().close();

    calls.length = 0;
    await useBatch.getState().open({ connId: "c", title: "y", build: () => BatchService.PlanDelete("c", []) });
    useBatch.getState().close();
    expect(calls).toEqual(["plan", "discard:p1"]);
  });

  it("interromper: sem relatório na promessa, aponta para o audit trail", async () => {
    applyImpl = () => Promise.reject(Object.assign(new Error("x"), { name: "CancelError" }));
    await useBatch.getState().open({ connId: "c", title: "z", build: () => BatchService.PlanDelete("c", []) });
    await useBatch.getState().apply();
    expect(useBatch.getState().phase).toBe("error");
    expect(useBatch.getState().error).toMatch(/painel de operações/);
  });
});

describe("prévias fora de ordem", () => {
  it("resposta antiga é descartada; vale a última opção pedida", async () => {
    calls.length = 0;
    const resolvers: ((v: unknown) => void)[] = [];
    const build = (opts: { overwrite: boolean }) =>
      new Promise((r) => resolvers.push(() => r({ planId: opts.overwrite ? "nova" : "velha", options: opts, counts: { create: 0, update: 0, delete: 1, skip: 0, total: 1 }, changes: [] })));
    const open = useBatch.getState().open({ connId: "c", title: "o", build: build as never });
    const second = useBatch.getState().setOptions({ overwrite: true, preserveLease: false, deleteExtra: false });
    resolvers[1]?.(undefined); // a nova chega primeiro
    resolvers[0]?.(undefined); // a velha depois
    await Promise.all([open, second]);
    expect(useBatch.getState().preview?.planId).toBe("nova");
    expect(useBatch.getState().options.overwrite).toBe(true);
    expect(calls).toContain("discard:velha");
  });
});

describe("seleção → itens do lote", () => {
  it("pasta que também é chave entra como pasta e chave, sem repetir", () => {
    const node = (o: object) => ({ name: "", id: "", prefixId: "", isDir: false, hasValue: false, binary: false, version: 0, createRevision: 0, modRevision: 0, lease: 0, ...o });
    useExplorer.setState({
      trees: {
        c: {
          ...useExplorer.getState().tree("c"),
          dirs: { r: { loaded: true, loading: false, cursor: "", children: [node({ name: "a", id: "K", prefixId: "P", isDir: true, hasValue: true }), node({ name: "b", id: "B", hasValue: true })] } },
          selected: ["r|d:P", "r|k:B", "r|d:P"],
        },
      },
    });
    expect(selectedSources("c")).toEqual([
      { id: "P", isDir: true },
      { id: "K", isDir: false },
      { id: "B", isDir: false },
    ]);
  });
});
