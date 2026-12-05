import { useSchemas } from "@/stores/schemas";
import { create } from "zustand";
import { Dialogs, Events, type CancellablePromise } from "@wailsio/runtime";
import * as TransferService from "@bindings/service/transferservice";
import type { Source } from "@bindings/batch/models";
import { displayOf } from "@/lib/keys";
import { errorCode, errorDetail, errorKey } from "@/lib/errors";
import { formatBytes } from "@/lib/format";
import { useActivity } from "@/stores/activity";
import { useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useExplorer } from "@/stores/explorer";
import { useOperations } from "@/stores/operations";
import { currentLocale, t, useSettings } from "@/stores/settings";

export type ExportFormat = "json" | "yaml" | "etcdstudio";

/**
 * Gancho de verificação: o roteiro do ETCD_STUDIO_SCRIPT (só em
 * desenvolvimento) pode definir o arquivo, porque o diálogo nativo do GTK4
 * roda pelo portal do sistema e não é alcançável por automação. Sem o roteiro,
 * nada muda: o diálogo é sempre aberto.
 */
function testPath(): string | undefined {
  return (globalThis as { __ETCD_STUDIO_TEST_PATH?: string }).__ETCD_STUDIO_TEST_PATH;
}

const notifyErr = (err: unknown) => {
  if ((err as Error)?.name === "CancelError") return;
  useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
};

/** Nome sugerido: último segmento do item (ou conexão) + data. */
function suggestedName(connId: string, items: Source[], format: ExportFormat): string {
  const conn = useConnections.getState().connections.find((c) => c.id === connId);
  const first = items.length === 1 ? displayOf(items[0].id).replace(/[/\\]+$/, "").split(/[/\\]/).pop() : "";
  const base = (first || conn?.name || "etcd").replace(/[^\w.-]+/g, "-");
  const day = new Date().toISOString().slice(0, 10);
  return `${base}-${day}.${format}`;
}

/** Exportação em andamento (uma por vez): andamento e cancelamento. */
interface ExportState {
  running: { path: string; keys: number; bytes: number } | null;
  promise: CancellablePromise<unknown> | null;
  cancel: () => void;
}

export const useExport = create<ExportState>((_set, get) => ({
  running: null,
  promise: null,
  cancel: () => get().promise?.cancel(),
}));

Events.On("transfer:progress", (ev) => {
  const p = ev.data as { path: string; keys: number; bytes: number };
  const cur = useExport.getState().running;
  if (cur && cur.path === p.path) useExport.setState({ running: { ...cur, keys: p.keys, bytes: p.bytes } });
});

/** Exporta chaves e pastas (pastas inteiras incluídas) no formato escolhido. */
export async function exportItems(connId: string, items: Source[], format: ExportFormat) {
  if (!items.length) return;
  if (useExport.getState().running) {
    useActivity.getState().notify("info", t("transfer.exportBusy"));
    return;
  }
  try {
    const path = testPath() ?? ((await Dialogs.SaveFile({ Title: t("transfer.exportTitle"), Filename: suggestedName(connId, items, format) })) as string);
    if (!path) return;
    const promise = TransferService.Export(connId, items, format, path);
    useExport.setState({ running: { path, keys: 0, bytes: 0 }, promise });
    try {
      const res = await promise;
      useOperations.getState().bump();
      useActivity.getState().notify("success", t("transfer.exported", { n: res.keys, size: formatBytes(res.bytes, currentLocale()) }), `${path} · SHA-256 ${res.sha256.slice(0, 16)}…`);
    } finally {
      useExport.setState({ running: null, promise: null });
    }
  } catch (err) {
    const name = (err as Error)?.name;
    if (name === "CancelError" || errorCode(err) === "canceled") {
      useActivity.getState().notify("info", t("transfer.exportCanceled"));
      return;
    }
    notifyErr(err);
  }
}

/** Diálogo de importação/restauração (prefixo de destino opcional). */
interface ImportDialogState {
  req: { connId: string; prefix: string } | null;
  open: (connId: string, prefix?: string) => void;
  close: () => void;
}

export const useImportDialog = create<ImportDialogState>((set) => ({
  req: null,
  open: (connId, prefix = "") => set({ req: { connId, prefix } }),
  close: () => set({ req: null }),
}));

/** Escolhe o arquivo de importação/backup. */
export async function pickImportFile(): Promise<string> {
  if (testPath()) return testPath()!;
  try {
    return ((await Dialogs.OpenFile({
      Title: t("transfer.importTitle"),
      CanChooseFiles: true,
      Filters: [
        { DisplayName: t("transfer.filterAll"), Pattern: "*.etcdstudio;*.json;*.yaml;*.yml;*.env;*.properties;*.toml" },
        { DisplayName: "ETCD Studio (.etcdstudio)", Pattern: "*.etcdstudio" },
        { DisplayName: "JSON / YAML", Pattern: "*.json;*.yaml;*.yml" },
        { DisplayName: ".env / .properties / .toml", Pattern: "*.env;*.properties;*.toml" },
      ],
    })) as string) || "";
  } catch {
    return "";
  }
}

/** Backup das configurações do app (sem senhas nem chaves privadas). */
export async function backupConfig() {
  try {
    const day = new Date().toISOString().slice(0, 10);
    const path = (await Dialogs.SaveFile({ Title: t("transfer.configBackupTitle"), Filename: `etcd-studio-config-${day}.etcdstudio-config` })) as string;
    if (!path) return;
    const n = await TransferService.BackupConfig(path);
    useOperations.getState().bump();
    useActivity.getState().notify("success", t("transfer.configBackedUp", { n }), path);
  } catch (err) {
    notifyErr(err);
  }
}

/** Escolhe o arquivo de backup de configurações. */
export async function pickConfigBackup(): Promise<string> {
  try {
    return ((await Dialogs.OpenFile({
      Title: t("transfer.configRestoreTitle"),
      CanChooseFiles: true,
      Filters: [{ DisplayName: "ETCD Studio config", Pattern: "*.etcdstudio-config" }],
    })) as string) || "";
  } catch {
    return "";
  }
}

/** Restaura o backup de configurações (valida o SHA-256 antes de trocar arquivos). */
export async function restoreConfig() {
  const path = await pickConfigBackup();
  if (!path) return;
  useDialogs.getState().askConfirm({
    title: t("settings.backup.restore"),
    message: t("settings.backup.restoreConfirm", { file: path.split(/[/\\]/).pop() ?? path }),
    confirmLabel: t("settings.backup.restore"),
    danger: true,
    onConfirm: async () => {
      const n = await TransferService.RestoreConfig(path);
      await Promise.all([useSettings.getState().load(), useConnections.getState().load(), useSchemas.getState().load().catch(() => {})]);
      useExplorer.setState({ trees: {} }); // favoritos e fixadas recarregam ao abrir
      useActivity.getState().notify("success", t("settings.backup.restored", { n }), path);
    },
  });
}
