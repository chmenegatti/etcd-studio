import { beforeAll, describe, expect, it, vi } from "vitest";
import type { Session } from "@bindings/store/models";

const saved: Session[] = [];
let stored: Session;
vi.mock("@bindings/service/sessionservice", () => ({
  Get: async () => stored,
  Save: async (s: Session) => void saved.push(s),
}));
vi.mock("@bindings/service/settingsservice", () => ({}));
vi.mock("@bindings/service/connectionservice", () => ({}));
vi.mock("@bindings/service/keysservice", () => ({}));
vi.mock("@bindings/service/windowservice", () => ({}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Window: {} }));

let mod: typeof import("./session");
let tabs: typeof import("@/stores/tabs");
let conns: typeof import("@/stores/connections");
let ex: typeof import("@/stores/explorer");
let settings: typeof import("@/stores/settings");

beforeAll(async () => {
  vi.stubGlobal("window", { matchMedia: () => ({ matches: true, addEventListener: () => {} }) });
  vi.stubGlobal("navigator", { language: "pt-BR" });
  mod = await import("./session");
  tabs = await import("@/stores/tabs");
  conns = await import("@/stores/connections");
  ex = await import("@/stores/explorer");
  settings = await import("@/stores/settings");
});

describe("sessão", () => {
  it("reabre abas das conexões que existem, reconecta sem abrir aba e expande as pastas; depois grava as mudanças", async () => {
    vi.useFakeTimers();
    settings.useSettings.setState({ settings: { restoreSession: true } as never });
    const connect = vi.fn(async (id: string) => {
      conns.useConnections.setState((s) => ({ opened: [...s.opened, id] }));
      return { endpoint: "x" } as never;
    });
    const expand = vi.fn(async () => {});
    conns.useConnections.setState({ connections: [{ id: "c1", name: "A" }] as never, connect, opened: [] });
    ex.useExplorer.setState({ expand });
    stored = {
      tabs: [
        { kind: "welcome", ref: null },
        { kind: "dir", connId: "c1", ref: "/b/", back: ["/"], forward: [] },
        { kind: "key", connId: "apagada", ref: "/x" },
      ],
      activeTab: 1,
      activeConn: "c1",
      connected: ["c1", "apagada"],
      expanded: { c1: ["/a/b/", "/a/"] },
    } as Session;

    await mod.startSession();
    const st = tabs.useTabs.getState();
    expect(st.tabs.map((t) => t.id)).toEqual(["welcome", "dir:c1:/b/"]);
    expect(st.tabs[1].back).toEqual(["/"]);
    expect(st.activeId).toBe("dir:c1:/b/");
    expect(connect).toHaveBeenCalledTimes(1);
    expect(connect).toHaveBeenCalledWith("c1", {}, false, { openTab: false });
    expect(expand.mock.calls.map((c) => (c as unknown[])[1])).toEqual(["/a/", "/a/b/"]); // pai antes do filho
    expect(conns.useConnections.getState().activeId).toBe("c1");

    tabs.useTabs.getState().open("settings");
    await vi.advanceTimersByTimeAsync(600);
    const last = saved[saved.length - 1];
    expect(last.tabs!.map((t) => t.kind)).toEqual(["welcome", "dir", "settings"]);
    expect(last.activeTab).toBe(2);
    expect(last.connected).toEqual(["c1"]);

    // mudanças contínuas (etcd movimentado) não adiam a gravação para sempre
    const before = saved.length;
    tabs.useTabs.getState().open("search", "c1");
    for (let i = 0; i < 10; i++) {
      conns.useConnections.setState({ activeId: i % 2 ? "c1" : null });
      await vi.advanceTimersByTimeAsync(100);
    }
    expect(saved.length).toBeGreaterThan(before);
    expect(saved[before].tabs!.map((t) => t.kind)).toContain("search");

    // segunda chamada (StrictMode) não restaura de novo
    await mod.startSession();
    expect(connect).toHaveBeenCalledTimes(1);
    vi.useRealTimers();
  });
});
