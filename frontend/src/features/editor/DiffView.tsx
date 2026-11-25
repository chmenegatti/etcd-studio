import { useEffect, useRef } from "react";
import { MergeView } from "@codemirror/merge";
import { cn } from "@/lib/utils";
import { readOnlyExtensions, type EditFormat } from "./codemirror";

interface Props {
  a: string;
  b: string;
  aLabel: string;
  bLabel: string;
  format: EditFormat;
  className?: string;
}

/** Diff lado a lado (somente leitura), trechos iguais recolhidos. */
export function DiffView({ a, b, aLabel, bLabel, format, className }: Props) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const mv = new MergeView({
      a: { doc: a, extensions: readOnlyExtensions(format) },
      b: { doc: b, extensions: readOnlyExtensions(format) },
      parent: host.current!,
      highlightChanges: true,
      gutter: true,
      collapseUnchanged: { margin: 3, minSize: 6 },
    });
    return () => mv.destroy();
  }, [a, b, format]);
  return (
    <div className={cn("flex min-h-0 flex-col overflow-hidden rounded-xl border border-line bg-bg/60", className)}>
      <div className="grid shrink-0 grid-cols-2 border-b border-line text-xs text-muted">
        <span className="truncate px-3 py-1.5">{aLabel}</span>
        <span className="truncate border-l border-line px-3 py-1.5">{bLabel}</span>
      </div>
      <div ref={host} className="min-h-0 flex-1 overflow-auto [&_.cm-mergeView]:h-full [&_.cm-mergeViewEditors]:min-h-full" />
    </div>
  );
}
