import { Database } from "lucide-react";
import { useT } from "@/stores/settings";

export function Sidebar() {
  const t = useT();
  return (
    <aside className="flex h-full flex-col bg-bg/40">
      <div className="flex h-9 items-center px-3 text-[11px] font-semibold tracking-wider text-faint uppercase">
        {t("sidebar.connections")}
      </div>
      <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center">
        <div className="grid h-12 w-12 place-items-center rounded-full border border-accent-2/60 text-accent-2-light">
          <Database className="h-5 w-5" />
        </div>
        <p className="text-muted">{t("sidebar.empty")}</p>
      </div>
    </aside>
  );
}
