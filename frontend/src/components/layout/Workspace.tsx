import { Activity, BookText, Bot, Share2, Database, LayoutTemplate, SquareTerminal, File, FileCheck2, ServerCog, Folder, GitCompare, Home, PanelTopOpen, RotateCcw, Search, Settings, X, XCircle } from "lucide-react";
import { ContextMenu, type MenuItem } from "@/components/ui/menu";
import { canDetach, detachTab } from "@/features/windows/detach";
import { t as tr } from "@/stores/settings";
import { useTabs, type Tab, type TabKind } from "@/stores/tabs";
import { breadcrumb, displayOf } from "@/lib/keys";
import { KeyEditor } from "@/features/editor/KeyEditor";
import { useEditors } from "@/stores/editors";
import { requestCloseTab } from "@/features/editor/close-tab";
import { SearchTab } from "@/features/search/SearchTab";
import { DiffTab } from "@/features/envdiff/DiffTab";
import { DirView } from "@/features/explorer/DirView";
import { useT } from "@/stores/settings";
import { cn } from "@/lib/utils";
import { ErrorBoundary } from "@/components/ErrorBoundary";
import { WelcomeTab } from "@/features/welcome/WelcomeTab";
import { SettingsTab } from "@/features/settings/SettingsTab";
import { ConnectionOverview } from "@/features/connections/ConnectionOverview";
import { ClusterAdmin } from "@/features/admin/ClusterAdmin";
import { MonitorTab } from "@/features/monitor/MonitorTab";
import { TerminalTab } from "@/features/terminal/TerminalTab";
import { SchemasTab } from "@/features/schemas/SchemasTab";
import { TemplatesTab } from "@/features/templates/TemplatesTab";
import { AutomationsTab } from "@/features/automations/AutomationsTab";
import { DepsTab } from "@/features/deps/DepsTab";
import { DocsTab } from "@/features/keydocs/DocsTab";
import { useConnections } from "@/stores/connections";
import { EnvBadge } from "@/components/ui/env-badge";
import type { MessageKey } from "@/lib/i18n";

const meta: Record<TabKind, { icon: typeof Home; title: MessageKey }> = {
  welcome: { icon: Home, title: "tabs.welcome" },
  settings: { icon: Settings, title: "tabs.settings" },
  connection: { icon: Database, title: "tabs.connection" },
  key: { icon: File, title: "tabs.key" },
  dir: { icon: Folder, title: "tree.root" },
  search: { icon: Search, title: "tabs.search" },
  diff: { icon: GitCompare, title: "tabs.diff" },
  cluster: { icon: ServerCog, title: "tabs.cluster" },
  monitor: { icon: Activity, title: "tabs.monitor" },
  terminal: { icon: SquareTerminal, title: "tabs.terminal" },
  schemas: { icon: FileCheck2, title: "tabs.schemas" },
  templates: { icon: LayoutTemplate, title: "tabs.templates" },
  docs: { icon: BookText, title: "tabs.docs" },
  automations: { icon: Bot, title: "tabs.automations" },
  deps: { icon: Share2, title: "tabs.deps" },
};

/** Título da aba: conexão, último segmento da chave ou da pasta. */
function tabTitle(tab: Tab, connName: string | undefined, fallback: string, sep?: string): string {
  if (tab.kind === "connection") return connName ?? fallback;
  if (tab.kind === "cluster" || tab.kind === "monitor" || tab.kind === "terminal" || tab.kind === "docs" || tab.kind === "deps") return connName ? `${fallback} · ${connName}` : fallback;
  if ((tab.kind === "key" || tab.kind === "dir") && tab.ref !== undefined) {
    if (tab.ref === "") return fallback;
    const segs = breadcrumb(tab.ref, sep ?? "/");
    return segs[segs.length - 1]?.label || fallback;
  }
  return fallback;
}

const ico = "h-3.5 w-3.5";
/** Menu de contexto da aba (as mesmas ações estão na Command Palette). */
function tabMenu(tab: Tab): MenuItem[] {
  const st = useTabs.getState();
  return [
    { label: tr("tabs.close"), icon: <X className={ico} />, shortcut: "Ctrl+W", onSelect: () => requestCloseTab(tab.id) },
    { label: tr("cmd.closeOthers"), icon: <XCircle className={ico} />, disabled: st.tabs.length < 2, onSelect: () => st.tabs.filter((x) => x.id !== tab.id).forEach((x) => requestCloseTab(x.id)) },
    { label: tr("cmd.closeAll"), icon: <XCircle className={ico} />, onSelect: () => st.tabs.forEach((x) => requestCloseTab(x.id)) },
    { label: tr("cmd.reopenTab"), icon: <RotateCcw className={ico} />, disabled: st.closed.length === 0, onSelect: () => st.reopenClosed() },
    { label: tr("cmd.detachTab"), icon: <PanelTopOpen className={ico} />, separatorBefore: true, disabled: !canDetach(tab), onSelect: () => void detachTab(tab) },
  ];
}

/** Área central: barra de abas + conteúdo da aba ativa. */
export function Workspace() {
  const t = useT();
  const { tabs, activeId, activate, open } = useTabs();
  const active = tabs.find((x) => x.id === activeId);
  const connections = useConnections((s) => s.connections);
  const setActiveConn = useConnections((s) => s.setActive);
  const dirty = useEditors((s) => s.dirty);
  const closeTab = (tab: Tab) => requestCloseTab(tab.id);
  const keyTabs = tabs.filter((x) => x.kind === "key" && x.connId && x.ref !== undefined);
  return (
    <main className="flex h-full flex-col">
      <div role="tablist" className="flex h-9 shrink-0 items-end gap-0.5 overflow-x-auto border-b border-line bg-bg/40 px-1.5">
        {tabs.map((tab) => {
          const { icon: Icon, title } = meta[tab.kind];
          const selected = tab.id === activeId;
          return (
            <ContextMenu key={tab.id} items={tabMenu(tab)}>
            <div
              role="tab"
              aria-selected={selected}
              tabIndex={0}
              onClick={() => {
                activate(tab.id);
                if (tab.connId) setActiveConn(tab.connId);
              }}
              onKeyDown={(e) => e.key === "Enter" && activate(tab.id)}
              onAuxClick={(e) => e.button === 1 && closeTab(tab)}
              className={cn(
                "group flex h-8 cursor-pointer items-center gap-2 rounded-t-lg border border-b-0 px-3 transition-ui",
                selected
                  ? "border-line bg-surface text-fg shadow-[inset_0_2px_0_var(--accent)]"
                  : "border-transparent text-muted hover:bg-surface/50 hover:text-fg",
              )}
            >
              <Icon className={cn("h-3.5 w-3.5", selected ? "text-accent" : "text-faint")} />
              <span className="max-w-48 truncate" title={tab.ref !== undefined ? displayOf(tab.ref) : undefined}>
                {tabTitle(tab, connections.find((c) => c.id === tab.connId)?.name, t(title), connections.find((c) => c.id === tab.connId)?.separator)}
              </span>
              {dirty[tab.id] && <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-warning" title={t("editor.unsaved")} aria-label={t("editor.unsaved")} />}
              {tab.connId && <EnvBadge env={connections.find((c) => c.id === tab.connId)?.environment ?? ""} />}
              <button
                aria-label={t("tabs.close")}
                onClick={(e) => {
                  e.stopPropagation();
                  closeTab(tab);
                }}
                className={cn(
                  "rounded p-0.5 text-faint group-hover:opacity-100 hover:bg-surface-hover hover:text-fg",
                  selected ? "opacity-100" : "opacity-0",
                )}
              >
                <X className="h-3 w-3" />
              </button>
            </div>
            </ContextMenu>
          );
        })}
      </div>
      <div className="relative min-h-0 flex-1 overflow-auto">
        {/* Abas de chave ficam montadas (escondidas) para não perder edição nem o desfazer ao trocar de aba. */}
        {keyTabs.map((k) => (
          <div key={k.id} className={cn("absolute inset-0", k.id !== activeId && "hidden")}>
            <ErrorBoundary source="key">
              <KeyEditor tabId={k.id} connId={k.connId!} keyId={k.ref!} />
            </ErrorBoundary>
          </div>
        ))}
        {active?.kind === "key" ? null : active ? (
          <TabBody key={active.id} tab={active} />
        ) : (
          <div className="grid h-full place-items-center">
            <button onClick={() => open("welcome")} className="text-muted hover:text-accent">
              {t("tabs.welcome")}
            </button>
          </div>
        )}
      </div>
    </main>
  );
}

/** Conteúdo de uma aba (também usado na janela destacada). */
export function TabBody({ tab }: { tab: Tab }) {
  return (
    <ErrorBoundary source={tab.kind}>
      {tab.kind === "welcome" && <WelcomeTab />}
      {tab.kind === "settings" && <SettingsTab />}
      {tab.kind === "search" && <SearchTab />}
      {tab.kind === "diff" && <DiffTab />}
      {tab.kind === "connection" && tab.connId && <ConnectionOverview connId={tab.connId} />}
      {tab.kind === "cluster" && tab.connId && <ClusterAdmin connId={tab.connId} />}
      {tab.kind === "monitor" && tab.connId && <MonitorTab connId={tab.connId} />}
      {tab.kind === "terminal" && tab.connId && <TerminalTab connId={tab.connId} />}
      {tab.kind === "schemas" && <SchemasTab />}
      {tab.kind === "templates" && <TemplatesTab />}
      {tab.kind === "docs" && tab.connId && <DocsTab connId={tab.connId} />}
      {tab.kind === "automations" && <AutomationsTab />}
      {tab.kind === "deps" && tab.connId && <DepsTab key={tab.id} connId={tab.connId} prefixId={tab.ref} />}
      {tab.kind === "key" && tab.connId && tab.ref !== undefined && <KeyEditor tabId={tab.id} connId={tab.connId} keyId={tab.ref} />}
      {tab.kind === "dir" && tab.connId && tab.ref !== undefined && <DirView tabId={tab.id} connId={tab.connId} prefixId={tab.ref} />}
    </ErrorBoundary>
  );
}
