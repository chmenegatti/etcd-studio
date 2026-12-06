import * as SessionService from "@bindings/service/sessionservice";
import type { Session, SessionTab } from "@bindings/store/models";
import { useConnections } from "@/stores/connections";
import { useExplorer } from "@/stores/explorer";
import { useSettings } from "@/stores/settings";
import { tabId, useTabs, type Tab, type TabKind } from "@/stores/tabs";
import { useWindows } from "@/features/windows/detach";

const SAVE_DEBOUNCE_MS = 500;
/** Pastas expandidas reabertas em paralelo, em lotes (não inunda o etcd). */
const EXPAND_BATCH = 8;

const toSaved = (t: Tab): SessionTab => ({ kind: t.kind, connId: t.connId, ref: t.ref ?? null, back: t.back ?? [], forward: t.forward ?? [] });
const fromSaved = (t: SessionTab): Tab => ({
  id: tabId(t.kind as TabKind, t.connId || undefined, t.ref ?? undefined),
  kind: t.kind as TabKind,
  connId: t.connId || undefined,
  ref: t.ref ?? undefined,
  back: t.back ?? [],
  forward: t.forward ?? [],
});

/** Estado atual para gravar (abas destacadas voltam como abas da principal). */
export function snapshot(): Session {
  const { tabs, activeId } = useTabs.getState();
  const all = [...tabs, ...useWindows.getState().detached.map((d) => d.tab)];
  const conns = useConnections.getState();
  const trees = useExplorer.getState().trees;
  const expanded: Record<string, string[]> = {};
  for (const id of conns.opened) {
    const list = Object.entries(trees[id]?.expanded ?? {}).filter(([, v]) => v).map(([k]) => k);
    if (list.length) expanded[id] = list;
  }
  return {
    tabs: all.map(toSaved),
    activeTab: tabs.findIndex((t) => t.id === activeId),
    activeConn: conns.activeId ?? "",
    connected: conns.opened,
    expanded,
  };
}

let restoring = false;
// troca de workspace em andamento: nada mais é gravado até a recarga (os
// avisos de desconexão da troca gravariam as abas no workspace novo)
let suspended = false;
let timer: ReturnType<typeof setTimeout> | undefined;
let last = "";

/**
 * Grava até 500 ms depois da primeira mudança, com o estado do momento. Não
 * reinicia a espera a cada mudança: com o etcd movimentado a árvore muda o
 * tempo todo e um debounce nunca chegaria a gravar.
 */
function schedule() {
  if (restoring || suspended || timer !== undefined) return;
  timer = setTimeout(() => {
    timer = undefined;
    const s = snapshot();
    const json = JSON.stringify(s);
    if (json === last) return;
    last = json;
    SessionService.Save(s).catch(() => {}); // auxiliar: falha não incomoda o usuário
  }, SAVE_DEBOUNCE_MS);
}

/**
 * Grava agora e suspende a gravação automática (antes de trocar de
 * workspace: a página vai recarregar). `resumeSession` volta a gravar se a
 * troca falhar ou for cancelada.
 */
export async function flushSession() {
  clearTimeout(timer);
  timer = undefined;
  if (!started || restoring) {
    suspended = true;
    return;
  }
  const s = snapshot();
  last = JSON.stringify(s);
  suspended = true;
  await SessionService.Save(s).catch(() => {});
}

/** Para de gravar sem gravar agora (a página vai recarregar por outro motivo). */
export function suspendSession() {
  clearTimeout(timer);
  timer = undefined;
  suspended = true;
}

/** Volta a gravar a sessão (a troca de workspace não aconteceu). */
export function resumeSession() {
  if (!suspended) return;
  suspended = false;
  schedule();
}

/** Reabre a última sessão (se ligado nas preferências) e passa a gravar as mudanças. */
let started = false;

export async function startSession() {
  // uma vez por janela (o StrictMode do desenvolvimento roda o efeito duas vezes)
  if (started) return;
  started = true;
  if (useSettings.getState().settings?.restoreSession) {
    restoring = true;
    try {
      await restore(await SessionService.Get());
    } catch {
      /* sessão ilegível: começa limpo */
    } finally {
      restoring = false;
    }
  }
  useTabs.subscribe(schedule);
  useWindows.subscribe(schedule);
  useConnections.subscribe((s, p) => (s.opened !== p.opened || s.activeId !== p.activeId) && schedule());
  useExplorer.subscribe((s, p) => s.trees !== p.trees && schedule());
  schedule();
}

async function restore(ss: Session) {
  const conns = useConnections.getState();
  const exists = (id?: string | null) => !id || conns.connections.some((c) => c.id === id);
  const saved = ss.tabs ?? [];
  const tabs = saved.filter((t) => exists(t.connId)).map(fromSaved);
  // sem duplicar (mesma aba duas vezes, ex.: destacada e reaberta)
  const unique = tabs.filter((t, i) => tabs.findIndex((x) => x.id === t.id) === i);
  const activeId = ss.activeTab >= 0 ? (saved[ss.activeTab] ? fromSaved(saved[ss.activeTab]).id : null) : null;
  if (unique.length) useTabs.getState().restore(unique, activeId);

  // reconecta uma a uma: senha pedida aparece uma de cada vez
  for (const id of (ss.connected ?? []).filter((x) => exists(x))) {
    const info = await useConnections.getState().connect(id, {}, false, { openTab: false }).catch(() => null);
    if (!info) continue;
    const prefixes = [...(ss.expanded?.[id] ?? [])].sort((a, b) => a.length - b.length);
    for (let i = 0; i < prefixes.length; i += EXPAND_BATCH) {
      await Promise.all(prefixes.slice(i, i + EXPAND_BATCH).map((p) => useExplorer.getState().expand(id, p).catch(() => {})));
    }
  }
  if (ss.activeConn && exists(ss.activeConn)) useConnections.getState().setActive(ss.activeConn);
  if (activeId && useTabs.getState().tabs.some((t) => t.id === activeId)) useTabs.getState().activate(activeId);
}
