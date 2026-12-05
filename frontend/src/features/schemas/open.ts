import { useSchemas } from "@/stores/schemas";
import { useTabs } from "@/stores/tabs";

/** Abre a aba de schemas (num schema, ou num novo já com a regra de um caminho). */
export function openSchemas(opts: { schemaId?: string; pattern?: string } = {}) {
  if (opts.schemaId || opts.pattern) useSchemas.getState().open(opts);
  useTabs.getState().open("schemas");
}
