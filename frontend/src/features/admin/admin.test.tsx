// @vitest-environment jsdom
import { beforeAll, describe, expect, it, vi } from "vitest";

const calls: unknown[][] = [];
const member = (id: string, name: string, extra: Record<string, unknown> = {}) => ({
  id, name, peerUrls: [`http://${name}:2380`], clientUrls: [`http://${name}:2379`], isLearner: false, started: !!name, isLeader: false, healthy: true, reach: "ok",
  status: { endpoint: `http://${name}:2379`, ok: true, memberId: id, dbSize: 200 << 20, dbSizeInUse: 50 << 20, isLeader: false },
  ...extra,
});
let readOnly = false;
let extra: Record<string, unknown> = {};
let overviewErr: unknown = null;
const handlers: Record<string, (ev: { data: unknown }) => void> = {};
let impact = { before: { voters: 3, quorum: 2, canLose: 1 }, after: { voters: 2, quorum: 2, canLose: 0 }, losesQuorum: false, reducesTolerance: true, lastVoter: false, isLeader: false, isLearner: false, unhealthy: false };
const overview = () => ({
  connName: "Cluster prod", environment: "prod", readOnly, state: "degraded", clusterId: "c1", leaderId: "a1",
  endpoints: [{ endpoint: "http://e1:2379", ok: true, memberId: "a1", version: "3.6.1", storageVersion: "3.6.0", dbSize: 200 << 20, dbSizeInUse: 50 << 20, dbSizeQuota: 0, isLeader: true, isLearner: false, raftTerm: 4, raftIndex: 99, raftAppliedIndex: 99, revision: 500, errors: [], latencyMs: 3 }],
  health: [{ endpoint: "http://e1:2379", healthy: true, source: "http", reason: "", latencyMs: 2 }],
  members: [member("a1", "e1", { isLeader: true }), member("b2", "e2"), member("c3", "", { started: false, healthy: false, isLearner: true, status: null, reach: "not_started" })],
  quorum: { voters: 2, learners: 1, quorum: 2, tolerance: 0, healthyVoters: 2, unknownVoters: 0, exact: true, canLose: 0, hasQuorum: true },
  alarms: [{ memberId: "b2", type: "NOSPACE" }],
  fragmentation: [{ endpoint: "http://e1:2379", dbSize: 200 << 20, inUse: 50 << 20, free: 150 << 20, freePct: 75, recommend: true, quotaPct: 0, nearQuota: false, quotaBytes: 0 }],
  revision: 5000, compactRevision: 1000, compactKnown: true, at: Date.now(),
  ...extra,
});
vi.mock("@bindings/service/adminservice", () => ({
  Overview: async (...a: unknown[]) => {
    calls.push(["Overview", ...a]);
    if (overviewErr) throw overviewErr;
    return overview();
  },
  MemberImpact: async (...a: unknown[]) => (calls.push(["MemberImpact", ...a]), a[1] === "" ? (a[2] ? { ...impact, isLearner: true, losesQuorum: false } : { ...impact, losesQuorum: true }) : impact),
  RemoveMember: async (...a: unknown[]) => (calls.push(["RemoveMember", ...a]), impact),
  PromoteMember: async (...a: unknown[]) => void calls.push(["PromoteMember", ...a]),
  AddMember: async (...a: unknown[]) => (calls.push(["AddMember", ...a]), { member: { id: "d4" }, impact, env: 'ETCD_NAME="e4"\n' }),
  UpdateMember: async (...a: unknown[]) => void calls.push(["UpdateMember", ...a]),
  Compact: async (...a: unknown[]) => (calls.push(["Compact", ...a]), { revision: a[1], previous: 1000 }),
  Defragment: async (...a: unknown[]) => (calls.push(["Defragment", ...a]), [{ endpoint: "http://e1:2379", ok: true, before: 200 << 20, after: 50 << 20, durationMs: 40 }]),
  DisarmAlarm: async (...a: unknown[]) => void calls.push(["DisarmAlarm", ...a]),
  Metrics: async (...a: unknown[]) => (calls.push(["Metrics", ...a]), {
    endpoint: a[1], truncated: false, at: 0,
    highlights: [{ key: "hasLeader", value: 1, unit: "bool" }, { key: "dbTotal", value: 1048576, unit: "bytes" }],
    families: [{ name: "etcd_server_has_leader", type: "gauge", help: "Whether a leader exists", total: 1, samples: [{ name: "etcd_server_has_leader", labels: "", value: 1 }] }, { name: "go_goroutines", type: "gauge", help: "goroutines", total: 1, samples: [] }],
  }),
}));
vi.mock("@bindings/service/settingsservice", () => ({}));
vi.mock("@bindings/service/connectionservice", () => ({}));
vi.mock("@bindings/service/keysservice", () => ({}));
vi.mock("@bindings/service/windowservice", () => ({}));
vi.mock("@bindings/service/transferservice", () => ({}));
vi.mock("@bindings/service/batchservice", () => ({}));
vi.mock("@wailsio/runtime", () => ({
  Events: { On: (name: string, h: (ev: { data: unknown }) => void) => ((handlers[name] = h), () => {}), Emit: async () => true },
  Dialogs: { SaveFile: async () => "" },
  Clipboard: { SetText: async () => {} },
  Window: { Focus: async () => {} },
}));

beforeAll(async () => {
  window.matchMedia = (() => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} })) as unknown as typeof window.matchMedia;
  const settings = await import("@/stores/settings");
  settings.useSettings.setState({ systemLanguage: "pt-BR", settings: { theme: "system", language: "pt-BR", keybindings: {}, layout: {} } as never });
});

async function mount(state = "degradado") {
  const rtl = await import("@testing-library/react");
  const { ClusterAdmin } = await import("./ClusterAdmin");
  const { ConfirmDialog } = await import("@/features/connections/ConfirmDialog");
  rtl.render(
    <>
      <ClusterAdmin connId="c1" />
      <ConfirmDialog />
    </>,
  );
  await rtl.screen.findByText(state);
  return rtl;
}

const confirmTyping = async (rtl: typeof import("@testing-library/react"), text: string, button: string | RegExp) => {
  rtl.fireEvent.change(await rtl.screen.findByLabelText(`Digite "${text}" para confirmar`), { target: { value: text } });
  rtl.fireEvent.click(rtl.screen.getAllByRole("button", { name: button }).at(-1)!);
};

describe("Administração do cluster", () => {
  it("status: endpoint status, quorum e alarme com desarmar digitando o nome", async () => {
    const rtl = await mount();
    expect(rtl.screen.getByText("2/2")).toBeTruthy();
    expect(rtl.screen.getByText("3.6.1 (3.6.0)")).toBeTruthy();
    expect(rtl.screen.getByText(/até 0 podem cair/)).toBeTruthy();
    expect(rtl.screen.getByText("NOSPACE")).toBeTruthy();
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: /Desarmar/ }));
    await confirmTyping(rtl, "Cluster prod", "Desarmar");
    await rtl.waitFor(() => expect(calls.find((c) => c[0] === "DisarmAlarm")).toEqual(["DisarmAlarm", "c1", "b2", "NOSPACE", "Cluster prod"]));
    rtl.cleanup();
  });

  it("membros: remover mostra o impacto e digita o nome do membro; remoção que perde quorum é recusada antes", async () => {
    const rtl = await mount();
    rtl.fireEvent.click(rtl.screen.getByRole("radio", { name: "Membros" }));
    rtl.fireEvent.click(await rtl.screen.findByRole("button", { name: "Remover e2" }));
    await rtl.screen.findByText(/Votantes: 3 → 2/);
    await confirmTyping(rtl, "e2", "Remover");
    await rtl.waitFor(() => expect(calls.find((c) => c[0] === "RemoveMember")).toEqual(["RemoveMember", "c1", "b2", "e2"]));

    impact = { ...impact, losesQuorum: true };
    const { useActivity } = await import("@/stores/activity");
    const notify = vi.spyOn(useActivity.getState(), "notify");
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: "Remover e1" }));
    await rtl.waitFor(() => expect(notify).toHaveBeenCalledWith("error", "Remoção recusada: deixaria o cluster sem quorum", expect.stringContaining("pararia")));
    impact = { ...impact, losesQuorum: false };
    // membro não iniciado: digita o ID
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: "Promover c3" }));
    await confirmTyping(rtl, "Cluster prod", "Promover");
    await rtl.waitFor(() => expect(calls.find((c) => c[0] === "PromoteMember")).toEqual(["PromoteMember", "c1", "c3", "Cluster prod"]));
    rtl.cleanup();
  });

  it("adicionar: votante que perde quorum fica bloqueado; learner mostra a configuração para subir", async () => {
    const rtl = await mount();
    rtl.fireEvent.click(rtl.screen.getByRole("radio", { name: "Membros" }));
    rtl.fireEvent.click(await rtl.screen.findByRole("button", { name: "Adicionar membro" }));
    rtl.fireEvent.change(rtl.screen.getByLabelText("URLs de peer (uma por linha)"), { target: { value: "http://e4:2380" } });
    rtl.fireEvent.change(rtl.screen.getByLabelText("Nome do novo membro (para a configuração)"), { target: { value: "e4" } });
    rtl.fireEvent.change(rtl.screen.getByLabelText('Digite "Cluster prod" para confirmar'), { target: { value: "Cluster prod" } });
    const submit = () => rtl.screen.getAllByRole("button", { name: "Adicionar membro" }).at(-1) as HTMLButtonElement;
    await rtl.screen.findByText(/Learner: não vota/);
    rtl.fireEvent.click(rtl.screen.getByLabelText(/Adicionar como learner/));
    await rtl.screen.findByText(/Adicione como learner/);
    expect(submit().disabled).toBe(true);
    rtl.fireEvent.click(rtl.screen.getByLabelText(/Adicionar como learner/));
    await rtl.waitFor(() => expect(submit().disabled).toBe(false));
    rtl.fireEvent.click(submit());
    await rtl.screen.findByText(/ETCD_NAME="e4"/);
    expect(calls.find((c) => c[0] === "AddMember")).toEqual(["AddMember", "c1", "e4", ["http://e4:2380"], true, "Cluster prod"]);
    rtl.cleanup();
  });

  it("manutenção: compacta mantendo as últimas N e desfragmenta os recomendados", async () => {
    const rtl = await mount();
    rtl.fireEvent.click(rtl.screen.getByRole("radio", { name: "Manutenção" }));
    rtl.fireEvent.change(await rtl.screen.findByLabelText("Manter as últimas N revisões"), { target: { value: "500" } });
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: "Compactar até 4500" }));
    await confirmTyping(rtl, "Cluster prod", "Compactar");
    await rtl.waitFor(() => expect(calls.find((c) => c[0] === "Compact")).toEqual(["Compact", "c1", 4500, true, "Cluster prod"]));

    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: "Desfragmentar (1)" }));
    await confirmTyping(rtl, "Cluster prod", "Desfragmentar");
    await rtl.waitFor(() => expect(calls.find((c) => c[0] === "Defragment")).toEqual(["Defragment", "c1", ["http://e1:2379"], "Cluster prod"]));
    await rtl.screen.findByText(/200 MB → 50 MB/);
    rtl.cleanup();
  });

  it("métricas: destaques e filtro", async () => {
    const rtl = await mount();
    rtl.fireEvent.click(rtl.screen.getByRole("radio", { name: "Métricas" }));
    rtl.fireEvent.click(await rtl.screen.findByRole("button", { name: "Ler métricas" }));
    await rtl.screen.findByText("Tem líder");
    expect(calls.find((c) => c[0] === "Metrics")).toEqual(["Metrics", "c1", "http://e1:2379"]);
    expect(rtl.screen.getByText("go_goroutines")).toBeTruthy();
    rtl.fireEvent.change(rtl.screen.getByLabelText("Filtrar por nome ou descrição"), { target: { value: "leader" } });
    expect(rtl.screen.queryByText("go_goroutines")).toBeNull();
    rtl.cleanup();
  });

  it("somente leitura: sem ações administrativas; aba destacável", async () => {
    readOnly = true;
    const rtl = await mount();
    expect(rtl.screen.queryByRole("button", { name: /Desarmar/ })).toBeNull();
    rtl.fireEvent.click(rtl.screen.getByRole("radio", { name: "Membros" }));
    await rtl.screen.findByText(/somente leitura/);
    expect(rtl.screen.queryByRole("button", { name: "Adicionar membro" })).toBeNull();
    expect(rtl.screen.queryByRole("button", { name: /^Remover/ })).toBeNull();
    rtl.fireEvent.click(rtl.screen.getByRole("radio", { name: "Manutenção" }));
    expect(rtl.screen.queryByRole("button", { name: /Compactar até/ })).toBeNull();
    readOnly = false;
    rtl.cleanup();
    const { canDetach } = await import("@/features/windows/detach");
    expect(canDetach({ id: "cluster:c1", kind: "cluster", connId: "c1", back: [], forward: [] })).toBe(true);
  });

  it("membro não visível daqui: saúde desconhecida, não caído; impacto incerto; compactada desconhecida", async () => {
    extra = {
      members: [member("a1", "e1", { isLeader: true }), member("b2", "e2", { healthy: false, status: null, reach: "not_visible" })],
      quorum: { voters: 2, learners: 0, quorum: 2, tolerance: 0, healthyVoters: 1, unknownVoters: 1, exact: false, canLose: -1, hasQuorum: true },
      compactKnown: false, compactRevision: 0,
    };
    impact = { ...impact, uncertain: true, losesQuorum: false, reducesTolerance: false } as typeof impact;
    const rtl = await mount();
    expect(rtl.screen.getByText(/1 não visível/)).toBeTruthy();
    expect(rtl.screen.getByText("desconhecida (sem permissão de leitura)")).toBeTruthy();
    rtl.fireEvent.click(rtl.screen.getByRole("radio", { name: "Membros" }));
    expect(await rtl.screen.findByText("não visível daqui")).toBeTruthy();
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: "Remover e2" }));
    await rtl.screen.findByText(/quem confere o quorum é o etcd/);
    rtl.fireEvent.click(rtl.screen.getByRole("button", { name: "Cancelar" }));
    rtl.fireEvent.click(rtl.screen.getByRole("radio", { name: "Manutenção" }));
    // sem saber a compactada, qualquer revisão até a atual vale (o etcd valida)
    rtl.fireEvent.change(await rtl.screen.findByLabelText("ou até a revisão"), { target: { value: "10" } });
    expect((rtl.screen.getByRole("button", { name: "Compactar até 10" }) as HTMLButtonElement).disabled).toBe(false);
    extra = {};
    impact = { ...impact, uncertain: false } as typeof impact;
    rtl.cleanup();
  });

  it("desfragmentação: confirmação fecha logo e o andamento aparece por membro", async () => {
    const rtl = await mount();
    rtl.fireEvent.click(rtl.screen.getByRole("radio", { name: "Manutenção" }));
    await rtl.screen.findByText("Desfragmentação");
    handlers["admin:defrag"]({ data: { connId: "c1", endpoint: "http://e1:2379", running: true } });
    await rtl.screen.findByText("desfragmentando…");
    handlers["admin:defrag"]({ data: { connId: "outra", endpoint: "http://e1:2379", running: false, result: { endpoint: "http://e1:2379", ok: true, before: 1, after: 1, durationMs: 1 } } });
    expect(rtl.screen.getByText("desfragmentando…")).toBeTruthy();
    handlers["admin:defrag"]({ data: { connId: "c1", endpoint: "http://e1:2379", running: false, result: { endpoint: "http://e1:2379", ok: true, before: 200 << 20, after: 50 << 20, durationMs: 9 } } });
    await rtl.screen.findByText(/200 MB → 50 MB em 9 ms/);
    rtl.cleanup();
  });

  it("aba com a conexão fechada: oferece conectar", async () => {
    overviewErr = { cause: { code: "not_connected" } };
    const rtl = await import("@testing-library/react");
    const { ClusterAdmin } = await import("./ClusterAdmin");
    rtl.render(<ClusterAdmin connId="c1" />);
    expect(await rtl.screen.findByRole("button", { name: "Conectar" })).toBeTruthy();
    overviewErr = null;
    rtl.cleanup();
  });
});
