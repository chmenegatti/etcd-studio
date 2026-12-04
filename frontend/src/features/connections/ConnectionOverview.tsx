import { Activity, CheckCircle2, Crown, Lock, Plug, RefreshCw, ServerCog, SquareTerminal, XCircle } from "lucide-react";
import { useTabs } from "@/stores/tabs";
import type { ReactNode } from "react";
import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { EnvBadge } from "@/components/ui/env-badge";
import { StatusDot } from "@/components/ui/status-dot";
import { Skeleton } from "@/components/ui/skeleton";
import { errorKey } from "@/lib/errors";
import { formatBytes } from "@/lib/format";
import { connState, useConnections } from "@/stores/connections";
import { currentLocale, useT } from "@/stores/settings";

/** Visão geral da conexão aberta: cluster, membros, endpoints. */
export function ConnectionOverview({ connId }: { connId: string }) {
  const t = useT();
  const conn = useConnections((s) => s.connections.find((c) => c.id === connId));
  const status = useConnections((s) => s.statuses[connId]);
  const connect = useConnections((s) => s.connect);
  const state = connState(status);
  const info = status?.info;
  const locale = currentLocale();

  if (!conn) return null;
  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-5 px-8 py-8">
      <div className="flex items-center gap-3">
        <StatusDot state={state} label={t(`state.${state}`)} className="h-2.5 w-2.5" />
        <h1 className="text-xl font-semibold tracking-tight">{conn.name}</h1>
        <EnvBadge env={conn.environment} />
        {conn.readOnly && (
          <span className="inline-flex items-center gap-1 rounded border border-line-strong px-1.5 text-2xs text-muted">
            <Lock className="h-3 w-3" />
            {t("conn.readOnly")}
          </span>
        )}
        <span className="text-muted">· {t(`state.${state}`)}</span>
        <div className="flex-1" />
        <Button variant="ghost" onClick={() => useTabs.getState().open("terminal", connId)}>
          <SquareTerminal className="h-4 w-4" />
          {t("term.open")}
        </Button>
        <Button variant="ghost" onClick={() => useTabs.getState().open("monitor", connId)}>
          <Activity className="h-4 w-4" />
          {t("monitor.open")}
        </Button>
        {info && (
          <Button variant="ghost" onClick={() => useTabs.getState().open("cluster", connId)}>
            <ServerCog className="h-4 w-4" />
            {t("admin.open")}
          </Button>
        )}
        {(state === "disconnected" || state === "error") && (
          <Button variant="selected" onClick={() => void connect(connId).catch(() => {})}>
            <Plug className="h-4 w-4" />
            {t("conn.connect")}
          </Button>
        )}
      </div>

      {status?.errorCode && (
        <Card className="border-warning/50 p-4 text-warning">
          <div className="flex items-center gap-2">
            <RefreshCw className="h-4 w-4" />
            <span className="font-medium">{t(errorKey({ cause: { code: status.errorCode } }))}</span>
          </div>
          <p className="mt-1 font-mono text-xs text-muted select-text">{status.errorMessage}</p>
        </Card>
      )}

      {!info ? (
        <div className="grid grid-cols-4 gap-4">
          {Array.from({ length: 4 }).map((_, i) => (
            <Skeleton key={i} className="h-20" />
          ))}
        </div>
      ) : (
        <>
          <div className="grid grid-cols-2 gap-4 md:grid-cols-4">
            <Stat label={t("overview.version")} value={info.version} />
            <Stat label={t("overview.revision")} value={info.revision.toLocaleString(locale)} />
            <Stat label={t("overview.dbSize")} value={formatBytes(info.dbSize, locale)} sub={t("overview.inUse", { size: formatBytes(info.dbSizeInUse, locale) })} />
            <Stat label={t("overview.leader")} value={info.leaderName || info.leaderId} sub={t("overview.raftTerm", { term: info.raftTerm })} />
          </div>

          {status?.tunnel && (
            <Card className="p-5">
              <h2 className="mb-3 text-2xs font-semibold tracking-wider text-faint uppercase">{t("overview.tunnel")}</h2>
              <dl className="grid grid-cols-[160px_minmax(0,1fr)] gap-x-4 gap-y-2 font-mono text-xs select-text">
                <Row k={t("overview.bastion")} v={`${conn.ssh.user}@${status.tunnel.bastion}`} />
                {(conn.ssh.jumpHosts ?? []).length > 0 && <Row k={t("ssh.jumps")} v={(conn.ssh.jumpHosts ?? []).join(" → ")} />}
                <Row k={t("tunnel.label")} v={`${t(`tunnel.${status.tunnel.state}` as "tunnel.up")}${status.tunnel.reconnects ? " · " + t("tunnel.reconnects", { count: status.tunnel.reconnects }) : ""}`} />
              </dl>
            </Card>
          )}

          <Card className="p-5">
            <h2 className="mb-3 text-2xs font-semibold tracking-wider text-faint uppercase">{t("overview.cluster")}</h2>
            <dl className="grid grid-cols-[160px_minmax(0,1fr)] gap-x-4 gap-y-2 font-mono text-xs select-text">
              <Row k={t("overview.clusterId")} v={info.clusterId} />
              <Row k={t("overview.memberId")} v={info.memberId} />
              <Row k={t("overview.endpoint")} v={info.endpoint} />
            </dl>
          </Card>

          <div className="grid gap-4 md:grid-cols-2">
            <Card className="p-5">
              <h2 className="mb-3 text-2xs font-semibold tracking-wider text-faint uppercase">{t("overview.members", { count: info.members?.length ?? 0 })}</h2>
              <ul className="flex flex-col gap-2">
                {(info.members ?? []).map((m) => (
                  <li key={m.id} className="flex items-center gap-2">
                    {m.isLeader ? <Crown className="h-3.5 w-3.5 text-warning" aria-label={t("overview.leader")} /> : <span className="w-3.5" />}
                    <span className="font-medium">{m.name || m.id}</span>
                    {m.isLearner && <span className="text-2xs text-accent-2-light">{t("overview.learner")}</span>}
                    <span className="ml-auto truncate font-mono text-2xs text-faint">{(m.clientUrls ?? []).join(", ")}</span>
                  </li>
                ))}
              </ul>
            </Card>
            <Card className="p-5">
              <h2 className="mb-3 text-2xs font-semibold tracking-wider text-faint uppercase">{t("overview.endpoints")}</h2>
              <ul className="flex flex-col gap-2 font-mono text-xs">
                {(info.endpoints ?? []).map((e) => (
                  <li key={e.endpoint} className="flex items-center gap-2">
                    {e.ok ? <CheckCircle2 className="h-3.5 w-3.5 text-success" /> : <XCircle className="h-3.5 w-3.5 text-danger" />}
                    <span className="truncate">{e.endpoint}</span>
                    <span className="ml-auto text-faint">{e.ok ? `${e.latencyMs} ms` : t(errorKey({ cause: { code: e.errorCode } }))}</span>
                  </li>
                ))}
              </ul>
            </Card>
          </div>
        </>
      )}
    </div>
  );
}

function Stat({ label, value, sub }: { label: string; value: ReactNode; sub?: string }) {
  return (
    <Card className="p-4">
      <div className="text-2xs font-semibold tracking-wider text-faint uppercase">{label}</div>
      <div className="mt-1 truncate font-mono text-lg font-semibold">{value}</div>
      {sub && <div className="text-xs text-muted">{sub}</div>}
    </Card>
  );
}

function Row({ k, v }: { k: string; v: string }) {
  return (
    <>
      <dt className="font-sans text-muted">{k}</dt>
      <dd className="truncate">{v}</dd>
    </>
  );
}
