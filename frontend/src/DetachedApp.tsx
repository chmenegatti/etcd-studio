import { useEffect, useState } from "react";
import { Events, Window } from "@wailsio/runtime";
import * as WindowService from "@bindings/service/windowservice";
import { PanelTopOpen } from "lucide-react";
import { Toaster } from "@/components/ui/toaster";
import { Button } from "@/components/ui/button";
import { EnvBadge } from "@/components/ui/env-badge";
import { StatusBar } from "@/components/layout/StatusBar";
import { TabBody } from "@/components/layout/Workspace";
import { Logo } from "@/components/layout/TopBar";
import { applyDocument } from "@/lib/theme";
import { resolveLocale } from "@/lib/i18n";
import { envColor } from "@/lib/env";
import { errorDetail, errorKey } from "@/lib/errors";
import { useShortcuts } from "@/hooks/useShortcuts";
import { useActivity } from "@/stores/activity";
import { useConnections } from "@/stores/connections";
import { useEditors } from "@/stores/editors";
import { listenSettingsChanges, t, useResolvedTheme, useSettings, useT } from "@/stores/settings";
import { useTabs } from "@/stores/tabs";
import { ConnectionEditor } from "@/features/connections/ConnectionEditor";
import { PasswordPrompt } from "@/features/connections/PasswordPrompt";
import { ConfirmDialog } from "@/features/connections/ConfirmDialog";
import { PromptDialog } from "@/features/connections/PromptDialog";
import { HostKeyDialog } from "@/features/connections/HostKeyDialog";
import { CreateKeyDialog } from "@/features/editor/CreateKeyDialog";
import { ChangePreviewDialog } from "@/features/batch/ChangePreviewDialog";
import { ImportDialog } from "@/features/transfer/ImportDialog";
import { FolderChangesDialog } from "@/features/history/FolderChangesDialog";
import { ExportProgress } from "@/features/transfer/ExportProgress";
import { CommandPalette } from "@/features/commands/CommandPalette";
import { listenCloseRequests, parseSpec, restoreSpecState, specJSON, tabOf, trackUnsaved, windowTitle } from "@/features/windows/detach";

/**
 * Janela destacada: mostra uma aba só. Abrir outra coisa (uma chave a partir
 * da pasta, por exemplo) abre na janela principal; fechar a aba fecha a janela.
 */
export function DetachedApp({ spec: raw, win }: { spec: string; win: string }) {
  const [spec] = useState(() => parseSpec(raw));
  const loaded = useSettings((s) => s.settings !== null);
  const animations = useSettings((s) => s.settings?.animations ?? true);
  const appearance = useSettings((s) => s.settings?.appearance);
  const locale = useSettings((s) => resolveLocale(s.settings?.language ?? "system", s.systemLanguage));
  const theme = useResolvedTheme();
  useShortcuts();

  useEffect(() => {
    if (!spec) return;
    const tab = tabOf(spec);
    useTabs.setState({
      tabs: [tab],
      activeId: tab.id,
      open: (kind, connId, ref) => void Events.Emit("window:open-tab", JSON.stringify({ kind, connId, ref })),
      // fechar a aba já perguntou sobre edições não salvas: fecha sem perguntar de novo
      close: () => void WindowService.ConfirmClose(win),
    });
    if (spec.connId) useConnections.getState().setActive(spec.connId);
    restoreSpecState(spec);
    void useSettings.getState().load();
    useConnections.getState().load().catch((err) => useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err)));
    const offs = [listenSettingsChanges(), trackUnsaved(win), listenCloseRequests(win)];
    return () => offs.forEach((off) => off());
  }, [spec, win]);

  useEffect(() => {
    if (appearance) applyDocument(theme, appearance, locale, animations);
  }, [theme, appearance, locale, animations]);

  const tab = useTabs((s) => s.tabs[0]);
  const conn = useConnections((s) => s.connections.find((c) => c.id === spec?.connId));
  // a pasta navegou: a principal guarda a aba atual (sessão, reabrir aba fechada)
  useEffect(() => {
    if (tab) void WindowService.UpdateTab(win, specJSON(tab)).catch(() => {});
  }, [tab, win]);
  useEffect(() => {
    if (spec && loaded) void Window.SetTitle(windowTitle({ ...spec, ref: tab?.ref }));
  }, [spec, tab?.ref, conn?.name, loaded]);

  if (!spec) return <div className="grid h-full place-items-center text-muted">{t("window.invalid")}</div>;
  if (!loaded || !tab) return null;
  return (
    <div
      className="flex h-full flex-col"
      style={conn?.environment ? { boxShadow: `inset 0 ${conn.environment === "prod" ? 3 : 2}px 0 ${envColor(conn.environment)}` } : undefined}
    >
      <DetachedBar win={win} />
      <div className="relative min-h-0 flex-1 overflow-auto">
        <TabBody tab={tab} />
      </div>
      <StatusBar />
      <Toaster />
      <ConnectionEditor />
      <PasswordPrompt />
      <ConfirmDialog />
      <PromptDialog />
      <CreateKeyDialog />
      <ChangePreviewDialog />
      <ImportDialog />
      <FolderChangesDialog />
      <ExportProgress />
      <HostKeyDialog />
      <CommandPalette />
    </div>
  );
}

function DetachedBar({ win }: { win: string }) {
  const t = useT();
  const tab = useTabs((s) => s.tabs[0]);
  const conn = useConnections((s) => s.connections.find((c) => c.id === tab?.connId));
  const dirty = useEditors((s) => (tab ? !!s.dirty[tab.id] : false));
  const reattach = async () => {
    if (dirty) {
      useActivity.getState().notify("info", t("window.reattachDirty"));
      return;
    }
    // a aba volta como está agora (a pasta pode ter navegado)
    try {
      await WindowService.Reattach(win, specJSON(tab));
    } catch (err) {
      useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
    }
  };
  return (
    <header className="flex h-10 shrink-0 items-center gap-2 border-b border-line bg-panel px-3 backdrop-blur-md">
      <Logo size={18} />
      <span className="min-w-0 truncate text-sm font-medium">{windowTitle({ kind: tab.kind, connId: tab.connId, ref: tab.ref }).replace(/ — ETCD Studio$/, "")}</span>
      {conn && <EnvBadge env={conn.environment} />}
      <div className="flex-1" />
      <Button size="sm" variant="ghost" onClick={() => void reattach()} title={t("window.reattach")}>
        <PanelTopOpen className="h-3.5 w-3.5" />
        {t("window.reattach")}
      </Button>
    </header>
  );
}
