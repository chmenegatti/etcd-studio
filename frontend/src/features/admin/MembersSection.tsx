import { useEffect, useState } from "react";
import { ArrowUpCircle, Copy, Crown, Loader2, Pencil, Plus, Trash2 } from "lucide-react";
import * as AdminService from "@bindings/service/adminservice";
import type { Impact } from "@bindings/admin/models";
import type { MemberView } from "@bindings/service/models";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Dialog } from "@/components/ui/dialog";
import { Field, Input, Textarea } from "@/components/ui/input";
import { errorCode } from "@/lib/errors";
import { Clipboard } from "@wailsio/runtime";
import { useActivity } from "@/stores/activity";
import { useDialogs } from "@/stores/dialogs";
import { t as tr, useT } from "@/stores/settings";
import { done, failed, type AdminCtx } from "./ClusterAdmin";

/** Rótulo digitado para remover: o nome, ou o ID se ainda não subiu. */
const label = (m: MemberView) => m.name || m.id;

/** Texto do impacto sobre o quorum, mostrado antes de confirmar. */
export function impactText(im: Impact, removing: boolean): string {
  const lines: string[] = [];
  if (im.isLearner) {
    lines.push(tr("admin.impact.learner"));
  } else {
    lines.push(
      tr("admin.impact.quorum", {
        before: im.before.voters,
        after: im.after.voters,
        q: im.after.quorum,
        lose: Math.max(im.after.canLose, 0),
      }),
    );
    if (im.uncertain) lines.push(tr("admin.impact.uncertain"));
    if (im.lastVoter) lines.push(tr("admin.impact.lastVoter"));
    else if (im.losesQuorum) lines.push(tr(removing ? "admin.impact.losesQuorum" : "admin.impact.losesQuorumAdd"));
    else if (im.reducesTolerance) lines.push(tr(removing ? "admin.impact.reduces" : "admin.impact.reducesAdd"));
  }
  if (removing && im.isLeader) lines.push(tr("admin.impact.leader"));
  if (removing && im.unhealthy) lines.push(tr("admin.impact.unhealthy"));
  return lines.join("\n\n");
}

export function MembersSection({ connId, ov, reload }: AdminCtx) {
  const t = useT();
  const [dialog, setDialog] = useState<{ mode: "add" } | { mode: "update"; member: MemberView } | null>(null);
  const members = ov.members ?? [];
  const canWrite = !ov.readOnly;

  const remove = async (m: MemberView) => {
    let im: Impact;
    try {
      im = await AdminService.MemberImpact(connId, m.id, false);
    } catch (err) {
      failed(err);
      return;
    }
    if (im.lastVoter || im.losesQuorum) {
      useActivity.getState().notify("error", t("admin.removeBlocked"), impactText(im, true));
      return;
    }
    useDialogs.getState().askConfirm({
      title: t("admin.removeTitle", { name: label(m) }),
      message: impactText(im, true),
      confirmLabel: t("admin.remove"),
      danger: true,
      typeToConfirm: label(m),
      onConfirm: async () => {
        await AdminService.RemoveMember(connId, m.id, label(m));
        done(t("admin.removed", { name: label(m) }));
        await reload();
      },
    });
  };

  const promote = (m: MemberView) =>
    useDialogs.getState().askConfirm({
      title: t("admin.promoteTitle", { name: label(m) }),
      message: t("admin.promoteMessage"),
      confirmLabel: t("admin.promote"),
      typeToConfirm: ov.connName,
      onConfirm: async () => {
        await AdminService.PromoteMember(connId, m.id, ov.connName);
        done(t("admin.promoted", { name: label(m) }));
        await reload();
      },
    });

  return (
    <div className="flex flex-col gap-4">
      {canWrite ? (
        <p className="rounded-lg border border-warning/40 bg-warning/5 px-3 py-2 text-xs text-warning">{t("admin.membersDanger")}</p>
      ) : (
        <p className="text-xs text-muted">{t("admin.readOnlyNote")}</p>
      )}
      <Card className="overflow-x-auto p-5">
        <div className="mb-3 flex items-center gap-3">
          <h2 className="text-2xs font-semibold tracking-wider text-faint uppercase">{t("overview.members", { count: members.length })}</h2>
          <span className="text-xs text-muted">{t("admin.quorumHealthy", { healthy: ov.quorum.healthyVoters, voters: ov.quorum.voters })}</span>
          <div className="flex-1" />
          {canWrite && (
            <Button size="sm" variant="selected" onClick={() => setDialog({ mode: "add" })}>
              <Plus className="h-3.5 w-3.5" />
              {t("admin.addMember")}
            </Button>
          )}
        </div>
        <table className="w-full text-xs" data-members>
          <thead className="text-left text-2xs text-muted">
            <tr>
              <th className="py-1 pr-3 font-medium">{t("admin.name")}</th>
              <th className="py-1 pr-3 font-medium">ID</th>
              <th className="py-1 pr-3 font-medium">{t("admin.role")}</th>
              <th className="py-1 pr-3 font-medium">{t("admin.situation")}</th>
              <th className="py-1 pr-3 font-medium">{t("admin.peerUrls")}</th>
              <th className="py-1 pr-3 font-medium">{t("admin.clientUrls")}</th>
              <th className="py-1 font-medium" />
            </tr>
          </thead>
          <tbody>
            {members.map((m) => (
              <tr key={m.id} className="border-t border-line/40 align-top" data-member={m.id}>
                <td className="py-1.5 pr-3 font-medium">{m.name || <span className="text-faint italic">{t("admin.notStarted")}</span>}</td>
                <td className="py-1.5 pr-3 font-mono">{m.id}</td>
                <td className="py-1.5 pr-3">
                  {m.isLeader ? (
                    <span className="inline-flex items-center gap-1"><Crown className="h-3 w-3 text-warning" />{t("overview.leader")}</span>
                  ) : m.isLearner ? t("overview.learner") : t("admin.follower")}
                </td>
                <td className="py-1.5 pr-3">
                  {m.reach === "ok" ? (
                    <span className="text-success">{t("admin.healthy")}</span>
                  ) : m.reach === "not_started" ? (
                    <span className="text-warning">{t("admin.notStarted")}</span>
                  ) : m.reach === "not_visible" ? (
                    <span className="text-muted" title={t("admin.notVisibleHint")}>{t("admin.notVisible")}</span>
                  ) : (
                    <span className="text-danger">{t("admin.noResponse")}</span>
                  )}
                </td>
                <td className="py-1.5 pr-3 font-mono break-all">{(m.peerUrls ?? []).join(", ")}</td>
                <td className="py-1.5 pr-3 font-mono break-all">{(m.clientUrls ?? []).join(", ") || "—"}</td>
                <td className="py-1.5 whitespace-nowrap">
                  {canWrite && (
                    <span className="flex justify-end gap-1">
                      {m.isLearner && (
                        <Button size="icon" variant="ghost" title={t("admin.promote")} aria-label={`${t("admin.promote")} ${label(m)}`} onClick={() => promote(m)}>
                          <ArrowUpCircle className="h-3.5 w-3.5" />
                        </Button>
                      )}
                      <Button size="icon" variant="ghost" title={t("admin.updateUrls")} aria-label={`${t("admin.updateUrls")} ${label(m)}`} onClick={() => setDialog({ mode: "update", member: m })}>
                        <Pencil className="h-3.5 w-3.5" />
                      </Button>
                      <Button size="icon" variant="ghost" title={t("admin.remove")} aria-label={`${t("admin.remove")} ${label(m)}`} onClick={() => void remove(m)}>
                        <Trash2 className="h-3.5 w-3.5 text-danger" />
                      </Button>
                    </span>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </Card>
      {dialog && <MemberDialog connId={connId} connName={ov.connName} req={dialog} onClose={() => setDialog(null)} onDone={reload} />}
    </div>
  );
}

/** Adicionar membro (com o impacto no quorum e a configuração para subir) ou trocar as URLs de peer. */
function MemberDialog({
  connId,
  connName,
  req,
  onClose,
  onDone,
}: {
  connId: string;
  connName: string;
  req: { mode: "add" } | { mode: "update"; member: MemberView };
  onClose: () => void;
  onDone: () => Promise<void>;
}) {
  const t = useT();
  const adding = req.mode === "add";
  const [name, setName] = useState("");
  const [urls, setUrls] = useState(adding ? "" : (req.member.peerUrls ?? []).join("\n"));
  const [learner, setLearner] = useState(true);
  const [typed, setTyped] = useState("");
  const [impact, setImpact] = useState<Impact | null>(null);
  const [busy, setBusy] = useState(false);
  const [env, setEnv] = useState("");

  useEffect(() => {
    if (!adding) return;
    let alive = true;
    AdminService.MemberImpact(connId, "", learner)
      .then((im) => alive && setImpact(im))
      .catch(() => alive && setImpact(null));
    return () => {
      alive = false;
    };
  }, [adding, connId, learner]);

  const list = urls.split(/[\s,]+/).filter(Boolean);
  const submit = async () => {
    setBusy(true);
    try {
      if (adding) {
        const r = await AdminService.AddMember(connId, name.trim(), list, learner, typed);
        done(t("admin.added", { id: r.member.id }));
        setEnv(r.env);
      } else {
        await AdminService.UpdateMember(connId, req.member.id, list, typed);
        done(t("admin.updated", { name: label(req.member) }));
        onClose();
      }
      await onDone();
    } catch (err) {
      failed(err);
      if (errorCode(err) === "quorum_risk") setLearner(true);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={adding ? t("admin.addMember") : t("admin.updateTitle", { name: label(req.member) })}
      description={adding ? t("admin.addHint") : t("admin.updateHint")}
      closeLabel={t("common.close")}
      className="w-[min(620px,92vw)]"
      footer={
        env ? (
          <>
            <div className="flex-1" />
            <Button onClick={onClose}>{t("common.close")}</Button>
          </>
        ) : (
          <>
            <div className="flex-1" />
            <Button variant="ghost" onClick={onClose}>{t("common.cancel")}</Button>
            <Button variant="danger" disabled={busy || typed !== connName || list.length === 0 || (adding && !!impact?.losesQuorum)} onClick={() => void submit()}>
              {busy && <Loader2 className="h-4 w-4 animate-spin" />}
              {adding ? t("admin.addMember") : t("admin.updateUrls")}
            </Button>
          </>
        )
      }
    >
      {env ? (
        <div className="flex flex-col gap-3">
          <p className="text-sm">{t("admin.addedNext")}</p>
          <pre className="rounded-lg border border-line bg-bg/60 p-3 font-mono text-xs whitespace-pre-wrap select-text" data-env>{env}</pre>
          <Button size="sm" variant="ghost" className="self-start" onClick={() => void Clipboard.SetText(env)}>
            <Copy className="h-3.5 w-3.5" />
            {t("common.copy")}
          </Button>
        </div>
      ) : (
        <div className="flex flex-col gap-3">
          {adding && (
            <Field label={t("admin.newName")} htmlFor="mb-name">
              <Input id="mb-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="etcd4" />
            </Field>
          )}
          <Field label={t("admin.peerUrlsField")} htmlFor="mb-urls">
            <Textarea id="mb-urls" rows={2} value={urls} onChange={(e) => setUrls(e.target.value)} placeholder="https://10.0.0.4:2380" />
          </Field>
          {adding && (
            <>
              <label className="flex items-start gap-2 text-sm">
                <input type="checkbox" className="mt-1 accent-[var(--color-accent)]" checked={learner} onChange={(e) => setLearner(e.target.checked)} />
                <span>
                  {t("admin.asLearner")}
                  <span className="block text-xs text-muted">{t("admin.asLearnerHint")}</span>
                </span>
              </label>
              {impact && (
                <p className={"rounded-lg border px-3 py-2 text-xs whitespace-pre-line " + (impact.losesQuorum ? "border-danger/50 text-danger" : impact.reducesTolerance ? "border-warning/50 text-warning" : "border-line text-muted")} data-impact>
                  {impactText(impact, false)}
                </p>
              )}
            </>
          )}
          <Field label={t("confirm.typeToConfirm", { text: connName })} htmlFor="mb-confirm">
            <Input id="mb-confirm" value={typed} onChange={(e) => setTyped(e.target.value)} />
          </Field>
        </div>
      )}
    </Dialog>
  );
}
