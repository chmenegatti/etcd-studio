import { Settings, WifiOff } from "lucide-react";
import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Kbd } from "@/components/ui/kbd";
import { Logo } from "@/components/layout/TopBar";
import { useTabs } from "@/stores/tabs";
import { useT } from "@/stores/settings";
import { shortcuts } from "@/hooks/useShortcuts";

export function WelcomeTab() {
  const t = useT();
  const open = useTabs((s) => s.open);
  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-6 px-8 py-12">
      <div className="flex items-center gap-4">
        <Logo size={52} />
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">{t("welcome.title")}</h1>
          <p className="mt-1 text-muted">{t("welcome.subtitle")}</p>
        </div>
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <Card className="p-5">
          <h2 className="mb-3 text-sm font-semibold">{t("welcome.shortcuts")}</h2>
          <ul className="flex flex-col gap-2">
            {shortcuts.map((s) => (
              <li key={s.combo} className="flex items-center justify-between">
                <span className="text-muted">{t(s.label)}</span>
                <Kbd>{s.combo}</Kbd>
              </li>
            ))}
          </ul>
        </Card>
        <Card className="flex flex-col justify-between gap-4 p-5">
          <div className="flex items-start gap-3">
            <div className="grid h-10 w-10 shrink-0 place-items-center rounded-full border border-accent/60 text-accent">
              <WifiOff className="h-4 w-4" />
            </div>
            <p className="text-muted">{t("welcome.offline")}</p>
          </div>
          <Button variant="selected" className="self-start" onClick={() => open("settings")}>
            <Settings className="h-4 w-4" />
            {t("welcome.openSettings")}
          </Button>
        </Card>
      </div>
    </div>
  );
}
