import { displayOf } from "@/lib/keys";
import { useConnections } from "@/stores/connections";
import { presetSides, useEnvDiff, type DiffMode } from "@/stores/envdiff";
import { useTabs } from "@/stores/tabs";

/**
 * Abre a aba de comparação. Com conexão e pasta (ou chave), já preenche a
 * origem e um destino (outra conexão aberta, mesmo caminho).
 */
export function openDiff(connId?: string, id?: string, mode: DiffMode = "prefix") {
  const st = useEnvDiff.getState();
  if (connId !== undefined) {
    st.preset(mode, presetSides(connId, id !== undefined ? displayOf(id) : ""));
  } else if (!st.sides.some((s) => s.connId || s.file)) {
    const active = useConnections.getState().activeId;
    if (active) st.preset("prefix", presetSides(active, ""));
  }
  useTabs.getState().open("diff");
}
