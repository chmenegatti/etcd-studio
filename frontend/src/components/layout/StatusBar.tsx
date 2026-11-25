import { Circle } from "lucide-react";
import { useEffect, useState } from "react";
import * as AppService from "@bindings/service/appservice";
import { useT } from "@/stores/settings";

export function StatusBar() {
  const t = useT();
  const [version, setVersion] = useState("");
  useEffect(() => {
    AppService.Info().then((i) => setVersion(i.version)).catch(() => {});
  }, []);
  return (
    <footer className="flex h-6 shrink-0 items-center gap-3 border-t border-line bg-bg-elevated px-3 text-[11px] text-muted">
      <span className="flex items-center gap-1.5">
        <Circle className="h-2 w-2 fill-faint text-faint" />
        {t("status.noConnection")}
      </span>
      <div className="flex-1" />
      {version && <span className="font-mono">v{version}</span>}
    </footer>
  );
}
