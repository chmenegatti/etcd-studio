import { ContextMenu as CM, DropdownMenu as DM } from "radix-ui";
import type { ReactNode } from "react";
import { cn } from "@/lib/utils";

const content =
  "z-50 min-w-48 overflow-hidden rounded-xl border border-line-strong bg-bg-elevated p-1 text-[13px] shadow-panel animate-toast";
const item =
  "flex cursor-default items-center gap-2 rounded-lg px-2.5 py-1.5 text-fg outline-none select-none data-[disabled]:opacity-45 data-[highlighted]:bg-surface-hover";

export interface MenuItem {
  label: string;
  icon?: ReactNode;
  onSelect?: () => void;
  danger?: boolean;
  disabled?: boolean;
  separatorBefore?: boolean;
  shortcut?: string;
}

function Items({ items, Item, Sep }: { items: MenuItem[]; Item: typeof DM.Item; Sep: typeof DM.Separator }) {
  return (
    <>
      {items.map((it, i) => (
        <div key={i}>
          {it.separatorBefore && <Sep className="my-1 h-px bg-line" />}
          <Item className={cn(item, it.danger && "text-danger")} onSelect={it.onSelect} disabled={it.disabled}>
            <span className="flex h-4 w-4 items-center justify-center text-muted">{it.icon}</span>
            <span className="flex-1">{it.label}</span>
            {it.shortcut && <span className="font-mono text-[11px] text-faint">{it.shortcut}</span>}
          </Item>
        </div>
      ))}
    </>
  );
}

/** Menu suspenso preso a um gatilho. */
export function DropdownMenu({ trigger, items, align = "end", header }: { trigger: ReactNode; items: MenuItem[]; align?: "start" | "end"; header?: ReactNode }) {
  return (
    <DM.Root>
      <DM.Trigger asChild>{trigger}</DM.Trigger>
      <DM.Portal>
        <DM.Content align={align} sideOffset={6} className={content}>
          {header}
          <Items items={items} Item={DM.Item} Sep={DM.Separator} />
        </DM.Content>
      </DM.Portal>
    </DM.Root>
  );
}

/** Menu do botão direito. */
export function ContextMenu({ children, items }: { children: ReactNode; items: MenuItem[] }) {
  return (
    <CM.Root>
      <CM.Trigger asChild>{children}</CM.Trigger>
      <CM.Portal>
        <CM.Content className={content}>
          <Items items={items} Item={CM.Item as typeof DM.Item} Sep={CM.Separator as typeof DM.Separator} />
        </CM.Content>
      </CM.Portal>
    </CM.Root>
  );
}
