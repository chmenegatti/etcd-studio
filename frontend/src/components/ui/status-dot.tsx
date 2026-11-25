import { cn } from "@/lib/utils";

export type ConnState = "connected" | "connecting" | "reconnecting" | "disconnected" | "error";

const color: Record<ConnState, string> = {
  connected: "bg-success",
  connecting: "bg-accent-2-light animate-pulse",
  reconnecting: "bg-warning animate-pulse",
  disconnected: "bg-faint/60",
  error: "bg-danger",
};

export function StatusDot({ state, className, label }: { state: ConnState; className?: string; label: string }) {
  return <span role="img" aria-label={label} title={label} className={cn("inline-block h-2 w-2 shrink-0 rounded-full", color[state], className)} />;
}
