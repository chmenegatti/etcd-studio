import { CheckCircle2, Info, XCircle } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useActivity } from "@/stores/activity";
import { useT } from "@/stores/settings";
import { cn } from "@/lib/utils";

const icons = { success: CheckCircle2, error: XCircle, info: Info };
const colors = { success: "text-success", error: "text-danger", info: "text-accent-2-light" };

/** Painel inferior: atividade da sessão (feedback de todas as operações). */
export function BottomPanel() {
  const t = useT();
  const entries = useActivity((s) => s.entries);
  const clear = useActivity((s) => s.clear);
  return (
    <section className="flex h-full flex-col bg-bg/50">
      <div className="flex h-8 shrink-0 items-center border-b border-line px-3">
        <span className="text-[11px] font-semibold tracking-wider text-faint uppercase">{t("panel.activity")}</span>
        <div className="flex-1" />
        <Button variant="ghost" size="sm" onClick={clear} disabled={entries.length === 0}>
          {t("panel.clear")}
        </Button>
      </div>
      <ol className="min-h-0 flex-1 overflow-auto px-3 py-1.5 font-mono text-xs">
        {entries.length === 0 && <li className="py-2 font-sans text-muted">{t("panel.empty")}</li>}
        {entries.map((e) => {
          const Icon = icons[e.level];
          return (
            <li key={e.id} className="flex items-start gap-2 py-0.5 select-text">
              <span className="shrink-0 text-faint">{e.at.toLocaleTimeString()}</span>
              <Icon className={cn("mt-0.5 h-3.5 w-3.5 shrink-0", colors[e.level])} />
              <span className="text-fg">{e.message}</span>
              {e.detail && <span className="truncate text-muted">— {e.detail}</span>}
            </li>
          );
        })}
      </ol>
    </section>
  );
}
