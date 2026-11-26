// @vitest-environment jsdom
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import type { FileInfo } from "@bindings/service/models";

// Respostas da inspeção por teste; PlanImport só registra o pedido.
let inspectImpl: (path: string, parse: unknown) => Promise<FileInfo>;
const planned: unknown[] = [];
vi.mock("@bindings/service/transferservice", () => ({
  Inspect: (path: string, parse: unknown) => inspectImpl(path, parse),
  PlanImport: async (_conn: string, req: unknown) => {
    planned.push(req);
    return { planId: "p1" };
  },
}));
vi.mock("@bindings/service/batchservice", () => ({}));
vi.mock("@bindings/service/keysservice", () => ({}));
vi.mock("@bindings/service/settingsservice", () => ({}));
vi.mock("@bindings/service/connectionsservice", () => ({}));
vi.mock("@wailsio/runtime", () => ({
  Events: { On: () => () => {} },
  Dialogs: { OpenFile: async () => "", SaveFile: async () => "" },
  Clipboard: { SetText: async () => {} },
}));

type RTL = typeof import("@testing-library/react");
let rtl: RTL;
let ImportDialog: typeof import("./ImportDialog").ImportDialog;
let useImportDialog: typeof import("./transfer-actions").useImportDialog;
let useBatch: typeof import("@/stores/batch").useBatch;
let useConnections: typeof import("@/stores/connections").useConnections;

const base: FileInfo = {
  path: "/tmp/x.json", name: "x.json", kind: "json", size: 10, entries: 3, valid: true,
  sample: ["/app/a", "/app/b", "/app/c"],
} as FileInfo;

beforeAll(async () => {
  window.matchMedia = (() => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} })) as unknown as typeof window.matchMedia;
  (globalThis as { __ETCD_STUDIO_TEST_PATH?: string }).__ETCD_STUDIO_TEST_PATH = "/tmp/x.json";
  rtl = await import("@testing-library/react");
  ({ ImportDialog } = await import("./ImportDialog"));
  ({ useImportDialog } = await import("./transfer-actions"));
  ({ useBatch } = await import("@/stores/batch"));
  ({ useConnections } = await import("@/stores/connections"));
  useConnections.setState({ connections: [{ id: "c1", name: "Local", separator: "/" }] as never });
  const { useSettings } = await import("@/stores/settings");
  useSettings.setState({ systemLanguage: "pt-BR" }); // textos dos botões em pt-BR
});

afterEach(() => {
  rtl.cleanup();
  useImportDialog.getState().close();
  planned.length = 0;
});

const byId = (id: string) => document.getElementById(id) as HTMLInputElement | null;

async function openDialog(prefix: string) {
  const open = vi.fn(async (req: { build: () => Promise<unknown> }) => void (await req.build()));
  useBatch.setState({ open } as never);
  rtl.render(<ImportDialog />);
  rtl.act(() => useImportDialog.getState().open("c1", prefix));
  await rtl.waitFor(() => expect(document.body.textContent).toContain("x.json"));
  return open;
}

describe("ImportDialog", () => {
  it("chaves completas: mostra a troca de prefixo, sugere pasta comum → pasta escolhida, e a prévia leva o pedido", async () => {
    inspectImpl = async () => ({ ...base, mapping: "keys", commonPrefix: "/app/" }) as FileInfo;
    const open = await openDialog("/copia/");
    await rtl.waitFor(() => expect(byId("im-from")?.value).toBe("/app/"));
    expect(byId("im-to")?.value).toBe("/copia/");
    expect(byId("im-prefix")).toBeNull(); // prefixo de destino não vale para chaves completas

    const preview = rtl.screen.getAllByRole("button").find((b) => b.textContent === "Ver prévia")!;
    rtl.fireEvent.click(preview);
    await rtl.waitFor(() => expect(open).toHaveBeenCalled());
    expect(planned[0]).toMatchObject({ path: "/tmp/x.json", kind: "json", remapFrom: "/app/", remapTo: "/copia/", overwrite: false });
  });

  it("árvore: mostra a pasta de destino e não a troca de prefixo", async () => {
    inspectImpl = async () => ({ ...base, kind: "yaml", name: "cfg.yaml", mapping: "tree" }) as FileInfo;
    rtl.render(<ImportDialog />);
    rtl.act(() => useImportDialog.getState().open("c1", "/cfg/"));
    await rtl.waitFor(() => expect(byId("im-prefix")?.value).toBe("/cfg/"));
    expect(byId("im-from")).toBeNull();
  });

  it("arquivo adulterado: mostra o erro e a chave, e não deixa ver a prévia", async () => {
    inspectImpl = async () =>
      ({ ...base, kind: "etcdstudio", valid: false, entries: 0, errorCode: "integrity", errorKey: "/app/json", sample: [] }) as FileInfo;
    await openDialog("");
    await rtl.waitFor(() => expect(document.body.textContent).toContain("/app/json"));
    const preview = rtl.screen.getAllByRole("button").find((b) => b.textContent === "Ver prévia")!;
    expect((preview as HTMLButtonElement).disabled).toBe(true);
  });

  it("inspeções fora de ordem: só a última vale", async () => {
    const resolvers: Array<(f: FileInfo) => void> = [];
    inspectImpl = () => new Promise<FileInfo>((r) => resolvers.push(r));
    rtl.render(<ImportDialog />);
    rtl.act(() => useImportDialog.getState().open("c1", ""));
    await rtl.waitFor(() => expect(resolvers.length).toBe(1));
    // primeira resposta (árvore) chega, usuário troca para "Chaves completas"
    await rtl.act(async () => resolvers[0]({ ...base, mapping: "tree" } as FileInfo));
    rtl.fireEvent.click(rtl.screen.getByRole("radio", { name: "Chaves completas" }));
    rtl.fireEvent.click(rtl.screen.getByRole("radio", { name: /Árvore/ }));
    await rtl.waitFor(() => expect(resolvers.length).toBe(3));
    // a mais nova (árvore) chega antes da anterior (chaves): a anterior é ignorada
    await rtl.act(async () => resolvers[2]({ ...base, mapping: "tree" } as FileInfo));
    await rtl.act(async () => resolvers[1]({ ...base, mapping: "keys", commonPrefix: "/app/" } as FileInfo));
    expect(byId("im-prefix")).not.toBeNull();
    expect(byId("im-from")).toBeNull();
  });
});
