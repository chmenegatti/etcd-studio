import { create } from "zustand";
import { Dialogs, Events } from "@wailsio/runtime";
import * as EnvDiffService from "@bindings/service/envdiffservice";
import type { Progress, Rule } from "@bindings/envdiff/models";
import type { DiffRow, DiffSideInfo, DiffUpdate, SyncCount, ValueCompare } from "@bindings/service/models";
import { errorDetail, errorKey } from "@/lib/errors";
import { textToId } from "@/lib/keys";
import { useActivity } from "./activity";
import { useBatch } from "./batch";
import { connState, useConnections } from "./connections";
import { t } from "./settings";

/** Um lado do formulário: conexão aberta ou arquivo de backup, e a pasta (ou chave). */
export interface SideForm {
  source: "conn" | "file";
  connId: string;
  file: string;
  /** Caminho exibível: pasta (modo pastas) ou chave (modo chaves). */
  path: string;
}

export type DiffMode = "prefix" | "keys";
export type DiffView = "split" | "inline" | "structural";
export type DiffState = "idle" | "running" | "done" | "canceled" | "error";
/** Filtro de situação: "" todas, "changes" só diferenças, ou uma situação. */
export type StatusFilter = "" | "changes" | "identical" | "different" | "onlySource" | "onlyTarget";
export type ExportKind = "html" | "json" | "csv" | "md";

export const MAX_SIDES = 6;
const PAGE = 500;
/** Espera da digitação no filtro de texto antes de pedir as linhas. */
const TEXT_DEBOUNCE = 200;

interface EnvDiffState {
  mode: DiffMode;
  sides: SideForm[];
  diffId: string | null;
  info: DiffSideInfo[];
  state: DiffState;
  progress: Progress | null;
  error: { code: string; message: string } | null;
  filter: { status: StatusFilter; text: string };
  rows: DiffRow[];
  total: number;
  loadingRows: boolean;
  /** Linha aberta (chave relativa, ID); no modo chaves, "keys". */
  selected: string | null;
  compare: ValueCompare | null;
  loadingValues: boolean;
  view: DiffView;
  /** Destino comparado com a origem no detalhe (índice do lado). */
  target: number;
  rules: Rule[];
  /** Linhas marcadas para sincronizar (relId). */
  checked: Record<string, true>;
  /** Por lado: o que sincronizar as linhas do filtro faria nesse destino (do backend). */
  targets: SyncCount[];
  setMode: (m: DiffMode) => void;
  setSide: (i: number, patch: Partial<SideForm>) => void;
  addSide: () => void;
  removeSide: (i: number) => void;
  swap: () => void;
  preset: (mode: DiffMode, sides: SideForm[]) => void;
  pickFile: (i: number) => Promise<void>;
  start: () => Promise<void>;
  cancel: () => void;
  setFilter: (patch: Partial<EnvDiffState["filter"]>) => void;
  loadRows: (reset: boolean) => Promise<void>;
  select: (relId: string | null) => Promise<void>;
  setView: (v: DiffView) => void;
  setTarget: (i: number) => void;
  exportAs: (kind: ExportKind, onlyChanges: boolean) => Promise<void>;
  loadRules: () => Promise<void>;
  saveRules: (rules: Rule[]) => Promise<boolean>;
  /** Acrescenta um campo ignorado (do diff estrutural) e grava. */
  ignoreField: (pattern: string, prefix?: string) => Promise<void>;
  toggleCheck: (relId: string) => void;
  setChecked: (relIds: string[], on: boolean) => void;
  /**
   * Sincroniza origem → destino (lado `target`) pelo Change Preview: as
   * linhas marcadas, uma linha (`relId`) ou todas as diferenças do filtro.
   */
  sync: (target: number, scope: { relIds?: string[] }) => void;
  /** Retoma o formulário e a comparação de outra janela (aba destacada ou que voltou). */
  restore: (snapshot: string) => Promise<void>;
}

/** O que a aba leva ao mudar de janela (os resultados ficam no backend, pelo ID). */
interface DiffSnapshot {
  mode: DiffMode;
  sides: SideForm[];
  diffId: string | null;
  filter: { status: StatusFilter; text: string };
  view: DiffView;
  /** Linhas marcadas (relId); fora quando não cabem (ver checkedDropped). */
  checked?: string[];
  /** Marcações que não couberam no estado levado para a outra janela. */
  checkedDropped?: number;
}

/** Teto do estado levado (a descrição da aba vai inteira para outra janela; o Go aceita até 8 KiB). */
const MAX_SNAPSHOT = 6000;

const notifyErr = (err: unknown) => useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));

const blank = (connId = ""): SideForm => ({ source: "conn", connId, file: "", path: "" });

/** Separador da conexão do lado (arquivo: "/"). */
function sepOf(side: SideForm): string {
  if (side.source === "file") return "/";
  return useConnections.getState().connections.find((c) => c.id === side.connId)?.separator || "/";
}

/** ID da pasta do lado: termina no separador (senão "/app/dev" pegaria "/app/devx"). */
export function prefixIdOf(side: SideForm): string {
  let p = side.path.trim();
  if (p && !p.endsWith(sepOf(side))) p += sepOf(side);
  return p ? textToId(p) : "";
}

/** O formulário está pronto para comparar? */
export function canStart(s: Pick<EnvDiffState, "mode" | "sides">): boolean {
  if (s.sides.length < 2) return false;
  return s.sides.every((x) => {
    if (s.mode === "keys") return x.source === "conn" && !!x.connId && x.path.trim() !== "";
    return x.source === "conn" ? !!x.connId : !!x.file;
  });
}

const early = new Map<string, DiffUpdate[]>();
/** Pedido de linhas mais recente: resposta de um pedido anterior é descartada. */
let rowsSeq = 0;
let textTimer: ReturnType<typeof setTimeout> | undefined;

export const useEnvDiff = create<EnvDiffState>((set, get) => {
  const apply = (u: DiffUpdate) => {
    set({
      state: u.state as DiffState,
      progress: u.progress,
      error: u.error ? { code: u.error, message: u.message ?? "" } : null,
    });
    if (u.state === "done") void get().loadRows(true);
  };
  return {
    mode: "prefix",
    sides: [blank(), blank()],
    diffId: null,
    info: [],
    state: "idle",
    progress: null,
    error: null,
    filter: { status: "changes", text: "" },
    rows: [],
    total: 0,
    loadingRows: false,
    selected: null,
    compare: null,
    loadingValues: false,
    view: "split",
    target: 1,
    rules: [],
    checked: {},
    targets: [],
    setMode: (mode) => set({ mode, compare: null, selected: null }),
    setSide: (i, patch) => set((s) => ({ sides: s.sides.map((x, j) => (j === i ? { ...x, ...patch } : x)) })),
    addSide: () =>
      set((s) => (s.sides.length >= MAX_SIDES ? s : { sides: [...s.sides, { ...blank(), path: s.sides[s.sides.length - 1]?.path ?? "" }] })),
    removeSide: (i) => set((s) => (s.sides.length <= 2 ? s : { sides: s.sides.filter((_, j) => j !== i) })),
    swap: () => set((s) => ({ sides: [s.sides[1], s.sides[0], ...s.sides.slice(2)] })),
    preset: (mode, sides) => {
      if (get().state === "running") get().cancel();
      set({ mode, sides, diffId: null, info: [], state: "idle", progress: null, error: null, rows: [], total: 0, selected: null, compare: null, target: 1, checked: {} });
    },
    pickFile: async (i) => {
      try {
        const path = (await Dialogs.OpenFile({
          Title: t("diff.pickBackup"),
          CanChooseFiles: true,
          Filters: [
            { DisplayName: t("diff.backupFiles"), Pattern: "*.etcdstudio;*.json;*.yaml;*.yml;*.toml;*.env;*.properties" },
            { DisplayName: "*", Pattern: "*" },
          ],
        })) as string;
        if (path) get().setSide(i, { source: "file", file: path });
      } catch {
        /* cancelado */
      }
    },
    start: async () => {
      const s = get();
      if (!canStart(s)) return;
      if (s.diffId && s.state === "running") void EnvDiffService.Cancel(s.diffId);
      set({ diffId: null, info: [], state: "running", progress: null, error: null, rows: [], total: 0, selected: null, compare: null, target: 1, checked: {} });
      if (s.mode === "keys") {
        set({ selected: "keys", loadingValues: true });
        try {
          const compare = await EnvDiffService.CompareKeys(s.sides.map((x) => ({ connId: x.connId, keyId: textToId(x.path.trim()) })));
          const conns = useConnections.getState().connections;
          const info = s.sides.map((x) => {
            const c = conns.find((cc) => cc.id === x.connId);
            return { connId: x.connId, file: "", name: c?.name ?? x.connId, environment: c?.environment ?? "", prefix: x.path.trim(), prefixId: textToId(x.path.trim()) };
          });
          set({ compare, info, state: "done", loadingValues: false, target: firstDiffering(compare) });
        } catch (err) {
          set({ state: "error", loadingValues: false, selected: null, error: { code: errorKey(err), message: errorDetail(err) ?? "" } });
          notifyErr(err);
        }
        return;
      }
      try {
        const res = await EnvDiffService.Start({
          sides: s.sides.map((x) => (x.source === "file" ? { connId: "", file: x.file, prefixId: prefixIdOf(x) } : { connId: x.connId, file: "", prefixId: prefixIdOf(x) })),
        });
        set({ diffId: res.diffId, info: res.sides ?? [] });
        for (const u of early.get(res.diffId) ?? []) apply(u);
        early.delete(res.diffId);
      } catch (err) {
        set({ state: "error", error: { code: errorKey(err), message: errorDetail(err) ?? "" } });
        notifyErr(err);
      }
    },
    cancel: () => {
      const id = get().diffId;
      if (id) void EnvDiffService.Cancel(id);
    },
    setFilter: (patch) => {
      set((s) => ({ filter: { ...s.filter, ...patch } }));
      clearTimeout(textTimer);
      // digitação: espera parar (cada pedido varre todas as linhas no backend)
      if (patch.status === undefined) textTimer = setTimeout(() => void get().loadRows(true), TEXT_DEBOUNCE);
      else void get().loadRows(true);
    },
    loadRows: async (reset) => {
      const { diffId, filter, rows, state } = get();
      if (!diffId || state !== "done") return;
      const seq = ++rowsSeq;
      set({ loadingRows: true });
      try {
        const page = await EnvDiffService.Rows(diffId, { status: filter.status, text: filter.text, offset: reset ? 0 : rows.length, limit: PAGE });
        // outra comparação, outro filtro ou outra página foi pedida depois
        if (seq !== rowsSeq || get().diffId !== diffId) return;
        set((s) => ({ rows: reset ? (page.rows ?? []) : [...s.rows, ...(page.rows ?? [])], total: page.total, targets: page.targets ?? [] }));
      } catch (err) {
        if (seq === rowsSeq) notifyErr(err);
      } finally {
        if (seq === rowsSeq) set({ loadingRows: false });
      }
    },
    select: async (relId) => {
      const { diffId } = get();
      set({ selected: relId, compare: null });
      if (!relId || !diffId) return;
      set({ loadingValues: true });
      try {
        const compare = await EnvDiffService.Values(diffId, relId);
        if (get().selected !== relId) return;
        set({ compare, target: firstDiffering(compare) });
      } catch (err) {
        notifyErr(err);
      } finally {
        set({ loadingValues: false });
      }
    },
    setView: (view) => set({ view }),
    setTarget: (target) => set({ target }),
    exportAs: async (kind, onlyChanges) => {
      const id = get().diffId;
      if (!id) return;
      try {
        const path = await Dialogs.SaveFile({ Title: t("diff.exportTitle"), Filename: `etcd-studio-diff.${kind}` });
        if (!path) return;
        const n = await EnvDiffService.Export(id, path, kind, onlyChanges);
        useActivity.getState().notify("success", t("diff.exported", { n }), path);
      } catch (err) {
        if ((err as Error)?.name !== "CancelError") notifyErr(err);
      }
    },
    loadRules: async () => {
      try {
        set({ rules: (await EnvDiffService.IgnoreRules()) ?? [] });
      } catch {
        /* auxiliar */
      }
    },
    saveRules: async (rules) => {
      try {
        set({ rules: (await EnvDiffService.SaveIgnoreRules(rules)) ?? [] });
        useActivity.getState().notify("success", t("diff.rulesSaved"), t("diff.rulesNext"));
        return true;
      } catch (err) {
        notifyErr(err);
        return false;
      }
    },
    ignoreField: async (pattern, prefix = "") => {
      const rules = get().rules;
      if (rules.some((r) => r.pattern === pattern && r.prefix === prefix)) return;
      await get().saveRules([...rules, { prefix, pattern }]);
    },
    toggleCheck: (relId) =>
      set((s) => {
        const checked = { ...s.checked };
        if (checked[relId]) delete checked[relId];
        else checked[relId] = true;
        return { checked };
      }),
    setChecked: (relIds, on) =>
      set((s) => {
        const checked = { ...s.checked };
        for (const id of relIds) {
          if (on) checked[id] = true;
          else delete checked[id];
        }
        return { checked };
      }),
    sync: (target, scope) => {
      const { diffId, info, filter, state } = get();
      const to = info[target];
      if (!diffId || state !== "done" || !to?.connId) return;
      const relIds = scope.relIds ?? [];
      useBatch.getState().open({
        connId: to.connId,
        title: t("diff.syncTitle", { from: info[0]?.name ?? "", to: to.name }),
        syncOptions: true,
        confirmName: true,
        build: (options) => EnvDiffService.PlanSync({ diffId, target, relIds, filter: { status: filter.status, text: filter.text, offset: 0, limit: 0 }, options }),
        // o destino mudou: compara de novo (os mesmos lados), para a lista refletir o
        // resultado. Formulário editado depois da comparação: só avisa (não compara outra coisa).
        onApplied: (r) => {
          if (r.done === 0 || get().diffId !== diffId) return;
          if (formMatches(get().sides, get().info)) void get().start();
          else useActivity.getState().notify("info", t("diff.syncCompareAgain"));
        },
      });
    },
    restore: async (raw) => {
      let snap: DiffSnapshot;
      try {
        snap = JSON.parse(raw) as DiffSnapshot;
        if (!Array.isArray(snap.sides) || snap.sides.length < 2) return;
      } catch {
        return;
      }
      get().preset(snap.mode === "keys" ? "keys" : "prefix", snap.sides.slice(0, MAX_SIDES));
      set({ filter: snap.filter ?? { status: "changes", text: "" }, view: snap.view ?? "split" });
      if (!snap.diffId) return;
      try {
        const st = await EnvDiffService.Status(snap.diffId);
        const checked: Record<string, true> = {};
        for (const id of Array.isArray(snap.checked) ? snap.checked : []) if (typeof id === "string") checked[id] = true;
        set({ diffId: st.diffId, info: st.sides ?? [], checked });
        if (snap.checkedDropped) useActivity.getState().notify("info", t("diff.checkedDropped", { n: snap.checkedDropped }));
        apply(st.update); // concluída: carrega as linhas; rodando: o resto chega pelo evento
      } catch {
        /* comparação já descartada (ou de outra execução): fica o formulário */
      }
    },
  };
});

/** Primeiro destino diferente da origem (para abrir o detalhe já nele). */
function firstDiffering(c: ValueCompare): number {
  const vals = c.values ?? [];
  const base = vals[0];
  for (let i = 1; i < vals.length; i++) {
    const v = vals[i];
    if (v.present !== base?.present || v.text !== base?.text || v.size !== base?.size) return i;
  }
  return 1;
}

Events.On("envdiff:update", (ev) => {
  const u = ev.data as DiffUpdate;
  const cur = useEnvDiff.getState().diffId;
  if (cur === u.diffId) {
    useEnvDiff.setState({ state: u.state as DiffState, progress: u.progress, error: u.error ? { code: u.error, message: u.message ?? "" } : null });
    if (u.state === "done") void useEnvDiff.getState().loadRows(true);
    return;
  }
  if (cur === null && useEnvDiff.getState().state === "running") {
    // Start ainda não respondeu: guarda para aplicar quando o ID chegar.
    const l = early.get(u.diffId) ?? [];
    l.push(u);
    early.set(u.diffId, l);
    if (early.size > 10) early.delete(early.keys().next().value!);
  }
});

/** O formulário ainda descreve a comparação mostrada (mesmos lados e pastas)? */
export function formMatches(sides: SideForm[], info: DiffSideInfo[]): boolean {
  return (
    sides.length === info.length &&
    sides.every((s, i) => {
      const x = info[i];
      const same = s.source === "file" ? s.file === x.file && !x.connId : s.connId === x.connId && !x.file;
      return same && prefixIdOf(s) === x.prefixId;
    })
  );
}

/** Estado que a aba leva para outra janela (ver TabSpec.state). */
export function diffSnapshot(): string {
  const { mode, sides, diffId, filter, view } = useEnvDiff.getState();
  const snap: DiffSnapshot = { mode, sides, diffId: mode === "prefix" ? diffId : null, filter, view };
  const checked = Object.keys(useEnvDiff.getState().checked);
  if (checked.length && snap.diffId) {
    const withChecked = JSON.stringify({ ...snap, checked });
    if (withChecked.length <= MAX_SNAPSHOT) return withChecked;
    snap.checkedDropped = checked.length; // não cabe: avisa na outra janela
  }
  return JSON.stringify(snap);
}

/** Abre a aba de comparação já preenchida (menus da árvore e da conexão). */
export function presetSides(connId: string, path: string): SideForm[] {
  const st = useConnections.getState();
  const online = (id: string) => ["connected", "reconnecting"].includes(connState(st.statuses[id]));
  const other = st.connections.find((c) => c.id !== connId && online(c.id))?.id ?? "";
  return [
    { source: "conn", connId, file: "", path },
    { source: "conn", connId: other, file: "", path },
  ];
}
