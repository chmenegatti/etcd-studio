import { useEffect, useRef, useState } from "react";
import { AlertTriangle, Loader2, Pencil, Plus, Trash2 } from "lucide-react";
import * as MVCCService from "@bindings/service/mvccservice";
import type { ChangePage } from "@bindings/mvcc/models";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { errorDetail, errorKey } from "@/lib/errors";
import { displayOf } from "@/lib/keys";
import { formatBytes } from "@/lib/format";
import { useActivity } from "@/stores/activity";
import { useTimeline } from "@/stores/timeline";
import { currentLocale, useT } from "@/stores/settings";
import { openKey } from "@/features/explorer/actions";
import { tabId } from "@/stores/tabs";

/** Alterações recentes sob uma pasta, lidas do etcd (Watch a partir de uma revisão). */
export function FolderChangesDialog() {
  const req = useTimeline((s) => s.changes);
  const close = useTimeline((s) => s.closeChanges);
  if (!req) return null;
  return <ChangesBody key={`${req.connId}:${req.prefixId}`} connId={req.connId} prefixId={req.prefixId} onClose={close} />;
}

function ChangesBody({ connId, prefixId, onClose }: { connId: string; prefixId: string; onClose: () => void }) {
  const t = useT();
  const locale = currentLocale();
  const [page, setPage] = useState<ChangePage | null>(null);
  const [from, setFrom] = useState("");
  const [busy, setBusy] = useState(false);
  const seq = useRef(0);
  const folder = displayOf(prefixId) || "/";

  const load = async (start: number, append: boolean) => {
    const my = ++seq.current;
    setBusy(true);
    try {
      const p = await MVCCService.Changes(connId, prefixId, start);
      if (my !== seq.current) return;
      setPage((cur) => (append && cur ? { ...p, from: cur.from, compacted: cur.compacted, changes: [...(cur.changes ?? []), ...(p.changes ?? [])] } : p));
      if (!append) setFrom(String(p.from));
    } catch (err) {
      if (my === seq.current) useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
    } finally {
      if (my === seq.current) setBusy(false);
    }
  };
  useEffect(() => {
    void load(0, false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const open = (keyId: string) => {
    openKey(connId, keyId);
    useTimeline.getState().setPanel(tabId("key", connId, keyId), "mvcc");
    onClose();
  };
  const changes = page?.changes ?? [];

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={t("mvcc.changesTitle", { folder })}
      description={page ? t("mvcc.changesRange", { from: page.from, until: page.until, n: changes.length }) : undefined}
      closeLabel={t("common.close")}
      className="h-[min(720px,86vh)] w-[min(900px,92vw)]"
      footer={
        <>
          <label className="flex items-center gap-2 text-xs text-muted">
            {t("mvcc.changesFrom")}
            <input
              value={from}
              onChange={(e) => setFrom(e.target.value.replace(/\D/g, ""))}
              onKeyDown={(e) => e.key === "Enter" && void load(Number(from) || 0, false)}
              inputMode="numeric"
              className="h-8 w-32 rounded-lg border border-line-strong bg-bg/60 px-3 font-mono text-ui text-fg focus:border-accent-2 focus:outline-none"
            />
          </label>
          <Button size="sm" variant="ghost" disabled={busy} onClick={() => void load(Number(from) || 0, false)}>
            {t("mvcc.changesReload")}
          </Button>
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>{t("common.close")}</Button>
        </>
      }
    >
      <div className="flex flex-col gap-2">
        {page && page.compacted > 0 && (
          <p className="flex items-start gap-2 text-xs text-warning" data-compacted>
            <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            {t("mvcc.compacted", { rev: page.compacted })}
          </p>
        )}
        {page?.limited && <p className="text-xs text-muted" data-limited>{t("mvcc.changesLimited")}</p>}
        {page && changes.length === 0 && !busy && <p className="text-sm text-muted">{t("mvcc.changesEmpty")}</p>}
        {changes.length > 0 && (
          <table className="w-full text-ui" data-changes>
            <thead className="sticky top-0 bg-bg-elevated text-left text-xs text-muted">
              <tr>
                <th className="px-2 py-1 font-medium">{t("mvcc.revision")}</th>
                <th className="px-2 py-1 font-medium">{t("mvcc.change")}</th>
                <th className="px-2 py-1 font-medium">{t("diff.key")}</th>
                <th className="px-2 py-1 text-right font-medium">{t("mvcc.size")}</th>
              </tr>
            </thead>
            <tbody>
              {changes.map((c, i) => (
                <tr key={`${c.modRevision}:${c.keyId}:${i}`} className="border-t border-line/40 hover:bg-surface-hover">
                  <td className="px-2 py-1 font-mono text-xs text-muted">{c.modRevision}</td>
                  <td className="px-2 py-1 text-xs">
                    <span className="flex items-center gap-1.5">
                      {c.deleted ? <Trash2 className="h-3.5 w-3.5 text-danger" /> : c.created ? <Plus className="h-3.5 w-3.5 text-success" /> : <Pencil className="h-3.5 w-3.5 text-accent" />}
                      {c.deleted ? t("mvcc.kindDeleted") : c.created ? t("mvcc.kindCreated") : t("mvcc.kindUpdated", { v: c.version })}
                    </span>
                  </td>
                  <td className="px-2 py-1">
                    <button className="font-mono text-xs break-all text-fg hover:underline" onClick={() => open(c.keyId)} title={t("mvcc.openTimeline")}>
                      {c.key}
                    </button>
                  </td>
                  <td className="px-2 py-1 text-right text-xs text-muted">{c.deleted ? "—" : formatBytes(c.size, locale)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        <div className="flex justify-center py-2">
          {busy ? (
            <Loader2 className="h-4 w-4 animate-spin text-muted" />
          ) : (
            page &&
            page.next > 0 && (
              <Button size="sm" variant="ghost" onClick={() => void load(page.next, true)}>
                {t("mvcc.loadMore")}
              </Button>
            )
          )}
        </div>
      </div>
    </Dialog>
  );
}
