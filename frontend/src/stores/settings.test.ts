import { beforeAll, describe, expect, it, vi } from "vitest";
import type { Settings } from "@bindings/settings/models";

// Save lento e controlável: simula a resposta de um save antigo chegando
// depois de uma alteração mais nova.
const pending: Array<{ st: Settings; resolve: (s: Settings) => void }> = [];
vi.mock("@bindings/service/settingsservice", () => ({
  Get: async (): Promise<Settings> => ({
    language: "system",
    theme: "system",
    animations: true,
    layout: { sidebarSize: 22, sidebarCollapsed: false, panelSize: 24, panelCollapsed: true, sidebarSide: "left", panelSide: "bottom" },
    autoRefresh: true,
    treeSort: "type", editorIndent: "2",
    appearance: { accentColor: "", accent2Color: "", uiFont: "", monoFont: "", fontSize: 13, editorFontSize: 13, lineHeight: 1.55, density: "normal", iconSize: "normal", transparency: 25 },
    keybindings: {},
    restoreSession: true,
  }),
  Save: (st: Settings) => new Promise<Settings>((resolve) => pending.push({ st, resolve })),
  Defaults: async () => ({}),
}));

let useSettings: typeof import("./settings").useSettings;

beforeAll(async () => {
  vi.stubGlobal("window", { matchMedia: () => ({ matches: true, addEventListener: () => {} }) });
  vi.stubGlobal("navigator", { language: "pt-BR" });
  ({ useSettings } = await import("./settings"));
});

describe("settings store", () => {
  it("resposta de save antigo não desfaz alteração mais nova", async () => {
    vi.useFakeTimers();
    await useSettings.getState().load();
    useSettings.getState().update({ language: "en" });
    await vi.advanceTimersByTimeAsync(400); // primeiro save sai
    useSettings.getState().update({ theme: "studio-dark" }); // alteração durante o save
    pending.shift()!.resolve({ ...pending[0]?.st, language: "en", theme: "system" } as Settings);
    await vi.advanceTimersByTimeAsync(0);
    expect(useSettings.getState().settings?.theme).toBe("studio-dark");
    await vi.advanceTimersByTimeAsync(400); // segundo save leva o tema novo
    expect(pending[0].st.theme).toBe("studio-dark");
    vi.useRealTimers();
  });
});
