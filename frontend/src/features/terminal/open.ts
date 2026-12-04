import { useTabs } from "@/stores/tabs";
import { useTerminal } from "@/stores/terminal";

/** Palavra pronta para a linha do terminal (aspas só se precisar; igual ao etcdctl.Quote do Go). */
export function quoteArg(s: string): string {
  if (s !== "" && !/[\s'"\\]/.test(s)) return s;
  if (!s.includes("'")) return `'${s}'`;
  return `"${s.replace(/\\/g, "\\\\").replace(/"/g, '\\"')}"`;
}

/** Abre o terminal da conexão, opcionalmente com uma linha já digitada. */
export function openTerminal(connId: string, prefill?: string) {
  if (prefill !== undefined) useTerminal.getState().setPrefill(connId, prefill);
  useTabs.getState().open("terminal", connId);
}
