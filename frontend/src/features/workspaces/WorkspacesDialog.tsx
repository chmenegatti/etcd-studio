import { useEffect, useState } from "react";
import { ArrowRightLeft, Check, Pencil, Plus, Trash2, X } from "lucide-react";
import * as WorkspaceService from "@bindings/service/workspaceservice";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Field, Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { errorCode, errorDetail, errorDetails, errorKey } from "@/lib/errors";
import type { MessageKey } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import { useActivity } from "@/stores/activity";
import { useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { releaseConnection, openWorkWarning } from "@/features/connections/release";
import { t as tr, useT } from "@/stores/settings";
import { useWorkspaces, workspaceName } from "@/stores/workspaces";
import { switchWorkspace } from "./switch";

/** Erro de workspace com o motivo traduzido. */
export function wsErrorText(err: unknown): string {
  const d = errorDetails(err);
  if (errorCode(err) === "invalid_argument" && d.reason?.startsWith("workspace_")) return tr(`ws.err.${d.reason}` as MessageKey, d);
  return `${tr(errorKey(err))} — ${errorDetail(err)}`;
}

/** Gerenciar workspaces: criar, renomear, trocar e excluir. */
export function WorkspacesDialog() {
  const t = useT();
  const { list, active, manageOpen, setManage } = useWorkspaces();
  const [name, setName] = useState("");
  const [desc, setDesc] = useState("");
  const [copy, setCopy] = useState(true);
  const [edit, setEdit] = useState<{ id: string; name: string; desc: string } | null>(null);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (manageOpen) {
      setErr("");
      setEdit(null);
      void useWorkspaces.getState().load().catch(() => {});
    }
  }, [manageOpen]);
  if (!manageOpen) return null;

  const create = async () => {
    setBusy(true);
    setErr("");
    try {
      const w = await WorkspaceService.Create(name, desc, copy);
      await useWorkspaces.getState().load();
      setName("");
      setDesc("");
      useActivity.getState().notify("success", t("ws.created"), workspaceName(w));
    } catch (e) {
      setErr(wsErrorText(e));
    } finally {
      setBusy(false);
    }
  };

  const saveEdit = async () => {
    if (!edit) return;
    setErr("");
    try {
      await WorkspaceService.Update(edit.id, edit.name, edit.desc);
      await useWorkspaces.getState().load();
      setEdit(null);
    } catch (e) {
      setErr(wsErrorText(e));
    }
  };

  const remove = (id: string) => {
    const w = list.find((x) => x.id === id);
    if (!w) return;
    useDialogs.getState().askConfirm({
      title: t("ws.deleteTitle"),
      message: t("ws.deleteMsg", { name: workspaceName(w), n: w.connections }),
      confirmLabel: t("ws.delete"),
      danger: true,
      typeToConfirm: w.name,
      onConfirm: async () => {
        await WorkspaceService.Delete(id, w.name);
        await useWorkspaces.getState().load();
        useActivity.getState().notify("success", t("ws.deleted"), workspaceName(w));
      },
    });
  };

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && setManage(false)}
      title={t("ws.manageTitle")}
      description={t("ws.intro")}
      closeLabel={t("common.close")}
      className="w-[min(720px,94vw)]"
    >
      <div className="flex flex-col gap-4">
        <ul className="flex flex-col gap-1.5" data-workspace-list>
          {list.map((w) => (
            <li key={w.id} className={cn("flex items-center gap-3 rounded-xl border border-line px-3 py-2", w.id === active && "border-accent/60 bg-accent/5")} data-workspace-row={workspaceName(w)}>
              {edit?.id === w.id ? (
                <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                  <Input aria-label={t("ws.name")} value={edit.name} placeholder={w.id === "default" ? t("ws.defaultName") : ""} onChange={(e) => setEdit({ ...edit, name: e.target.value })} maxLength={60} autoFocus />
                  <Input aria-label={t("ws.description")} value={edit.desc} placeholder={t("ws.description")} onChange={(e) => setEdit({ ...edit, desc: e.target.value })} maxLength={500} />
                </div>
              ) : (
                <div className="min-w-0 flex-1">
                  <p className="flex items-center gap-2 truncate text-sm font-medium text-fg">
                    {workspaceName(w)}
                    {w.id === active && <span className="rounded bg-accent/15 px-1.5 py-0.5 text-2xs text-accent">{t("ws.active")}</span>}
                  </p>
                  <p className="truncate text-xs text-faint">
                    {t("ws.connCount", { n: w.connections })}
                    {w.description ? ` · ${w.description}` : ""}
                  </p>
                </div>
              )}
              {edit?.id === w.id ? (
                <>
                  <Button size="icon" variant="ghost" aria-label={t("common.save")} title={t("common.save")} onClick={() => void saveEdit()}>
                    <Check className="h-4 w-4" />
                  </Button>
                  <Button size="icon" variant="ghost" aria-label={t("common.cancel")} title={t("common.cancel")} onClick={() => setEdit(null)}>
                    <X className="h-4 w-4" />
                  </Button>
                </>
              ) : (
                <>
                  {w.id !== active && (
                    <Button size="sm" variant="ghost" onClick={() => { setManage(false); void switchWorkspace(w.id); }} data-workspace-switch={workspaceName(w)}>
                      <ArrowRightLeft className="h-3.5 w-3.5" />
                      {t("ws.switch")}
                    </Button>
                  )}
                  <Button size="icon" variant="ghost" aria-label={t("ws.rename")} title={t("ws.rename")} onClick={() => setEdit({ id: w.id, name: w.name, desc: w.description })}>
                    <Pencil className="h-3.5 w-3.5" />
                  </Button>
                  <Button
                    size="icon"
                    variant="ghost"
                    aria-label={t("ws.delete")}
                    title={w.id === "default" ? t("ws.err.workspace_default") : w.id === active ? t("ws.err.workspace_active") : t("ws.delete")}
                    disabled={w.id === "default" || w.id === active}
                    onClick={() => remove(w.id)}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </Button>
                </>
              )}
            </li>
          ))}
        </ul>

        <form
          className="flex flex-col gap-3 rounded-xl border border-line p-3"
          onSubmit={(e) => {
            e.preventDefault();
            void create();
          }}
          data-workspace-new
        >
          <p className="text-xs font-semibold text-muted">{t("ws.new")}</p>
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            <Field label={t("ws.name")} htmlFor="ws-name">
              <Input id="ws-name" value={name} onChange={(e) => setName(e.target.value)} maxLength={60} />
            </Field>
            <Field label={t("ws.description")} htmlFor="ws-desc">
              <Input id="ws-desc" value={desc} onChange={(e) => setDesc(e.target.value)} maxLength={500} />
            </Field>
          </div>
          <label className="flex items-center gap-3 text-xs text-muted">
            <Switch checked={copy} onCheckedChange={setCopy} label={t("ws.copySettings")} />
            {t("ws.copySettings")}
          </label>
          <div className="flex items-center gap-2">
            <p className="flex-1 text-xs text-faint">{t("ws.newHint")}</p>
            <Button type="submit" size="sm" disabled={busy || !name.trim()}>
              <Plus className="h-3.5 w-3.5" />
              {t("ws.create")}
            </Button>
          </div>
        </form>
        {err && <p className="text-xs text-danger" role="alert">{err}</p>}
      </div>
    </Dialog>
  );
}

/** Mover uma conexão para outro workspace (com marcações e documentação). */
export function MoveConnectionDialog() {
  const t = useT();
  const { list, active, moveConn, setMoveConn } = useWorkspaces();
  const conn = useConnections((s) => s.connections.find((c) => c.id === moveConn));
  const [target, setTarget] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const others = list.filter((w) => w.id !== active);

  useEffect(() => {
    if (moveConn) {
      setErr("");
      void useWorkspaces.getState().load().catch(() => {});
    }
  }, [moveConn]);
  useEffect(() => {
    if (!others.some((w) => w.id === target)) setTarget(others[0]?.id ?? "");
  }, [others, target]);
  if (!moveConn || !conn) return null;
  const warning = openWorkWarning(conn.id);

  const move = async () => {
    setBusy(true);
    setErr("");
    try {
      await WorkspaceService.MoveConnection(conn.id, target);
      releaseConnection(conn.id);
      await useConnections.getState().load();
      await useWorkspaces.getState().load();
      useActivity.getState().notify("success", t("ws.moved"), t("ws.movedDetail", { conn: conn.name, ws: workspaceName(list.find((w) => w.id === target)) }));
      setMoveConn(null);
    } catch (e) {
      setErr(wsErrorText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && setMoveConn(null)}
      title={t("ws.moveTitle", { name: conn.name })}
      description={t("ws.moveHint")}
      closeLabel={t("common.close")}
      className="w-[min(480px,92vw)]"
      footer={
        <>
          <div className="flex-1" />
          <Button variant="ghost" onClick={() => setMoveConn(null)}>{t("common.cancel")}</Button>
          <Button onClick={() => void move()} disabled={busy || !target} data-move-conn>
            {t("ws.move")}
          </Button>
        </>
      }
    >
      {others.length === 0 ? (
        <p className="text-sm text-muted">{t("ws.moveNone")}</p>
      ) : (
        <Field label={t("ws.target")} htmlFor="ws-target">
          <select id="ws-target" value={target} onChange={(e) => setTarget(e.target.value)} className="h-8 rounded-lg border border-line-strong bg-bg/60 px-2 text-ui text-fg">
            {others.map((w) => (
              <option key={w.id} value={w.id}>
                {workspaceName(w)}
              </option>
            ))}
          </select>
        </Field>
      )}
      {warning && <p className="mt-3 text-xs text-warning" data-move-warning>{warning}</p>}
      {err && <p className="mt-3 text-xs text-danger" role="alert">{err}</p>}
    </Dialog>
  );
}
