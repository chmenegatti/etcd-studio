import { Events } from "@wailsio/runtime";
import * as WorkspaceService from "@bindings/service/workspaceservice";
import { errorCode, errorDetail, errorDetails, errorKey } from "@/lib/errors";
import { flushSession, resumeSession, suspendSession } from "@/features/session/session";
import { useActivity } from "@/stores/activity";
import { useDialogs } from "@/stores/dialogs";
import { t } from "@/stores/settings";
import { useWorkspaces, workspaceName } from "@/stores/workspaces";

const EVENT = "workspace:changed";

/** Recarrega a janela: abas, conexões e preferências são de outro workspace. */
function reload() {
  suspendSession();
  window.location.reload();
}

/**
 * Troca de workspace: grava a sessão atual (abas e pastas abertas voltam
 * quando voltar a ele), pede ao backend e recarrega. Com edição não salva,
 * pergunta antes.
 */
export async function switchWorkspace(id: string) {
  if (id === useWorkspaces.getState().active) return;
  await flushSession();
  try {
    await WorkspaceService.Switch(id, false);
    reload();
  } catch (e) {
    if (errorCode(e) === "confirmation_required" && errorDetails(e).reason === "unsaved") {
      resumeSession(); // a pergunta pode demorar: continua gravando até confirmar
      const w = useWorkspaces.getState().list.find((x) => x.id === id);
      useDialogs.getState().askConfirm({
        title: t("ws.unsavedTitle"),
        message: t("ws.unsavedMsg", { name: workspaceName(w), n: errorDetails(e).windows ?? "1" }),
        confirmLabel: t("ws.switchAnyway"),
        danger: true,
        onConfirm: async () => {
          await flushSession();
          try {
            await WorkspaceService.Switch(id, true);
            reload();
          } catch (err) {
            resumeSession();
            useActivity.getState().notify("error", t(errorKey(err)), errorDetail(err));
          }
        },
      });
      return;
    }
    resumeSession();
    useActivity.getState().notify("error", t(errorKey(e)), errorDetail(e));
  }
}

/** Outra janela trocou o workspace (as destacadas fecham; a principal recarrega). */
export function listenWorkspaceChanges(): () => void {
  return Events.On(EVENT, reload);
}
