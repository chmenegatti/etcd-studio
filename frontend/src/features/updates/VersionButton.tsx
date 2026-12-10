import { useEffect, useState } from "react";
import { Popover } from "radix-ui";
import { Browser } from "@wailsio/runtime";
import { Download, ExternalLink, FolderOpen, RefreshCw, RotateCw } from "lucide-react";
import * as AppService from "@bindings/service/appservice";
import { Button } from "@/components/ui/button";
import { useT } from "@/stores/settings";
import { useUpdates } from "@/stores/updates";
import type { MessageKey } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import { installUpdate, updateFailed } from "./install";

const mb = (n: number) => (n / (1 << 20)).toFixed(1);

/**
 * Versão no canto do rodapé. Clicar abre um painel que verifica a última
 * release (pedido explícito: vale mesmo com a verificação automática
 * desligada) e, havendo versão nova, baixa e instala com um botão.
 */
export function VersionButton({ version }: { version: string }) {
  const t = useT();
  const { info, progress, busy, load, check, download } = useUpdates();
  const [open, setOpen] = useState(false);
  useEffect(() => {
    void load().catch(() => {});
  }, [load]);

  const onOpenChange = (o: boolean) => {
    setOpen(o);
    if (o && busy === "" && !useUpdates.getState().info?.checked) void check().catch(updateFailed);
  };
  const doCheck = () => void check().catch(updateFailed);
  const doUpdate = async () => {
    try {
      const cur = useUpdates.getState().info;
      const got = cur?.downloaded ? cur : await download();
      if (got.downloaded && got.canInstall) await installUpdate();
    } catch (e) {
      updateFailed(e);
    }
  };

  const kind = info?.kind ?? "";
  const newer = !!info?.newer;
  let status = "";
  if (busy === "check") status = t("upd.checking");
  else if (info?.checked) {
    if (info.noRelease) status = t("upd.noRelease");
    else if (!newer) status = t("upd.upToDate", { version: info.latest });
    else status = t("upd.available", { version: info.latest });
  }
  const pct = progress && progress.total > 0 ? Math.min(100, (progress.done / progress.total) * 100) : 0;

  return (
    <Popover.Root open={open} onOpenChange={onOpenChange}>
      <Popover.Trigger asChild>
        <button
          className={cn("mr-1 flex h-full items-center gap-1.5 px-2 font-mono transition-ui hover:bg-surface-hover hover:text-fg", newer && "text-accent")}
          title={newer ? t("upd.available", { version: info?.latest ?? "" }) : t("upd.check")}
          data-status-version
        >
          <RefreshCw className={cn("h-3 w-3", busy !== "" && "animate-spin")} />v{version}
          {newer && <span className="h-1.5 w-1.5 rounded-full bg-accent" aria-hidden />}
        </button>
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content align="end" side="top" sideOffset={6} className="animate-toast z-50 w-96 overflow-hidden rounded-xl border border-line-strong bg-bg-elevated text-ui shadow-panel">
          <div className="bg-accent-gradient px-3 py-2 font-semibold text-accent-fg">{t("upd.current", { version })}</div>
          <div className="flex flex-col gap-2 p-3 text-xs" data-status-update>
            {kind && <span className="text-faint">{t(`upd.kind.${kind}` as MessageKey)}</span>}
            {status && <span className={newer ? "font-medium text-accent" : "text-muted"}>{status}</span>}
            {info?.checked && busy !== "check" && <span className="text-faint">{t("upd.checkedAt", { when: new Date(info.checkedAt).toLocaleString() })}</span>}
            {newer && info?.notes && <pre className="max-h-32 overflow-auto rounded-md bg-surface-hover p-2 font-sans whitespace-pre-wrap text-muted">{info.notes}</pre>}
            {busy === "download" && pct > 0 && (
              <span className="flex items-center gap-2 text-faint">
                <span className="h-1.5 flex-1 overflow-hidden rounded-full bg-track/60">
                  <span className="block h-full bg-accent-gradient" style={{ width: `${pct}%` }} />
                </span>
                {mb(progress!.done)} / {mb(progress!.total)} MB
              </span>
            )}
            {newer && info && (
              <div className="flex flex-wrap items-center gap-2">
                {info.canInstall ? (
                  <Button size="sm" onClick={() => void doUpdate()} disabled={busy !== ""} data-status-update-install>
                    {info.downloaded ? <RotateCw className="h-3.5 w-3.5" /> : <Download className="h-3.5 w-3.5" />}
                    {t("upd.updateTo", { version: info.latest })}
                  </Button>
                ) : info.canDownload && !info.downloaded ? (
                  <Button size="sm" onClick={() => void download().catch(updateFailed)} disabled={busy !== ""}>
                    <Download className="h-3.5 w-3.5" />
                    {t("upd.download", { size: mb(info.size) })}
                  </Button>
                ) : info.downloaded ? (
                  <Button size="sm" variant="ghost" onClick={() => void AppService.RevealFile(info.downloaded).catch(updateFailed)}>
                    <FolderOpen className="h-3.5 w-3.5" />
                    {t("upd.showFile")}
                  </Button>
                ) : (
                  <span className="text-faint">{t(`upd.manual.${kind || "other"}` as MessageKey)}</span>
                )}
              </div>
            )}
            {newer && info?.canInstall && (kind === "deb" || kind === "rpm") && <span className="text-faint">{t("upd.adminHint")}</span>}
            <div className="flex items-center gap-1 border-t border-line pt-2">
              <Button size="sm" variant="ghost" onClick={doCheck} disabled={busy !== ""} data-status-update-check>
                <RefreshCw className={cn("h-3.5 w-3.5", busy === "check" && "animate-spin")} />
                {t("upd.checkNow")}
              </Button>
              {info?.url && (
                <Button size="sm" variant="ghost" onClick={() => void Browser.OpenURL(info.url)}>
                  <ExternalLink className="h-3.5 w-3.5" />
                  {t("upd.release")}
                </Button>
              )}
            </div>
          </div>
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
}
