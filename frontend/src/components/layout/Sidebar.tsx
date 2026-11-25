import { Group, Panel, Separator } from "react-resizable-panels";
import { ConnectionList } from "@/features/connections/ConnectionList";
import { KeyTree } from "@/features/explorer/KeyTree";

/** Barra lateral: conexões em cima, árvore de chaves da conexão ativa embaixo. */
export function Sidebar() {
  return (
    <div className="h-full bg-bg/40">
      <Group orientation="vertical">
        <Panel id="connections" defaultSize="38" minSize="15">
          <ConnectionList />
        </Panel>
        <Separator className="h-px bg-line transition-ui hover:bg-accent-2 data-[separator=active]:bg-accent-2" />
        <Panel id="keys" minSize="20">
          <KeyTree />
        </Panel>
      </Group>
    </div>
  );
}
