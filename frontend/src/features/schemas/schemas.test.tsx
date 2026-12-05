// @vitest-environment jsdom
import { beforeAll, describe, expect, it, vi } from "vitest";

const calls: unknown[][] = [];
let saved: unknown[] = [];

vi.mock("@bindings/service/schemaservice", () => ({
  List: async () => saved,
  Save: async (s: { name: string; text: string; rules: unknown[]; mode: string }) => {
    calls.push(["Save", s]);
    if (s.text.includes('"type": 3')) {
      throw Object.assign(new Error("x"), { cause: { code: "invalid_argument", message: "x", details: { reason: "schema_compile", error: "type deve ser string" } } });
    }
    saved = [{ ...s, id: "s1", updatedAt: 1 }];
    return saved;
  },
  Delete: async () => [],
  Test: async (s: { text: string }, value: string) => {
    calls.push(["Test", value]);
    if (s.text.includes('"type": 3')) throw Object.assign(new Error("x"), { cause: { code: "invalid_argument", message: "x", details: { reason: "schema_compile", error: "type deve ser string" } } });
    return value.includes("70000")
      ? { schemas: [], issues: [{ schemaId: "", schema: "x", mode: "warn", pointer: "/port", code: "maximum", params: { got: "70000", want: "65535" }, message: "", line: 1, column: 10 }], blocked: false, truncated: false }
      : { schemas: [], issues: [], blocked: false, truncated: false };
  },
  Matches: async () => [{ id: "s1", name: "Serviço", mode: "warn" }],
  ReadFile: async () => '{"type":"object"}',
  Validate: async () => ({ schemas: [], issues: [] }),
}));
vi.mock("@bindings/service/keysservice", () => ({ GetKey: async () => ({ text: '{"port": 70000}' }), ListChildren: async () => ({ children: [] }) }));
vi.mock("@bindings/service/connectionservice", () => ({}));
vi.mock("@bindings/service/settingsservice", () => ({ Save: async (s: unknown) => s }));
vi.mock("@wailsio/runtime", () => ({
  Events: { On: () => () => {}, Emit: async () => true },
  Dialogs: { OpenFile: async () => "" },
  Clipboard: { SetText: async () => {} },
  Window: { Focus: async () => {} },
}));

beforeAll(async () => {
  window.matchMedia = (() => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} })) as unknown as typeof window.matchMedia;
  document.createRange = () => ({ getBoundingClientRect: () => ({}), getClientRects: () => [], setStart: () => {}, setEnd: () => {}, commonAncestorContainer: document.body }) as unknown as Range;
  const settings = await import("@/stores/settings");
  settings.useSettings.setState({ systemLanguage: "pt-BR", settings: { theme: "system", language: "pt-BR", keybindings: {}, layout: {} } as never });
  const conns = await import("@/stores/connections");
  conns.useConnections.setState({ connections: [{ id: "c1", name: "Dev", environment: "dev", endpoints: [] } as never], statuses: { c1: { id: "c1", state: "connected" } as never } });
});

describe("SchemasTab", () => {
  it("cria com regra vinda do editor, mostra erro traduzido e salva", async () => {
    const rtl = await import("@testing-library/react");
    const { SchemasTab } = await import("./SchemasTab");
    const { openSchemas } = await import("./open");
    rtl.render(<SchemasTab />);
    openSchemas({ pattern: "/svc/a" });
    const pattern = await rtl.screen.findByLabelText("Padrão da chave");
    expect((pattern as HTMLInputElement).value).toBe("/svc/a");
    rtl.fireEvent.change(rtl.screen.getByLabelText("Nome"), { target: { value: "Serviço" } });
    rtl.fireEvent.click(rtl.screen.getByRole("radio", { name: "bloquear" }));

    // teste com valor: compila e mostra o problema traduzido
    rtl.fireEvent.change(document.querySelector("[data-test-value]")!, { target: { value: '{"port": 70000}' } });
    await rtl.waitFor(() => expect(document.querySelector("[data-test-result]")?.textContent).toContain("70000 é maior que o máximo 65535"), { timeout: 2000 });

    // ler de uma chave mostra quais schemas ela usa hoje
    rtl.fireEvent.change(rtl.screen.getByPlaceholderText("/caminho/da/chave"), { target: { value: "/svc/a" } });
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: "Ler" }));
    await rtl.screen.findByText("Esta chave usa hoje: Serviço");

    rtl.fireEvent.click(document.querySelector("[data-save-schema]")!);
    await rtl.waitFor(() => expect(document.querySelector("[data-schema-item]")?.getAttribute("data-schema-item")).toBe("Serviço"));
    const save = calls.find((c) => c[0] === "Save")![1] as { mode: string; rules: { pattern: string }[] };
    expect(save.mode).toBe("block");
    expect(save.rules[0].pattern).toBe("/svc/a");
  });

  it("schema que não compila: erro do backend traduzido", async () => {
    const { schemaErrorTextForTest } = await import("./SchemasTab");
    const err = Object.assign(new Error("x"), { cause: { code: "invalid_argument", message: "x", details: { reason: "schema_compile", error: "type deve ser string" } } });
    expect(schemaErrorTextForTest(err)).toBe("O schema não compila: type deve ser string");
  });
});
