import { useEffect, useRef, useState } from "react";
import { AlertTriangle, Download, GitCommitVertical, KeyRound, Loader2, Search, Trash2, X } from "lucide-react";
import * as MVCCService from "@bindings/service/mvccservice";
import type { Version } from "@bindings/mvcc/models";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { errorDetail, errorKey } from "@/lib/errors";
import { formatBytes } from "@/lib/format";
import { useActivity } from "@/stores/activity";
import { exportVersions } from "@/stores/timeline";
import { currentLocale, useT } from "@/stores/settings";

interface Props {
  connId: string;
  keyId: string;
  /** Muda quando a chave muda (escrita do app ou de fora): recarrega. */
  version: string;
  /** A chave não existe agora: a primeira página já procura a exclusão. */
  missing: boolean;
  /**
   * Abrir uma versão (comparar com a atual) ou duas (comparar entre si).
   * sameAsCurrent: a versão tem os mesmos bytes da atual (hash e tamanho).
   */
  onCompare: (a: Version | null, b: Version, sameAsCurrent: boolean) => void;
  onClose: () => void;
}

interface State {
  versions: Version[];
  next: number;
  needsScan: boolean;
  compacted: number;
}

const empty: State = { versions: [], next: 0, needsScan: false, compacted: 0 };

/** Linha do tempo da chave: as versões que o etcd ainda guarda (MVCC). */
export function VersionsPanel({ connId, keyId, version, missing, onCompare, onClose }: Props) {
  const t = useT();
  const locale = currentLocale();
  const [st, setSt] = useState<State>(empty);
  const [busy, setBusy] = useState(false);
  const [checked, setChecked] = useState<number[]>([]);
  const seq = useRef(0);

  const load = async (reset: boolean, scan: boolean) => {
    const my = ++seq.current;
    setBusy(true);
    try {
      const p = await MVCCService.Versions(connId, keyId, reset ? 0 : st.next, scan);
      if (my !== seq.current) return;
      setSt((cur) => ({
        versions: [...(reset ? [] : cur.versions), ...(p.versions ?? [])],
        next: p.next,
        needsScan: p.needsScan,
        compacted: p.compacted,
      }));
      if (reset) setChecked([]);
    } catch (err) {
      if (my === seq.current) useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
    } finally {
      if (my === seq.current) setBusy(false);
    }
  };

  /**
   * A chave mudou (escrita do app ou de fora): busca só o topo e junta as
   * versões novas, mantendo páginas e varreduras já feitas. Sem
   * sobreposição com o topo atual (muitas versões novas, outra incarnação),
   * recomeça.
   */
  const refresh = async () => {
    const my = ++seq.current;
    try {
      const p = await MVCCService.Versions(connId, keyId, 0, false);
      if (my !== seq.current) return;
      const fresh = p.versions ?? [];
      setSt((cur) => {
        const top = cur.versions[0]?.modRevision;
        const i = top === undefined ? -1 : fresh.findIndex((v) => v.modRevision === top);
        if (i < 0) return { versions: fresh, next: p.next, needsScan: p.needsScan, compacted: p.compacted };
        return { ...cur, versions: [...fresh.slice(0, i), ...cur.versions] };
      });
    } catch (err) {
      if (my === seq.current) useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
    }
  };

  const resetKey = `${connId}\n${keyId}\n${missing}`;
  const lastReset = useRef("");
  useEffect(() => {
    if (lastReset.current !== resetKey) {
      lastReset.current = resetKey;
      void load(true, missing);
    } else void refresh();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [resetKey, version]);

  const toggle = (rev: number) =>
    setChecked((c) => (c.includes(rev) ? c.filter((r) => r !== rev) : [...c, rev].slice(-2)));
  const live = !missing && st.versions[0] && !st.versions[0].deleted ? st.versions[0].modRevision : 0;
  const byRev = (r: number) => st.versions.find((v) => v.modRevision === r)!;
  const compareChecked = () => {
    const [x, y] = checked.map(byRev).sort((a, b) => a.modRevision - b.modRevision);
    onCompare(x, y, false);
  };
  const sameAsLive = (v: Version) => {
    const cur = live ? byRev(live) : undefined;
    return !!cur && cur.hash === v.hash && cur.size === v.size;
  };

  return (
    <aside aria-label={t("mvcc.title")} className="flex w-80 shrink-0 flex-col border-l border-line bg-surface/30">
      <div className="flex items-center gap-2 border-b border-line px-3 py-2 text-xs font-medium">
        <GitCommitVertical className="h-3.5 w-3.5 text-accent" />
        {t("mvcc.title")}
        <div className="flex-1" />
        <Button size="icon" variant="ghost" aria-label={t("mvcc.export")} title={t("mvcc.export")} onClick={() => void exportVersions(connId, keyId)}>
          <Download className="h-3.5 w-3.5" />
        </Button>
        <Button size="icon" variant="ghost" aria-label={t("common.close")} onClick={onClose}>
          <X className="h-3.5 w-3.5" />
        </Button>
      </div>
      <p className="border-b border-line px-3 py-2 text-2xs leading-4 text-faint">{t("mvcc.hint")}</p>
      {checked.length === 2 && (
        <div className="flex items-center gap-2 border-b border-line px-3 py-2">
          <span className="text-2xs text-muted">{t("mvcc.checked", { a: Math.min(...checked), b: Math.max(...checked) })}</span>
          <div className="flex-1" />
          <Button size="sm" onClick={compareChecked}>{t("mvcc.compare")}</Button>
        </div>
      )}
      <div className="min-h-0 flex-1 overflow-auto" data-timeline>
        {!busy && st.versions.length === 0 && !st.needsScan && !st.compacted && <p className="p-3 text-xs text-muted">{t("mvcc.empty")}</p>}
        {st.versions.map((v, i) => {
          const created = !v.deleted && v.modRevision === v.createRevision;
          const prev = st.versions[i - 1];
          return (
            <div key={v.modRevision}>
              {prev?.deleted && i > 0 && <div className="bg-surface/60 px-3 py-1 text-2xs text-faint">{t("mvcc.previousIncarnation")}</div>}
              <div
                data-rev={v.modRevision}
                className={cn("flex items-start gap-2 border-b border-line/60 px-3 py-2 text-xs hover:bg-surface-hover", checked.includes(v.modRevision) && "bg-accent/10")}
              >
                {!v.deleted ? (
                  <input
                    type="checkbox"
                    className="mt-0.5 accent-[var(--color-accent)]"
                    checked={checked.includes(v.modRevision)}
                    onChange={() => toggle(v.modRevision)}
                    aria-label={t("mvcc.select", { rev: v.modRevision })}
                  />
                ) : (
                  <Trash2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-danger" />
                )}
                <button
                  className="flex min-w-0 flex-1 flex-col gap-0.5 text-left disabled:cursor-default"
                  disabled={v.deleted}
                  onClick={() => onCompare(null, v, sameAsLive(v))}
                  title={v.deleted ? undefined : t("mvcc.openVersion")}
                >
                  <span className="flex items-center gap-2">
                    <span className="font-mono font-medium text-fg">rev {v.modRevision}</span>
                    {v.modRevision === live && <span className="rounded-full bg-success/15 px-1.5 text-2xs text-success">{t("mvcc.current")}</span>}
                    {created && <span className="rounded-full bg-accent/15 px-1.5 text-2xs text-accent">{t("mvcc.created")}</span>}
                    {v.lease !== 0 && <KeyRound className="h-3 w-3 text-muted" aria-label={t("viewer.lease")} />}
                  </span>
                  {v.deleted ? (
                    <span className="text-2xs text-danger">{t("mvcc.deletedAt")}</span>
                  ) : (
                    <span className="font-mono text-2xs text-muted">
                      v{v.version} · {formatBytes(v.size, locale)} · {v.format} · #{v.hash}
                    </span>
                  )}
                </button>
              </div>
            </div>
          );
        })}
        {st.compacted > 0 && (
          <p className="flex items-start gap-2 p-3 text-xs text-warning" data-compacted>
            <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            {t("mvcc.compacted", { rev: st.compacted })}
          </p>
        )}
        <div className="flex flex-col items-center gap-1 p-3">
          {busy && <Loader2 className="h-4 w-4 animate-spin text-muted" />}
          {!busy && st.next > 0 && !st.needsScan && (
            <Button size="sm" variant="ghost" onClick={() => void load(false, false)}>
              {t("mvcc.loadMore")}
            </Button>
          )}
          {!busy && st.needsScan && (
            <>
              <Button size="sm" variant="ghost" onClick={() => void load(false, true)}>
                <Search className="h-3.5 w-3.5" />
                {t("mvcc.scanOlder")}
              </Button>
              <span className="text-center text-2xs text-faint">{t("mvcc.scanHint", { rev: st.next + 1 })}</span>
            </>
          )}
        </div>
      </div>
    </aside>
  );
}
