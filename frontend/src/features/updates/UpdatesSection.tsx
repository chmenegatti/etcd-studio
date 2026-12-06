import { useEffect } from "react";
import { Browser } from "@wailsio/runtime";
import { Download, ExternalLink, FolderOpen, RefreshCw, RotateCw } from "lucide-react";
import * as AppService from "@bindings/service/appservice";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { useActivity } from "@/stores/activity";
import { useDialogs } from "@/stores/dialogs";
import { useSettings, useT } from "@/stores/settings";
import { useUpdates } from "@/stores/updates";
import { flushSession, resumeSession } from "@/features/session/session";
import { errorCode, errorDetail, errorDetails, errorKey } from "@/lib/errors";
import type { MessageKey } from "@/lib/i18n";

const mb = (n: number) => (n / (1 << 20)).toFixed(1);

/** Seção "Atualizações" das Preferências. */
export function UpdatesSection({ Row }: { Row: (p: { label: string; hint?: string; children: React.ReactNode }) => React.ReactElement }) {
  const t = useT();
  const settings = useSettings((s) => s.settings);
  const update = useSettings((s) => s.update);
  const { info, progress, busy, load, check, download, install } = useUpdates();
  const notify = useActivity((s) => s.notify);
  useEffect(() => {
    void load().catch(() => {});
  }, [load]);

  const fail = (e: unknown) => notify("error", t(errorKey(e)), errorDetail(e));
  const doCheck = () => void check().catch(fail);
  const doDownload = () => void download().catch(fail);
  const doInstall = async (force: boolean) => {
    try {
      await flushSession();
      await install(force);
    } catch (e) {
      resumeSession(); // não reiniciou: a sessão volta a ser gravada
      if (errorCode(e) === "confirmation_required" && errorDetails(e).reason === "unsaved") {
        useDialogs.getState().askConfirm({
          title: t("upd.unsavedTitle"),
          message: t("upd.unsavedMsg", { n: errorDetails(e).windows ?? "1" }),
          confirmLabel: t("upd.installAnyway"),
          danger: true,
          onConfirm: () => doInstall(true),
        });
        return;
      }
      fail(e);
    }
  };

  const kind = info?.kind ?? "";
  let status = "";
  if (info?.checked) {
    if (info.noRelease) status = t("upd.noRelease");
    else if (!info.newer) status = t("upd.upToDate", { version: info.latest });
    else status = t("upd.available", { version: info.latest });
  }

  return (
    <>
      <Row label={t("upd.check")} hint={t("upd.checkHint")}>
        <Switch label={t("upd.check")} checked={settings?.updates?.check ?? false} onCheckedChange={(check) => update({ updates: { check } })} data-settings-updates />
      </Row>
      <Row label={t("upd.current", { version: info?.current ?? "" })} hint={kind ? t(`upd.kind.${kind}` as MessageKey) : undefined}>
        <Button variant="ghost" onClick={doCheck} disabled={busy !== ""} data-update-check>
          <RefreshCw className={busy === "check" ? "h-4 w-4 animate-spin" : "h-4 w-4"} />
          {t("upd.checkNow")}
        </Button>
      </Row>
      {info?.checked && (
        <div className="flex flex-col gap-2 rounded-lg border border-line p-3 text-xs" data-update-status>
          <div className="flex flex-wrap items-center gap-2">
            <span className={info.newer ? "font-medium text-accent" : "text-muted"}>{status}</span>
            <span className="text-faint">· {t("upd.checkedAt", { when: new Date(info.checkedAt).toLocaleString() })}</span>
            {info.url && (
              <Button size="sm" variant="ghost" onClick={() => void Browser.OpenURL(info.url)}>
                <ExternalLink className="h-3.5 w-3.5" />
                {t("upd.release")}
              </Button>
            )}
          </div>
          {info.newer && (
            <>
              {info.notes && <pre className="max-h-40 overflow-auto rounded-md bg-surface-hover p-2 font-sans whitespace-pre-wrap text-muted">{info.notes}</pre>}
              {info.canDownload && !info.downloaded && (
                <div className="flex items-center gap-3">
                  <Button size="sm" onClick={doDownload} disabled={busy !== ""} data-update-download>
                    <Download className="h-3.5 w-3.5" />
                    {t("upd.download", { size: mb(info.size) })}
                  </Button>
                  {busy === "download" && progress && progress.total > 0 && (
                    <span className="flex items-center gap-2 text-faint">
                      <span className="h-1.5 w-40 overflow-hidden rounded-full bg-track/60">
                        <span className="block h-full bg-accent-gradient" style={{ width: `${Math.min(100, (progress.done / progress.total) * 100)}%` }} />
                      </span>
                      {mb(progress.done)} / {mb(progress.total)} MB
                    </span>
                  )}
                </div>
              )}
              {info.downloaded && (
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-success">{t("upd.verified")}</span>
                  {info.canInstall ? (
                    <Button size="sm" onClick={() => void doInstall(false)} disabled={busy !== ""} data-update-install>
                      <RotateCw className="h-3.5 w-3.5" />
                      {t("upd.install")}
                    </Button>
                  ) : (
                    <Button size="sm" variant="ghost" onClick={() => void AppService.RevealFile(info.downloaded).catch(fail)} data-update-reveal>
                      <FolderOpen className="h-3.5 w-3.5" />
                      {t("upd.showFile")}
                    </Button>
                  )}
                </div>
              )}
              {!info.canDownload && <span className="text-faint">{t(`upd.manual.${kind || "other"}` as MessageKey)}</span>}
            </>
          )}
        </div>
      )}
    </>
  );
}
