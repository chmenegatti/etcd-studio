// @vitest-environment jsdom
import { beforeAll, describe, expect, it, vi } from "vitest";

const calls: unknown[][] = [];
const handlers: Record<string, (ev: { data: unknown }) => void> = {};
let next: (line: string, opts: { confirmed: boolean; confirm: string }) => unknown = () => ({});

const kvsOut = {
  kind: "kvs", text: "/app/a\n1", count: 1, more: false, revision: 9, notices: [{ code: "default_limit", params: { limit: "1000", count: "1500" } }],
  kvs: [{ key: "/app/a", keyBinary: false, value: "linha1\nlinha2", binary: false, size: 13, truncated: false, createRevision: 2, modRevision: 5, version: 3, lease: 0 }],
};

vi.mock("@bindings/service/terminalservice", () => ({
  Run: async (connId: string, line: string, opts: { confirmed: boolean; confirm: string }) => {
    calls.push(["Run", connId, line, opts]);
    const r = next(line, opts);
    if (r instanceof Error) throw r;
    return r;
  },
  Complete: async (connId: string, line: string, cursor: number) => {
    calls.push(["Complete", connId, line, cursor]);
    if (line === "get /app --prefix") {
      return { from: 9, to: 17, items: [{ label: "--prefix", insert: "--prefix ", kind: "flag" }], context: "flag", command: "get", usage: "", argIndex: -1, argName: "", flag: "" };
    }
    if (line === "get /ap") {
      return { from: 4, to: 7, items: [{ label: "/app/", insert: "/app/", kind: "dir" }], context: "arg", command: "get", usage: "get KEY [RANGE_END] [flags]", argIndex: 0, argName: "KEY", flag: "" };
    }
    return { from: cursor, to: cursor, items: [], context: "none", command: "", usage: "", argIndex: -1, argName: "", flag: "" };
  },
  StopWatch: async (id: string) => void calls.push(["StopWatch", id]),
  History: async () => [{ line: "put /db/senha ", redacted: true, connId: "c1", at: 1 }],
  Favorites: async () => [],
  ClearHistory: async () => {},
  SaveFavorite: async () => [],
  DeleteFavorite: async () => [],
  Spec: async () => ({
    commands: [{ name: "get", class: "read", usage: "get KEY [RANGE_END] [flags]", args: [], flags: [{ name: "prefix", kind: "bool" }] }],
    globalFlags: [],
    unsupported: ["snapshot"],
  }),
}));
vi.mock("@bindings/service/batchservice", () => ({
  PlanDelete: async (...a: unknown[]) => (calls.push(["PlanDelete", ...a]), { planId: "p1", counts: { total: 1, skip: 0 }, options: {}, items: [] }),
  Discard: async () => {},
}));
vi.mock("@bindings/service/connectionservice", () => ({}));
vi.mock("@bindings/service/keysservice", () => ({ ListChildren: async () => ({ children: [] }) }));
vi.mock("@bindings/service/settingsservice", () => ({ Save: async (s: unknown) => s }));
vi.mock("@bindings/service/windowservice", () => ({}));
vi.mock("@bindings/service/transferservice", () => ({}));
vi.mock("@bindings/service/editservice", () => ({}));
vi.mock("@wailsio/runtime", () => ({
  Events: { On: (name: string, h: (ev: { data: unknown }) => void) => ((handlers[name] = h), () => {}), Emit: async () => true },
  Dialogs: { SaveFile: async () => "" },
  Clipboard: { SetText: async (s: string) => void calls.push(["Clip", s]) },
  Window: { Focus: async () => {} },
}));

beforeAll(async () => {
  window.matchMedia = (() => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} })) as unknown as typeof window.matchMedia;
  Element.prototype.scrollIntoView = () => {};
  const settings = await import("@/stores/settings");
  settings.useSettings.setState({ systemLanguage: "pt-BR", settings: { theme: "system", language: "pt-BR", keybindings: {}, layout: {} } as never });
  const conns = await import("@/stores/connections");
  conns.useConnections.setState({
    connections: [{ id: "c1", name: "Prod", environment: "prod", endpoints: [] } as never],
    statuses: { c1: { id: "c1", state: "connected" } as never },
  });
});

async function mount() {
  const rtl = await import("@testing-library/react");
  const { TerminalTab } = await import("./TerminalTab");
  const { ConfirmDialog } = await import("@/features/connections/ConfirmDialog");
  rtl.cleanup();
  rtl.render(
    <>
      <TerminalTab connId="c1" />
      <ConfirmDialog />
    </>,
  );
  const input = document.querySelector("[data-input]") as HTMLInputElement;
  const type = async (text: string) => {
    rtl.fireEvent.change(input, { target: { value: text } });
    rtl.fireEvent.keyDown(input, { key: "Enter" });
    await rtl.waitFor(() => expect(document.querySelector('[data-entry="running"]')).toBeNull());
  };
  return { rtl, input, type };
}

describe("TerminalTab", () => {
  it("executa, formata chaves e avisos, e copia o comando", async () => {
    next = () => ({ status: "done", command: "get", class: "read", output: kvsOut, durationMs: 3 });
    const { rtl, type } = await mount();
    await type("get /app --prefix");
    expect(calls.some((c) => c[0] === "Run" && c[1] === "c1" && c[2] === "get /app --prefix")).toBe(true);
    expect(document.querySelector("[data-kvs]")!.textContent).toContain("/app/a");
    expect(document.querySelector("[data-kvs]")!.textContent).toContain("rev 5 · versão 3");
    expect(document.querySelector('[data-notice="default_limit"]')!.textContent).toBe("Mostrando as primeiras 1000 de 1500. Use --limit para outro teto.");
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: "Copiar comando" }));
    await rtl.waitFor(() => expect(calls.some((c) => c[0] === "Clip" && c[1] === "get /app --prefix")).toBe(true));
  });

  it("erro de leitura da linha vira mensagem traduzida; help e clear são locais", async () => {
    const err = Object.assign(new Error("x"), { cause: { code: "invalid_argument", message: "x", details: { reason: "context_flag", flag: "--endpoints" } } });
    next = () => err;
    const { type, rtl } = await mount();
    await type("get /a --endpoints=x");
    expect(document.querySelector("[data-error]")!.textContent).toBe("--endpoints não existe aqui: endpoints, credenciais e TLS vêm da conexão desta aba.");
    const n = calls.filter((c) => c[0] === "Run").length;
    await type("help get");
    await rtl.waitFor(() => expect(document.querySelector('[data-entry="help"] pre')?.textContent).toContain("get KEY [RANGE_END] [flags]"));
    expect(document.querySelector('[data-entry="help"] pre')!.textContent).toContain("--prefix");
    await type("clear");
    expect(document.querySelectorAll("[data-entry]").length).toBe(0);
    expect(calls.filter((c) => c[0] === "Run").length).toBe(n);
  });

  it("confirmação digitada repete com confirmed; cancelar não executa", async () => {
    next = (_l, o) =>
      o.confirmed
        ? { status: "done", command: "put", class: "write", output: { kind: "text", text: "OK", notices: [], count: 0, more: false, revision: 10 } }
        : { status: "confirm", command: "put", class: "write", confirm: { command: "put", expected: "/app/a", key: "/app/a", exists: true, expectRev: 7, targets: ["/app/a"] } };
    const { rtl, type } = await mount();
    await type("put /app/a 3");
    const dialog = await rtl.screen.findByText(/Sobrescreve o valor atual \(revisão 7\)/);
    expect(dialog).toBeTruthy();
    const run = rtl.screen.getAllByRole("button", { name: "Executar" }).at(-1)!;
    expect((run as HTMLButtonElement).disabled).toBe(true);
    rtl.fireEvent.change(document.getElementById("cf-type")!, { target: { value: "/app/a" } });
    rtl.fireEvent.click(run);
    await rtl.waitFor(() => expect(document.querySelector('[data-entry="done"] [data-output="text"]')?.textContent).toContain("OK"));
    const confirmed = calls.filter((c) => c[0] === "Run").at(-1)!;
    expect(confirmed[3]).toEqual({ confirmed: true, confirm: "/app/a", expectRev: 7, targets: ["/app/a"] });

    await type("put /app/a 4");
    await rtl.screen.findByText(/Sobrescreve/);
    const before = calls.filter((c) => c[0] === "Run").length;
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: "Cancelar" }));
    await rtl.waitFor(() => expect(document.querySelector('[data-entry="canceled"]')).toBeTruthy());
    expect(calls.filter((c) => c[0] === "Run").length).toBe(before);
  });

  it("del abre o Change Preview; watch mostra eventos e para", async () => {
    next = (l) =>
      l.startsWith("del")
        ? { status: "batch", command: "del", class: "write", batch: [{ id: "L2FwcA", isDir: true }] }
        : { status: "watch", command: "watch", class: "stream", watchId: "w1" };
    const { rtl, type } = await mount();
    await type("del /app --prefix");
    const { useBatch } = await import("@/stores/batch");
    await rtl.waitFor(() => expect(calls.some((c) => c[0] === "PlanDelete" && c[1] === "c1")).toBe(true));
    expect(useBatch.getState().req?.title).toContain("/app*");
    useBatch.getState().close();

    await type("watch /w --prefix");
    rtl.act(() => handlers["terminal:watch"]({ data: { id: "w1", events: [{ type: "PUT", key: "/w/a", value: "v", binary: false, truncated: false, modRevision: 11 }], total: 1, done: false } }));
    await rtl.waitFor(() => expect(document.querySelector('[data-watch="live"]')!.textContent).toContain("/w/a"));
    rtl.fireEvent.click(document.querySelector("[data-stop]")!);
    await rtl.waitFor(() => expect(calls.some((c) => c[0] === "StopWatch" && c[1] === "w1")).toBe(true));
    rtl.act(() => handlers["terminal:watch"]({ data: { id: "w1", events: [], total: 1, done: true, reason: "stopped" } }));
    await rtl.waitFor(() => expect(document.querySelector('[data-watch="done"]')!.textContent).toContain("watch parado · 1 evento(s)"));
  });

  it("autocompleta com Tab, mostra o uso e recupera o histórico com ↑", async () => {
    next = () => ({ status: "done", command: "get", class: "read", output: kvsOut });
    const { rtl, input, type } = await mount();
    rtl.fireEvent.change(input, { target: { value: "get /ap" } });
    input.setSelectionRange(7, 7);
    await rtl.waitFor(() => expect(document.querySelector("[data-suggestions]")).toBeTruthy(), { timeout: 2000 });
    expect(document.querySelector("[data-hint]")!.textContent).toContain("get KEY [RANGE_END] [flags]");
    rtl.fireEvent.keyDown(input, { key: "Tab" });
    expect(input.value).toBe("get /app/");
    await type("get /app --prefix");
    await type("get /app/x");
    rtl.fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(input.value).toBe("get /app/x");
    rtl.fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(input.value).toBe("get /app --prefix");
    // linha do histórico com sugestão não abre a lista: ↑ continua no histórico
    await new Promise((r) => setTimeout(r, 250));
    expect(document.querySelector("[data-suggestions]")).toBeNull();
    rtl.fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(input.value).not.toBe("get /app --prefix");
  });

  it("fechar a aba do terminal para o watch e limpa a tela", async () => {
    next = () => ({ status: "watch", command: "watch", class: "stream", watchId: "w9" });
    const { type } = await mount();
    await type("watch /z");
    const { useTabs } = await import("@/stores/tabs");
    const { useTerminal } = await import("@/stores/terminal");
    useTabs.getState().open("terminal", "c1");
    const id = useTabs.getState().tabs.find((t) => t.kind === "terminal")!.id;
    useTabs.getState().close(id);
    expect(calls.some((c) => c[0] === "StopWatch" && c[1] === "w9")).toBe(true);
    expect(useTerminal.getState().entries.c1).toEqual([]);
  });

  it("histórico guardado mostra o put sem o valor", async () => {
    const { rtl } = await mount();
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: "Histórico" }));
    await rtl.waitFor(() => expect(document.querySelector("[data-hist]")?.textContent).toContain("‹valor omitido›"));
  });
});
