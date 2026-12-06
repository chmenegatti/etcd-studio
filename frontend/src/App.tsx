import { useEffect } from "react";
import { AppShell } from "@/components/layout/AppShell";
import { Toaster } from "@/components/ui/toaster";
import { Skeleton } from "@/components/ui/skeleton";
import { listenSettingsChanges, t, useSettings, useResolvedTheme } from "@/stores/settings";
import { applyDocument } from "@/lib/theme";
import { resolveLocale } from "@/lib/i18n";
import { useShortcuts } from "@/hooks/useShortcuts";
import { useConnections } from "@/stores/connections";
import { listenMonitorAlerts, useMonitor } from "@/stores/monitor";
import { useActivity } from "@/stores/activity";
import { errorDetail } from "@/lib/errors";
import { ConnectionEditor } from "@/features/connections/ConnectionEditor";
import { PasswordPrompt } from "@/features/connections/PasswordPrompt";
import { ConfirmDialog } from "@/features/connections/ConfirmDialog";
import { CreateKeyDialog } from "@/features/editor/CreateKeyDialog";
import { ChangePreviewDialog } from "@/features/batch/ChangePreviewDialog";
import { ImportDialog } from "@/features/transfer/ImportDialog";
import { FolderChangesDialog } from "@/features/history/FolderChangesDialog";
import { ExportProgress } from "@/features/transfer/ExportProgress";
import { PromptDialog } from "@/features/connections/PromptDialog";
import { HostKeyDialog } from "@/features/connections/HostKeyDialog";
import { CommandPalette } from "@/features/commands/CommandPalette";
import { listenCloseRequests, listenDetachedWindows, trackUnsaved } from "@/features/windows/detach";
import { startSession } from "@/features/session/session";
import { MoveConnectionDialog, WorkspacesDialog } from "@/features/workspaces/WorkspacesDialog";
import { listenWorkspaceChanges } from "@/features/workspaces/switch";
import { listenAutomations } from "@/features/automations/events";
import { listenUpdates } from "@/stores/updates";
import { ApplyTemplateDialog } from "@/features/templates/ApplyTemplateDialog";
import { KeyDocDialog } from "@/features/keydocs/KeyDocPanel";

export function App() {
  const loaded = useSettings((s) => s.settings !== null);
  const load = useSettings((s) => s.load);
  const animations = useSettings((s) => s.settings?.animations ?? true);
  const locale = useSettings((s) => resolveLocale(s.settings?.language ?? "system", s.systemLanguage));
  const theme = useResolvedTheme();
  const appearance = useSettings((s) => s.settings?.appearance);
  useShortcuts();

  const loadConnections = useConnections((s) => s.load);
  useEffect(() => {
    const settings = load().catch(() => useSettings.setState({ settings: null }));
    const conns = loadConnections().catch((err) => {
      // Ex.: connections.json corrompido. O arquivo não é sobrescrito; o usuário precisa saber.
      useConnections.setState({ loaded: true });
      useActivity.getState().notify("error", t("conn.loadFailed"), errorDetail(err));
    });
    // a sessão precisa das preferências (reabrir ou não) e das conexões (as que ainda existem)
    void Promise.all([settings, conns]).then(() => startSession());
    void useMonitor.getState().load().catch(() => {});
    const offs = [listenDetachedWindows(), listenSettingsChanges(), trackUnsaved("main"), listenCloseRequests("main"), listenMonitorAlerts(), listenWorkspaceChanges(), listenAutomations(), listenUpdates()];
    return () => offs.forEach((off) => off());
  }, [load, loadConnections]);

  useEffect(() => {
    if (appearance) applyDocument(theme, appearance, locale, animations);
  }, [theme, appearance, locale, animations]);

  if (!loaded) return <BootSkeleton />;
  return (
    <>
      <AppShell />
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
      <WorkspacesDialog />
      <MoveConnectionDialog />
      <ApplyTemplateDialog />
      <KeyDocDialog />
    </>
  );
}

/** Esqueleto enquanto as preferências carregam (evita piscar o layout). */
function BootSkeleton() {
  return (
    <div className="flex h-full flex-col gap-2 p-2">
      <Skeleton className="h-9" />
      <div className="flex flex-1 gap-2">
        <Skeleton className="w-64" />
        <Skeleton className="flex-1" />
      </div>
    </div>
  );
}
