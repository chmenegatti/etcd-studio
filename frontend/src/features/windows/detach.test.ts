// @vitest-environment jsdom
import { beforeAll, describe, expect, it, vi } from "vitest";

const calls: unknown[][] = [];
const handlers: Record<string, (ev: { data: unknown }) => void> = {};
vi.mock("@bindings/service/windowservice", () => ({
  SetDirty: async (...a: unknown[]) => void calls.push(["SetDirty", ...a]),
  ConfirmClose: async (...a: unknown[]) => void calls.push(["ConfirmClose", ...a]),
}));
vi.mock("@bindings/service/settingsservice", () => ({}));
vi.mock("@bindings/service/connectionservice", () => ({}));
vi.mock("@wailsio/runtime", () => ({
  Events: { On: (n: string, f: (ev: { data: unknown }) => void) => ((handlers[n] = f), () => delete handlers[n]) },
  Window: { Focus: async () => {} },
}));

let w: typeof import("./detach");
let editors: typeof import("@/stores/editors");
let dialogs: typeof import("@/stores/dialogs");

beforeAll(async () => {
  window.matchMedia = (() => ({ matches: false, addEventListener: () => {} })) as unknown as typeof window.matchMedia;
  w = await import("./detach");
  editors = await import("@/stores/editors");
  dialogs = await import("@/stores/dialogs");
});

describe("janelas", () => {
  it("informa edições não salvas ao Go e pergunta quando o fechamento é barrado", () => {
    const offs = [w.trackUnsaved("main"), w.listenCloseRequests("main")];
    expect(calls).toEqual([]); // sem edições: nada a informar
    editors.useEditors.getState().setDirty("key:c1:/a", true);
    editors.useEditors.getState().setDirty("key:c1:/b", true);
    editors.useEditors.getState().setDirty("key:c1:/a", false);
    editors.useEditors.getState().setDirty("key:c1:/b", false);
    expect(calls).toEqual([["SetDirty", "main", true], ["SetDirty", "main", false]]);

    handlers["window:confirm-close"]({ data: { name: "detached-1", here: true, others: 0 } });
    expect(dialogs.useDialogs.getState().confirm).toBeNull(); // pedido de outra janela
    handlers["window:confirm-close"]({ data: { name: "main", here: false, others: 2 } });
    const req = dialogs.useDialogs.getState().confirm!;
    expect(req.message).toContain("2");
    req.onConfirm();
    expect(calls.at(-1)).toEqual(["ConfirmClose", "main"]);
    offs.forEach((off) => off());
  });

  it("janela destacada que navegou: a principal guarda a aba atual (sessão)", () => {
    const off = w.listenDetachedWindows();
    w.useWindows.setState({ detached: [{ name: "detached-1", tab: w.tabOf({ kind: "dir", connId: "c1", ref: "/a/" }) }] });
    handlers["window:tab-changed"]({ data: { name: "detached-1", tab: JSON.stringify({ kind: "dir", connId: "c1", ref: "/b/", back: ["/a/"] }) } });
    const tab = w.useWindows.getState().detached[0].tab;
    expect(tab.ref).toBe("/b/");
    expect(tab.back).toEqual(["/a/"]);
    off();
  });
});
