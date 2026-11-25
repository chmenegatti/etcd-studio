import { CheckCircle2, Info, X, XCircle } from "lucide-react";
import { useActivity } from "@/stores/activity";
import { useT } from "@/stores/settings";
import { cn } from "@/lib/utils";

const icons = { success: CheckCircle2, error: XCircle, info: Info };
const colors = { success: "text-success", error: "text-danger", info: "text-accent-2-light" };

/** Avisos rápidos de feedback das operações (canto inferior direito). */
export function Toaster() {
  const toasts = useActivity((s) => s.toasts);
  const dismiss = useActivity((s) => s.dismiss);
  const t = useT();
  return (
    <div className="pointer-events-none fixed right-4 bottom-10 z-50 flex w-80 flex-col gap-2" aria-live="polite">
      {toasts.map((toast) => {
        const Icon = icons[toast.level];
        return (
          <div
            key={toast.id}
            role={toast.level === "error" ? "alert" : "status"}
            className="animate-toast pointer-events-auto flex items-start gap-2.5 rounded-xl border border-line-strong bg-surface-glass p-3 shadow-panel backdrop-blur-md"
          >
            <Icon className={cn("mt-0.5 h-4 w-4 shrink-0", colors[toast.level])} />
            <div className="min-w-0 flex-1">
              <p className="text-fg">{toast.message}</p>
              {toast.detail && <p className="mt-0.5 truncate text-xs text-muted">{toast.detail}</p>}
            </div>
            <button onClick={() => dismiss(toast.id)} aria-label={t("tabs.close")} className="text-faint hover:text-fg">
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        );
      })}
    </div>
  );
}
