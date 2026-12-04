// @vitest-environment jsdom
import { beforeAll, describe, expect, it, vi } from "vitest";

const calls: unknown[][] = [];
const v = (rev: number, create: number, extra: Record<string, unknown> = {}) => ({
  modRevision: rev, createRevision: create, version: rev - create + 1, lease: 0, size: 12, hash: "abc123", format: "json", deleted: false, ...extra,
});
let revertResult: unknown = { ok: true, modRevision: 30 };
let top: ReturnType<typeof v>[] = [v(20, 15), v(15, 15)];
vi.mock("@bindings/service/mvccservice", () => ({
  Versions: async (...a: unknown[]) => {
    calls.push(["Versions", ...a]);
    if (a[3]) return { versions: [{ ...v(9, 0), deleted: true, createRevision: 0 }, v(8, 5), v(5, 5)], next: 4, needsScan: true, compacted: 0, revision: 20 };
    return { versions: top, next: 14, needsScan: true, compacted: 0, revision: 20 };
  },
  CompareRevisions: async (...a: unknown[]) => {
    calls.push(["CompareRevisions", ...a]);
    return {
      values: [
        { present: true, text: '{"a":2}', binary: false, truncated: false, format: "json", size: 7, modRevision: 20, changed: false },
        { present: true, text: '{"a":1}', binary: false, truncated: false, format: "json", size: 7, modRevision: 8, changed: false },
      ],
      structural: [{ ok: false, changes: [], truncated: false, differs: false }, { ok: true, changes: [{ path: "/a", kind: "changed", left: "2", right: "1", ignored: false }], truncated: false, differs: true }],
    };
  },
  Revert: async (...a: unknown[]) => (calls.push(["Revert", ...a]), revertResult),
  Changes: async (...a: unknown[]) => {
    calls.push(["Changes", ...a]);
    return { changes: [{ key: "/app/x", keyId: "eA", binary: false, deleted: true, modRevision: 7, version: 0, created: false, size: 0 }], from: 4, until: 9, next: 0, compacted: 3 };
  },
  ExportVersions: async (...a: unknown[]) => (calls.push(["ExportVersions", ...a]), 3),
}));
vi.mock("@bindings/service/settingsservice", () => ({}));
vi.mock("@bindings/service/connectionservice", () => ({}));
vi.mock("@bindings/service/keysservice", () => ({}));
vi.mock("@bindings/service/windowservice", () => ({}));
vi.mock("@bindings/service/transferservice", () => ({}));
vi.mock("@bindings/service/batchservice", () => ({}));
vi.mock("@wailsio/runtime", () => ({
  Events: { On: () => () => {}, Emit: async () => true },
  Dialogs: { SaveFile: async () => "/tmp/v.json" },
  Clipboard: { SetText: async () => {} },
  Window: { Focus: async () => {} },
}));

beforeAll(async () => {
  window.matchMedia = (() => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} })) as unknown as typeof window.matchMedia;
  const settings = await import("@/stores/settings");
  settings.useSettings.setState({ systemLanguage: "pt-BR", settings: { theme: "system", language: "pt-BR", keybindings: {}, layout: {} } as never });
});

describe("Linha do tempo (MVCC)", () => {
  it("lista versões, marca atual e criação, procura a incarnação anterior só quando pedido", async () => {
    const rtl = await import("@testing-library/react");
    const { VersionsPanel } = await import("./VersionsPanel");
    const onCompare = vi.fn();
    const view = rtl.render(<VersionsPanel connId="c1" keyId="k1" version="1" missing={false} onCompare={onCompare} onClose={() => {}} />);
    await rtl.screen.findByText("rev 20");
    expect(calls.at(-1)).toEqual(["Versions", "c1", "k1", 0, false]);
    expect(rtl.screen.getByText("atual")).toBeTruthy();
    expect(rtl.screen.getByText("criada")).toBeTruthy();
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: /Procurar versões anteriores/ }));
    await rtl.screen.findByText("rev 9");
    expect(calls.at(-1)).toEqual(["Versions", "c1", "k1", 14, true]);
    expect(rtl.screen.getByText("Excluída nesta revisão")).toBeTruthy();
    expect(rtl.screen.getByText("Antes da exclusão")).toBeTruthy();
    // uma versão: compara com a atual; duas marcadas: entre si (antiga à esquerda)
    rtl.fireEvent.click(rtl.screen.getByText("rev 8"));
    expect(onCompare).toHaveBeenLastCalledWith(null, expect.objectContaining({ modRevision: 8 }), true); // mesmo hash da atual
    rtl.fireEvent.click(rtl.screen.getByLabelText("Selecionar revisão 20 para comparar"));
    rtl.fireEvent.click(rtl.screen.getByLabelText("Selecionar revisão 5 para comparar"));
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: "Comparar" }));
    expect(onCompare).toHaveBeenLastCalledWith(expect.objectContaining({ modRevision: 5 }), expect.objectContaining({ modRevision: 20 }), false);

    // mudança na chave: junta a versão nova no topo e mantém o que a varredura achou
    top = [v(21, 15, { hash: "novo" }), v(20, 15), v(15, 15)];
    view.rerender(<VersionsPanel connId="c1" keyId="k1" version="2" missing={false} onCompare={onCompare} onClose={() => {}} />);
    await rtl.screen.findByText("rev 21");
    expect(rtl.screen.getByText("rev 5")).toBeTruthy();
    expect(calls.at(-1)).toEqual(["Versions", "c1", "k1", 0, false]);
    // sem sobreposição com o topo (outra incarnação): recomeça
    top = [v(40, 40)];
    view.rerender(<VersionsPanel connId="c1" keyId="k1" version="3" missing={false} onCompare={onCompare} onClose={() => {}} />);
    await rtl.screen.findByText("rev 40");
    expect(rtl.screen.queryByText("rev 5")).toBeNull();
    top = [v(20, 15), v(15, 15)];
    rtl.cleanup();
  });

  it("chave excluída: a primeira leitura já procura a exclusão", async () => {
    const rtl = await import("@testing-library/react");
    const { VersionsPanel } = await import("./VersionsPanel");
    rtl.render(<VersionsPanel connId="c1" keyId="k1" version="1" missing onCompare={() => {}} onClose={() => {}} />);
    await rtl.screen.findByText("rev 9");
    expect(calls.at(-1)).toEqual(["Versions", "c1", "k1", 0, true]);
    rtl.cleanup();
  });

  it("restaurar em PROD exige o nome digitado e compara com a revisão mostrada; conflito refaz a comparação", async () => {
    const rtl = await import("@testing-library/react");
    const { RevisionDialog } = await import("./RevisionDialog");
    const onRestored = vi.fn();
    const req = { connId: "c1", keyId: "k1", a: 0, b: 8, canRestore: true, env: "prod", connName: "Cluster prod" };
    rtl.render(<RevisionDialog req={req} onClose={() => {}} onRestored={onRestored} />);
    rtl.fireEvent.click(await rtl.screen.findByRole("radio", { name: "Estrutural" }));
    await rtl.screen.findByText("/a");
    const btn = rtl.screen.getByRole("button", { name: /Restaurar revisão 8/ }) as HTMLButtonElement;
    expect(btn.disabled).toBe(true);
    rtl.fireEvent.change(rtl.screen.getByLabelText('Digite "Cluster prod" para confirmar'), { target: { value: "Cluster prod" } });
    expect(btn.disabled).toBe(false);

    revertResult = { ok: false, conflict: { deleted: false, current: { modRevision: 25 } } };
    const before = calls.filter((c) => c[0] === "CompareRevisions").length;
    rtl.fireEvent.click(btn);
    await rtl.waitFor(() => expect(calls.filter((c) => c[0] === "CompareRevisions").length).toBe(before + 1));
    expect(calls.find((c) => c[0] === "Revert")).toEqual(["Revert", "c1", "k1", 8, 20, "Cluster prod"]);
    expect(onRestored).not.toHaveBeenCalled();

    revertResult = { ok: true, modRevision: 30 };
    rtl.fireEvent.click(await rtl.screen.findByRole("button", { name: /Restaurar revisão 8/ }));
    await rtl.waitFor(() => expect(onRestored).toHaveBeenCalled());
    rtl.cleanup();
  });

  it("versão com os mesmos bytes da atual não oferece restaurar", async () => {
    const rtl = await import("@testing-library/react");
    const { RevisionDialog } = await import("./RevisionDialog");
    const req = { connId: "c1", keyId: "k1", a: 0, b: 8, canRestore: true, sameAsCurrent: true, env: "dev", connName: "Dev" };
    rtl.render(<RevisionDialog req={req} onClose={() => {}} onRestored={() => {}} />);
    await rtl.screen.findByText("Valores iguais");
    expect(rtl.screen.queryByRole("button", { name: /Restaurar revisão/ })).toBeNull();
    rtl.cleanup();
  });

  it("painel aberto vai junto ao destacar a aba e sai ao fechar", async () => {
    const { specOf, restoreSpecState } = await import("@/features/windows/detach");
    const { useTimeline } = await import("@/stores/timeline");
    const tab = { id: "key:c1:k9", kind: "key", connId: "c1", ref: "k9", back: [], forward: [] } as never;
    useTimeline.getState().setPanel("key:c1:k9", "mvcc");
    const spec = specOf(tab);
    useTimeline.getState().setPanel("key:c1:k9", null);
    expect("key:c1:k9" in useTimeline.getState().panels).toBe(false);
    restoreSpecState(spec);
    expect(useTimeline.getState().panels["key:c1:k9"]).toBe("mvcc");
  });

  it("alterações da pasta: aviso de compactação e abre a chave com a linha do tempo", async () => {
    const rtl = await import("@testing-library/react");
    const { FolderChangesDialog } = await import("./FolderChangesDialog");
    const { useTimeline } = await import("@/stores/timeline");
    useTimeline.getState().openChanges("c1", btoa("/app/"));
    rtl.render(<FolderChangesDialog />);
    await rtl.screen.findByText("/app/x");
    expect(calls.at(-1)).toEqual(["Changes", "c1", btoa("/app/"), 0]);
    expect(rtl.screen.getByText("Histórico anterior à revisão 3 foi compactado")).toBeTruthy();
    rtl.fireEvent.click(rtl.screen.getByText("/app/x"));
    expect(useTimeline.getState().panels["key:c1:eA"]).toBe("mvcc");
    expect(useTimeline.getState().changes).toBeNull();
    rtl.cleanup();
  });
});
