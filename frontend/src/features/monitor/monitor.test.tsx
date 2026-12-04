// @vitest-environment jsdom
import { beforeAll, describe, expect, it, vi } from "vitest";

const calls: unknown[][] = [];
const handlers: Record<string, (ev: { data: unknown }) => void> = {};
const now = Date.now();
const pt = (at: number, extra: Record<string, unknown> = {}) => ({ at, n: 1, up: 1, latencyMs: 3, dbSize: 1 << 20, reads: 5, writes: 1, cpu: 2, memBytes: 5e7, ...extra });
let hasMetrics = true;
let alerts: unknown[] = [];
let collecting = true;
const dashboard = () => ({
  connId: "c1", connected: true, collecting, alertsAt: now - 2000, config: { enabled: true, intervalSec: 15, retentionDays: 7 },
  rangeSec: 3600, from: now - 3600_000, now, stepMs: 15_000, at: now - 2000, quorum: true, leaderId: "a1", lastLeaderChange: 0,
  ranges: [900, 3600, 21600, 86400, 604800], thresholds: { slowFactor: 3, slowMinMs: 50, slowAbsMs: 1000 },
  hasMetrics, metricsErr: hasMetrics ? "" : "unsupported",
  alerts,
  endpoints: [
    { endpoint: "http://e1:2379", at: now, up: true, latencyMs: 3, memberId: "a1", dbSize: 2 << 20, dbInUse: 1 << 20, quota: 8 << 20, revision: 9, raftTerm: 2, leaderId: "a1", isLeader: true, hasMetrics, reads: 4, writes: 2, cpu: 1.5, memBytes: 5e7, fsyncMs: null, commitMs: null, pending: 0, uptime: { samples: 10, pct: 100 }, medianMs: 3, slow: false, outages: 0 },
    { endpoint: "http://e2:2379", at: now, up: false, latencyMs: 0, errorCode: "timeout", memberId: "", dbSize: 0, dbInUse: 0, quota: 0, revision: 0, raftTerm: 0, leaderId: "", isLeader: false, hasMetrics: false, reads: null, writes: null, cpu: null, memBytes: null, uptime: { samples: 10, pct: 60 }, medianMs: 400, slow: true, outages: 1 },
  ],
  series: [
    { endpoint: "http://e1:2379", points: [pt(now - 60_000), pt(now - 45_000), pt(now - 30_000)] },
    { endpoint: "http://e2:2379", points: [pt(now - 60_000, { up: 0, latencyMs: null }), pt(now - 30_000, { up: 0.5 })] },
  ],
  outages: [{ endpoint: "http://e2:2379", start: now - 120_000, end: 0, cut: false, detail: "timeout" }, { endpoint: "http://e1:2379", start: now - 900_000, end: now - 800_000, cut: true, detail: "" }],
  events: [{ at: now - 120_000, kind: "down", endpoint: "http://e2:2379", detail: "timeout" }, { at: now - 300_000, kind: "leader", endpoint: "", detail: "b2→a1" }],
});
vi.mock("@bindings/service/monitorservice", () => ({
  Dashboard: async (...a: unknown[]) => (calls.push(["Dashboard", ...a]), dashboard()),
  CollectNow: async (...a: unknown[]) => void calls.push(["CollectNow", ...a]),
  ClearHistory: async (...a: unknown[]) => void calls.push(["ClearHistory", ...a]),
  Alerts: async () => ({}),
}));
vi.mock("@bindings/service/adminservice", () => ({ Metrics: async () => ({ families: [], highlights: [] }) }));
vi.mock("@bindings/service/settingsservice", () => ({ Save: async (s: unknown) => s }));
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
  globalThis.ResizeObserver = class {
    observe() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
  Object.defineProperty(HTMLElement.prototype, "clientWidth", { configurable: true, get: () => 500 });
  const settings = await import("@/stores/settings");
  settings.useSettings.setState({
    systemLanguage: "pt-BR",
    settings: { theme: "system", language: "pt-BR", keybindings: {}, layout: {}, monitor: { enabled: true, intervalSec: 15, retentionDays: 7 } } as never,
  });
  const conns = await import("@/stores/connections");
  conns.useConnections.setState({ connections: [{ id: "c1", name: "Prod", environment: "prod", endpoints: [] } as never] });
});

async function mount() {
  const rtl = await import("@testing-library/react");
  const { MonitorTab } = await import("./MonitorTab");
  const { ConfirmDialog } = await import("@/features/connections/ConfirmDialog");
  rtl.cleanup();
  rtl.render(
    <>
      <MonitorTab connId="c1" />
      <ConfirmDialog />
    </>,
  );
  await rtl.screen.findByText("Endpoints respondendo");
  return rtl;
}

describe("MonitorTab", () => {
  it("mostra saúde, latência, lentidão, quedas e eventos", async () => {
    alerts = [
      { code: "endpoint_down", severity: "danger", endpoint: "http://e2:2379", detail: "timeout" },
      { code: "slow_endpoint", severity: "warning", endpoint: "http://e2:2379", value: 400 },
    ];
    const rtl = await mount();
    const { screen } = rtl;
    expect(screen.getByText("1/2")).toBeTruthy();
    expect(screen.getByText("Endpoint fora: e2:2379")).toBeTruthy();
    expect(screen.getByText(/Endpoint lento: e2:2379 \(400 ms\)/)).toBeTruthy();
    expect(document.querySelector('[data-ep="http://e2:2379"] [data-slow]')).toBeTruthy();
    expect(screen.getByText("60%")).toBeTruthy();
    expect(screen.getByText(/fora há/)).toBeTruthy();
    expect(screen.getByText(/fim não visto/)).toBeTruthy();
    expect(screen.getByText("Líder trocou (b2→a1)")).toBeTruthy();
    expect(screen.getByText(/1 troca\(s\) de líder/)).toBeTruthy();
    expect(document.querySelectorAll("[data-chart]").length).toBe(8);
    expect(document.querySelector("[data-no-metrics]")).toBeNull();
    expect(document.querySelectorAll("[data-legend] > span").length).toBeGreaterThanOrEqual(2);
    expect(document.querySelector("[data-collect]")!.textContent).toMatch(/^coletando a cada 15 s/);
  });

  it("sem /metrics: só o que o app mede, e diz isso", async () => {
    hasMetrics = false;
    alerts = [];
    const { screen } = await mount();
    expect(document.querySelector("[data-no-metrics]")).toBeTruthy();
    expect(document.querySelectorAll("[data-chart]").length).toBe(2);
    expect(screen.getByText("Sem alertas")).toBeTruthy();
    hasMetrics = true;
  });

  it("coleta manual (automática desligada): alertas no painel com o aviso", async () => {
    collecting = false;
    alerts = [{ code: "endpoint_down", severity: "danger", endpoint: "http://e2:2379", detail: "timeout" }];
    const settings = await import("@/stores/settings");
    const s0 = settings.useSettings.getState().settings!;
    settings.useSettings.setState({ settings: { ...s0, monitor: { ...s0.monitor, enabled: false } } });
    const { screen } = await mount();
    expect(screen.getByText("Endpoint fora: e2:2379")).toBeTruthy();
    expect(document.querySelector("[data-manual]")!.textContent).toMatch(/^coleta manual/);
    expect(document.querySelector("[data-collect]")!.textContent).toMatch(/^coleta desligada/);
    // religar vale na hora, sem esperar a próxima coleta
    settings.useSettings.setState({ settings: s0 });
    await screen.findByText(/^coletando a cada 15 s/);
    expect(document.querySelector("[data-manual]")).toBeNull();
    collecting = true;
  });

  it("relê a cada coleta, coleta agora, troca o intervalo e limpa com confirmação", async () => {
    const rtl = await mount();
    const { screen, fireEvent, waitFor } = rtl;
    const before = calls.filter((c) => c[0] === "Dashboard").length;
    rtl.act(() => handlers["monitor:update"]({ data: { connId: "c1", at: now + 1, alerts: [] } }));
    await waitFor(() => expect(calls.filter((c) => c[0] === "Dashboard").length).toBeGreaterThan(before));

    fireEvent.click(screen.getByRole("button", { name: "Coletar agora" }));
    await waitFor(() => expect(calls.some((c) => c[0] === "CollectNow" && c[1] === "c1")).toBe(true));

    fireEvent.change(screen.getByLabelText("Coleta automática"), { target: { value: "0" } });
    const settings = await import("@/stores/settings");
    expect(settings.useSettings.getState().settings!.monitor.enabled).toBe(false);
    fireEvent.change(screen.getByLabelText("Coleta automática"), { target: { value: "60" } });
    expect(settings.useSettings.getState().settings!.monitor).toEqual({ enabled: true, intervalSec: 60, retentionDays: 7 });

    fireEvent.click(screen.getAllByRole("button", { name: /Limpar histórico/ })[0]);
    expect((await screen.findAllByText("Limpar o histórico do monitoramento?")).length).toBeGreaterThan(0);
    fireEvent.click(screen.getAllByRole("button", { name: "Limpar histórico" }).at(-1)!);
    await waitFor(() => expect(calls.some((c) => c[0] === "ClearHistory")).toBe(true));
  });

  it("avisa só quando um alerta grave aparece", async () => {
    const { listenMonitorAlerts, useMonitor } = await import("@/stores/monitor");
    const { useActivity } = await import("@/stores/activity");
    const off = listenMonitorAlerts();
    const down = { code: "endpoint_down", severity: "danger", endpoint: "http://e2:2379" };
    const slow = { code: "slow_endpoint", severity: "warning", endpoint: "http://e1:2379", value: 90 };
    const n0 = useActivity.getState().entries.length;
    handlers["monitor:update"]({ data: { connId: "c2", at: 1, alerts: [slow] } });
    expect(useActivity.getState().entries.length).toBe(n0);
    handlers["monitor:update"]({ data: { connId: "c2", at: 2, alerts: [down, slow] } });
    expect(useActivity.getState().entries.length).toBe(n0 + 1);
    expect(useActivity.getState().entries[0].detail).toBe("Endpoint fora: e2:2379");
    handlers["monitor:update"]({ data: { connId: "c2", at: 3, alerts: [down] } });
    expect(useActivity.getState().entries.length).toBe(n0 + 1);
    expect(useMonitor.getState().alerts.c2).toHaveLength(1);
    handlers["monitor:update"]({ data: { connId: "c2", at: 4, alerts: [], stopped: true } });
    expect(useMonitor.getState().alerts.c2).toBeUndefined();
    // coleta manual: sem selo e sem aviso
    handlers["monitor:update"]({ data: { connId: "c2", at: 5, alerts: [down], manual: true } });
    expect(useMonitor.getState().alerts.c2).toBeUndefined();
    expect(useMonitor.getState().at.c2).toBe(5);
    expect(useActivity.getState().entries.length).toBe(n0 + 1);
    off();
  });
});
