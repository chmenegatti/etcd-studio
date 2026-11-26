import { Loader2, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { formatBytes } from "@/lib/format";
import { currentLocale, useT } from "@/stores/settings";
import { useExport } from "./transfer-actions";

/** Andamento da exportação (canto inferior esquerdo), com cancelar. */
export function ExportProgress() {
  const t = useT();
  const running = useExport((s) => s.running);
  const cancel = useExport((s) => s.cancel);
  if (!running) return null;
  const name = running.path.split(/[/\\]/).pop() ?? running.path;
  return (
    <div role="status" aria-live="polite" className="animate-toast fixed bottom-10 left-4 z-50 flex w-80 items-center gap-3 rounded-xl border border-line-strong bg-surface-glass p-3 shadow-panel backdrop-blur-md">
      <Loader2 className="h-4 w-4 shrink-0 animate-spin text-accent" />
      <div className="min-w-0 flex-1">
        <p className="truncate text-fg">{t("transfer.exporting", { file: name })}</p>
        <p className="text-xs text-muted">
          {t("transfer.exportProgress", { n: running.keys.toLocaleString(currentLocale()), size: formatBytes(running.bytes, currentLocale()) })}
        </p>
      </div>
      <Button size="sm" variant="ghost" onClick={cancel}>
        <X className="h-3.5 w-3.5" />
        {t("common.cancel")}
      </Button>
    </div>
  );
}
