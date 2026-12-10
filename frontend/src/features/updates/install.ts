import { useActivity } from "@/stores/activity";
import { useDialogs } from "@/stores/dialogs";
import { t } from "@/stores/settings";
import { useUpdates } from "@/stores/updates";
import { flushSession, resumeSession } from "@/features/session/session";
import { errorCode, errorDetail, errorDetails, errorKey } from "@/lib/errors";

/** Mostra a falha de uma etapa da atualização (cancelar a senha não é erro). */
export function updateFailed(e: unknown) {
  if (errorCode(e) === "canceled") {
    useActivity.getState().notify("info", t("upd.canceled"), errorDetail(e));
    return;
  }
  useActivity.getState().notify("error", t(errorKey(e)), errorDetail(e));
}

/**
 * Instala a versão baixada e reinicia: grava a sessão antes e pergunta se há
 * editor com alteração não salva. Usado pelas Preferências e pelo rodapé.
 */
export async function installUpdate(force = false): Promise<void> {
  try {
    await flushSession();
    await useUpdates.getState().install(force);
  } catch (e) {
    resumeSession(); // não reiniciou: a sessão volta a ser gravada
    if (errorCode(e) === "confirmation_required" && errorDetails(e).reason === "unsaved") {
      useDialogs.getState().askConfirm({
        title: t("upd.unsavedTitle"),
        message: t("upd.unsavedMsg", { n: errorDetails(e).windows ?? "1" }),
        confirmLabel: t("upd.installAnyway"),
        danger: true,
        onConfirm: () => installUpdate(true),
      });
      return;
    }
    updateFailed(e);
  }
}
