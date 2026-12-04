import { useEffect, useRef } from "react";
import { EditorView } from "@codemirror/view";
import { EditorState } from "@codemirror/state";
import { unifiedMergeView } from "@codemirror/merge";
import { cn } from "@/lib/utils";
import { readOnlyExtensions, type EditFormat } from "@/features/editor/codemirror";

/** Diff numa coluna só (inline): o texto do destino com as linhas da origem removidas acima. */
export function InlineDiff({ a, b, format, className }: { a: string; b: string; format: EditFormat; className?: string }) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const view = new EditorView({
      parent: host.current!,
      state: EditorState.create({
        doc: b,
        extensions: [readOnlyExtensions(format), unifiedMergeView({ original: a, mergeControls: false, highlightChanges: true, gutter: true, collapseUnchanged: { margin: 3, minSize: 6 } })],
      }),
    });
    return () => view.destroy();
  }, [a, b, format]);
  return <div ref={host} className={cn("min-h-0 overflow-auto rounded-xl border border-line bg-bg/60", className)} />;
}
