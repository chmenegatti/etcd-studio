import { CheckCircle2, Info, XCircle } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useActivity } from "@/stores/activity";
import { useT } from "@/stores/settings";
import { cn } from "@/lib/utils";
import { useOperations } from "@/stores/operations";
import { OperationsPanel } from "@/features/operations/OperationsPanel";

const icons = { success: CheckCircle2, error: XCircle, info: Info };
const colors = { success: "text-success", error: "text-danger", info: "text-accent-2-light" };

/** Painel inferior: atividade da sessão (feedback de todas as operações). */
export function BottomPanel() {
  const t = useT();
  const entries = useActivity((s) => s.entries);
  const clear = useActivity((s) => s.clear);
  const tab = useOperations((s) => s.tab);
  const setTab = useOperations((s) => s.setTab);
  const tabCls = (on: boolean) =>
    cn("h-8 border-b-2 px-1 text-[11px] font-semibold tracking-wider uppercase transition-ui", on ? "border-accent text-fg" : "border-transparent text-faint hover:text-muted");
  return (
    <section className="flex h-full flex-col bg-bg/50">
      <div role="tablist" className="flex h-8 shrink-0 items-center gap-4 border-b border-line px-3">
        <button role="tab" aria-selected={tab === "activity"} className={tabCls(tab === "activity")} onClick={() => setTab("activity")}>{t("panel.activity")}</button>
        <button role="tab" aria-selected={tab === "operations"} className={tabCls(tab === "operations")} onClick={() => setTab("operations")}>{t("panel.operations")}</button>
        <div className="flex-1" />
        {tab === "activity" && (
          <Button variant="ghost" size="sm" onClick={clear} disabled={entries.length === 0}>
            {t("panel.clear")}
          </Button>
        )}
      </div>
      {tab === "operations" ? <OperationsPanel /> : <ol className="min-h-0 flex-1 overflow-auto px-3 py-1.5 font-mono text-xs">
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
      </ol>}
    </section>
  );
}
