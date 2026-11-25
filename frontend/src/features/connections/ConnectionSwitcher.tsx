import { useMemo, useState } from "react";
import { Popover } from "radix-ui";
import { Check, ChevronDown, Plus } from "lucide-react";
import { EnvBadge } from "@/components/ui/env-badge";
import { StatusDot } from "@/components/ui/status-dot";
import { envColor, envLabel, envs, type Env } from "@/lib/env";
import { cn } from "@/lib/utils";
import { connState, useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useT } from "@/stores/settings";

/** Seletor de conexão na barra superior, com filtro por ambiente. */
export function ConnectionSwitcher() {
  const t = useT();
  const { connections, statuses, activeId, setActive, connect } = useConnections();
  const openEditor = useDialogs((s) => s.openEditor);
  const [open, setOpen] = useState(false);
  const [env, setEnv] = useState<Env | "all">("all");
  const active = connections.find((c) => c.id === activeId);
  const usedEnvs = useMemo(() => envs.filter((e) => e && connections.some((c) => c.environment === e)), [connections]);
  const list = connections
    .filter((c) => env === "all" || c.environment === env)
    .sort((a, b) => Number(b.favorite) - Number(a.favorite) || (b.lastUsedAt ?? 0) - (a.lastUsedAt ?? 0));

  const choose = (id: string) => {
    setOpen(false);
    setActive(id);
    const st = connState(statuses[id]);
    if (st !== "connected" && st !== "connecting") void connect(id).catch(() => {});
  };

  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Popover.Trigger asChild>
        <button
          className="flex h-8 max-w-80 min-w-56 items-center gap-2 rounded-lg border border-line-strong bg-surface/60 px-2.5 text-left transition-ui hover:bg-surface-hover"
          aria-label={t("switcher.label")}
          style={active?.environment ? { borderColor: `color-mix(in srgb, ${envColor(active.environment)} 55%, transparent)` } : undefined}
        >
          {active ? (
            <>
              <StatusDot state={connState(statuses[active.id])} label={t(`state.${connState(statuses[active.id])}`)} />
              <span className="min-w-0 flex-1 truncate font-medium">{active.name}</span>
              <EnvBadge env={active.environment} />
            </>
          ) : (
            <span className="flex-1 text-muted">{t("switcher.none")}</span>
          )}
          <ChevronDown className="h-3.5 w-3.5 text-faint" />
        </button>
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content align="center" sideOffset={6} className="animate-toast z-50 w-96 overflow-hidden rounded-xl border border-line-strong bg-bg-elevated shadow-panel">
          <div className="bg-accent-gradient px-3 py-2 text-[13px] font-semibold text-accent-fg">{t("switcher.title")}</div>
          {usedEnvs.length > 0 && (
            <div className="flex flex-wrap gap-1 border-b border-line px-2 py-2" role="radiogroup" aria-label={t("switcher.filterEnv")}>
              {(["all", ...usedEnvs] as const).map((e) => (
                <button
                  key={e}
                  role="radio"
                  aria-checked={env === e}
                  onClick={() => setEnv(e)}
                  className={cn("h-6 rounded-full px-2.5 text-xs font-medium transition-ui", env === e ? "bg-surface-hover text-fg" : "text-muted hover:text-fg")}
                  style={e !== "all" && env === e ? { color: envColor(e) } : undefined}
                >
                  {e === "all" ? t("switcher.allEnvs") : t(envLabel[e])}
                </button>
              ))}
            </div>
          )}
          <ul className="max-h-80 overflow-auto p-1">
            {list.map((c) => {
              const st = connState(statuses[c.id]);
              return (
                <li key={c.id}>
                  <button onClick={() => choose(c.id)} className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left hover:bg-surface-hover">
                    <StatusDot state={st} label={t(`state.${st}`)} />
                    <span className="min-w-0 flex-1 truncate">{c.name}</span>
                    <span className="truncate font-mono text-[11px] text-faint">{c.endpoints?.[0]}</span>
                    <EnvBadge env={c.environment} />
                    {c.id === activeId && <Check className="h-3.5 w-3.5 text-accent" />}
                  </button>
                </li>
              );
            })}
            {list.length === 0 && <li className="px-3 py-3 text-xs text-muted">{t("switcher.empty")}</li>}
          </ul>
          <div className="border-t border-line p-1">
            <button onClick={() => { setOpen(false); openEditor(null); }} className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-muted hover:bg-surface-hover hover:text-fg">
              <Plus className="h-3.5 w-3.5" />
              {t("conn.new")}
            </button>
          </div>
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
}
