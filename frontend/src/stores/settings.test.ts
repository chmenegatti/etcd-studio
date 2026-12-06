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
    monitor: { enabled: true, intervalSec: 15, retentionDays: 7 },
    tray: { enabled: false, startHidden: false },
    updates: { check: false },
  }),
  Save: (st: Settings) => new Promise<Settings>((resolve) => pending.push({ st, resolve })),
  Defaults: async () => ({}),
}));
const handlers: Record<string, (ev: { data: unknown }) => void> = {};
vi.mock("@wailsio/runtime", () => ({ Events: { On: (n: string, f: (ev: { data: unknown }) => void) => ((handlers[n] = f), () => delete handlers[n]) } }));

let useSettings: typeof import("./settings").useSettings;
let listenSettingsChanges: typeof import("./settings").listenSettingsChanges;

beforeAll(async () => {
  vi.stubGlobal("window", { matchMedia: () => ({ matches: true, addEventListener: () => {} }) });
  vi.stubGlobal("navigator", { language: "pt-BR" });
  ({ useSettings, listenSettingsChanges } = await import("./settings"));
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

  it("preferências gravadas noutra janela: aplica, e remonta os painéis se a disposição mudou", async () => {
    vi.useRealTimers();
    while (pending.length) pending.shift()!.resolve(pending[0]?.st ?? useSettings.getState().settings!);
    await new Promise((r) => setTimeout(r, 0)); // gravações locais terminam
    await useSettings.getState().load();
    const off = listenSettingsChanges();
    const cur = useSettings.getState().settings!;
    const epoch = useSettings.getState().layoutEpoch;
    handlers["settings:changed"]({ data: { ...cur, theme: "midnight" } });
    expect(useSettings.getState().settings?.theme).toBe("midnight");
    expect(useSettings.getState().layoutEpoch).toBe(epoch);
    handlers["settings:changed"]({ data: { ...cur, layout: { ...cur.layout, sidebarSide: "right" } } });
    expect(useSettings.getState().settings?.layout.sidebarSide).toBe("right");
    expect(useSettings.getState().layoutEpoch).toBe(epoch + 1);
    off();
  });

  it("alteração simultânea em duas janelas: junta os campos e grava a junção", async () => {
    vi.useFakeTimers();
    const off = listenSettingsChanges();
    const base = useSettings.getState().settings!;
    useSettings.getState().update({ language: "en" }, { quiet: true }); // pendente aqui
    handlers["settings:changed"]({ data: { ...base, theme: "ember" } }); // outra janela gravou o tema
    expect(useSettings.getState().settings).toMatchObject({ language: "en", theme: "ember" });
    await vi.advanceTimersByTimeAsync(400);
    const sent = pending.shift()!;
    expect(sent.st).toMatchObject({ language: "en", theme: "ember" });

    // gravação em andamento + aviso de outra janela: a resposta antiga não desfaz a junção, e a junção é regravada
    handlers["settings:changed"]({ data: { ...sent.st, language: base.language, treeSort: "name" } });
    sent.resolve(sent.st);
    await vi.advanceTimersByTimeAsync(400);
    expect(useSettings.getState().settings).toMatchObject({ language: "en", theme: "ember", treeSort: "name" });
    expect(pending.shift()!.st).toMatchObject({ language: "en", theme: "ember", treeSort: "name" });
    off();
    vi.useRealTimers();
  });
});
