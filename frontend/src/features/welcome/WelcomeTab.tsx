import { Clock, Plug, Plus, Settings, Upload, WifiOff } from "lucide-react";
import { Card } from "@/components/ui/card";
import { Kbd } from "@/components/ui/kbd";
import { EnvBadge } from "@/components/ui/env-badge";
import { StatusDot } from "@/components/ui/status-dot";
import { Logo } from "@/components/layout/TopBar";
import { relativeTime } from "@/lib/format";
import { useTabs } from "@/stores/tabs";
import { connState, useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { currentLocale, useSettings, useT } from "@/stores/settings";
import { commandDefs, keysOf } from "@/features/commands/commands";
import { importProfiles } from "@/features/connections/actions";

export function WelcomeTab() {
  const t = useT();
  const keybindings = useSettings((s) => s.settings?.keybindings);
  const open = useTabs((s) => s.open);
  const openEditor = useDialogs((s) => s.openEditor);
  const { connections, statuses, connect } = useConnections();
  const recents = [...connections].filter((c) => c.lastUsedAt).sort((a, b) => b.lastUsedAt - a.lastUsedAt).slice(0, 6);
  const locale = currentLocale();

  return (
    <div className="mx-auto flex max-w-4xl flex-col gap-6 px-8 py-12">
      <div className="flex items-center gap-4">
        <Logo size={52} />
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">{t("welcome.title")}</h1>
          <p className="mt-1 text-muted">{t("welcome.subtitle")}</p>
        </div>
      </div>

      <div className="grid gap-3 md:grid-cols-3">
        <Action icon={<Plus className="h-4 w-4" />} title={t("welcome.newConnection")} hint={t("welcome.newConnectionHint")} onClick={() => openEditor(null)} primary />
        <Action icon={<Upload className="h-4 w-4" />} title={t("welcome.import")} hint={t("welcome.importHint")} onClick={() => void importProfiles()} />
        <Action icon={<Settings className="h-4 w-4" />} title={t("welcome.openSettings")} hint={t("welcome.settingsHint")} onClick={() => open("settings")} />
      </div>

      <div className="grid gap-4 md:grid-cols-[3fr_2fr]">
        <Card className="p-5">
          <h2 className="mb-3 flex items-center gap-2 text-sm font-semibold">
            <Clock className="h-4 w-4 text-accent" />
            {t("welcome.recents")}
          </h2>
          {recents.length === 0 ? (
            <p className="text-muted">{t("welcome.noRecents")}</p>
          ) : (
            <ul className="flex flex-col gap-1">
              {recents.map((c) => {
                const st = connState(statuses[c.id]);
                return (
                  <li key={c.id}>
                    <button onClick={() => void connect(c.id).catch(() => {})} className="group flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left hover:bg-surface-hover">
                      <StatusDot state={st} label={t(`state.${st}`)} />
                      <span className="font-medium">{c.name}</span>
                      <EnvBadge env={c.environment} />
                      <span className="truncate font-mono text-2xs text-faint">{c.endpoints?.[0]}</span>
                      <span className="ml-auto text-xs text-faint">{relativeTime(c.lastUsedAt, locale)}</span>
                      <Plug className="h-3.5 w-3.5 text-accent opacity-0 group-hover:opacity-100" />
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </Card>
        <Card className="flex flex-col gap-4 p-5">
          <h2 className="text-sm font-semibold">{t("welcome.shortcuts")}</h2>
          <ul className="flex flex-col gap-2">
            {commandDefs
              .filter((d) => d.welcome && keysOf(d, keybindings))
              .map((d) => (
                <li key={d.id} className="flex items-center justify-between">
                  <span className="text-muted">{t(d.title)}</span>
                  <Kbd>{keysOf(d, keybindings)!}</Kbd>
                </li>
              ))}
          </ul>
          <div className="mt-auto flex items-start gap-2 text-xs text-muted">
            <WifiOff className="mt-0.5 h-3.5 w-3.5 shrink-0 text-accent" />
            {t("welcome.offline")}
          </div>
        </Card>
      </div>
    </div>
  );
}

function Action({ icon, title, hint, onClick, primary }: { icon: React.ReactNode; title: string; hint: string; onClick: () => void; primary?: boolean }) {
  return (
    <button onClick={onClick} className="group flex items-start gap-3 rounded-xl border border-line bg-surface-glass p-4 text-left shadow-panel transition-ui hover:border-accent hover:shadow-glow">
      <span className={primary ? "grid h-9 w-9 shrink-0 place-items-center rounded-full bg-accent-gradient text-accent-fg" : "grid h-9 w-9 shrink-0 place-items-center rounded-full border border-accent-2/60 text-accent-2-light"}>
        {icon}
      </span>
      <span>
        <span className="block font-medium">{title}</span>
        <span className="block text-xs text-muted">{hint}</span>
      </span>
    </button>
  );
}
