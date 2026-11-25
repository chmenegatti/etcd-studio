import { useEffect } from "react";
import { AppShell } from "@/components/layout/AppShell";
import { Toaster } from "@/components/ui/toaster";
import { Skeleton } from "@/components/ui/skeleton";
import { useSettings, useResolvedTheme } from "@/stores/settings";
import { applyDocument } from "@/lib/theme";
import { resolveLocale } from "@/lib/i18n";
import { useShortcuts } from "@/hooks/useShortcuts";

export function App() {
  const loaded = useSettings((s) => s.settings !== null);
  const load = useSettings((s) => s.load);
  const animations = useSettings((s) => s.settings?.animations ?? true);
  const locale = useSettings((s) => resolveLocale(s.settings?.language ?? "system", s.systemLanguage));
  const theme = useResolvedTheme();
  useShortcuts();

  useEffect(() => {
    load().catch(() => useSettings.setState({ settings: null }));
  }, [load]);

  useEffect(() => applyDocument(theme, locale, animations), [theme, locale, animations]);

  if (!loaded) return <BootSkeleton />;
  return (
    <>
      <AppShell />
      <Toaster />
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
