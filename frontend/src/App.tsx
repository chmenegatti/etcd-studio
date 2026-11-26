import { useEffect } from "react";
import { AppShell } from "@/components/layout/AppShell";
import { Toaster } from "@/components/ui/toaster";
import { Skeleton } from "@/components/ui/skeleton";
import { t, useSettings, useResolvedTheme } from "@/stores/settings";
import { applyDocument } from "@/lib/theme";
import { resolveLocale } from "@/lib/i18n";
import { useShortcuts } from "@/hooks/useShortcuts";
import { useConnections } from "@/stores/connections";
import { useActivity } from "@/stores/activity";
import { errorDetail } from "@/lib/errors";
import { ConnectionEditor } from "@/features/connections/ConnectionEditor";
import { PasswordPrompt } from "@/features/connections/PasswordPrompt";
import { ConfirmDialog } from "@/features/connections/ConfirmDialog";
import { CreateKeyDialog } from "@/features/editor/CreateKeyDialog";
import { ChangePreviewDialog } from "@/features/batch/ChangePreviewDialog";
import { ImportDialog } from "@/features/transfer/ImportDialog";
import { ExportProgress } from "@/features/transfer/ExportProgress";
import { PromptDialog } from "@/features/connections/PromptDialog";
import { HostKeyDialog } from "@/features/connections/HostKeyDialog";

export function App() {
  const loaded = useSettings((s) => s.settings !== null);
  const load = useSettings((s) => s.load);
  const animations = useSettings((s) => s.settings?.animations ?? true);
  const locale = useSettings((s) => resolveLocale(s.settings?.language ?? "system", s.systemLanguage));
  const theme = useResolvedTheme();
  useShortcuts();

  const loadConnections = useConnections((s) => s.load);
  useEffect(() => {
    load().catch(() => useSettings.setState({ settings: null }));
    loadConnections().catch((err) => {
      // Ex.: connections.json corrompido. O arquivo não é sobrescrito; o usuário precisa saber.
      useConnections.setState({ loaded: true });
      useActivity.getState().notify("error", t("conn.loadFailed"), errorDetail(err));
    });
  }, [load, loadConnections]);

  useEffect(() => applyDocument(theme, locale, animations), [theme, locale, animations]);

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
      <ExportProgress />
      <HostKeyDialog />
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
