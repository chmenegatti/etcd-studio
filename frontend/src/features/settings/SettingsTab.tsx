import { useEffect, useState, type ReactNode } from "react";
import { Archive, ArchiveRestore, FileCheck2, Layers } from "lucide-react";
import { openSchemas } from "@/features/schemas/open";
import { openTemplates } from "@/features/templates/open";
import { openAutomations } from "@/features/automations/events";
import { UpdatesSection } from "@/features/updates/UpdatesSection";
import { useWorkspaces } from "@/stores/workspaces";
import { backupConfig, restoreConfig } from "@/features/transfer/transfer-actions";
import { Bot, FolderOpen, LayoutTemplate } from "lucide-react";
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
import { AppearanceSection } from "./AppearanceSection";
import { ShortcutsSection } from "./ShortcutsSection";
import { MONITOR_INTERVALS } from "@/features/monitor/alerts";

type Language = "system" | "pt-BR" | "en";

export function SettingsTab() {
  const t = useT();
  const settings = useSettings((s) => s.settings!);
  const update = useSettings((s) => s.update);
  const resetLayout = useSettings((s) => s.resetLayout);
  const updateLayoutShape = useSettings((s) => s.updateLayoutShape);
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
        <AppearanceSection Row={Row} />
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
        <Row label={t("settings.sidebarSide")}>
          <Segmented<"left" | "right">
            label={t("settings.sidebarSide")}
            value={settings.layout.sidebarSide as "left" | "right"}
            onChange={(sidebarSide) => updateLayoutShape({ sidebarSide })}
            options={[
              { value: "left", label: t("settings.side.left") },
              { value: "right", label: t("settings.side.right") },
            ]}
          />
        </Row>
        <Row label={t("settings.panelSide")}>
          <Segmented<"bottom" | "right">
            label={t("settings.panelSide")}
            value={settings.layout.panelSide as "bottom" | "right"}
            onChange={(panelSide) => updateLayoutShape({ panelSide })}
            options={[
              { value: "bottom", label: t("settings.side.bottom") },
              { value: "right", label: t("settings.side.right") },
            ]}
          />
        </Row>
        <Row label={t("settings.layout")} hint={t("settings.layout.hint")}>
          <Button onClick={resetLayout}>
            <LayoutTemplate className="h-4 w-4" />
            {t("settings.layout.reset")}
          </Button>
        </Row>
      </Section>

      <Section title={t("settings.session")}>
        <Row label={t("settings.restoreSession")} hint={t("settings.restoreSession.hint")}>
          <Switch label={t("settings.restoreSession")} checked={settings.restoreSession} onCheckedChange={(restoreSession) => update({ restoreSession })} />
        </Row>
      </Section>

      <Section title={t("settings.monitor")}>
        <Row label={t("settings.monitor.enabled")} hint={t("settings.monitor.enabled.hint")}>
          <Switch label={t("settings.monitor.enabled")} checked={settings.monitor.enabled} onCheckedChange={(enabled) => update({ monitor: { ...settings.monitor, enabled } })} />
        </Row>
        <Row label={t("settings.monitor.interval")}>
          <select
            aria-label={t("settings.monitor.interval")}
            value={settings.monitor.intervalSec}
            disabled={!settings.monitor.enabled}
            onChange={(e) => update({ monitor: { ...settings.monitor, intervalSec: Number(e.target.value) } })}
            className="h-8 rounded-lg border border-line-strong bg-bg/60 px-2 text-sm text-fg"
          >
            {MONITOR_INTERVALS.map((s) => (
              <option key={s} value={s}>{s < 60 ? t("monitor.sec", { n: s }) : t("monitor.min", { n: s / 60 })}</option>
            ))}
          </select>
        </Row>
        <Row label={t("settings.monitor.retention")} hint={t("settings.monitor.retention.hint")}>
          <select
            aria-label={t("settings.monitor.retention")}
            value={settings.monitor.retentionDays}
            onChange={(e) => update({ monitor: { ...settings.monitor, retentionDays: Number(e.target.value) } })}
            className="h-8 rounded-lg border border-line-strong bg-bg/60 px-2 text-sm text-fg"
          >
            {[1, 3, 7, 14, 30, 90].map((d) => (
              <option key={d} value={d}>{t("settings.monitor.days", { n: d })}</option>
            ))}
          </select>
        </Row>
      </Section>

      <ShortcutsSection Section={Section} />

      <Section title={t("tabs.schemas")}>
        <Row label={t("tabs.schemas")} hint={t("settings.schemas.hint")}>
          <Button onClick={() => openSchemas()}>
            <FileCheck2 className="h-4 w-4" />
            {t("settings.schemas.open")}
          </Button>
        </Row>
      </Section>

      <Section title={t("settings.workspace")}>
        <Row label={t("ws.label")} hint={t("settings.workspace.hint")}>
          <Button onClick={() => useWorkspaces.getState().setManage(true)}>
            <Layers className="h-4 w-4" />
            {t("ws.manage")}
          </Button>
        </Row>
        <Row label={t("tabs.templates")} hint={t("settings.templates.hint")}>
          <Button onClick={() => openTemplates()}>
            <LayoutTemplate className="h-4 w-4" />
            {t("settings.templates.open")}
          </Button>
        </Row>
      </Section>

      <Section title={t("settings.automations")}>
        <Row label={t("tabs.automations")} hint={t("settings.automations.hint")}>
          <Button onClick={() => openAutomations()} data-settings-automations>
            <Bot className="h-4 w-4" />
            {t("settings.automations.open")}
          </Button>
        </Row>
        <Row label={t("settings.tray")} hint={t("settings.tray.hint")}>
          <Switch label={t("settings.tray")} checked={settings.tray?.enabled ?? false} onCheckedChange={(enabled) => update({ tray: { enabled, startHidden: enabled && (settings.tray?.startHidden ?? false) } })} data-settings-tray />
        </Row>
        <Row label={t("settings.tray.startHidden")} hint={t("settings.tray.startHiddenHint")}>
          <Switch label={t("settings.tray.startHidden")} disabled={!settings.tray?.enabled} checked={settings.tray?.startHidden ?? false} onCheckedChange={(startHidden) => update({ tray: { enabled: settings.tray?.enabled ?? false, startHidden } })} data-settings-tray-hidden />
        </Row>
      </Section>

      <Section title={t("upd.title")}>
        <UpdatesSection Row={Row} />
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
      <h2 className="mb-4 text-2xs font-semibold tracking-wider text-faint uppercase">{title}</h2>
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
