import { Database, File, Folder, Home, Settings, X } from "lucide-react";
import { useTabs, type Tab, type TabKind } from "@/stores/tabs";
import { breadcrumb, displayOf } from "@/lib/keys";
import { KeyEditor } from "@/features/editor/KeyEditor";
import { useEditors } from "@/stores/editors";
import { useDialogs } from "@/stores/dialogs";
import { DirView } from "@/features/explorer/DirView";
import { useT } from "@/stores/settings";
import { cn } from "@/lib/utils";
import { ErrorBoundary } from "@/components/ErrorBoundary";
import { WelcomeTab } from "@/features/welcome/WelcomeTab";
import { SettingsTab } from "@/features/settings/SettingsTab";
import { ConnectionOverview } from "@/features/connections/ConnectionOverview";
import { useConnections } from "@/stores/connections";
import { EnvBadge } from "@/components/ui/env-badge";
import type { MessageKey } from "@/lib/i18n";

const meta: Record<TabKind, { icon: typeof Home; title: MessageKey }> = {
  welcome: { icon: Home, title: "tabs.welcome" },
  settings: { icon: Settings, title: "tabs.settings" },
  connection: { icon: Database, title: "tabs.connection" },
  key: { icon: File, title: "tabs.key" },
  dir: { icon: Folder, title: "tree.root" },
};

/** Título da aba: conexão, último segmento da chave ou da pasta. */
function tabTitle(tab: Tab, connName: string | undefined, fallback: string, sep?: string): string {
  if (tab.kind === "connection") return connName ?? fallback;
  if ((tab.kind === "key" || tab.kind === "dir") && tab.ref !== undefined) {
    if (tab.ref === "") return fallback;
    const segs = breadcrumb(tab.ref, sep ?? "/");
    return segs[segs.length - 1]?.label || fallback;
  }
  return fallback;
}

/** Área central: barra de abas + conteúdo da aba ativa. */
export function Workspace() {
  const t = useT();
  const { tabs, activeId, activate, close, open } = useTabs();
  const active = tabs.find((x) => x.id === activeId);
  const connections = useConnections((s) => s.connections);
  const setActiveConn = useConnections((s) => s.setActive);
  const dirty = useEditors((s) => s.dirty);
  // Fechar aba com alteração não salva pede confirmação.
  const closeTab = (tab: Tab) => {
    if (!dirty[tab.id]) return close(tab.id);
    useDialogs.getState().askConfirm({
      title: t("editor.closeDirtyTitle"),
      message: t("editor.closeDirtyMessage", { key: tab.ref !== undefined ? displayOf(tab.ref) : "" }),
      confirmLabel: t("editor.closeDirtyConfirm"),
      danger: true,
      onConfirm: () => {
        useEditors.getState().setDirty(tab.id, false);
        close(tab.id);
      },
    });
  };
  const keyTabs = tabs.filter((x) => x.kind === "key" && x.connId && x.ref !== undefined);
  return (
    <main className="flex h-full flex-col">
      <div role="tablist" className="flex h-9 shrink-0 items-end gap-0.5 overflow-x-auto border-b border-line bg-bg/40 px-1.5">
        {tabs.map((tab) => {
          const { icon: Icon, title } = meta[tab.kind];
          const selected = tab.id === activeId;
          return (
            <div
              key={tab.id}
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
          <ErrorBoundary key={active.id} source={active.kind}>
            {active.kind === "welcome" && <WelcomeTab />}
            {active.kind === "settings" && <SettingsTab />}
            {active.kind === "connection" && active.connId && <ConnectionOverview connId={active.connId} />}
            {active.kind === "dir" && active.connId && active.ref !== undefined && (
              <DirView tabId={active.id} connId={active.connId} prefixId={active.ref} />
            )}
          </ErrorBoundary>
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
