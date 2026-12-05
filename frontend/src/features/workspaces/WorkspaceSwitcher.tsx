import { useEffect, useState } from "react";
import { Popover } from "radix-ui";
import { Check, ChevronDown, Layers, Settings2 } from "lucide-react";
import { cn } from "@/lib/utils";
import { useT } from "@/stores/settings";
import { useWorkspaces, workspaceName } from "@/stores/workspaces";
import { switchWorkspace } from "./switch";

/** Workspace ativo na barra superior: trocar e gerenciar. */
export function WorkspaceSwitcher() {
  const t = useT();
  const { list, active, loaded } = useWorkspaces();
  const [open, setOpen] = useState(false);
  useEffect(() => {
    void useWorkspaces.getState().load().catch(() => {});
  }, []);
  const cur = list.find((w) => w.id === active);
  // um workspace só: discreto (só o ícone), mas sempre à mão
  const single = loaded && list.length <= 1;

  return (
    <Popover.Root
      open={open}
      onOpenChange={(o) => {
        setOpen(o);
        if (o) void useWorkspaces.getState().load().catch(() => {});
      }}
    >
      <Popover.Trigger asChild>
        <button
          className={cn("flex h-8 max-w-52 items-center gap-1.5 rounded-lg px-2 text-left text-xs text-muted transition-ui hover:bg-surface-hover hover:text-fg", !single && "border border-line bg-surface/40")}
          aria-label={t("ws.label")}
          title={t("ws.label")}
          data-workspace-switcher
        >
          <Layers className="h-4 w-4 shrink-0 text-accent" />
          {!single && <span className="truncate font-medium text-fg">{workspaceName(cur)}</span>}
          <ChevronDown className="h-3.5 w-3.5 shrink-0 text-faint" />
        </button>
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content align="start" sideOffset={6} className="z-50 w-72 rounded-xl border border-line-strong bg-bg-elevated p-1 text-ui shadow-panel animate-toast">
          <p className="px-2.5 pt-1.5 pb-1 text-2xs font-semibold tracking-wide text-faint uppercase">{t("ws.label")}</p>
          {list.map((w) => (
            <button
              key={w.id}
              type="button"
              onClick={() => {
                setOpen(false);
                void switchWorkspace(w.id);
              }}
              className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left hover:bg-surface-hover"
              data-workspace-item={workspaceName(w)}
            >
              <span className="flex h-4 w-4 items-center justify-center text-accent">{w.id === active && <Check className="h-3.5 w-3.5" />}</span>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-fg">{workspaceName(w)}</span>
                {w.description && <span className="block truncate text-2xs text-faint">{w.description}</span>}
              </span>
              <span className="shrink-0 text-2xs text-faint">{t("ws.connCount", { n: w.connections })}</span>
            </button>
          ))}
          <div className="my-1 h-px bg-line" />
          <button
            type="button"
            onClick={() => {
              setOpen(false);
              useWorkspaces.getState().setManage(true);
            }}
            className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-fg hover:bg-surface-hover"
            data-workspace-manage
          >
            <Settings2 className="h-3.5 w-3.5 text-muted" />
            {t("ws.manage")}
          </button>
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
}
