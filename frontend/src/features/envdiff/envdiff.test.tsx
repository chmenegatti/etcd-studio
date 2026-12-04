// @vitest-environment jsdom
import { beforeAll, describe, expect, it, vi } from "vitest";

const calls: unknown[][] = [];
const handlers: Record<string, (ev: { data: unknown }) => void> = {};
const counts = { identical: 9998, different: 1, onlySource: 1, onlyTarget: 0, ignored: 9998 };
const row = (key: string, status: string) => ({
  key,
  relId: btoa(key).replace(/=+$/, ""),
  status,
  ignored: false,
  cells: [
    { state: "base", modRevision: 5, version: 1, size: 10, hash: "aa", keyId: "k0" },
    { state: status === "onlySource" ? "missing" : "differs", modRevision: 7, version: 1, size: 12, hash: "bb", keyId: "k1" },
  ],
});
vi.mock("@bindings/service/envdiffservice", () => ({
  Start: async (req: unknown) => {
    calls.push(["Start", req]);
    // o evento de fim pode chegar antes da resposta
    handlers["envdiff:update"]({ data: { diffId: "7", state: "done", progress: { scanned: [10000, 9999], revisions: [3, 4], counts, truncated: false } } });
    return { diffId: "7", sides: [{ connId: "dev", file: "", name: "Dev", environment: "dev", prefix: "/app/dev/", prefixId: btoa("/app/dev/") }, { connId: "hml", file: "", name: "Hml", environment: "hml", prefix: "/app/hml/", prefixId: btoa("/app/hml/") }] };
  },
  Rows: async (id: string, q: unknown) => {
    calls.push(["Rows", id, q]);
    return { rows: [row("db", "different"), row("só-dev", "onlySource")], total: 2, targets: [{ writes: 0, extra: 0 }, { writes: 2, extra: 0 }] };
  },
  Values: async (id: string, rel: string) => {
    calls.push(["Values", id, rel]);
    return {
      values: [
        { present: true, text: '{"host":"a"}', binary: false, truncated: false, format: "json", size: 12, modRevision: 5, changed: false },
        { present: true, text: '{"host":"b"}', binary: false, truncated: false, format: "json", size: 12, modRevision: 7, changed: true },
      ],
      structural: [{ ok: false, changes: [], truncated: false, differs: false }, { ok: true, changes: [{ path: "/host", kind: "changed", left: '"a"', right: '"b"', ignored: false }], truncated: false, differs: true }],
    };
  },
  Status: async (id: string) => {
    calls.push(["Status", id]);
    if (id !== "7") throw new Error("not_found");
    return {
      diffId: id,
      sides: [{ connId: "dev", file: "", name: "Dev", environment: "dev", prefix: "/app/dev/", prefixId: btoa("/app/dev/") }, { connId: "hml", file: "", name: "Hml", environment: "hml", prefix: "/app/hml/", prefixId: btoa("/app/hml/") }],
      update: { diffId: id, state: "done", progress: { scanned: [10000, 9999], revisions: [3, 4], counts, truncated: false } },
    };
  },
  PlanSync: async (req: unknown) => {
    calls.push(["PlanSync", req]);
    return {
      planId: "p1", kind: "sync", summary: "Dev /app/dev/ → Hml /app/hml/", revision: 9, atomic: true, truncated: false, expiresAt: 0,
      options: (req as { options: unknown }).options,
      counts: { create: 0, update: 1, delete: 0, skip: 0, total: 1 },
      changes: [{ action: "update", keyId: "x", key: "/app/hml/db", source: "/app/dev/db" }],
    };
  },
  IgnoreRules: async () => [],
  SaveIgnoreRules: async (rules: unknown) => (calls.push(["SaveIgnoreRules", rules]), rules),
  CompareKeys: async (keys: unknown) => (calls.push(["CompareKeys", keys]), { values: [], structural: [] }),
  Cancel: async () => {},
  Export: async (...a: unknown[]) => (calls.push(["Export", ...a]), 2),
}));
vi.mock("@bindings/service/settingsservice", () => ({}));
vi.mock("@bindings/service/connectionservice", () => ({}));
vi.mock("@bindings/service/keysservice", () => ({}));
vi.mock("@bindings/service/windowservice", () => ({}));
vi.mock("@bindings/service/transferservice", () => ({}));
vi.mock("@bindings/service/batchservice", () => ({
  Apply: async (id: string, confirm: string) => (calls.push(["Apply", id, confirm]), { operationId: 3, done: 1, failed: 0, skipped: 0, total: 1, canceled: false, durationMs: 5, results: [], truncated: false, valuesNotKept: 0 }),
  Discard: async () => {},
}));
vi.mock("@wailsio/runtime", () => ({
  Events: { On: (n: string, f: (ev: { data: unknown }) => void) => ((handlers[n] = f), () => delete handlers[n]), Emit: async () => true },
  Dialogs: { OpenFile: async () => "/tmp/b.etcdstudio", SaveFile: async () => "/tmp/r.html" },
  Clipboard: { SetText: async () => {} },
  Window: { Focus: async () => {} },
}));

let d: typeof import("@/stores/envdiff");
let conns: typeof import("@/stores/connections");
let settings: typeof import("@/stores/settings");

beforeAll(async () => {
  // jsdom não faz layout: a lista virtual precisa de uma altura para desenhar linhas
  Object.defineProperty(Element.prototype, "clientHeight", { configurable: true, get: () => 600 });
  Object.defineProperty(Element.prototype, "clientWidth", { configurable: true, get: () => 800 });
  window.matchMedia = (() => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} })) as unknown as typeof window.matchMedia;
  d = await import("@/stores/envdiff");
  conns = await import("@/stores/connections");
  settings = await import("@/stores/settings");
  settings.useSettings.setState({ systemLanguage: "pt-BR", settings: { theme: "system", language: "pt-BR", keybindings: {}, layout: {} } as never });
  conns.useConnections.setState({
    connections: [
      { id: "dev", name: "Dev", separator: "/", environment: "dev" },
      { id: "hml", name: "Hml", separator: "/", environment: "hml" },
      { id: "off", name: "Off", separator: "/", environment: "prod" },
    ] as never,
    statuses: { dev: { id: "dev", state: "connected" }, hml: { id: "hml", state: "connected" } } as never,
  });
});

describe("Environment Diff", () => {
  it("pasta termina no separador; formulário pronto só com os dois lados escolhidos", () => {
    const side = (path: string) => ({ source: "conn" as const, connId: "dev", file: "", path });
    expect(atob(d.prefixIdOf(side("/app/dev")))).toBe("/app/dev/");
    expect(d.prefixIdOf(side(""))).toBe("");
    expect(d.canStart({ mode: "prefix", sides: [side("/a"), { ...side("/a"), connId: "" }] })).toBe(false);
    expect(d.canStart({ mode: "prefix", sides: [side("/a"), { source: "file", connId: "", file: "/b.etcdstudio", path: "" }] })).toBe(true);
    expect(d.canStart({ mode: "keys", sides: [side("/a"), side("")] })).toBe(false); // chave vazia
    // preenchido pelo menu: destino é outra conexão aberta (não a desconectada)
    expect(d.presetSides("dev", "/app/").map((s) => s.connId)).toEqual(["dev", "hml"]);
    // refazer a comparação depois de sincronizar só se o formulário ainda for o dela
    const info = [
      { connId: "dev", file: "", name: "Dev", environment: "dev", prefix: "/app/dev/", prefixId: btoa("/app/dev/") },
      { connId: "hml", file: "", name: "Hml", environment: "hml", prefix: "/app/hml/", prefixId: btoa("/app/hml/") },
    ];
    const form = [side("/app/dev"), { ...side("/app/hml/"), connId: "hml" }];
    const enc = (x: string) => btoa(x);
    info.forEach((x) => (x.prefixId = d.prefixIdOf(form[info.indexOf(x)]) || enc(x.prefix)));
    expect(d.formMatches(form, info)).toBe(true);
    expect(d.formMatches([form[0], { ...form[1], path: "/outra" }], info)).toBe(false);
  });

  it("compara, lista as diferenças, abre a linha no diff estrutural e ignora o campo", async () => {
    const rtl = await import("@testing-library/react");
    const { DiffTab } = await import("./DiffTab");
    d.useEnvDiff.getState().preset("prefix", [
      { source: "conn", connId: "dev", file: "", path: "/app/dev" },
      { source: "conn", connId: "hml", file: "", path: "/app/hml/" },
    ]);
    d.useEnvDiff.setState({ view: "structural" });
    rtl.render(<DiffTab />);
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: "Comparar" }));
    await rtl.screen.findByText("db");
    const start = calls.find((c) => c[0] === "Start")![1] as { sides: { prefixId: string }[] };
    expect(start.sides.map((s) => atob(s.prefixId))).toEqual(["/app/dev/", "/app/hml/"]);
    expect(calls.find((c) => c[0] === "Rows")).toEqual(["Rows", "7", { status: "changes", text: "", offset: 0, limit: 500 }]);
    expect(rtl.screen.getByRole("radio", { name: /Diferenças/ }).textContent).toContain("2");
    expect(rtl.screen.getByText("ausente")).toBeTruthy(); // célula de quem não tem a chave

    rtl.fireEvent.click(rtl.screen.getByText("db"));
    await rtl.screen.findByText("/host");
    expect(rtl.screen.getByText("mudou desde a comparação")).toBeTruthy();
    // escopo do campo ignorado: todas as chaves ou só esta (sem pasta: "db" está na raiz)
    rtl.fireEvent.keyDown(rtl.screen.getByRole("button", { name: "Ignorar este campo nas comparações" }), { key: "Enter" });
    expect((await rtl.screen.findAllByRole("menuitem")).map((m) => m.textContent)).toEqual(["Ignorar em todas as chaves", "Ignorar só em db"]);
    rtl.fireEvent.click(rtl.screen.getByRole("menuitem", { name: "Ignorar só em db" }));
    await rtl.waitFor(() => expect(calls.find((c) => c[0] === "SaveIgnoreRules")?.[1]).toEqual([{ prefix: "db", pattern: "/host" }]));

    await d.useEnvDiff.getState().exportAs("html", true);
    expect(calls.find((c) => c[0] === "Export")).toEqual(["Export", "7", "/tmp/r.html", "html", true]);
    rtl.cleanup();
  });

  it("modo chaves compara chaves avulsas pelo caminho", async () => {
    d.useEnvDiff.getState().preset("keys", [
      { source: "conn", connId: "dev", file: "", path: "/app/dev/db" },
      { source: "conn", connId: "hml", file: "", path: "/outro/nome" },
    ]);
    await d.useEnvDiff.getState().start();
    const keys = calls.find((c) => c[0] === "CompareKeys")![1] as { connId: string; keyId: string }[];
    expect(keys.map((k) => [k.connId, atob(k.keyId)])).toEqual([["dev", "/app/dev/db"], ["hml", "/outro/nome"]]);
    expect(d.useEnvDiff.getState().state).toBe("done");
  });

  it("filtro de texto espera a digitação e só a última resposta vale", async () => {
    d.useEnvDiff.setState({ diffId: "7", state: "done" });
    const before = calls.filter((c) => c[0] === "Rows").length;
    for (const text of ["s", "sv", "svc"]) d.useEnvDiff.getState().setFilter({ text });
    await new Promise((r) => setTimeout(r, 300));
    const rows = calls.filter((c) => c[0] === "Rows").slice(before);
    expect(rows.map((c) => (c[2] as { text: string }).text)).toEqual(["svc"]);
  });

  it("aba levada para outra janela retoma formulário e comparação pelo ID", async () => {
    const sides = [
      { source: "conn" as const, connId: "dev", file: "", path: "/app/dev" },
      { source: "conn" as const, connId: "hml", file: "", path: "/app/hml" },
    ];
    d.useEnvDiff.getState().preset("prefix", sides);
    d.useEnvDiff.setState({ diffId: "7", state: "done", view: "structural", filter: { status: "different", text: "" }, checked: { ZGI: true } });
    const snap = d.diffSnapshot();
    // marcações demais não cabem: ficam de fora, com a contagem para avisar
    d.useEnvDiff.setState({ checked: Object.fromEntries(Array.from({ length: 2000 }, (_, i) => [`k${i}`, true])) });
    expect(JSON.parse(d.diffSnapshot())).toMatchObject({ checkedDropped: 2000 });
    expect(JSON.parse(d.diffSnapshot()).checked).toBeUndefined();
    d.useEnvDiff.setState({ checked: { ZGI: true } });
    const { specOf, tabOf } = await import("@/features/windows/detach");
    const spec = specOf({ id: "diff", kind: "diff", back: [], forward: [] } as never);
    expect(spec.state).toBe(snap);
    expect("state" in tabOf(spec)).toBe(false); // não vai para a aba nem para a sessão

    d.useEnvDiff.getState().preset("prefix", [sides[0], { ...sides[1], connId: "" }]); // outra janela, store vazio
    await d.useEnvDiff.getState().restore(snap);
    await vi.waitFor(() => expect(d.useEnvDiff.getState().rows.length).toBe(2));
    const st = d.useEnvDiff.getState();
    expect([st.diffId, st.state, st.view, st.filter.status, st.sides[1].connId, st.info[1].name]).toEqual(["7", "done", "structural", "different", "hml", "Hml"]);
    expect(Object.keys(st.checked)).toEqual(["ZGI"]); // marcações vieram junto

    // comparação já descartada no backend: fica só o formulário
    await d.useEnvDiff.getState().restore(JSON.stringify({ ...JSON.parse(snap), diffId: "99" }));
    expect([d.useEnvDiff.getState().diffId, d.useEnvDiff.getState().state, d.useEnvDiff.getState().sides[0].path]).toEqual([null, "idle", "/app/dev"]);
  });

  it("diferença só de formatação é explicada no diff estrutural", async () => {
    const rtl = await import("@testing-library/react");
    const { StructuralViewForTest } = await import("./DiffTab");
    rtl.render(<StructuralViewForTest changes={[]} ok truncated={false} formattingOnly scopes={[]} onIgnore={() => {}} />);
    expect(rtl.screen.getByText(/diferem só na formatação/)).toBeTruthy();
    rtl.cleanup();
  });

  it("busca levada para outra janela volta com o formulário e busca de novo", async () => {
    const search = await import("@/stores/search");
    search.useSearch.setState({ form: { ...search.defaultForm(), text: "", connIds: ["dev"] }, order: ["dev"] });
    const snap = search.searchSnapshot();
    expect(JSON.parse(snap)).toMatchObject({ ran: true, form: { connIds: ["dev"] } });
    const start = vi.spyOn(search.useSearch.getState(), "start");
    search.useSearch.setState({ form: search.defaultForm(), order: [] });
    search.useSearch.getState().restore(snap);
    expect(search.useSearch.getState().form.connIds).toEqual(["dev"]);
    expect(start).toHaveBeenCalled();
  });

  it("sincroniza as marcadas: prévia pede o nome do destino e compara de novo depois", async () => {
    const rtl = await import("@testing-library/react");
    const { DiffTab } = await import("./DiffTab");
    const { ChangePreviewDialog } = await import("@/features/batch/ChangePreviewDialog");
    d.useEnvDiff.getState().preset("prefix", [
      { source: "conn", connId: "dev", file: "", path: "/app/dev" },
      { source: "conn", connId: "hml", file: "", path: "/app/hml/" },
    ]);
    d.useEnvDiff.setState({ view: "split" });
    rtl.render(
      <>
        <DiffTab />
        <ChangePreviewDialog />
      </>,
    );
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: "Comparar" }));
    await rtl.screen.findByText("db");
    rtl.fireEvent.click(rtl.screen.getByRole("checkbox", { name: "Marcar db" }));
    rtl.fireEvent.keyDown(rtl.screen.getByRole("button", { name: "Sincronizar" }), { key: "Enter" });
    // contagem do filtro vem do backend, por destino
    expect((await rtl.screen.findAllByRole("menuitem")).map((m) => m.textContent)).toEqual(["Marcadas (1) → Hml", "Diferenças do filtro (2) → Hml"]);
    rtl.fireEvent.click(await rtl.screen.findByRole("menuitem", { name: "Marcadas (1) → Hml" }));
    await rtl.screen.findByText("/app/dev/db");
    const req = calls.filter((c) => c[0] === "PlanSync").pop()![1] as { diffId: string; target: number; relIds: string[] };
    expect([req.diffId, req.target, req.relIds]).toEqual(["7", 1, [btoa("db").replace(/=+$/, "")]]);

    const apply = rtl.screen.getByRole("button", { name: /Aplicar/ });
    expect((apply as HTMLButtonElement).disabled).toBe(true); // sem digitar o nome do destino (mesmo fora de PROD)
    rtl.fireEvent.change(rtl.screen.getByLabelText(/Digite/), { target: { value: "Hml" } });
    expect((apply as HTMLButtonElement).disabled).toBe(false);
    const starts = calls.filter((c) => c[0] === "Start").length;
    rtl.fireEvent.click(apply);
    await rtl.waitFor(() => expect(calls.some((c) => c[0] === "Apply" && c[1] === "p1" && c[2] === "Hml")).toBe(true)); // o nome vai ao backend
    await rtl.waitFor(() => expect(calls.filter((c) => c[0] === "Start").length).toBe(starts + 1)); // compara de novo
    rtl.cleanup();
  });
});
