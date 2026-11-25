import type { HTMLAttributes } from "react";
import { cn } from "@/lib/utils";

/** Superfície de vidro escuro com borda fina (referência visual). */
export function Card({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      className={cn("rounded-xl border border-line bg-surface-glass shadow-panel backdrop-blur-md", className)}
      {...props}
    />
  );
}
