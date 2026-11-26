import { displayOf } from "@/lib/keys";
import { useConnections } from "@/stores/connections";
import { useSearch } from "@/stores/search";
import { useTabs } from "@/stores/tabs";

/** Abre a aba de busca; com pasta, já filtra por ela (e pela conexão). */
export function openSearch(connId?: string, prefixId?: string) {
  if (connId !== undefined && prefixId !== undefined) {
    useSearch.getState().setForm({ scope: displayOf(prefixId), connIds: [connId], envs: [] });
  } else if (useSearch.getState().form.connIds.length === 0) {
    const active = useConnections.getState().activeId;
    if (active) useSearch.getState().setForm({ connIds: [active] });
  }
  useTabs.getState().open("search");
}
