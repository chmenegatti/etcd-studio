import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { AlertTriangle, BellOff, CheckCircle2, Crown, Loader2, Lock, Plug, RefreshCw, XCircle } from "lucide-react";
import * as AdminService from "@bindings/service/adminservice";
import type { AdminOverview } from "@bindings/service/models";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { EnvBadge } from "@/components/ui/env-badge";
import { Segmented } from "@/components/ui/segmented";
import { Skeleton } from "@/components/ui/skeleton";
import { errorCode, errorDetail, errorKey } from "@/lib/errors";
import { connState, useConnections } from "@/stores/connections";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";
import { useActivity } from "@/stores/activity";
import { useDialogs } from "@/stores/dialogs";
import { useOperations } from "@/stores/operations";
import { currentLocale, t as tr, useT } from "@/stores/settings";
import { MembersSection } from "./MembersSection";
import { MaintenanceSection } from "./MaintenanceSection";
import { MetricsSection } from "./MetricsSection";

export type AdminSection = "status" | "members" | "maintenance" | "metrics";

/** Contexto que as seções recebem: o painel lido e como reler. */
export interface AdminCtx {
  connId: string;
  ov: AdminOverview;
  reload: () => Promise<void>;
}

/**
 * Administração do cluster: status (o `etcdctl endpoint status/health`),
 * membros e quorum, manutenção (compactação, desfragmentação, alarmes) e
 * métricas. Escritas ficam em seções próprias, com confirmação digitada, e
 * somem em conexão somente leitura (o backend também recusa).
 */
export function ClusterAdmin({ connId, initialSection = "status" }: { connId: string; initialSection?: AdminSection }) {
  const t = useT();
  const [ov, setOv] = useState<AdminOverview | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const [section, setSection] = useState<AdminSection>(initialSection);
  const seq = useRef(0);

  const reload = useCallback(async () => {
    const my = ++seq.current;
    setBusy(true);
    try {
      const o = await AdminService.Overview(connId);
      if (my !== seq.current) return;
      setOv(o);
      setErr(null);
    } catch (e) {
      if (my === seq.current) setErr(e);
    } finally {
      if (my === seq.current) setBusy(false);
    }
  }, [connId]);

  // Relê quando a conexão muda de estado (aba restaurada com a conexão fechada recarrega ao conectar).
  const state = useConnections((s) => connState(s.statuses[connId]));
  useEffect(() => {
    if (state !== "connecting") void reload();
  }, [reload, state]);

  const ctx = ov ? { connId, ov, reload } : null;
  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-5 px-8 py-8" data-admin>
      <div className="flex items-center gap-3">
        <h1 className="text-xl font-semibold tracking-tight">{t("admin.title")}</h1>
        {ov && (
          <>
            <span className="text-muted">· {ov.connName}</span>
            <EnvBadge env={ov.environment} />
            {ov.readOnly && (
              <span className="inline-flex items-center gap-1 rounded border border-line-strong px-1.5 text-2xs text-muted">
                <Lock className="h-3 w-3" />
                {t("conn.readOnly")}
              </span>
            )}
            <StateChip state={ov.state} />
          </>
        )}
        <div className="flex-1" />
        {ov && <span className="text-2xs text-faint">{t("admin.readAt", { time: new Date(ov.at).toLocaleTimeString(currentLocale()) })}</span>}
        <Button variant="ghost" size="sm" onClick={() => void reload()} disabled={busy} aria-label={t("admin.refresh")}>
          {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <RefreshCw className="h-4 w-4" />}
          {t("admin.refresh")}
        </Button>
      </div>

      {err != null && (
        <Card className="border-danger/50 p-4 text-danger">
          <div className="flex items-center gap-3">
            <div className="font-medium">{t(errorKey(err))}</div>
            <div className="flex-1" />
            {errorCode(err) === "not_connected" && (
              <Button variant="selected" size="sm" onClick={() => void useConnections.getState().connect(connId).catch(() => {})}>
                <Plug className="h-4 w-4" />
                {t("conn.connect")}
              </Button>
            )}
          </div>
          <p className="mt-1 font-mono text-xs text-muted select-text">{errorDetail(err)}</p>
        </Card>
      )}

      <Segmented
        label={t("admin.sections")}
        value={section}
        onChange={setSection}
        options={[
          { value: "status", label: t("admin.section.status") },
          { value: "members", label: t("admin.section.members") },
          { value: "maintenance", label: t("admin.section.maintenance") },
          { value: "metrics", label: t("admin.section.metrics") },
        ]}
      />

      {!ctx ? (
        err == null && (
          <div className="grid grid-cols-4 gap-4">
            {Array.from({ length: 4 }).map((_, i) => (
              <Skeleton key={i} className="h-20" />
            ))}
          </div>
        )
      ) : section === "status" ? (
        <StatusSection {...ctx} />
      ) : section === "members" ? (
        <MembersSection {...ctx} />
      ) : section === "maintenance" ? (
        <MaintenanceSection {...ctx} />
      ) : (
        <MetricsSection {...ctx} />
      )}
    </div>
  );
}

function StateChip({ state }: { state: string }) {
  const t = useT();
  const cls = state === "healthy" ? "bg-success/15 text-success" : state === "degraded" ? "bg-warning/15 text-warning" : "bg-danger/15 text-danger";
  return (
    <span className={cn("rounded-full px-2 py-0.5 text-2xs font-medium", cls)} data-state={state}>
      {t(`admin.state.${state}` as "admin.state.healthy")}
    </span>
  );
}

function StatusSection({ connId, ov, reload }: AdminCtx) {
  const t = useT();
  const locale = currentLocale();
  const q = ov.quorum;
  const leader = (ov.members ?? []).find((m) => m.id === ov.leaderId);
  const health = new Map((ov.health ?? []).map((h) => [h.endpoint, h]));
  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-2 gap-4 md:grid-cols-5">
        <Stat label={t("overview.revision")} value={ov.revision.toLocaleString(locale)} />
        <Stat
          label={t("admin.compacted")}
          value={!ov.compactKnown ? "?" : ov.compactRevision ? ov.compactRevision.toLocaleString(locale) : "—"}
          sub={!ov.compactKnown ? t("admin.compactUnknown") : ov.compactRevision ? undefined : t("admin.neverCompacted")}
        />
        <Stat label={t("overview.leader")} value={leader?.name || ov.leaderId || "—"} sub={ov.leaderId ? `id ${ov.leaderId}` : t("admin.noLeader")} />
        <Stat
          label={t("admin.quorum")}
          value={(ov.members ?? []).length ? t("admin.quorumValue", { healthy: q.healthyVoters, voters: q.voters }) : "—"}
          sub={
            !q.hasQuorum
              ? t("admin.noQuorum")
              : !(ov.members ?? []).length
                ? t(errorKey({ cause: { code: ov.membersError } }))
                : q.exact
                  ? t("admin.canLose", { n: q.canLose })
                  : t("admin.notVisibleCount", { n: q.unknownVoters })
          }
          tone={!q.hasQuorum ? "danger" : q.exact && q.canLose === 0 && q.voters > 1 ? "warning" : undefined}
        />
        <Stat
          label={t("admin.alarms")}
          value={ov.alarmsError ? "?" : String(ov.alarms?.length ?? 0)}
          sub={ov.alarmsError ? t(errorKey({ cause: { code: ov.alarmsError } })) : undefined}
          tone={(ov.alarms?.length ?? 0) > 0 ? "danger" : undefined}
        />
      </div>

      {(ov.members ?? []).length > 0 && (
        <p className="text-xs text-muted">
          {t("admin.quorumExplain", { voters: q.voters, quorum: q.quorum, tolerance: q.tolerance })}
          {q.learners > 0 && " " + t("admin.learnersExplain", { n: q.learners })}
          {!q.exact && " " + t("admin.notVisibleExplain")}
        </p>
      )}

      <AlarmsCard connId={connId} ov={ov} reload={reload} />

      <Card className="overflow-x-auto p-5">
        <h2 className="mb-3 text-2xs font-semibold tracking-wider text-faint uppercase">{t("admin.endpointStatus")}</h2>
        <table className="w-full text-xs" data-endpoints>
          <thead className="text-left text-2xs text-muted">
            <tr>
              <th className="py-1 pr-3 font-medium">{t("overview.endpoint")}</th>
              <th className="py-1 pr-3 font-medium">{t("admin.health")}</th>
              <th className="py-1 pr-3 font-medium">ID</th>
              <th className="py-1 pr-3 font-medium">{t("overview.version")}</th>
              <th className="py-1 pr-3 text-right font-medium">{t("overview.dbSize")}</th>
              <th className="py-1 pr-3 text-right font-medium">{t("admin.inUse")}</th>
              <th className="py-1 pr-3 font-medium">{t("admin.role")}</th>
              <th className="py-1 pr-3 text-right font-medium">{t("admin.raftTerm")}</th>
              <th className="py-1 pr-3 text-right font-medium">{t("admin.raftIndex")}</th>
              <th className="py-1 pr-3 text-right font-medium">{t("admin.raftApplied")}</th>
              <th className="py-1 text-right font-medium">{t("admin.latency")}</th>
            </tr>
          </thead>
          <tbody className="font-mono">
            {(ov.endpoints ?? []).map((e) => {
              const h = health.get(e.endpoint);
              return (
                <tr key={e.endpoint} className="border-t border-line/40 align-top" data-endpoint={e.endpoint}>
                  <td className="py-1.5 pr-3 break-all">{e.endpoint}</td>
                  <td className="py-1.5 pr-3 font-sans">
                    {h && (
                      <span className="inline-flex items-center gap-1" title={h.source === "status" ? t("admin.healthFromStatus") : t("admin.healthFromHttp")}>
                        {h.healthy ? <CheckCircle2 className="h-3.5 w-3.5 text-success" /> : <XCircle className="h-3.5 w-3.5 text-danger" />}
                        {h.healthy ? t("admin.healthy") : h.reason || t("admin.unhealthy")}
                      </span>
                    )}
                  </td>
                  {e.ok ? (
                    <>
                      <td className="py-1.5 pr-3">{e.memberId}</td>
                      <td className="py-1.5 pr-3">{e.version}{e.storageVersion && e.storageVersion !== e.version ? ` (${e.storageVersion})` : ""}</td>
                      <td className="py-1.5 pr-3 text-right">{formatBytes(e.dbSize, locale)}</td>
                      <td className="py-1.5 pr-3 text-right">{formatBytes(e.dbSizeInUse, locale)}</td>
                      <td className="py-1.5 pr-3 font-sans">
                        {e.isLeader ? (
                          <span className="inline-flex items-center gap-1"><Crown className="h-3 w-3 text-warning" />{t("overview.leader")}</span>
                        ) : e.isLearner ? t("overview.learner") : t("admin.follower")}
                      </td>
                      <td className="py-1.5 pr-3 text-right">{e.raftTerm}</td>
                      <td className="py-1.5 pr-3 text-right">{e.raftIndex}</td>
                      <td className="py-1.5 pr-3 text-right">{e.raftAppliedIndex}</td>
                      <td className="py-1.5 text-right">{e.latencyMs} ms</td>
                    </>
                  ) : (
                    <td colSpan={9} className="py-1.5 font-sans text-danger">{t(errorKey({ cause: { code: e.errorCode } }))}</td>
                  )}
                </tr>
              );
            })}
          </tbody>
        </table>
        {(ov.endpoints ?? []).some((e) => (e.errors ?? []).length > 0) && (
          <ul className="mt-3 flex flex-col gap-1 text-xs text-danger">
            {(ov.endpoints ?? []).flatMap((e) => (e.errors ?? []).map((x) => <li key={e.endpoint + x}>{e.endpoint}: {x}</li>))}
          </ul>
        )}
      </Card>

      <Card className="p-5">
        <h2 className="mb-3 text-2xs font-semibold tracking-wider text-faint uppercase">{t("overview.cluster")}</h2>
        <dl className="grid grid-cols-[180px_minmax(0,1fr)] gap-x-4 gap-y-2 font-mono text-xs select-text">
          <dt className="font-sans text-muted">{t("overview.clusterId")}</dt>
          <dd>{ov.clusterId || "—"}</dd>
          <dt className="font-sans text-muted">{t("admin.membersCount")}</dt>
          <dd>{t("admin.membersSummary", { voters: q.voters, learners: q.learners })}</dd>
        </dl>
      </Card>
    </div>
  );
}

function AlarmsCard({ connId, ov, reload }: AdminCtx) {
  const t = useT();
  const alarms = ov.alarms ?? [];
  if (alarms.length === 0) return null;
  const name = (id: string) => (ov.members ?? []).find((m) => m.id === id)?.name || id;
  const disarm = (memberId: string, type: string) =>
    useDialogs.getState().askConfirm({
      title: t("admin.disarmTitle", { alarm: type }),
      message: t("admin.disarmMessage", { alarm: type, member: name(memberId) }),
      confirmLabel: t("admin.disarm"),
      danger: true,
      typeToConfirm: ov.connName,
      onConfirm: async () => {
        await AdminService.DisarmAlarm(connId, memberId, type, ov.connName);
        done(t("admin.disarmed", { alarm: type }));
        await reload();
      },
    });
  return (
    <Card className="border-danger/50 p-5" data-alarms>
      <h2 className="mb-3 flex items-center gap-2 text-2xs font-semibold tracking-wider text-danger uppercase">
        <AlertTriangle className="h-3.5 w-3.5" />
        {t("admin.activeAlarms")}
      </h2>
      <ul className="flex flex-col gap-2 text-sm">
        {alarms.map((a) => (
          <li key={a.memberId + a.type} className="flex items-center gap-3">
            <span className="font-mono font-semibold text-danger">{a.type}</span>
            <span className="text-muted">{name(a.memberId)}</span>
            <span className="text-xs text-faint">{t(`admin.alarmHint.${a.type === "NOSPACE" ? "NOSPACE" : "CORRUPT"}`)}</span>
            <div className="flex-1" />
            {!ov.readOnly && (
              <Button size="sm" variant="ghost" onClick={() => disarm(a.memberId, a.type)}>
                <BellOff className="h-3.5 w-3.5" />
                {t("admin.disarm")}
              </Button>
            )}
          </li>
        ))}
      </ul>
    </Card>
  );
}

export function Stat({ label, value, sub, tone }: { label: string; value: ReactNode; sub?: string; tone?: "danger" | "warning" }) {
  return (
    <Card className={cn("p-4", tone === "danger" && "border-danger/50", tone === "warning" && "border-warning/50")}>
      <div className="text-2xs font-semibold tracking-wider text-faint uppercase">{label}</div>
      <div className={cn("mt-1 truncate font-mono text-lg font-semibold", tone === "danger" && "text-danger", tone === "warning" && "text-warning")}>{value}</div>
      {sub && <div className="truncate text-xs text-muted" title={sub}>{sub}</div>}
    </Card>
  );
}

/** Avisa o sucesso e atualiza o painel de operações (audit trail). */
export function done(title: string, detail?: string) {
  useOperations.getState().bump();
  useActivity.getState().notify("success", title, detail);
}

/** Erro de uma operação administrativa. */
export function failed(err: unknown) {
  useOperations.getState().bump(); // falhas também vão para o audit trail
  useActivity.getState().notify("error", tr(errorKey(err)), errorDetail(err));
}
