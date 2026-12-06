import { create } from "zustand";
import { Events, type CancellablePromise } from "@wailsio/runtime";
import * as BatchService from "@bindings/service/batchservice";
import type { BatchReport, Preview } from "@bindings/service/models";
import type { Options } from "@bindings/batch/models";
import { errorDetail, errorKey } from "@/lib/errors";
import { useExplorer } from "./explorer";
import { useKeyDocs } from "./keydocs";
import { useOperations } from "./operations";
import { t } from "./settings";

/** Pedido de operação em lote: o diálogo de Change Preview monta e aplica. */
export interface BatchRequest {
  connId: string;
  title: string;
  /** Monta a prévia no backend (chamado de novo quando as opções mudam). */
  build: (opts: Options) => Promise<Preview>;
  /** Mover/renomear mostra as opções (sobrescrever, preservar lease). */
  hasOptions?: boolean;
  /** Sincronizar: opção "excluir do destino as chaves que não existem na origem". */
  syncOptions?: boolean;
  /** Aplicar exige digitar o nome da conexão mesmo fora de PROD (sincronizar). */
  confirmName?: boolean;
  /** Depois de aplicar (com o relatório): ex. comparar de novo. */
  onApplied?: (report: BatchReport) => void;
}

type Phase = "loading" | "preview" | "applying" | "report" | "error";

interface BatchState {
  req: BatchRequest | null;
  phase: Phase;
  options: Options;
  preview: Preview | null;
  progress: { done: number; total: number };
  report: BatchReport | null;
  error: string;
  open: (req: BatchRequest) => Promise<void>;
  setOptions: (o: Options) => Promise<void>;
  /** Aplica a prévia; `confirm` é o nome do destino digitado (o backend confere quando exige). */
  apply: (confirm?: string) => Promise<void>;
  cancel: () => void;
  close: () => void;
}

const noOptions = (): Options => ({ overwrite: false, preserveLease: false, deleteExtra: false });

let running: CancellablePromise<BatchReport> | null = null;
/** Sobe a cada prévia pedida; respostas de pedidos anteriores são descartadas. */
let seq = 0;

export const useBatch = create<BatchState>((set, get) => {
  const build = async () => {
    const { req, options } = get();
    if (!req) return;
    const mine = ++seq;
    set({ phase: "loading", error: "" });
    try {
      const preview = await req.build(options);
      // Fechado, ou outra prévia pedida enquanto esta montava (opções
      // trocadas): a resposta antiga não pode virar o plano aplicado.
      if (get().req !== req || mine !== seq) {
        void BatchService.Discard(preview.planId);
        return;
      }
      // As opções mostradas passam a ser as do plano que será aplicado.
      set({ preview, phase: "preview", options: preview.options });
    } catch (err) {
      set({ phase: "error", error: `${t(errorKey(err))} — ${errorDetail(err)}` });
    }
  };
  const discard = () => {
    const p = get().preview;
    if (p && get().phase === "preview") void BatchService.Discard(p.planId);
  };
  return {
    req: null,
    phase: "loading",
    options: noOptions(),
    preview: null,
    progress: { done: 0, total: 0 },
    report: null,
    error: "",
    open: async (req) => {
      discard();
      set({ req, preview: null, report: null, options: noOptions(), progress: { done: 0, total: 0 } });
      await build();
    },
    setOptions: async (options) => {
      discard();
      set({ options, preview: null });
      await build();
    },
    apply: async (confirm = "") => {
      const { preview, req } = get();
      if (!preview || !req) return;
      set({ phase: "applying", progress: { done: 0, total: preview.counts.total - preview.counts.skip } });
      running = BatchService.Apply(preview.planId, confirm);
      try {
        const report = await running;
        set({ report, phase: "report" });
        req.onApplied?.(report);
      } catch (err) {
        // Cancelado: o backend para entre grupos e grava o relatório no
        // audit trail (a promessa cancelada não traz o resultado).
        const canceled = (err as Error)?.name === "CancelError";
        set({ phase: "error", error: canceled ? t("batch.canceledSeeAudit") : `${t(errorKey(err))} — ${errorDetail(err)}` });
      } finally {
        running = null;
        // A árvore recarrega o que tem aberto (o watch também avisaria).
        void useExplorer.getState().refresh(req.connId);
        useOperations.getState().bump();
        // mover/renomear leva a documentação local junto (marcadores da árvore)
        if ((preview.kind === "move" || preview.kind === "rename") && useKeyDocs.getState().byConn[req.connId]) {
          void useKeyDocs.getState().load(req.connId).catch(() => {});
        }
      }
    },
    cancel: () => running?.cancel(),
    close: () => {
      if (get().phase === "applying") return; // espera o relatório
      discard();
      set({ req: null, preview: null, report: null });
    },
  };
});

Events.On("batch:progress", (ev) => {
  const p = ev.data as { planId: string; done: number; total: number };
  const st = useBatch.getState();
  if (st.phase === "applying" && st.preview?.planId === p.planId) useBatch.setState({ progress: { done: p.done, total: p.total } });
});
