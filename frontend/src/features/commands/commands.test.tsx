// @vitest-environment jsdom
import { beforeAll, describe, expect, it, vi } from "vitest";

vi.mock("@bindings/service/transferservice", () => ({}));
vi.mock("@bindings/service/batchservice", () => ({}));
vi.mock("@bindings/service/keysservice", () => ({}));
vi.mock("@bindings/service/settingsservice", () => ({ Save: async (s: unknown) => s }));
vi.mock("@bindings/service/connectionservice", () => ({}));
vi.mock("@bindings/service/windowservice", () => ({}));
vi.mock("@wailsio/runtime", () => ({
  Events: { On: () => () => {}, Emit: async () => true },
  Dialogs: { OpenFile: async () => "", SaveFile: async () => "" },
  Clipboard: { SetText: async () => {} },
  Window: { Focus: async () => {}, Close: async () => {} },
}));

type M = {
  cmd: typeof import("./commands");
  tabs: typeof import("@/stores/tabs");
  conns: typeof import("@/stores/connections");
  ex: typeof import("@/stores/explorer");
  settings: typeof import("@/stores/settings");
  actions: typeof import("@/features/explorer/actions");
  connActions: typeof import("@/features/connections/actions");
  icons: typeof import("@/features/explorer/icons");
  connIcons: typeof import("@/features/connections/icons");
  shortcuts: typeof import("@/hooks/useShortcuts");
  commands: typeof import("@/stores/commands");
};
let m: M;

beforeAll(async () => {
  window.matchMedia = (() => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} })) as unknown as typeof window.matchMedia;
  m = {
    cmd: await import("./commands"),
    tabs: await import("@/stores/tabs"),
    conns: await import("@/stores/connections"),
    ex: await import("@/stores/explorer"),
    settings: await import("@/stores/settings"),
    actions: await import("@/features/explorer/actions"),
    connActions: await import("@/features/connections/actions"),
    icons: await import("@/features/explorer/icons"),
    connIcons: await import("@/features/connections/icons"),
    shortcuts: await import("@/hooks/useShortcuts"),
    commands: await import("@/stores/commands"),
  };
  m.settings.useSettings.setState({ systemLanguage: "pt-BR", settings: { theme: "system", language: "pt-BR", keybindings: {}, layout: {} } as never });
  m.conns.useConnections.setState({
    connections: [{ id: "c1", name: "Local", separator: "/", environment: "dev", endpoints: ["x:1"] }] as never,
    groups: ["Vazio"],
    activeId: "c1",
    statuses: { c1: { id: "c1", state: "connected" } } as never,
  });
});

const titles = () => m.cmd.collectCommands({ fromTree: false }).map((i) => i.title);

describe("Command Palette", () => {
  it("toda ação dos menus de contexto (chave, pasta, conexão, barra lateral) está na palette", () => {
    const { nodeMenu } = m.actions;
    // chave aberta na aba ativa
    m.tabs.useTabs.setState({ tabs: [{ id: "key:c1:/a", kind: "key", connId: "c1", ref: "/a" }], activeId: "key:c1:/a" });
    const keyNode = { id: "/a", prefixId: "/a", name: "", isDir: false, hasValue: true } as never;
    let got = titles();
    for (const it of nodeMenu("c1", keyNode, m.icons.treeIcons)) expect(got, it.label).toContain(it.label);
    // pasta aberta na aba ativa
    m.tabs.useTabs.setState({ tabs: [{ id: "dir:c1:/p/", kind: "dir", connId: "c1", ref: "/p/" }], activeId: "dir:c1:/p/" });
    const dirNode = { id: "/p/", prefixId: "/p/", name: "", isDir: true, hasValue: false } as never;
    got = titles();
    for (const it of nodeMenu("c1", dirNode, m.icons.treeIcons)) expect(got, it.label).toContain(it.label);
    // conexão ativa e menu "…" da barra lateral
    const conn = m.conns.useConnections.getState().connections[0];
    for (const it of m.connActions.connectionMenu(conn, m.connIcons.menuIcons)) expect(got, it.label).toContain(it.label);
    const t = m.settings.t;
    for (const label of [t("shortcut.newConnection"), t("group.new"), t("conn.importProfiles"), t("conn.exportProfiles")]) expect(got).toContain(label);
    // grupo vazio: renomear e remover
    expect(got).toContain(`${t("group.rename")}: Vazio`);
    expect(got).toContain(`${t("group.remove")}: Vazio`);
    // menu da aba
    for (const label of [t("shortcut.closeTab"), t("cmd.closeOthers"), t("cmd.closeAll"), t("cmd.reopenTab"), t("cmd.detachTab")]) expect(got).toContain(label);
  });

  it("seleção múltipla na árvore com foco nela: comandos do lote", () => {
    const ex = m.ex.useExplorer;
    ex.setState({ trees: { c1: { ...ex.getState().tree("c1"), dirs: { "": { children: [
      { id: "/a", prefixId: "/a/", name: "a", isDir: false, hasValue: true },
      { id: "/b", prefixId: "/b/", name: "b", isDir: false, hasValue: true },
    ], cursor: "", loaded: true, loading: false } }, selected: ["|k:/a", "|k:/b"] } } as never });
    const items = m.cmd.collectCommands({ fromTree: true });
    expect(items.some((i) => i.category === m.settings.t("cmd.cat.selection", { n: 2 }))).toBe(true);
  });

  it("filtro sem acento e sem caixa, título que começa com a busca primeiro", () => {
    const mk = (title: string, category = "x") => ({ id: title, title, category, run: () => {} });
    const items = [mk("Fechar todas as abas"), mk("Reabrir aba fechada"), mk("Destacar aba", "Abas")];
    expect(m.cmd.filterCommands(items, "FECHA").map((i) => i.title)).toEqual(["Fechar todas as abas", "Reabrir aba fechada"]);
    expect(m.cmd.filterCommands(items, "aba destacar").map((i) => i.title)).toEqual(["Destacar aba"]);
    expect(m.cmd.filterCommands([mk("Próximo tema")], "proximo")).toHaveLength(1);
    const off = { ...mk("Salvar"), disabled: true };
    expect(m.cmd.filterCommands([off, mk("Sair")], "").map((i) => i.title)).toEqual(["Sair", "Salvar"]);
    expect(m.cmd.filterCommands([off, mk("Salvar como")], "salvar").map((i) => i.title)).toEqual(["Salvar como", "Salvar"]);
  });

  it("atalho personalizado substitui o padrão; vazio remove", () => {
    const def = m.cmd.commandDefs.find((d) => d.id === "tabs.close")!;
    expect(m.cmd.keysOf(def, {})).toBe("Ctrl+W");
    expect(m.cmd.keysOf(def, { "tabs.close": "Alt+W" })).toBe("Alt+W");
    expect(m.cmd.keysOf(def, { "tabs.close": "" })).toBeUndefined();
    const map = m.shortcuts.bindingMap({ "palette.open": "Ctrl+K", "tabs.close": "" });
    expect(map.get("Ctrl+K")?.id).toBe("palette.open");
    expect(map.has("Ctrl+Shift+P")).toBe(false);
    expect(map.has("Ctrl+W")).toBe(false);
  });

  it("janela destacada: sem comandos de abas e layout (na palette e nos atalhos)", () => {
    history.replaceState(null, "", "/?detached=%7B%7D&win=detached-1");
    try {
      const got = titles();
      expect(got).not.toContain(m.settings.t("cmd.detachTab"));
      expect(got).not.toContain(m.settings.t("cmd.reopenTab"));
      expect(got).not.toContain(m.settings.t("shortcut.toggleSidebar"));
      expect(got).toContain(m.settings.t("shortcut.closeTab"));
      const map = m.shortcuts.bindingMap({});
      expect(map.has("Ctrl+B")).toBe(false);
      expect(map.has("Ctrl+Shift+T")).toBe(false);
      expect(map.get("Ctrl+W")?.id).toBe("tabs.close");
    } finally {
      history.replaceState(null, "", "/");
    }
    expect(titles()).toContain(m.settings.t("cmd.detachTab"));
  });

  it("os atalhos padrão não se repetem", () => {
    const keys = m.cmd.commandDefs.map((d) => d.keys).filter(Boolean);
    expect(new Set(keys).size).toBe(keys.length);
  });

  it("Ctrl+Shift+P abre a palette e Enter executa o comando filtrado", async () => {
    const rtl = await import("@testing-library/react");
    const { CommandPalette } = await import("./CommandPalette");
    function Host() {
      m.shortcuts.useShortcuts();
      return <CommandPalette />;
    }
    m.tabs.useTabs.setState({ tabs: [{ id: "welcome", kind: "welcome" }], activeId: "welcome", closed: [] });
    rtl.render(<Host />);
    rtl.fireEvent.keyDown(window, { key: "P", code: "KeyP", ctrlKey: true, shiftKey: true });
    const input = await rtl.screen.findByRole("combobox");
    rtl.fireEvent.change(input, { target: { value: "preferencias" } });
    rtl.fireEvent.keyDown(input, { key: "Enter" });
    await rtl.waitFor(() => expect(m.tabs.useTabs.getState().activeId).toBe("settings"));
    expect(m.commands.useCommandContext.getState().open).toBe(false);
    rtl.cleanup();
  });
});
