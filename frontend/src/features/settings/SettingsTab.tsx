import { useEffect, useState, type ReactNode } from "react";
import * as TransferService from "@bindings/service/transferservice";
import { Archive, ArchiveRestore } from "lucide-react";
import { backupConfig, pickConfigBackup } from "@/features/transfer/transfer-actions";
import { useDialogs } from "@/stores/dialogs";
import { useConnections } from "@/stores/connections";
import { useExplorer } from "@/stores/explorer";
import { t as tr } from "@/stores/settings";
import { FolderOpen, LayoutTemplate } from "lucide-react";
import * as AppService from "@bindings/service/appservice";
import type { AppInfo } from "@bindings/service/models";
import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Segmented } from "@/components/ui/segmented";
import { Switch } from "@/components/ui/switch";
import { Skeleton } from "@/components/ui/skeleton";
import { useSettings, useT } from "@/stores/settings";
import { useActivity } from "@/stores/activity";
import { errorDetail } from "@/lib/errors";

type Theme = "system" | "studio-dark" | "studio-light";
type Language = "system" | "pt-BR" | "en";

/** Restaura o backup de configurações (valida o SHA-256 antes de trocar arquivos). */
async function restoreConfig() {
  const path = await pickConfigBackup();
  if (!path) return;
  useDialogs.getState().askConfirm({
    title: tr("settings.backup.restore"),
    message: tr("settings.backup.restoreConfirm", { file: path.split(/[/\\]/).pop() ?? path }),
    confirmLabel: tr("settings.backup.restore"),
    danger: true,
    onConfirm: async () => {
      const n = await TransferService.RestoreConfig(path);
      await Promise.all([useSettings.getState().load(), useConnections.getState().load()]);
      useExplorer.setState({ trees: {} }); // favoritos e fixadas recarregam ao abrir
      useActivity.getState().notify("success", tr("settings.backup.restored", { n }), path);
    },
  });
}

export function SettingsTab() {
  const t = useT();
  const settings = useSettings((s) => s.settings!);
  const update = useSettings((s) => s.update);
  const resetLayout = useSettings((s) => s.resetLayout);
  const notify = useActivity((s) => s.notify);
  const [info, setInfo] = useState<AppInfo | null>(null);

  useEffect(() => {
    AppService.Info().then(setInfo).catch(() => {});
  }, []);

  const openLogs = () =>
    AppService.OpenLogDir().catch((err) => notify("error", t("toast.openLogsFailed"), errorDetail(err)));

  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-5 px-8 py-8">
      <h1 className="text-xl font-semibold tracking-tight">{t("tabs.settings")}</h1>

      <Section title={t("settings.appearance")}>
        <Row label={t("settings.theme")}>
          <Segmented<Theme>
            label={t("settings.theme")}
            value={settings.theme as Theme}
            onChange={(theme) => update({ theme })}
            options={(["system", "studio-dark", "studio-light"] as const).map((v) => ({
              value: v,
              label: t(`settings.theme.${v}`),
            }))}
          />
        </Row>
        <Row label={t("settings.language")}>
          <Segmented<Language>
            label={t("settings.language")}
            value={settings.language as Language}
            onChange={(language) => update({ language })}
            options={(["system", "pt-BR", "en"] as const).map((v) => ({
              value: v,
              label: t(`settings.language.${v}`),
            }))}
          />
        </Row>
        <Row label={t("settings.animations")} hint={t("settings.animations.hint")}>
          <Switch
            label={t("settings.animations")}
            checked={settings.animations}
            onCheckedChange={(animations) => update({ animations })}
          />
        </Row>
      </Section>

      <Section title={t("settings.explorer")}>
        <Row label={t("settings.autoRefresh")} hint={t("settings.autoRefresh.hint")}>
          <Switch label={t("settings.autoRefresh")} checked={settings.autoRefresh} onCheckedChange={(autoRefresh) => update({ autoRefresh })} />
        </Row>
        <Row label={t("settings.treeSort")}>
          <Segmented<"type" | "name">
            label={t("settings.treeSort")}
            value={settings.treeSort as "type" | "name"}
            onChange={(treeSort) => update({ treeSort })}
            options={[
              { value: "type", label: t("tree.sortType") },
              { value: "name", label: t("tree.sortName") },
            ]}
          />
        </Row>
      </Section>

      <Section title={t("settings.editor")}>
        <Row label={t("settings.editorIndent")} hint={t("settings.editorIndent.hint")}>
          <Segmented<"2" | "4" | "tab">
            label={t("settings.editorIndent")}
            value={settings.editorIndent as "2" | "4" | "tab"}
            onChange={(editorIndent) => update({ editorIndent })}
            options={[
              { value: "2", label: t("settings.indentSpaces", { n: 2 }) },
              { value: "4", label: t("settings.indentSpaces", { n: 4 }) },
              { value: "tab", label: t("settings.indentTab") },
            ]}
          />
        </Row>
      </Section>

      <Section title={t("settings.layout")}>
        <Row label={t("settings.layout")} hint={t("settings.layout.hint")}>
          <Button onClick={resetLayout}>
            <LayoutTemplate className="h-4 w-4" />
            {t("settings.layout.reset")}
          </Button>
        </Row>
      </Section>

      <Section title={t("settings.backup")}>
        <Row label={t("settings.backup")} hint={t("settings.backup.hint")}>
          <div className="flex gap-2">
            <Button onClick={() => void backupConfig()}>
              <Archive className="h-4 w-4" />
              {t("settings.backup.create")}
            </Button>
            <Button variant="ghost" onClick={() => void restoreConfig()}>
              <ArchiveRestore className="h-4 w-4" />
              {t("settings.backup.restore")}
            </Button>
          </div>
        </Row>
      </Section>

      <Section title={t("settings.about")}>
        {info ? (
          <dl className="grid grid-cols-[140px_minmax(0,1fr)] gap-x-4 gap-y-2 select-text">
            <dt className="text-muted">{t("settings.about.version")}</dt>
            <dd className="font-mono">{info.version}</dd>
            <dt className="text-muted">{t("settings.about.system")}</dt>
            <dd className="font-mono">{info.os}/{info.arch}</dd>
            <dt className="text-muted">{t("settings.about.config")}</dt>
            <dd className="truncate font-mono text-xs leading-5">{info.configDir}</dd>
            <dt className="text-muted">{t("settings.about.logs")}</dt>
            <dd className="flex min-w-0 items-center gap-2">
              <span className="truncate font-mono text-xs">{info.logDir}</span>
              <Button size="sm" variant="ghost" onClick={openLogs}>
                <FolderOpen className="h-3.5 w-3.5" />
                {t("settings.about.openLogs")}
              </Button>
            </dd>
          </dl>
        ) : (
          <div className="flex flex-col gap-2">
            <Skeleton className="h-4 w-1/3" />
            <Skeleton className="h-4 w-1/2" />
            <Skeleton className="h-4 w-2/3" />
          </div>
        )}
      </Section>
    </div>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Card className="p-5">
      <h2 className="mb-4 text-[11px] font-semibold tracking-wider text-faint uppercase">{title}</h2>
      <div className="flex flex-col gap-4">{children}</div>
    </Card>
  );
}

function Row({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-6">
      <div className="min-w-0">
        <div className="font-medium">{label}</div>
        {hint && <div className="mt-0.5 text-xs text-muted">{hint}</div>}
      </div>
      <div className="shrink-0">{children}</div>
    </div>
  );
}
