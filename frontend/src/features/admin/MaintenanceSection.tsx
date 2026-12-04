import { useEffect, useState } from "react";
import { Events } from "@wailsio/runtime";
import { Eraser, HardDrive, Loader2 } from "lucide-react";
import * as AdminService from "@bindings/service/adminservice";
import type { DefragProgress, DefragResult } from "@bindings/service/models";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Field, Input } from "@/components/ui/input";
import { errorKey } from "@/lib/errors";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";
import { useDialogs } from "@/stores/dialogs";
import { currentLocale, useT } from "@/stores/settings";
import { done, failed, type AdminCtx } from "./ClusterAdmin";

/** Compactação e desfragmentação: área separada, confirmação digitada. */
export function MaintenanceSection(ctx: AdminCtx) {
  const t = useT();
  return (
    <div className="flex flex-col gap-4">
      {ctx.ov.readOnly ? (
        <p className="text-xs text-muted">{t("admin.readOnlyNote")}</p>
      ) : (
        <p className="rounded-lg border border-warning/40 bg-warning/5 px-3 py-2 text-xs text-warning">{t("admin.maintenanceDanger")}</p>
      )}
      <CompactCard {...ctx} />
      <DefragCard {...ctx} />
    </div>
  );
}

function CompactCard({ connId, ov, reload }: AdminCtx) {
  const t = useT();
  const locale = currentLocale();
  const [keep, setKeep] = useState("1000");
  const [rev, setRev] = useState("");
  const [physical, setPhysical] = useState(true);
  const keepN = Number(keep) || 0;
  const target = rev ? Number(rev) : Math.max(ov.revision - keepN, 0);
  // revisão compactada desconhecida (sem permissão de leitura): o etcd valida
  const floor = ov.compactKnown ? ov.compactRevision : 0;
  const valid = target > floor && target <= ov.revision;

  const run = () =>
    useDialogs.getState().askConfirm({
      title: t("admin.compactTitle", { rev: target }),
      message: t("admin.compactMessage", { rev: target, discarded: Math.max(target - Math.max(floor, 1), 0) }),
      confirmLabel: t("admin.compact"),
      danger: true,
      typeToConfirm: ov.connName,
      onConfirm: async () => {
        try {
          const r = await AdminService.Compact(connId, target, physical, ov.connName);
          done(t("admin.compactDone", { rev: r.revision }), r.physicalPending ? t("admin.compactPending") : undefined);
        } catch (err) {
          failed(err);
        }
        await reload();
      },
    });

  return (
    <Card className="p-5" data-compact>
      <h2 className="mb-1 flex items-center gap-2 text-sm font-semibold">
        <Eraser className="h-4 w-4 text-accent" />
        {t("admin.compaction")}
      </h2>
      <p className="mb-4 text-xs text-muted">
        {t("admin.compactExplain", {
          current: ov.revision.toLocaleString(locale),
          compacted: !ov.compactKnown ? t("admin.compactUnknown") : ov.compactRevision ? ov.compactRevision.toLocaleString(locale) : t("admin.neverCompacted"),
        })}
      </p>
      <div className="flex flex-wrap items-end gap-4">
        <Field label={t("admin.keepLast")} htmlFor="cp-keep">
          <Input id="cp-keep" inputMode="numeric" className="w-36 font-mono" value={keep} disabled={!!rev} onChange={(e) => setKeep(e.target.value.replace(/\D/g, ""))} />
        </Field>
        <Field label={t("admin.orRevision")} htmlFor="cp-rev">
          <Input id="cp-rev" inputMode="numeric" className="w-40 font-mono" value={rev} placeholder={String(target)} onChange={(e) => setRev(e.target.value.replace(/\D/g, ""))} />
        </Field>
        <label className="flex h-8 items-center gap-2 text-sm">
          <input type="checkbox" className="accent-[var(--color-accent)]" checked={physical} onChange={(e) => setPhysical(e.target.checked)} />
          {t("admin.physical")}
        </label>
        <div className="flex-1" />
        {!ov.readOnly && (
          <Button variant="danger" disabled={!valid} onClick={run}>
            {t("admin.compactTo", { rev: target })}
          </Button>
        )}
      </div>
      {!valid && <p className="mt-2 text-xs text-warning">{t("admin.compactInvalid", { min: floor + 1, max: ov.revision })}</p>}
      <p className="mt-3 text-2xs text-faint">{t("admin.compactNote")}</p>
    </Card>
  );
}

function DefragCard({ connId, ov, reload }: AdminCtx) {
  const t = useT();
  const locale = currentLocale();
  const frags = ov.fragmentation ?? [];
  const [sel, setSel] = useState<string[]>(() => frags.filter((f) => f.recommend).map((f) => f.endpoint));
  const [busy, setBusy] = useState(false);
  const [results, setResults] = useState<DefragResult[] | null>(null);
  const [running, setRunning] = useState<string | null>(null);
  // Andamento membro a membro (o backend avisa cada início e fim).
  useEffect(
    () =>
      Events.On("admin:defrag", (ev: { data: DefragProgress }) => {
        const p = ev.data;
        if (p.connId !== connId) return;
        setRunning(p.running ? p.endpoint : null);
        if (p.result) setResults((rs) => [...(rs ?? []).filter((x) => x.endpoint !== p.endpoint), p.result!]);
      }),
    [connId],
  );
  const leaderEp = (ov.members ?? []).find((m) => m.isLeader)?.status?.endpoint;
  const toggle = (ep: string) => setSel((s) => (s.includes(ep) ? s.filter((x) => x !== ep) : [...s, ep]));

  const run = () =>
    useDialogs.getState().askConfirm({
      title: t("admin.defragTitle", { n: sel.length }),
      message: t("admin.defragMessage", { list: sel.join("\n") }),
      confirmLabel: t("admin.defrag"),
      danger: true,
      typeToConfirm: ov.connName,
      // A confirmação fecha logo; o andamento aparece na tabela.
      onConfirm: () => void runDefrag(),
    });
  const runDefrag = async () => {
    setBusy(true);
    setResults(null);
    try {
      const r = (await AdminService.Defragment(connId, sel, ov.connName)) ?? [];
      setResults(r);
      const ok = r.filter((x) => x.ok);
      const freed = ok.reduce((n, x) => n + Math.max(x.before - x.after, 0), 0);
      if (ok.length === r.length) done(t("admin.defragDone", { n: ok.length, freed: formatBytes(freed, locale) }));
      else failed({ cause: { code: r.find((x) => !x.ok && x.errorCode !== "skipped")?.errorCode ?? "internal" } });
    } catch (err) {
      failed(err);
    } finally {
      setBusy(false);
      setRunning(null);
    }
    await reload();
  };

  return (
    <Card className="p-5" data-defrag>
      <h2 className="mb-1 flex items-center gap-2 text-sm font-semibold">
        <HardDrive className="h-4 w-4 text-accent" />
        {t("admin.defragmentation")}
      </h2>
      <p className="mb-4 text-xs text-muted">{t("admin.defragExplain")}</p>
      <table className="w-full text-xs">
        <thead className="text-left text-2xs text-muted">
          <tr>
            <th className="w-6 py-1" />
            <th className="py-1 pr-3 font-medium">{t("overview.endpoint")}</th>
            <th className="py-1 pr-3 text-right font-medium">{t("overview.dbSize")}</th>
            <th className="py-1 pr-3 text-right font-medium">{t("admin.inUse")}</th>
            <th className="py-1 pr-3 text-right font-medium">{t("admin.free")}</th>
            <th className="py-1 pr-3 text-right font-medium">{t("admin.quotaUse")}</th>
            <th className="py-1 font-medium" />
          </tr>
        </thead>
        <tbody>
          {frags.map((f) => {
            const r = results?.find((x) => x.endpoint === f.endpoint);
            return (
              <tr key={f.endpoint} className="border-t border-line/40" data-frag={f.endpoint}>
                <td className="py-1.5">
                  {!ov.readOnly && (
                    <input
                      type="checkbox"
                      className="accent-[var(--color-accent)]"
                      checked={sel.includes(f.endpoint)}
                      onChange={() => toggle(f.endpoint)}
                      aria-label={t("admin.selectEndpoint", { ep: f.endpoint })}
                    />
                  )}
                </td>
                <td className="py-1.5 pr-3 font-mono break-all">
                  {f.endpoint}
                  {f.endpoint === leaderEp && <span className="ml-2 font-sans text-2xs text-warning">{t("overview.leader")}</span>}
                </td>
                <td className="py-1.5 pr-3 text-right font-mono">{formatBytes(f.dbSize, locale)}</td>
                <td className="py-1.5 pr-3 text-right font-mono">{formatBytes(f.inUse, locale)}</td>
                <td className={cn("py-1.5 pr-3 text-right font-mono", f.recommend && "text-warning")}>
                  {formatBytes(f.free, locale)} ({f.freePct.toLocaleString(locale)}%)
                </td>
                <td className={cn("py-1.5 pr-3 text-right font-mono", f.nearQuota && "text-danger")}>
                  {f.quotaBytes ? `${f.quotaPct.toLocaleString(locale)}% ${t("admin.ofQuota", { q: formatBytes(f.quotaBytes, locale) })}` : "—"}
                </td>
                <td className="py-1.5 text-xs">
                  {running === f.endpoint ? (
                    <span className="inline-flex items-center gap-1 text-accent"><Loader2 className="h-3 w-3 animate-spin" />{t("admin.defragRunning")}</span>
                  ) : r ? (
                    r.ok ? (
                      <span className="text-success">{t("admin.defragResult", { before: formatBytes(r.before, locale), after: formatBytes(r.after, locale), ms: r.durationMs })}</span>
                    ) : r.errorCode === "skipped" ? (
                      <span className="text-muted">{t("admin.defragSkipped")}</span>
                    ) : (
                      <span className="text-danger">{t(errorKey({ cause: { code: r.errorCode } }))}</span>
                    )
                  ) : (
                    f.recommend && <span className="rounded-full bg-warning/15 px-1.5 text-2xs text-warning">{t("admin.recommended")}</span>
                  )}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
      <div className="mt-4 flex items-center gap-3">
        <p className="flex-1 text-2xs text-faint">{t("admin.defragNote")}</p>
        {!ov.readOnly && (
          <Button variant="danger" disabled={sel.length === 0 || busy} onClick={run}>
            {busy && <Loader2 className="h-4 w-4 animate-spin" />}
            {t("admin.defragN", { n: sel.length })}
          </Button>
        )}
      </div>
    </Card>
  );
}
