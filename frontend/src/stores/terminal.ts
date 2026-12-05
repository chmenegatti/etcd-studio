import { create } from "zustand";
import { Events } from "@wailsio/runtime";
import * as TerminalService from "@bindings/service/terminalservice";
import type { TermResult, TermSpec, TerminalWatchEvent, TermWatchEntry } from "@bindings/service/models";
import type { TermFavorite, TermHistoryEntry } from "@bindings/store/models";
import { useTabs } from "./tabs";

/** Estado de uma linha executada no terminal. */
export type EntryStatus = "running" | "done" | "error" | "confirm" | "canceled" | "batch" | "watch" | "help";

export interface Entry {
  id: number;
  line: string;
  status: EntryStatus;
  at: number;
  result?: TermResult;
  error?: unknown;
  /** Linha de ajuda (comando local "help"). */
  help?: string[];
  /** Exclusão: resultado do Change Preview aplicado. */
  batchDone?: { done: number; failed: number; skipped: number };
}

/** Eventos de um watch (os mais recentes; o total vem do backend). */
export interface WatchState {
  events: TermWatchEntry[];
  total: number;
  done: boolean;
  reason?: string;
  errorCode?: string;
}

/** Eventos mostrados por watch (o resto continua contado no total). */
export const MAX_WATCH_SHOWN = 2000;
/** Linhas guardadas por conexão na tela (as antigas saem). */
export const MAX_ENTRIES = 300;

interface TerminalState {
  /** Linhas por conexão (a tela de cada aba). */
  entries: Record<string, Entry[]>;
  watches: Record<string, WatchState>;
  /** Linhas digitadas nesta sessão, completas (inclusive o valor de put). */
  session: string[];
  history: TermHistoryEntry[];
  favorites: TermFavorite[];
  spec: TermSpec | null;
  /** Linha a pôr no campo ao abrir a aba (ex.: "Abrir no terminal"). */
  prefill: Record<string, string>;
  add: (connId: string, e: Omit<Entry, "id" | "at">) => number;
  patch: (connId: string, id: number, p: Partial<Entry>) => void;
  clear: (connId: string) => void;
  remember: (line: string) => void;
  loadLists: () => Promise<void>;
  loadSpec: () => Promise<TermSpec>;
  setPrefill: (connId: string, line: string) => void;
  takePrefill: (connId: string) => string | undefined;
}

let nextId = 1;
/** Watches cuja linha saiu da tela: eventos atrasados são ignorados. */
const dropped = new Set<string>();

function dropWatches(watches: Record<string, WatchState>, gone: Entry[]): Record<string, WatchState> {
  const ids = gone.map((e) => e.result?.watchId).filter((w): w is string => !!w);
  if (!ids.length) return watches;
  const next = { ...watches };
  for (const w of ids) {
    if (!next[w]?.done) void TerminalService.StopWatch(w);
    delete next[w];
    dropped.add(w);
  }
  return next;
}

export const useTerminal = create<TerminalState>((set, get) => ({
  entries: {},
  watches: {},
  session: [],
  history: [],
  favorites: [],
  spec: null,
  prefill: {},
  add: (connId, e) => {
    const id = nextId++;
    set((s) => {
      const list = [...(s.entries[connId] ?? []), { ...e, id, at: Date.now() }];
      const kept = list.slice(-MAX_ENTRIES);
      // linhas que saem da tela levam junto os eventos do watch delas
      const gone = list.slice(0, list.length - kept.length);
      return { entries: { ...s.entries, [connId]: kept }, watches: dropWatches(s.watches, gone) };
    });
    return id;
  },
  patch: (connId, id, p) =>
    set((s) => ({ entries: { ...s.entries, [connId]: (s.entries[connId] ?? []).map((e) => (e.id === id ? { ...e, ...p } : e)) } })),
  clear: (connId) => {
    // watches em andamento param junto com a tela
    const list = get().entries[connId] ?? [];
    for (const e of list) {
      const w = e.result?.watchId;
      if (w && !get().watches[w]?.done) void TerminalService.StopWatch(w);
    }
    set((s) => ({ entries: { ...s.entries, [connId]: [] }, watches: dropWatches(s.watches, list) }));
  },
  remember: (line) =>
    set((s) => {
      if (s.session.at(-1) === line) return s;
      return { session: [...s.session, line].slice(-500) };
    }),
  loadLists: async () => {
    const [history, favorites] = await Promise.all([TerminalService.History(), TerminalService.Favorites()]);
    set({ history: history ?? [], favorites: favorites ?? [] });
  },
  loadSpec: async () => {
    const cur = get().spec;
    if (cur) return cur;
    const spec = await TerminalService.Spec();
    set({ spec });
    return spec;
  },
  setPrefill: (connId, line) => set((s) => ({ prefill: { ...s.prefill, [connId]: line } })),
  takePrefill: (connId) => {
    const v = get().prefill[connId];
    if (v !== undefined) set((s) => ({ prefill: Object.fromEntries(Object.entries(s.prefill).filter(([k]) => k !== connId)) }));
    return v;
  },
}));

Events.On("terminal:watch", (ev: { data: TerminalWatchEvent }) => {
  const e = ev.data;
  if (dropped.has(e.id)) return;
  useTerminal.setState((s) => {
    const cur = s.watches[e.id] ?? { events: [], total: 0, done: false };
    const events = [...cur.events, ...(e.events ?? [])].slice(-MAX_WATCH_SHOWN);
    return {
      watches: {
        ...s.watches,
        [e.id]: { events, total: e.total || cur.total, done: e.done, reason: e.reason || cur.reason, errorCode: e.errorCode || cur.errorCode },
      },
    };
  });
});

// fechar a aba do Terminal de uma conexão para os watches e limpa a tela dela
useTabs.subscribe((s, prev) => {
  const open = new Set(s.tabs.filter((t) => t.kind === "terminal").map((t) => t.connId));
  for (const t of prev.tabs) {
    if (t.kind === "terminal" && t.connId && !open.has(t.connId)) useTerminal.getState().clear(t.connId);
  }
});
