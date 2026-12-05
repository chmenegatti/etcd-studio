import * as TerminalService from "@bindings/service/terminalservice";
import * as BatchService from "@bindings/service/batchservice";
import type { TermConfirm, TermResult, TermSpec } from "@bindings/service/models";
import { errorCode, errorDetails, errorDetail, errorKey } from "@/lib/errors";
import type { MessageKey } from "@/lib/i18n";
import { displayOf, parentPrefix, textToId } from "@/lib/keys";
import { useBatch } from "@/stores/batch";
import { useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useExplorer } from "@/stores/explorer";
import { useOperations } from "@/stores/operations";
import { t } from "@/stores/settings";
import { useTerminal } from "@/stores/terminal";

const sepOf = (connId: string) => useConnections.getState().connections.find((c) => c.id === connId)?.separator || "/";

/** Mensagem traduzida de um erro do terminal (motivo de leitura da linha ou código do backend). */
export function termErrorText(err: unknown): { title: string; detail: string } {
  const d = errorDetails(err);
  if (errorCode(err) === "invalid_argument" && d.reason) {
    return { title: t(`term.err.${d.reason}` as MessageKey, d), detail: "" };
  }
  if (errorCode(err) === "conflict" && d.reason === "targets_changed") {
    return { title: t("term.err.targets_changed"), detail: "" };
  }
  if (errorCode(err) === "confirmation_required") {
    return { title: t("error.confirmation_required"), detail: d.expected ? t("term.expected", { text: d.expected }) : "" };
  }
  return { title: t(errorKey(err)), detail: errorDetail(err) };
}

/** Linhas da ajuda: lista de comandos ou o detalhe de um. */
export function helpLines(spec: TermSpec, topic: string): string[] {
  const cmds = spec.commands ?? [];
  if (!topic) {
    const out = [t("term.help.intro")];
    for (const c of cmds) out.push(`  ${c.usage.padEnd(42)} ${t(`term.cmd.${c.name}` as MessageKey)}`);
    out.push("", t("term.help.global"), `  -w, --write-out=simple|json|table`, "", t("term.help.more"));
    return out;
  }
  const c = cmds.find((x) => x.name === topic);
  if (!c) {
    if ((spec.unsupported ?? []).includes(topic)) return [t("term.err.unsupported_command", { command: topic })];
    return [t("term.err.unknown_command", { command: topic })];
  }
  const out = [c.usage, "", t(`term.cmd.${c.name}` as MessageKey)];
  const flags = c.flags ?? [];
  if (flags.length) {
    out.push("", t("term.help.flags"));
    for (const f of flags) {
      const name = `--${f.name}${f.arg ? `=${f.arg}` : ""}${f.values?.length ? ` (${f.values.join("|")})` : ""}`;
      out.push(`  ${name.padEnd(36)} ${t(`term.flag.${f.name}` as MessageKey)}`);
    }
  }
  if (c.class === "admin") out.push("", t("term.help.admin"));
  if (c.name === "put") out.push("", t("term.help.put"));
  if (c.name === "del") out.push("", t("term.help.del"));
  return out;
}

/** Executa uma linha na conexão: comandos locais (help, clear) ou o backend. */
export async function runLine(connId: string, raw: string) {
  const line = raw.trim();
  const st = useTerminal.getState();
  if (!line) return;
  st.remember(line);
  const words = line.split(/\s+/);
  if (words[0] === "clear") return st.clear(connId);
  if (words[0] === "help" || words[0] === "?") {
    const id = st.add(connId, { line, status: "help" });
    try {
      const spec = await st.loadSpec();
      st.patch(connId, id, { help: helpLines(spec, words.slice(1).join(" ")) });
    } catch (err) {
      st.patch(connId, id, { status: "error", error: err });
    }
    return;
  }
  const id = st.add(connId, { line, status: "running" });
  await execute(connId, id, line);
  void useTerminal.getState().loadLists().catch(() => {});
}

async function execute(connId: string, id: number, line: string, opts = { confirmed: false, confirm: "", expectRev: 0, targets: [] as string[] }) {
  const st = useTerminal.getState();
  try {
    const r = await TerminalService.Run(connId, line, opts);
    switch (r.status) {
      case "confirm":
        st.patch(connId, id, { status: "confirm", result: r });
        askConfirm(connId, id, line, r);
        return;
      case "batch":
        st.patch(connId, id, { status: "batch", result: r });
        openBatch(connId, id, r);
        return;
      case "watch":
        st.patch(connId, id, { status: "watch", result: r });
        return;
      default:
        st.patch(connId, id, { status: "done", result: r });
        afterWrite(connId, r);
    }
  } catch (err) {
    st.patch(connId, id, { status: "error", error: err });
  }
}

/** Escritas: a árvore e o audit trail atualizam (o watch da árvore também avisaria). */
function afterWrite(connId: string, r: TermResult) {
  if (r.class === "admin") useOperations.getState().bump();
  if (r.command === "put" && r.key) void useExplorer.getState().refresh(connId, [parentPrefix(textToId(r.key), sepOf(connId))]);
}

/** O que a confirmação mostra: comando, alvos e o impacto no quorum. */
export function confirmMessage(c: TermConfirm, connName: string): string {
  const lines = [t(`term.confirm.${c.command.replace(" ", "_")}` as MessageKey, { conn: connName, key: c.key ?? "" })];
  if (c.command === "put") lines.push(c.exists ? t("term.confirm.putExists", { rev: c.expectRev }) : t("term.confirm.putNew"));
  for (const x of c.targets ?? []) lines.push(`• ${x}`);
  const im = c.impact;
  if (im) {
    lines.push("", t("term.confirm.quorum", { before: im.before.canLose, after: im.after.canLose }));
    if (im.lastVoter) lines.push(t("term.confirm.lastVoter"));
    else if (im.losesQuorum) lines.push(t("term.confirm.losesQuorum"));
    else if (im.reducesTolerance) lines.push(t("term.confirm.reduces"));
    if (im.uncertain) lines.push(t("term.confirm.uncertain"));
  }
  return lines.join("\n");
}

function askConfirm(connId: string, id: number, line: string, r: TermResult) {
  const c = r.confirm!;
  const conn = useConnections.getState().connections.find((x) => x.id === connId);
  let confirmed = false;
  useDialogs.getState().askConfirm({
    title: t("term.confirm.title", { command: c.command }),
    message: confirmMessage(c, conn?.name ?? connId),
    confirmLabel: t("term.confirm.run"),
    danger: true,
    typeToConfirm: c.expected,
    onConfirm: () => {
      confirmed = true;
      useTerminal.getState().patch(connId, id, { status: "running" });
      // fecha o diálogo na hora; o resultado (ou o erro) vai para a linha
      void execute(connId, id, line, { confirmed: true, confirm: c.expected, expectRev: c.expectRev, targets: c.targets ?? [] });
    },
    onCancel: () => {
      if (!confirmed) useTerminal.getState().patch(connId, id, { status: "canceled" });
    },
  });
}

/** del: o Change Preview do lote (contagem, chaves, PROD com nome digitado, audit trail). */
function openBatch(connId: string, id: number, r: TermResult) {
  const items = r.batch ?? [];
  const what = items.length === 1 ? displayOf(items[0].id) + (items[0].isDir ? "*" : "") : t("batch.items", { n: items.length });
  void useBatch.getState().open({
    connId,
    title: t("batch.titleDelete", { what }),
    build: () => BatchService.PlanDelete(connId, items),
    onApplied: (rep) => useTerminal.getState().patch(connId, id, { batchDone: { done: rep.done, failed: rep.failed, skipped: rep.skipped } }),
  });
}

/** Para um watch do terminal. */
export function stopWatch(watchId: string) {
  void TerminalService.StopWatch(watchId);
}
