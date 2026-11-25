import { Lock } from "lucide-react";
import { useEffect, useState } from "react";
import * as AppService from "@bindings/service/appservice";
import { StatusDot } from "@/components/ui/status-dot";
import { envColor, envLabel, type Env } from "@/lib/env";
import { connState, useConnections } from "@/stores/connections";
import { currentLocale, useT } from "@/stores/settings";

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
  return (
    <footer className="flex h-6 shrink-0 items-center gap-3 border-t border-line bg-bg-elevated text-[11px] text-muted">
      {conn?.environment ? (
        <span className="flex h-full items-center px-2.5 font-bold tracking-wider text-white" style={{ background: envColor(conn.environment) }}>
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
      {version && <span className="pr-3 font-mono">v{version}</span>}
    </footer>
  );
}
