import { ChevronRight, House } from "lucide-react";
import { ROOT_ID, breadcrumb } from "@/lib/keys";
import { useT } from "@/stores/settings";

/** Caminho clicável: cada pasta abre/navega a vista de diretório. */
export function Breadcrumb({ id, sep, onDir, isDir }: { id: string; sep: string; onDir: (prefixId: string) => void; isDir?: boolean }) {
  const t = useT();
  const segs = id === ROOT_ID ? [] : breadcrumb(id, sep);
  return (
    <nav aria-label={t("viewer.path")} className="flex min-w-0 flex-wrap items-center gap-0.5 font-mono text-xs">
      <button onClick={() => onDir(ROOT_ID)} className="rounded px-1 py-0.5 text-muted hover:bg-surface-hover hover:text-fg" title={t("tree.root")}>
        <House className="h-3.5 w-3.5" />
      </button>
      {segs.map((s, i) => {
        const last = i === segs.length - 1;
        return (
          <span key={i} className="flex min-w-0 items-center gap-0.5">
            <ChevronRight className="h-3 w-3 shrink-0 text-faint" />
            {s.prefixId && !(last && !isDir) ? (
              <button onClick={() => onDir(s.prefixId)} className="truncate rounded px-1 py-0.5 text-muted hover:bg-surface-hover hover:text-fg">
                {s.label}
              </button>
            ) : (
              <span className="truncate px-1 py-0.5 text-fg select-text">{s.label}</span>
            )}
          </span>
        );
      })}
    </nav>
  );
}
