package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"etcdstudio/internal/audit"
	"etcdstudio/internal/batch"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/history"
)

// EventBatchProgress informa o andamento de um lote em aplicação.
const EventBatchProgress = "batch:progress"

// BatchProgress é o andamento de Apply.
type BatchProgress struct {
	PlanID string `json:"planId"`
	Done   int    `json:"done"`
	Total  int    `json:"total"`
}

// AuditRecorder grava operações no audit trail.
type AuditRecorder interface {
	Record(ctx context.Context, op audit.Operation, items []audit.Item) (int64, error)
}

// Limites do que vai ao frontend (o plano inteiro fica no backend).
const (
	maxPreviewRows = 2000
	maxReportDone  = 2000
	planTTL        = 15 * time.Minute
)

// historyBudget: valores excluídos por operação guardados no histórico
// local. Acima disso só o registro (sem valor) — uma pasta de 1 GB não pode
// virar 1 GB em memória e em disco. Variável só para os testes.
var historyBudget int64 = 64 << 20

// Preview é o Change Preview mostrado antes de aplicar.
type Preview struct {
	PlanID    string         `json:"planId"`
	Kind      string         `json:"kind"`
	Summary   string         `json:"summary"`
	Counts    batch.Counts   `json:"counts"`
	Changes   []batch.Change `json:"changes"`   // até maxPreviewRows (pulos primeiro)
	Truncated bool           `json:"truncated"` // há mais linhas que as mostradas
	Atomic    bool           `json:"atomic"`    // cabe numa transação só
	Options   batch.Options  `json:"options"`
	Revision  int64          `json:"revision"`
	ExpiresAt int64          `json:"expiresAt"` // unix ms
	// SchemaWarnings: linhas a gravar com problemas de schema (modo avisar);
	// SchemaBlocked: linhas puladas por um schema em modo bloquear.
	SchemaWarnings int `json:"schemaWarnings"`
	SchemaBlocked  int `json:"schemaBlocked"`
}

// BatchReport é o relatório por chave devolvido ao frontend.
type BatchReport struct {
	OperationID int64          `json:"operationId"` // no audit trail (0 se não gravou)
	Done        int            `json:"done"`
	Failed      int            `json:"failed"`
	Skipped     int            `json:"skipped"`
	Total       int            `json:"total"`
	Canceled    bool           `json:"canceled"`
	DurationMs  int64          `json:"durationMs"`
	Results     []batch.Result `json:"results"`   // todas as falhas e pulos + até maxReportDone concluídas
	Truncated   bool           `json:"truncated"` // concluídas omitidas (estão no audit trail)
	// ValuesNotKept: chaves excluídas sem o valor no histórico local (teto por operação).
	ValuesNotKept int `json:"valuesNotKept"`
}

// BatchService monta prévias e aplica operações em lote (excluir, mover,
// renomear). A prévia fica no backend e Apply executa exatamente ela.
type BatchService struct {
	sessions SessionSource
	audit    AuditRecorder
	history  BatchHistory
	emit     func(BatchProgress)
	log      *slog.Logger
	now      func() time.Time

	mu    sync.Mutex
	plans map[string]*storedPlan

	// schemaCheck valida os valores do lote (E15); nil = sem schemas.
	schemaCheck func(sess *etcd.Session) batch.SchemaCheck
	// moved recebe o que mover/renomear levou de lugar (ID antigo → novo),
	// para a documentação local acompanhar (E16); nil = nada.
	moved func(connID string, moves map[string]string)
}

// RelabelPlan troca o resumo de uma prévia guardada (a rotina que a gerou
// aparece no audit trail). Função, não método: não vira binding.
func RelabelPlan(s *BatchService, planID, summary string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sp := s.plans[planID]; sp != nil {
		sp.plan.Summary = summary
	}
}

// SetBatchMoved avisa, depois de mover/renomear, quais chaves e pastas
// mudaram de ID. Função, não método: não vira binding.
func SetBatchMoved(s *BatchService, fn func(connID string, moves map[string]string)) {
	s.moved = fn
}

// folderMoves: pastas de origem → destino, segundo a regra do plano.
func folderMoves(items []batch.Source, target func(string) string) map[string]string {
	out := map[string]string{}
	for _, it := range items {
		if !it.IsDir {
			continue
		}
		if src, err := explorer.FromID(it.ID); err == nil && src != "" {
			out[it.ID] = explorer.ID(target(src))
		}
	}
	return out
}

// movesOf: chaves concluídas (origem → destino) e as pastas de origem que
// ficaram sem nada (nenhuma chave dentro pulada ou com falha).
func movesOf(rep *batch.Report, folders map[string]string) map[string]string {
	out := map[string]string{}
	left := map[string]bool{}
	for _, r := range rep.Results {
		if r.FromID == "" {
			continue
		}
		if r.Status == batch.Done {
			out[r.FromID] = r.KeyID
			continue
		}
		key, err := explorer.FromID(r.FromID)
		if err != nil {
			continue
		}
		for f := range folders {
			if src, err := explorer.FromID(f); err == nil && strings.HasPrefix(key, src) {
				left[f] = true
			}
		}
	}
	if rep.Canceled {
		return out
	}
	for f, to := range folders {
		if !left[f] {
			out[f] = to
		}
	}
	return out
}

// SetBatchSchemaCheck liga a validação por schema nas prévias com valores
// (importar, restaurar, sincronizar). Função, não método: não vira binding.
func SetBatchSchemaCheck(s *BatchService, fn func(sess *etcd.Session) batch.SchemaCheck) {
	s.schemaCheck = fn
}

type storedPlan struct {
	plan    *batch.Plan
	connID  string
	expires time.Time
	// folders: mover/renomear, pasta de origem (ID) → pasta de destino (ID)
	folders map[string]string
}

// BatchHistory guarda no histórico local os valores excluídos pelo lote.
type BatchHistory interface {
	Enabled() bool
	RecordMany(ctx context.Context, ws []history.Write) error
}

func NewBatchService(s SessionSource, a AuditRecorder, h BatchHistory, emit func(BatchProgress), log *slog.Logger) *BatchService {
	return &BatchService{sessions: s, audit: a, history: h, emit: emit, log: log, now: time.Now, plans: map[string]*storedPlan{}}
}

// writable devolve a sessão se ela aceitar escrita (prévia de conexão
// somente leitura não faz sentido: a aplicação seria recusada).
func (s *BatchService) writable(connID string) (*etcd.Session, error) {
	sess, err := s.sessions.Session(connID)
	if err != nil {
		return nil, err
	}
	if sess.Conn.ReadOnly {
		return nil, etcd.ErrReadOnly()
	}
	return sess, nil
}

// PlanDelete monta a exclusão das chaves e pastas selecionadas.
func (s *BatchService) PlanDelete(ctx context.Context, connID string, items []batch.Source) (Preview, error) {
	sess, err := s.writable(connID)
	if err != nil {
		return Preview{}, err
	}
	if len(items) == 0 {
		return Preview{}, domain.NewError(domain.CodeInvalidArgument, "nada selecionado")
	}
	p, err := batch.PlanDelete(ctx, sess.KV, items)
	if err != nil {
		return Preview{}, wrapRead(err)
	}
	p.Kind, p.Summary = audit.KindBatchDelete, sourcesSummary(items)
	return s.store(ctx, connID, p)
}

// PlanMove monta mover as chaves e pastas selecionadas para dentro de outra
// pasta (dstPrefixID: ID do prefixo de destino, com separador).
func (s *BatchService) PlanMove(ctx context.Context, connID string, items []batch.Source, dstPrefixID string, opts batch.Options) (Preview, error) {
	sess, err := s.writable(connID)
	if err != nil {
		return Preview{}, err
	}
	if len(items) == 0 {
		return Preview{}, domain.NewError(domain.CodeInvalidArgument, "nada selecionado")
	}
	dst, err := explorer.FromID(dstPrefixID)
	if err != nil {
		return Preview{}, err
	}
	if dst != "" && dst[len(dst)-1] != sep(sess) {
		dst += string(sep(sess))
	}
	target, err := batch.MoveTarget(items, dst, sep(sess))
	if err != nil {
		return Preview{}, err
	}
	p, err := batch.PlanMove(ctx, sess.KV, items, target, opts)
	if err != nil {
		return Preview{}, wrapRead(err)
	}
	dd, _ := explorer.Display(dst)
	if dd == "" {
		dd = string(sep(sess))
	}
	p.Kind, p.Summary = audit.KindMove, sourcesSummary(items)+" → "+dd
	return s.storeMove(ctx, connID, p, folderMoves(items, target))
}

// PlanRename monta renomear uma chave (novo caminho completo) ou uma pasta
// (novo prefixo; tudo dentro acompanha).
func (s *BatchService) PlanRename(ctx context.Context, connID string, item batch.Source, newPath string, opts batch.Options) (Preview, error) {
	sess, err := s.writable(connID)
	if err != nil {
		return Preview{}, err
	}
	target, err := batch.RenameTarget(item, newPath, sep(sess))
	if err != nil {
		return Preview{}, err
	}
	p, err := batch.PlanMove(ctx, sess.KV, []batch.Source{item}, target, opts)
	if err != nil {
		return Preview{}, wrapRead(err)
	}
	p.Kind, p.Summary = audit.KindRename, sourcesSummary([]batch.Source{item})+" → "+newPath
	return s.storeMove(ctx, connID, p, folderMoves([]batch.Source{item}, target))
}

// Apply executa a prévia (uso único). Cancelar a chamada no frontend
// interrompe entre grupos: o que faltou sai como pulado. confirm é o nome da
// conexão digitado pelo usuário: exigido em sincronizações e em qualquer
// lote em PROD (conferido aqui, não só na tela). Texto errado não gasta a
// prévia.
func (s *BatchService) Apply(ctx context.Context, planID, confirm string) (BatchReport, error) {
	expired := domain.NewError(domain.CodePlanExpired, "a prévia expirou ou já foi aplicada; gere outra")
	s.mu.Lock()
	sp, ok := s.plans[planID]
	s.mu.Unlock()
	if !ok || s.now().After(sp.expires) {
		return BatchReport{}, expired
	}
	sess, err := s.writable(sp.connID)
	if err != nil {
		return BatchReport{}, err
	}
	if needsConfirm(sp.plan.Kind, sess.Conn.Environment) && confirm != sess.Conn.Name {
		return BatchReport{}, domain.NewError(domain.CodeConfirmation, "digite o nome da conexão de destino para confirmar").WithDetail("connection", sess.Conn.Name)
	}
	s.mu.Lock()
	_, still := s.plans[planID]
	delete(s.plans, planID) // uso único: duas aplicações simultâneas não passam
	s.mu.Unlock()
	if !still {
		return BatchReport{}, expired
	}
	started := s.now()
	if s.history != nil && s.history.Enabled() && keepsValues(sp.plan.Kind) {
		sp.plan.KeepValues = historyBudget
	}
	rep := batch.Apply(ctx, sess.KV, sp.plan, func(done, total int) {
		if s.emit != nil {
			s.emit(BatchProgress{PlanID: planID, Done: done, Total: total})
		}
	})
	out := BatchReport{Done: rep.Done, Failed: rep.Failed, Skipped: rep.Skipped, Total: rep.Total, Canceled: rep.Canceled, DurationMs: rep.DurationMs, ValuesNotKept: rep.ValuesNotKept}
	items := make([]audit.Item, len(rep.Results))
	done := 0
	for i, r := range rep.Results {
		from := r.From
		if from == "" {
			from = r.Source // sincronizar: a chave de origem (no outro cluster)
		}
		items[i] = audit.Item{Key: r.Key, From: from, Action: r.Action, Status: r.Status, ErrorCode: r.ErrorCode, Error: r.Error}
		if r.Status == batch.Done {
			if done++; done > maxReportDone {
				out.Truncated = true
				continue
			}
		}
		out.Results = append(out.Results, r)
	}
	op := audit.Operation{
		At: started.UnixMilli(), DurationMs: rep.DurationMs, ConnID: sp.connID, ConnName: sess.Conn.Name, Environment: string(sess.Conn.Environment),
		Kind: sp.plan.Kind, Summary: sp.plan.Summary, Total: rep.Total, Done: rep.Done, Failed: rep.Failed, Skipped: rep.Skipped,
		Status: audit.StatusOf(rep.Total, rep.Done, rep.Failed, rep.Skipped, rep.Canceled),
	}
	// O lote já aconteceu no cluster: gravar os registros não depende do ctx da chamada.
	rctx := context.WithoutCancel(ctx)
	// Valores excluídos vão para o histórico local cifrado, como na exclusão
	// simples: dá para recuperar o conteúdo de uma pasta apagada.
	if s.history != nil {
		var ws []history.Write
		for _, r := range rep.Results {
			if r.Status == batch.Done && r.Before != nil {
				w := history.Write{Entry: history.Entry{ConnID: sp.connID, KeyID: r.KeyID, Action: history.ActionDelete, RevBefore: r.Rev}, Before: r.Before}
				if r.Action == batch.Update { // importar/restaurar sobrescreveu: antes e depois
					w.Action, w.After = history.ActionSave, r.Value()
				}
				ws = append(ws, w)
			}
		}
		if err := s.history.RecordMany(rctx, ws); err != nil {
			s.log.Warn("histórico local do lote", "conn", sp.connID, "err", err)
		}
	}
	if s.moved != nil && (sp.plan.Kind == audit.KindMove || sp.plan.Kind == audit.KindRename) {
		if m := movesOf(rep, sp.folders); len(m) > 0 {
			s.moved(sp.connID, m)
		}
	}
	id, err := s.audit.Record(rctx, op, items)
	if err != nil {
		s.log.Warn("audit trail", "conn", sp.connID, "kind", op.Kind, "err", err)
	}
	out.OperationID = id
	return out, nil
}

// Discard descarta uma prévia que não será aplicada.
func (s *BatchService) Discard(ctx context.Context, planID string) {
	s.mu.Lock()
	delete(s.plans, planID)
	s.mu.Unlock()
}

func (s *BatchService) store(ctx context.Context, connID string, p *batch.Plan) (Preview, error) {
	return s.storeMove(ctx, connID, p, nil)
}

// storeMove é store com as pastas de mover/renomear (a documentação delas
// acompanha quando a pasta de origem fica vazia).
func (s *BatchService) storeMove(ctx context.Context, connID string, p *batch.Plan, folders map[string]string) (Preview, error) {
	if s.schemaCheck != nil {
		sess, err := s.sessions.Session(connID)
		if err != nil {
			return Preview{}, err
		}
		if err := batch.Annotate(ctx, p, sess.KV, s.schemaCheck(sess)); err != nil {
			return Preview{}, wrapRead(err)
		}
	}
	id := newPlanID()
	now := s.now()
	s.mu.Lock()
	for k, v := range s.plans { // poda as expiradas
		if now.After(v.expires) {
			delete(s.plans, k)
		}
	}
	s.plans[id] = &storedPlan{plan: p, connID: connID, expires: now.Add(planTTL), folders: folders}
	s.mu.Unlock()

	pv := Preview{PlanID: id, Kind: p.Kind, Summary: p.Summary, Counts: p.Counts, Options: p.Options, Revision: p.Revision, ExpiresAt: now.Add(planTTL).UnixMilli()}
	// Pulos primeiro, depois as linhas com aviso de schema: são o que o
	// usuário mais precisa ver antes de confirmar.
	for _, c := range p.Changes {
		switch {
		case c.Reason == batch.ReasonSchema:
			pv.SchemaBlocked++
		case c.Schema != nil && c.Action != batch.Skip:
			pv.SchemaWarnings++
		}
	}
	for _, c := range p.Changes {
		if c.Action == batch.Skip && len(pv.Changes) < maxPreviewRows {
			pv.Changes = append(pv.Changes, c)
		}
	}
	for _, c := range p.Changes {
		if c.Action != batch.Skip && c.Schema != nil && len(pv.Changes) < maxPreviewRows {
			pv.Changes = append(pv.Changes, c)
		}
	}
	for _, c := range p.Changes {
		if c.Action != batch.Skip && c.Schema == nil && len(pv.Changes) < maxPreviewRows {
			pv.Changes = append(pv.Changes, c)
		}
	}
	pv.Truncated = len(pv.Changes) < len(p.Changes)
	pv.Atomic = batch.Groups(p) <= 1
	if pv.Changes == nil {
		pv.Changes = []batch.Change{}
	}
	return pv, nil
}

// needsConfirm: operações que só se aplicam com o nome do destino digitado.
func needsConfirm(kind string, env domain.Environment) bool {
	return kind == audit.KindSync || env == domain.EnvProd
}

// keepsValues: operações que apagam ou sobrescrevem valores guardam o
// anterior no histórico local (dentro do teto por operação).
func keepsValues(kind string) bool {
	return kind == audit.KindBatchDelete || kind == audit.KindImport || kind == audit.KindRestore || kind == audit.KindSync || kind == audit.KindTemplate
}

func newPlanID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func sourcesSummary(items []batch.Source) string {
	if len(items) == 1 {
		k, err := explorer.FromID(items[0].ID)
		if err == nil {
			d, _ := explorer.Display(k)
			return d
		}
	}
	return strconv.Itoa(len(items)) + " itens"
}

// AuditService consulta o audit trail (painel de operações).
type AuditService struct {
	store AuditReader
}

// AuditReader lê o audit trail.
type AuditReader interface {
	List(ctx context.Context, f audit.Filter) ([]audit.Operation, error)
	Items(ctx context.Context, opID int64, onlyProblems bool, limit int) ([]audit.Item, error)
}

func NewAuditService(r AuditReader) *AuditService { return &AuditService{store: r} }

// List devolve as operações (mais nova primeiro).
func (s *AuditService) List(ctx context.Context, f audit.Filter) ([]audit.Operation, error) {
	ops, err := s.store.List(ctx, f)
	if err != nil {
		return nil, domain.Wrap(domain.CodeInternal, "ler audit trail", err)
	}
	return ops, nil
}

// Items devolve o relatório por chave de uma operação (até 5000 linhas).
func (s *AuditService) Items(ctx context.Context, opID int64, onlyProblems bool) ([]audit.Item, error) {
	it, err := s.store.Items(ctx, opID, onlyProblems, 5000)
	if err == audit.ErrNotFound {
		return nil, domain.Wrap(domain.CodeNotFound, "operação não encontrada", err)
	}
	if err != nil {
		return nil, domain.Wrap(domain.CodeInternal, "ler audit trail", err)
	}
	return it, nil
}
