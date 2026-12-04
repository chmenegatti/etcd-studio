import { useMemo, useState } from "react";
import { AlertTriangle, ChevronDown, Database, FolderPlus, Lock, MoreHorizontal, Network, Pencil, Plus, Search, Star, Trash2, Upload, Download } from "lucide-react";
import { useShallow } from "zustand/react/shallow";
import type { Connection } from "@bindings/domain/models";
import { Button } from "@/components/ui/button";
import { ContextMenu, DropdownMenu } from "@/components/ui/menu";
import { EnvBadge } from "@/components/ui/env-badge";
import { StatusDot } from "@/components/ui/status-dot";
import { Skeleton } from "@/components/ui/skeleton";
import { envColor } from "@/lib/env";
import { cn } from "@/lib/utils";
import { connState, useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useT } from "@/stores/settings";
import { useMonitor } from "@/stores/monitor";
import { useTabs } from "@/stores/tabs";
import { alertText } from "@/features/monitor/alerts";
import { connectionMenu, exportProfiles, importProfiles, newGroup, removeEmptyGroup, renameGroup } from "./actions";
import { menuIcons } from "./icons";

/** Conexões na barra lateral: favoritas, grupos e sem grupo. */
export function ConnectionList() {
  const t = useT();
  // Seletor raso: eventos de saúde (a cada 5 s por conexão) não re-renderizam a lista inteira.
  const { loaded, connections, groups } = useConnections(useShallow((s) => ({ loaded: s.loaded, connections: s.connections, groups: s.groups })));
  const openEditor = useDialogs((s) => s.openEditor);
  const [filter, setFilter] = useState("");
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});

  const visible = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return connections;
    return connections.filter((c) =>
      [c.name, c.group, c.environment, ...(c.endpoints ?? [])].some((v) => v?.toLowerCase().includes(q)),
    );
  }, [connections, filter]);

  const sections = useMemo(() => {
    const out: { key: string; title: string; group?: string; items: Connection[] }[] = [];
    const favs = visible.filter((c) => c.favorite);
    if (favs.length) out.push({ key: "__fav", title: t("sidebar.favorites"), items: favs });
    for (const g of groups) out.push({ key: `g:${g}`, title: g, group: g, items: visible.filter((c) => c.group === g) });
    const loose = visible.filter((c) => !c.group);
    if (loose.length || out.length === 0) out.push({ key: "__none", title: groups.length ? t("sidebar.ungrouped") : t("sidebar.connections"), items: loose });
    return out;
  }, [visible, groups, t]);

  return (
    <aside className="flex h-full flex-col">
      <div className="flex h-9 shrink-0 items-center gap-1 pr-1.5 pl-3">
        <span className="flex-1 text-2xs font-semibold tracking-wider text-faint uppercase">{t("sidebar.connections")}</span>
        <Button variant="ghost" size="icon" title={t("conn.new")} aria-label={t("conn.new")} onClick={() => openEditor(null)}>
          <Plus className="h-4 w-4" />
        </Button>
        <DropdownMenu
          trigger={
            <Button variant="ghost" size="icon" aria-label={t("sidebar.more")} title={t("sidebar.more")}>
              <MoreHorizontal className="h-4 w-4" />
            </Button>
          }
          items={[
            { label: t("conn.new"), icon: <Plus className="h-3.5 w-3.5" />, onSelect: () => openEditor(null) },
            { label: t("group.new"), icon: <FolderPlus className="h-3.5 w-3.5" />, onSelect: newGroup },
            { label: t("conn.importProfiles"), icon: <Upload className="h-3.5 w-3.5" />, separatorBefore: true, onSelect: () => void importProfiles() },
            { label: t("conn.exportProfiles"), icon: <Download className="h-3.5 w-3.5" />, disabled: connections.length === 0, onSelect: () => void exportProfiles() },
          ]}
        />
      </div>

      {connections.length > 0 && (
        <div className="px-2 pb-2">
          <div className="relative">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-faint" />
            <input
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              placeholder={t("sidebar.filter")}
              aria-label={t("sidebar.filter")}
              className="h-7 w-full rounded-lg border border-line bg-bg/60 pr-2 pl-8 text-xs text-fg placeholder:text-faint focus:border-accent-2 focus:outline-none"
            />
          </div>
        </div>
      )}

      <div className="min-h-0 flex-1 overflow-auto pb-2">
        {!loaded ? (
          <div className="flex flex-col gap-2 px-3">
            <Skeleton className="h-7" />
            <Skeleton className="h-7" />
            <Skeleton className="h-7 w-2/3" />
          </div>
        ) : connections.length === 0 ? (
          <Empty onCreate={() => openEditor(null)} />
        ) : (
          sections.map((sec) => {
            const isCollapsed = collapsed[sec.key];
            const header = (
              <button
                onClick={() => setCollapsed((s) => ({ ...s, [sec.key]: !isCollapsed }))}
                className="group flex w-full items-center gap-1 px-2 py-1 text-2xs font-semibold tracking-wide text-faint uppercase hover:text-muted"
              >
                <ChevronDown className={cn("h-3 w-3 transition-ui", isCollapsed && "-rotate-90")} />
                {sec.key === "__fav" && <Star className="h-3 w-3 fill-warning text-warning" />}
                <span className="truncate">{sec.title}</span>
                <span className="ml-auto font-normal">{sec.items.length}</span>
              </button>
            );
            return (
              <div key={sec.key} className="mb-1">
                {sec.group ? (
                  <ContextMenu
                    items={[
                      { label: t("group.rename"), icon: <Pencil className="h-3.5 w-3.5" />, onSelect: () => renameGroup(sec.group!) },
                      { label: t("group.remove"), icon: <Trash2 className="h-3.5 w-3.5" />, disabled: sec.items.length > 0, onSelect: () => void removeEmptyGroup(sec.group!) },
                    ]}
                  >
                    {header}
                  </ContextMenu>
                ) : (
                  header
                )}
                {!isCollapsed && (
                  <ul>
                    {sec.items.map((c) => (
                      <Item key={`${sec.key}:${c.id}`} c={c} />
                    ))}
                    {sec.items.length === 0 && <li className="px-7 py-1 text-xs text-faint">{t("sidebar.groupEmpty")}</li>}
                  </ul>
                )}
              </div>
            );
          })
        )}
      </div>
    </aside>
  );
}

function Item({ c }: { c: Connection }) {
  const t = useT();
  const status = useConnections((s) => s.statuses[c.id]);
  const activeId = useConnections((s) => s.activeId);
  const setActive = useConnections((s) => s.setActive);
  const connect = useConnections((s) => s.connect);
  const state = connState(status);
  const active = activeId === c.id;
  return (
    <ContextMenu items={connectionMenu(c, menuIcons)}>
      <li
        role="button"
        tabIndex={0}
        aria-current={active}
        onClick={() => setActive(c.id)}
        onDoubleClick={() => void connect(c.id).catch(() => {})}
        onKeyDown={(e) => e.key === "Enter" && void connect(c.id).catch(() => {})}
        className={cn(
          "relative mx-1.5 flex h-8 cursor-default items-center gap-2 rounded-lg px-2.5 transition-ui",
          active ? "bg-surface-hover text-fg" : "text-muted hover:bg-surface/70 hover:text-fg",
        )}
        title={(c.endpoints ?? []).join(", ")}
      >
        {active && <span className="absolute top-1.5 bottom-1.5 left-0 w-0.5 rounded-full" style={{ background: c.environment ? envColor(c.environment) : "var(--accent)" }} />}
        <StatusDot state={state} label={t(`state.${state}`)} />
        <span className="min-w-0 flex-1 truncate">{c.name}</span>
        <AlertBadge connId={c.id} />
        {c.ssh?.enabled && <Network className="h-3 w-3 shrink-0 text-faint" aria-label={t("tunnel.label")} />}
        {c.readOnly && <Lock className="h-3 w-3 shrink-0 text-faint" aria-label={t("conn.readOnly")} />}
        <EnvBadge env={c.environment} />
      </li>
    </ContextMenu>
  );
}

function Empty({ onCreate }: { onCreate: () => void }) {
  const t = useT();
  return (
    <div className="flex flex-col items-center gap-3 px-6 pt-16 text-center">
      <div className="grid h-12 w-12 place-items-center rounded-full border border-accent-2/60 text-accent-2-light">
        <Database className="h-5 w-5" />
      </div>
      <p className="text-muted">{t("sidebar.empty")}</p>
      <Button variant="selected" size="sm" onClick={onCreate}>
        <Plus className="h-3.5 w-3.5" />
        {t("conn.new")}
      </Button>
    </div>
  );
}

/** Selo de alertas do monitoramento (grave: vermelho; aviso: amarelo). Clica: abre o painel. */
function AlertBadge({ connId }: { connId: string }) {
  const t = useT();
  const alerts = useMonitor((s) => s.alerts[connId]);
  if (!alerts?.length) return null;
  const danger = alerts.some((a) => a.severity === "danger");
  return (
    <button
      type="button"
      data-alert-badge={connId}
      className={cn("inline-flex shrink-0 items-center gap-0.5 rounded px-1 text-2xs", danger ? "text-danger" : "text-warning")}
      title={alerts.map(alertText).join("\n")}
      aria-label={t("monitor.badge", { n: alerts.length })}
      onClick={(e) => {
        e.stopPropagation();
        useTabs.getState().open("monitor", connId);
      }}
    >
      <AlertTriangle className="h-3 w-3" />
      {alerts.length}
    </button>
  );
}
