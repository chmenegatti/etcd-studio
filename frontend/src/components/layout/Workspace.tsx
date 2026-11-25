import { Home, Settings, X } from "lucide-react";
import { useTabs, type TabKind } from "@/stores/tabs";
import { useT } from "@/stores/settings";
import { cn } from "@/lib/utils";
import { ErrorBoundary } from "@/components/ErrorBoundary";
import { WelcomeTab } from "@/features/welcome/WelcomeTab";
import { SettingsTab } from "@/features/settings/SettingsTab";
import type { MessageKey } from "@/lib/i18n";

const meta: Record<TabKind, { icon: typeof Home; title: MessageKey }> = {
  welcome: { icon: Home, title: "tabs.welcome" },
  settings: { icon: Settings, title: "tabs.settings" },
};

/** Área central: barra de abas + conteúdo da aba ativa. */
export function Workspace() {
  const t = useT();
  const { tabs, activeId, activate, close, open } = useTabs();
  const active = tabs.find((x) => x.id === activeId);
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
              onClick={() => activate(tab.id)}
              onKeyDown={(e) => e.key === "Enter" && activate(tab.id)}
              onAuxClick={(e) => e.button === 1 && close(tab.id)}
              className={cn(
                "group flex h-8 cursor-pointer items-center gap-2 rounded-t-lg border border-b-0 px-3 transition-ui",
                selected
                  ? "border-line bg-surface text-fg shadow-[inset_0_2px_0_var(--accent)]"
                  : "border-transparent text-muted hover:bg-surface/50 hover:text-fg",
              )}
            >
              <Icon className={cn("h-3.5 w-3.5", selected ? "text-accent" : "text-faint")} />
              <span>{t(title)}</span>
              <button
                aria-label={t("tabs.close")}
                onClick={(e) => {
                  e.stopPropagation();
                  close(tab.id);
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
      <div className="min-h-0 flex-1 overflow-auto">
        {active ? (
          <ErrorBoundary key={active.id} source={active.kind}>
            {active.kind === "welcome" && <WelcomeTab />}
            {active.kind === "settings" && <SettingsTab />}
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
