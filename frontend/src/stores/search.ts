import { create } from "zustand";
import { Dialogs, Events } from "@wailsio/runtime";
import * as SearchService from "@bindings/service/searchservice";
import type { Result, Progress } from "@bindings/search/models";
import type { SearchUpdate } from "@bindings/service/models";
import type { SavedSearch, Searches } from "@bindings/store/models";
import { errorDetail, errorKey } from "@/lib/errors";
import { displayOf, textToId } from "@/lib/keys";
import { useActivity } from "./activity";
import { useConnections } from "./connections";
import { useTabs } from "./tabs";
import { t } from "./settings";

export type Field = "name" | "key" | "value" | "any";
export type Match = "contains" | "exact" | "startsWith" | "regex";

export interface SearchForm {
  text: string;
  field: Field;
  match: Match;
  caseSensitive: boolean;
  /** Pasta (caminho exibível); vazio = keyspace inteiro. */
  scope: string;
  connIds: string[];
  envs: string[];
  maxScanned: number;
  maxResults: number;
}

export interface Group {
  connId: string;
  state: "running" | "done" | "canceled" | "error";
  progress: Progress;
  results: Result[];
  error?: string;
  message?: string;
}

interface SearchState {
  form: SearchForm;
  searchId: string | null;
  groups: Record<string, Group>;
  /** Ordem das conexões (a pedida). */
  order: string[];
  /** Resultado em foco (índice na lista achatada). */
  cursor: number;
  saved: Searches;
  setForm: (patch: Partial<SearchForm>) => void;
  start: () => Promise<void>;
  cancel: () => void;
  exportAs: (format: "json" | "csv") => Promise<void>;
  loadSaved: () => Promise<void>;
  saveFavorite: (name: string) => Promise<void>;
  removeSaved: (id: string) => Promise<void>;
  clearHistory: () => Promise<void>;
  apply: (s: SavedSearch) => void;
  setCursor: (i: number) => void;
  /** Abre o resultado i (aba da chave, conexão ativa). */
  openResult: (i: number) => void;
  /** Próximo/anterior a partir do cursor, abrindo a chave (F3 / Shift+F3). */
  step: (delta: number) => boolean;
  /**
   * Retoma a busca de outra janela (aba destacada ou que voltou). Os
   * resultados só existem na janela que buscou: com busca feita, busca de
   * novo (só leitura, com os mesmos tetos).
   */
  restore: (snapshot: string) => void;
}

/** O que a aba de busca leva ao mudar de janela. */
export function searchSnapshot(): string {
  const { form, order } = useSearch.getState();
  return JSON.stringify({ form, ran: order.length > 0 });
}

export const defaultForm = (): SearchForm => ({
  text: "",
  field: "key",
  match: "contains",
  caseSensitive: false,
  scope: "",
  connIds: [],
  envs: [],
  maxScanned: 500_000,
  maxResults: 2_000,
});

const emptyProgress: Progress = { scanned: 0, found: 0, revision: 0, truncated: false };

/** Eventos que chegam antes de Start responder (a busca já começou no backend). */
const early = new Map<string, SearchUpdate[]>();

function queryOf(f: SearchForm, sep = "/") {
  let scope = f.scope.trim();
  if (scope && !scope.endsWith(sep)) scope += sep;
  return {
    text: f.text,
    field: f.field,
    match: f.match,
    caseSensitive: f.caseSensitive,
    prefixId: scope ? textToId(scope) : "",
    maxScanned: f.maxScanned,
    maxResults: f.maxResults,
  };
}

/** Junta um evento ao grupo da conexão. */
function merge(s: Pick<SearchState, "groups">, u: SearchUpdate): Pick<SearchState, "groups"> {
  const g = s.groups[u.connId] ?? { connId: u.connId, state: "running", progress: emptyProgress, results: [] };
  return {
    groups: {
      ...s.groups,
      [u.connId]: {
        ...g,
        state: u.state as Group["state"],
        progress: u.progress,
        results: u.results?.length ? [...g.results, ...u.results] : g.results,
        error: u.error || undefined,
        message: u.message || undefined,
      },
    },
  };
}

const notifyErr = (err: unknown) => useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));

export const useSearch = create<SearchState>((set, get) => {
  const applyUpdate = (u: SearchUpdate) => set((s) => merge(s, u));
  return {
    form: defaultForm(),
    searchId: null,
    groups: {},
    order: [],
    cursor: -1,
    saved: { recent: [], favorites: [] },
    setForm: (patch) => set((s) => ({ form: { ...s.form, ...patch } })),
    restore: (raw) => {
      try {
        const snap = JSON.parse(raw) as { form?: Partial<SearchForm>; ran?: boolean };
        if (!snap.form || typeof snap.form !== "object") return;
        set({ form: { ...defaultForm(), ...snap.form } });
        if (snap.ran) void get().start();
      } catch {
        /* estado inválido: fica o formulário atual */
      }
    },
    start: async () => {
      const { form, searchId } = get();
      if (!form.text || form.connIds.length === 0) return;
      if (searchId) void SearchService.Cancel(searchId);
      const groups: Record<string, Group> = {};
      for (const id of form.connIds) groups[id] = { connId: id, state: "running", progress: emptyProgress, results: [] };
      set({ groups, order: [...form.connIds], cursor: -1, searchId: null });
      try {
        const id = await SearchService.Start({ query: queryOf(form), connIds: form.connIds, envs: form.envs });
        set({ searchId: id });
        for (const u of early.get(id) ?? []) applyUpdate(u);
        early.delete(id);
        void get().loadSaved(); // a busca entrou no histórico
      } catch (err) {
        set({ groups: {}, order: [] });
        notifyErr(err);
      }
    },
    cancel: () => {
      const id = get().searchId;
      if (id) void SearchService.Cancel(id);
    },
    exportAs: async (format) => {
      const id = get().searchId;
      if (!id) return;
      try {
        const path = await Dialogs.SaveFile({ Title: t("search.exportTitle"), Filename: `etcd-studio-busca.${format}` });
        if (!path) return;
        const n = await SearchService.Export(id, path, format);
        useActivity.getState().notify("success", t("search.exported", { n }), path);
      } catch (err) {
        if ((err as Error)?.name !== "CancelError") notifyErr(err);
      }
    },
    loadSaved: async () => {
      try {
        set({ saved: await SearchService.Saved() });
      } catch {
        /* auxiliar */
      }
    },
    saveFavorite: async (name) => {
      const { form } = get();
      try {
        set({ saved: await SearchService.SaveFavorite(name, { query: queryOf(form), connIds: form.connIds, envs: form.envs }) });
        useActivity.getState().notify("success", t("search.favoriteSaved"), name);
      } catch (err) {
        notifyErr(err);
      }
    },
    removeSaved: async (id) => {
      try {
        set({ saved: await SearchService.RemoveSaved(id) });
      } catch (err) {
        notifyErr(err);
      }
    },
    clearHistory: async () => {
      try {
        set({ saved: await SearchService.ClearHistory() });
      } catch (err) {
        notifyErr(err);
      }
    },
    apply: (s) => {
      const q = s.query;
      const scope = q.prefixId ? displayOf(q.prefixId) : "";
      set((st) => ({
        form: {
          ...st.form,
          text: q.text,
          field: q.field as Field,
          match: q.match as Match,
          caseSensitive: q.caseSensitive,
          scope,
          connIds: s.connIds ?? [],
          envs: s.envs ?? [],
          maxScanned: q.maxScanned || st.form.maxScanned,
          maxResults: q.maxResults || st.form.maxResults,
        },
      }));
    },
    setCursor: (cursor) => set({ cursor }),
    openResult: (i) => {
      const it = flatResults(get())[i];
      if (!it) return;
      set({ cursor: i });
      useConnections.getState().setActive(it.connId);
      useTabs.getState().open("key", it.connId, it.result.keyId);
    },
    step: (delta) => {
      const n = flatResults(get()).length;
      if (n === 0) return false;
      get().openResult(Math.max(0, Math.min(n - 1, get().cursor + delta)));
      return true;
    },
  };
});

/** Resultados na ordem exibida (agrupados por conexão), para navegar. */
export function flatResults(s: Pick<SearchState, "groups" | "order">): { connId: string; result: Result }[] {
  const out: { connId: string; result: Result }[] = [];
  for (const id of s.order) for (const r of s.groups[id]?.results ?? []) out.push({ connId: id, result: r });
  return out;
}

Events.On("search:update", (ev) => {
  const u = ev.data as SearchUpdate;
  const cur = useSearch.getState().searchId;
  if (cur === u.searchId) {
    useSearch.setState((s) => merge(s, u));
    return;
  }
  if (cur === null) {
    // Start ainda não respondeu: guarda para aplicar quando o ID chegar.
    const l = early.get(u.searchId) ?? [];
    l.push(u);
    early.set(u.searchId, l);
    if (early.size > 20) early.delete(early.keys().next().value!);
  }
});
