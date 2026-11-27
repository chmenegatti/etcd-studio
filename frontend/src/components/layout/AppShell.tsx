import { useEffect } from "react";
import { Group, Panel, Separator, usePanelRef, type PanelSize } from "react-resizable-panels";
import { useSettings } from "@/stores/settings";
import { useLayout } from "@/stores/layout";
import { TopBar } from "./TopBar";
import { Sidebar } from "./Sidebar";
import { useConnections } from "@/stores/connections";
import { envColor } from "@/lib/env";
import { Workspace } from "./Workspace";
import { BottomPanel } from "./BottomPanel";
import { StatusBar } from "./StatusBar";

const separator =
  "relative bg-line transition-ui hover:bg-accent-2 data-[separator=active]:bg-accent-2 aria-[orientation=vertical]:w-px aria-[orientation=horizontal]:h-px";

export function AppShell() {
  const layout = useSettings((s) => s.settings!.layout);
  const epoch = useSettings((s) => s.layoutEpoch);
  const updateLayout = useSettings((s) => s.updateLayout);
  const register = useLayout((s) => s.register);
  const activeEnv = useConnections((s) => s.connections.find((c) => c.id === s.activeId)?.environment ?? "");
  const sidebar = usePanelRef();
  const panel = usePanelRef();

  useEffect(() => {
    register({
      toggleSidebar: () => (sidebar.current?.isCollapsed() ? sidebar.current.expand() : sidebar.current?.collapse()),
      togglePanel: () => (panel.current?.isCollapsed() ? panel.current.expand() : panel.current?.collapse()),
      openPanel: () => panel.current?.expand(),
    });
  }, [register, sidebar, panel]);

  // Estado recolhido salvo: aplica ao montar (e após restaurar o layout).
  useEffect(() => {
    if (layout.sidebarCollapsed) sidebar.current?.collapse();
    if (layout.panelCollapsed) panel.current?.collapse();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [epoch]);

  const track =
    (sizeKey: "sidebarSize" | "panelSize", collapsedKey: "sidebarCollapsed" | "panelCollapsed") =>
    (size: PanelSize, _id: unknown, prev: PanelSize | undefined) => {
      if (!prev) return; // montagem: nada mudou pelo usuário
      if (size.asPercentage < 1) updateLayout({ [collapsedKey]: true });
      else updateLayout({ [sizeKey]: Math.round(size.asPercentage * 10) / 10, [collapsedKey]: false });
    };

  const sep = (key: string) => <Separator key={key} className={separator} />;
  const sidebarPanel = (
    <Panel
      key="sidebar"
      id="sidebar"
      panelRef={sidebar}
      defaultSize={`${layout.sidebarSize}`}
      minSize="12"
      maxSize="45"
      collapsible
      onResize={track("sidebarSize", "sidebarCollapsed")}
    >
      <Sidebar />
    </Panel>
  );
  // painel de atividade embaixo (padrão) ou à direita do espaço de trabalho
  const main = (
    <Panel key="main" id="main" minSize="40">
      <Group orientation={layout.panelSide === "right" ? "horizontal" : "vertical"}>
        <Panel id="workspace" minSize="30">
          <Workspace />
        </Panel>
        {sep("p")}
        <Panel
          id="bottom"
          panelRef={panel}
          defaultSize={`${layout.panelSize}`}
          minSize="10"
          maxSize="70"
          collapsible
          onResize={track("panelSize", "panelCollapsed")}
        >
          <BottomPanel />
        </Panel>
      </Group>
    </Panel>
  );

  return (
    <div
      className="flex h-full flex-col"
      // PROD (e os demais ambientes, mais discretos) marcam a janela inteira.
      style={activeEnv ? { boxShadow: `inset 0 ${activeEnv === "prod" ? 3 : 2}px 0 ${envColor(activeEnv)}` } : undefined}
      data-env={activeEnv || undefined}
    >
      <TopBar />
      <Group key={epoch} orientation="horizontal" className="min-h-0 flex-1">
        {layout.sidebarSide === "right" ? [main, sep("s"), sidebarPanel] : [sidebarPanel, sep("s"), main]}
      </Group>
      <StatusBar />
    </div>
  );
}
