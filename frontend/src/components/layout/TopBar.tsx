import { PanelBottom, PanelLeft, Search, Settings } from "lucide-react";
import { openSearch } from "@/features/search/open-search";
import { Button } from "@/components/ui/button";
import { useLayout } from "@/stores/layout";
import { useTabs } from "@/stores/tabs";
import { useT } from "@/stores/settings";
import { ConnectionSwitcher } from "@/features/connections/ConnectionSwitcher";
import { WorkspaceSwitcher } from "@/features/workspaces/WorkspaceSwitcher";

export function TopBar() {
  const t = useT();
  const { toggleSidebar, togglePanel } = useLayout();
  const open = useTabs((s) => s.open);
  return (
    <header className="flex h-11 shrink-0 items-center gap-2 border-b border-line bg-panel px-2 backdrop-blur-md">
      <Button variant="ghost" size="icon" onClick={toggleSidebar} title={t("topbar.toggleSidebar")} aria-label={t("topbar.toggleSidebar")}>
        <PanelLeft className="h-4 w-4" />
      </Button>
      <div className="flex items-center gap-2 pl-1">
        <Logo />
        <span className="text-sm font-semibold tracking-tight">{t("app.name")}</span>
      </div>
      <WorkspaceSwitcher />
      <div className="flex flex-1 justify-center">
        <ConnectionSwitcher />
      </div>
      <Button variant="ghost" size="icon" onClick={() => openSearch()} title={`${t("tabs.search")} (Ctrl+Shift+F)`} aria-label={t("tabs.search")}>
        <Search className="h-4 w-4" />
      </Button>
      <Button variant="ghost" size="icon" onClick={togglePanel} title={t("topbar.togglePanel")} aria-label={t("topbar.togglePanel")}>
        <PanelBottom className="h-4 w-4" />
      </Button>
      <Button variant="ghost" size="icon" onClick={() => open("settings")} title={t("topbar.settings")} aria-label={t("topbar.settings")}>
        <Settings className="h-4 w-4" />
      </Button>
    </header>
  );
}

/** Marca: árvore de chaves estilizada sobre o gradiente ciano. */
export function Logo({ size = 22 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden>
      <defs>
        <linearGradient id="logo-g" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor="var(--accent-from)" />
          <stop offset="0.5" stopColor="var(--accent-via)" />
          <stop offset="1" stopColor="var(--accent-2)" />
        </linearGradient>
      </defs>
      <rect x="1" y="1" width="22" height="22" rx="6" fill="url(#logo-g)" />
      <path d="M7 7h4M7 7v10M7 12h4M7 17h4" stroke="#fff" strokeWidth="1.8" strokeLinecap="round" fill="none" />
      <circle cx="14" cy="7" r="1.9" fill="#fff" />
      <circle cx="14" cy="12" r="1.9" fill="#fff" />
      <circle cx="14" cy="17" r="1.9" fill="#fff" />
    </svg>
  );
}
