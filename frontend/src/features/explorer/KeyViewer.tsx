import { useEffect, useRef, useState, type ReactNode } from "react";
import { AlertTriangle, Binary, Copy, FileX, Pin, RefreshCw, Star } from "lucide-react";
import * as KeysService from "@bindings/service/keysservice";
import type { KeyValue } from "@bindings/explorer/models";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";
import { displayOf } from "@/lib/keys";
import { errorCode, errorDetail, errorKey } from "@/lib/errors";
import { formatBytes } from "@/lib/format";
import { useConnections } from "@/stores/connections";
import { useExplorer } from "@/stores/explorer";
import { useActivity } from "@/stores/activity";
import { currentLocale, useT } from "@/stores/settings";
import { Breadcrumb } from "./Breadcrumb";
import { copyText, copyValue, openDir } from "./actions";
import type { MessageKey } from "@/lib/i18n";

/** Visualizador de chave (somente leitura nesta etapa). */
export function KeyViewer({ connId, keyId }: { connId: string; keyId: string }) {
  const t = useT();
  const sep = useConnections((s) => s.connections.find((c) => c.id === connId)?.separator || "/");
  const version = useExplorer((s) => (s.trees[connId]?.keyVersions[keyId] ?? 0) + (s.trees[connId]?.epoch ?? 0) * 1e6);
  const prefs = useExplorer((s) => s.trees[connId]?.prefs);
  const toggleBookmark = useExplorer((s) => s.toggleBookmark);
  const notify = useActivity((s) => s.notify);
  const [kv, setKv] = useState<KeyValue | null>(null);
  const [state, setState] = useState<"loading" | "ok" | "missing" | "error">("loading");
  const [err, setErr] = useState("");
  const [changed, setChanged] = useState(false);
  const first = useRef(true);
  const path = displayOf(keyId);

  const load = async (external = false) => {
    try {
      const v = await KeysService.GetKey(connId, keyId);
      setKv((prev) => {
        if (external && prev && prev.modRevision !== v.modRevision) setChanged(true);
        return v;
      });
      setState("ok");
    } catch (e) {
      if (errorCode(e) === "not_found") {
        setState("missing");
        if (external) notify("info", t("viewer.deletedOutside", { key: path }));
      } else {
        setState("error");
        setErr(`${t(errorKey(e))} — ${errorDetail(e)}`);
      }
    }
  };

  useEffect(() => {
    void load(!first.current);
    first.current = false;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connId, keyId, version]);

  const isFav = (prefs?.favorites ?? []).some((b) => !b.isDir && b.id === keyId);
  const isPinned = (prefs?.pinned ?? []).some((b) => !b.isDir && b.id === keyId);
  const locale = currentLocale();

  return (
    <div className="flex h-full flex-col">
      <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-line px-4 py-2">
        <Breadcrumb id={keyId} sep={sep} onDir={(p) => openDir(connId, p)} />
        <div className="flex-1" />
        <Button size="sm" variant="ghost" onClick={() => void copyText(path)}>
          <Copy className="h-3.5 w-3.5" />
          {t("tree.copyPath")}
        </Button>
        <Button size="sm" variant="ghost" onClick={() => void copyValue(connId, keyId)} disabled={state !== "ok"}>
          <Copy className="h-3.5 w-3.5" />
          {kv?.base64 ? t("viewer.copyBase64") : t("tree.copyValue")}
        </Button>
        <Button size="icon" variant="ghost" aria-label={isFav ? t("tree.unfavorite") : t("tree.favorite")} title={isFav ? t("tree.unfavorite") : t("tree.favorite")}
          onClick={() => void toggleBookmark(connId, "favorite", { id: keyId, path, isDir: false })}>
          <Star className={cn("h-3.5 w-3.5", isFav && "fill-warning text-warning")} />
        </Button>
        <Button size="icon" variant="ghost" aria-label={isPinned ? t("tree.unpin") : t("tree.pin")} title={isPinned ? t("tree.unpin") : t("tree.pin")}
          onClick={() => void toggleBookmark(connId, "pinned", { id: keyId, path, isDir: false })}>
          <Pin className={cn("h-3.5 w-3.5", isPinned && "text-accent")} />
        </Button>
        <Button size="icon" variant="ghost" aria-label={t("tree.refresh")} title={t("tree.refresh")} onClick={() => { setChanged(false); void load(); }}>
          <RefreshCw className="h-3.5 w-3.5" />
        </Button>
      </div>

      {state === "loading" && (
        <div className="flex flex-col gap-3 p-5">
          <Skeleton className="h-16" />
          <Skeleton className="h-64" />
        </div>
      )}
      {state === "missing" && <Empty icon={<FileX className="h-6 w-6" />} text={t("viewer.missing")} />}
      {state === "error" && <Empty icon={<AlertTriangle className="h-6 w-6 text-danger" />} text={err} />}

      {state === "ok" && kv && (
        <div className="flex min-h-0 flex-1 flex-col gap-3 p-4">
          {changed && (
            <div className="flex items-center gap-2 rounded-lg border border-accent-2/40 bg-accent-2/10 px-3 py-1.5 text-xs text-accent-2-light">
              <RefreshCw className="h-3.5 w-3.5" />
              {t("viewer.changedOutside", { rev: kv.modRevision })}
              <button className="ml-auto text-muted hover:text-fg" onClick={() => setChanged(false)}>{t("common.close")}</button>
            </div>
          )}
          <dl className="grid shrink-0 grid-cols-2 gap-x-6 gap-y-1.5 rounded-xl border border-line bg-surface/50 px-4 py-3 text-xs md:grid-cols-4">
            <Meta k={t("viewer.format")} v={t(`format.${kv.format}` as MessageKey)} />
            <Meta k={t("viewer.size")} v={`${formatBytes(kv.size, locale)}${kv.size >= 1024 ? ` (${kv.size.toLocaleString(locale)} B)` : ""}`} />
            <Meta k={t("viewer.version")} v={kv.version.toLocaleString(locale)} />
            <Meta k={t("viewer.lease")} v={kv.lease ? `${kv.lease.toString(16)} · ${kv.leaseTtl >= 0 ? t("viewer.ttl", { s: kv.leaseTtl }) : t("viewer.ttlUnknown")}` : t("viewer.noLease")} />
            <Meta k={t("viewer.createRevision")} v={kv.createRevision.toLocaleString(locale)} />
            <Meta k={t("viewer.modRevision")} v={kv.modRevision.toLocaleString(locale)} />
            <Meta k={t("viewer.readAt")} v={kv.revision.toLocaleString(locale)} />
            {kv.binaryKey && <Meta k={t("viewer.keyName")} v={t("viewer.binaryKey")} />}
          </dl>
          {kv.truncated && (
            <p className="flex shrink-0 items-center gap-2 text-xs text-warning">
              <AlertTriangle className="h-3.5 w-3.5" />
              {t("viewer.truncated", { size: formatBytes(kv.size, locale) })}
            </p>
          )}
          <Value kv={kv} />
        </div>
      )}
    </div>
  );
}

function Value({ kv }: { kv: KeyValue }) {
  const t = useT();
  if (kv.format === "empty") return <Empty icon={<FileX className="h-6 w-6" />} text={t("viewer.emptyValue")} />;
  if (kv.format === "binary" || kv.format === "kubernetes") {
    return (
      <div className="flex min-h-0 flex-1 flex-col gap-2">
        <p className="flex items-center gap-2 text-xs text-muted">
          <Binary className="h-3.5 w-3.5 text-warning" />
          {kv.format === "kubernetes" ? t("viewer.kubernetes") : t("viewer.binary")}
        </p>
        <pre className="min-h-0 flex-1 overflow-auto rounded-xl border border-line bg-bg/60 p-3 font-mono text-xs leading-5 text-muted select-text">{kv.hex}</pre>
      </div>
    );
  }
  const lines = kv.text.split("\n");
  const width = String(lines.length).length;
  return (
    <div className="min-h-0 flex-1 overflow-auto rounded-xl border border-line bg-bg/60 font-mono text-[13px] leading-5">
      <table className="w-full border-collapse">
        <tbody>
          {lines.map((l, i) => (
            <tr key={i}>
              <td className="sticky left-0 bg-bg/90 pr-3 pl-3 text-right align-top text-faint select-none" style={{ width: `${width + 2}ch` }}>
                {i + 1}
              </td>
              <td className="pr-4 whitespace-pre text-fg select-text">{l || " "}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Meta({ k, v }: { k: string; v: string }) {
  return (
    <div className="flex min-w-0 flex-col">
      <dt className="text-faint">{k}</dt>
      <dd className="truncate font-mono text-fg select-text">{v}</dd>
    </div>
  );
}

function Empty({ icon, text }: { icon: ReactNode; text: string }) {
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-2 p-8 text-center text-muted">
      {icon}
      <p className="max-w-lg text-sm break-words select-text">{text}</p>
    </div>
  );
}
