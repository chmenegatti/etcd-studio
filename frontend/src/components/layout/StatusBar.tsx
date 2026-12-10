import { Lock, Network } from "lucide-react";
import type { Status } from "@bindings/sshtunnel/models";
import { useEffect, useState } from "react";
import * as AppService from "@bindings/service/appservice";
import { StatusDot } from "@/components/ui/status-dot";
import { envColor, envLabel, type Env } from "@/lib/env";
import { connState, useConnections } from "@/stores/connections";
import { currentLocale, useResolvedTheme, useT } from "@/stores/settings";
import { readableOn } from "@/lib/contrast";
import type { Palette } from "@/lib/themes";
import { VersionButton } from "@/features/updates/VersionButton";

export function StatusBar() {
  const t = useT();
  const [version, setVersion] = useState("");
  const conn = useConnections((s) => s.connections.find((c) => c.id === s.activeId));
  const status = useConnections((s) => (s.activeId ? s.statuses[s.activeId] : undefined));
  useEffect(() => {
    AppService.Info().then((i) => setVersion(i.version)).catch(() => {});
  }, []);
  const state = connState(status);
  const info = status?.info;
  const isProd = conn?.environment === "prod";
  const palette = useResolvedTheme().palette;
  // Texto sobre a cor do ambiente: preto ou branco, o que tiver contraste (as cores mudam por tema).
  const envKey = conn?.environment ? (`env${conn.environment[0].toUpperCase()}${conn.environment.slice(1)}` as keyof Palette) : undefined;
  const envFg = envKey && palette[envKey] ? readableOn(palette[envKey]) : "#ffffff";
  return (
    <footer className="flex h-6 shrink-0 items-center gap-3 border-t border-line bg-panel text-2xs text-muted">
      {conn?.environment ? (
        <span className="flex h-full items-center px-2.5 font-bold tracking-wider" style={{ background: envColor(conn.environment), color: envFg }}>
          {isProd ? t("status.production") : t(envLabel[conn.environment as Env])}
        </span>
      ) : (
        <span className="w-1" />
      )}
      {conn ? (
        <>
          <span className="flex items-center gap-1.5">
            <StatusDot state={state} label={t(`state.${state}`)} />
            <span className="text-fg">{conn.name}</span>
            <span>· {t(`state.${state}`)}</span>
          </span>
          {conn.readOnly && (
            <span className="flex items-center gap-1 text-warning">
              <Lock className="h-3 w-3" />
              {t("conn.readOnly")}
            </span>
          )}
          {status?.tunnel && <TunnelChip tunnel={status.tunnel} />}
          {info && (
            <>
              <span className="font-mono">{info.endpoint}</span>
              <span>etcd {info.version}</span>
              <span>{t("status.revision", { rev: info.revision.toLocaleString(currentLocale()) })}</span>
              <span>{t("status.leader", { name: info.leaderName || info.leaderId })}</span>
              <span className="font-mono text-faint">{t("status.cluster", { id: info.clusterId })}</span>
            </>
          )}
        </>
      ) : (
        <span className="flex items-center gap-1.5">
          <StatusDot state="disconnected" label={t("status.noConnection")} />
          {t("status.noConnection")}
        </span>
      )}
      <div className="flex-1" />
      {version && <VersionButton version={version} />}
    </footer>
  );
}

function TunnelChip({ tunnel }: { tunnel: Status }) {
  const t = useT();
  const color = tunnel.state === "up" ? "text-success" : tunnel.state === "connecting" ? "text-accent-2-light" : "text-warning";
  const title = [tunnel.bastion, tunnel.reconnects ? t("tunnel.reconnects", { count: tunnel.reconnects }) : "", tunnel.error ?? ""].filter(Boolean).join(" · ");
  return (
    <span className={`flex items-center gap-1 ${color}`} title={title}>
      <Network className="h-3 w-3" />
      {t("tunnel.label")} {t(`tunnel.${tunnel.state}` as "tunnel.up")}
      <span className="font-mono text-faint">{tunnel.bastion}</span>
    </span>
  );
}
