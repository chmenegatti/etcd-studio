import * as TemplateService from "@bindings/service/templateservice";
import { errorDetail, errorKey } from "@/lib/errors";
import { useActivity } from "@/stores/activity";
import { t } from "@/stores/settings";
import { useTabs } from "@/stores/tabs";
import { useTemplates } from "@/stores/templates";

/** Abre a aba de templates (num template, se pedido). */
export function openTemplates(templateId?: string) {
  if (templateId) useTemplates.getState().open({ templateId });
  useTabs.getState().open("templates");
}

/** Monta um rascunho com as chaves da pasta e abre na aba de templates. */
export async function templateFromFolder(connId: string, prefixId: string) {
  try {
    const r = await TemplateService.FromPrefix(connId, prefixId);
    useTemplates.getState().open({ draft: r.template, skipped: r.skipped });
    useTabs.getState().open("templates");
  } catch (e) {
    useActivity.getState().notify("error", t(errorKey(e)), errorDetail(e));
  }
}

/** Aplicar um template aqui: escolhe o template no diálogo (base = a pasta). */
export function applyTemplateHere(connId: string, folder: string) {
  const list = useTemplates.getState().list;
  useTemplates.getState().askApply({ templateId: list[0]?.id ?? "", connId, values: { base: folder } });
  if (!useTemplates.getState().loaded) void useTemplates.getState().load().catch(() => {});
}
