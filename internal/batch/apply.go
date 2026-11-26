package batch

import (
	"context"
	"errors"
	"net"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"go.etcd.io/etcd/api/v3/etcdserverpb"
	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
)

// Situação de cada linha no relatório.
const (
	Done    = "done"
	Failed  = "failed"
	Skipped = "skipped"
)

// Tamanho dos grupos por transação. Cada chave de mover usa 2 comparações e
// 2 operações; excluir, 1 e 1. Ficam bem abaixo do max-txn-ops padrão (128),
// e um grupo que estoura o limite do servidor (ops ou bytes) é refeito chave
// a chave.
const (
	deleteGroup = 64
	moveGroup   = 32
)

// groupBytes: teto de bytes (chaves + valores) de um grupo de gravações. O
// servidor recusa pedidos acima de --max-request-bytes (1,5 MiB por padrão);
// sem o teto, todo grupo com valores grandes falharia e seria refeito chave a
// chave (o dobro do tráfego).
const groupBytes = 1 << 20

// opTimeout: prazo de cada transação (sem ele, com o cluster fora do ar o
// cliente tenta para sempre e o relatório nunca chega).
var opTimeout = 10 * time.Second

// abortAfter: falhas de transporte seguidas que interrompem o resto (o
// cluster caiu; tentar cada chave só atrasaria o relatório).
const abortAfter = 3

// Result é o desfecho de uma linha da prévia.
type Result struct {
	Change
	Status    string `json:"status"`
	ErrorCode string `json:"errorCode,omitempty"`
	Error     string `json:"error,omitempty"`

	// Before: valor excluído (para o histórico local cifrado; nunca vai ao frontend).
	Before []byte `json:"-"`
	// Rev: mod_revision vista na prévia (histórico: revisão antes).
	Rev int64 `json:"-"`
}

// Value é o valor gravado (importar/restaurar), para o histórico.
func (r Result) Value() []byte { return r.value }

// Report é o relatório por chave (backlog: concluída/falhou/pulada).
type Report struct {
	Results []Result `json:"results"`
	// ValuesNotKept: chaves excluídas cujo valor passou do orçamento do
	// histórico (Plan.KeepValues) e não foi guardado.
	ValuesNotKept int   `json:"valuesNotKept"`
	Done          int   `json:"done"`
	Failed        int   `json:"failed"`
	Skipped       int   `json:"skipped"`
	Total         int   `json:"total"`
	Canceled      bool  `json:"canceled"`
	DurationMs    int64 `json:"durationMs"`
}

// Progress é chamado depois de cada grupo (concluídas, total).
type Progress func(done, total int)

// Apply executa o plano. Cada grupo vai numa transação com as revisões da
// prévia nas comparações; se o grupo falhar (alguma chave mudou, limite do
// servidor), é refeito chave a chave para o relatório dizer exatamente qual
// falhou. Mover uma chave é sempre atômico (cópia e exclusão na mesma
// transação); o lote inteiro não é.
func Apply(ctx context.Context, w explorer.Writer, p *Plan, progress Progress) *Report {
	start := time.Now()
	rep := &Report{Total: len(p.Changes), Results: make([]Result, len(p.Changes))}
	var work []int
	for i, c := range p.Changes {
		rep.Results[i] = Result{Change: c, Rev: c.rev}
		if c.Action == Skip {
			rep.Results[i].Status, rep.Results[i].ErrorCode = Skipped, c.Reason
			continue
		}
		work = append(work, i)
	}
	a := applier{w: w, p: p, rep: rep, budget: p.KeepValues}
	processed := 0
	groups := split(p, work)
	for g, group := range groups {
		if ctx.Err() != nil || a.aborted != nil {
			for _, rest := range groups[g:] {
				a.skipRest(rest, ctx)
			}
			break
		}
		a.group(ctx, group)
		processed += len(group)
		if progress != nil {
			progress(processed, len(work))
		}
	}
	for _, r := range rep.Results {
		switch r.Status {
		case Done:
			rep.Done++
		case Failed:
			rep.Failed++
		default:
			rep.Skipped++
		}
	}
	rep.Canceled = ctx.Err() != nil
	rep.DurationMs = time.Since(start).Milliseconds()
	return rep
}

// split divide o trabalho em grupos por quantidade e, nas gravações, por
// bytes (um item sozinho maior que o teto vai num grupo só dele).
func split(p *Plan, work []int) [][]int {
	size := deleteGroup
	if hasMoves(p) {
		size = moveGroup
	}
	var out [][]int
	start, bytes := 0, 0
	for i, w := range work {
		c := p.Changes[w]
		n := len(c.value) + len(c.KeyID)
		if i > start && (i-start >= size || bytes+n > groupBytes) {
			out = append(out, work[start:i])
			start, bytes = i, 0
		}
		bytes += n
	}
	if start < len(work) {
		out = append(out, work[start:])
	}
	return out
}

func hasMoves(p *Plan) bool {
	for _, c := range p.Changes {
		if c.FromID != "" {
			return true
		}
	}
	return false
}

type applier struct {
	budget    int64 // bytes de valores excluídos que ainda cabem no histórico
	w         explorer.Writer
	p         *Plan
	rep       *Report
	transport int   // falhas de transporte seguidas
	aborted   error // motivo da interrupção
}

// prepared é uma linha pronta para a transação (valores de mover lidos).
type prepared struct {
	idx  int
	cmps []clientv3.Cmp
	ops  []clientv3.Op
}

func (a *applier) group(ctx context.Context, idx []int) {
	items, err := a.prepare(ctx, idx)
	if err != nil {
		switch {
		case fatal(ctx, err):
			a.failTransport(ctx, idx, err)
		case len(idx) > 1:
			// Leitura do grupo recusada (ex.: RBAC nega uma das origens):
			// uma a uma, para só a chave recusada falhar.
			for _, i := range idx {
				if ctx.Err() != nil || a.aborted != nil {
					a.skipRest([]int{i}, ctx)
					continue
				}
				a.group(ctx, []int{i})
			}
		default:
			a.fail(idx[0], err)
		}
		return
	}
	if len(items) == 0 {
		return
	}
	var cmps []clientv3.Cmp
	var ops []clientv3.Op
	for _, it := range items {
		cmps = append(cmps, it.cmps...)
		ops = append(ops, it.ops...)
	}
	resp, err := a.commit(ctx, cmps, ops)
	if err == nil && resp.Succeeded {
		a.transport = 0
		at := 0
		for _, it := range items {
			a.done(it, resp.Responses[at:at+len(it.ops)])
			at += len(it.ops)
		}
		return
	}
	if err != nil && fatal(ctx, err) {
		a.failTransport(ctx, indexes(items), err)
		return
	}
	// Alguma comparação falhou (ou o grupo estourou um limite): uma a uma.
	for _, it := range items {
		if ctx.Err() != nil || a.aborted != nil {
			a.skipRest([]int{it.idx}, ctx)
			continue
		}
		resp, err := a.commit(ctx, it.cmps, it.ops)
		switch {
		case err != nil && fatal(ctx, err):
			a.failTransport(ctx, []int{it.idx}, err)
		case err != nil:
			a.fail(it.idx, err)
		case !resp.Succeeded:
			a.fail(it.idx, domain.NewError(domain.CodeConflict, "a chave (origem ou destino) mudou depois da prévia"))
		default:
			a.transport = 0
			a.done(it, resp.Responses)
		}
	}
}

// prepare monta comparações e operações. Para mover, lê os valores das
// origens (transação só de leitura) e confere a revisão da prévia antes.
func (a *applier) prepare(ctx context.Context, idx []int) ([]prepared, error) {
	var out []prepared
	var moves []int
	for _, i := range idx {
		c := a.p.Changes[i]
		k, _ := explorer.FromID(c.KeyID)
		var prev []clientv3.OpOption
		if a.budget > 0 { // orçamento esgotado: nem pede os valores anteriores ao etcd
			prev = append(prev, clientv3.WithPrevKV())
		}
		switch {
		case c.FromID != "":
			moves = append(moves, i)
		case c.Action == Delete:
			out = append(out, prepared{idx: i,
				cmps: []clientv3.Cmp{clientv3.Compare(clientv3.ModRevision(k), "=", c.rev)},
				ops:  []clientv3.Op{clientv3.OpDelete(k, prev...)}})
		default: // gravar o valor do arquivo (importar/restaurar)
			cmp := clientv3.Compare(clientv3.CreateRevision(k), "=", 0)
			if c.Action == Update {
				cmp = clientv3.Compare(clientv3.ModRevision(k), "=", c.dstRev)
			} else {
				prev = nil // criar: não há valor anterior
			}
			out = append(out, prepared{idx: i,
				cmps: []clientv3.Cmp{cmp},
				ops:  []clientv3.Op{clientv3.OpPut(k, string(c.value), prev...)}})
		}
	}
	if len(moves) == 0 {
		return out, nil
	}
	ops := make([]clientv3.Op, len(moves))
	for j, i := range moves {
		src, _ := explorer.FromID(a.p.Changes[i].FromID)
		ops[j] = clientv3.OpGet(src)
	}
	resp, err := a.commit(ctx, nil, ops)
	if err != nil {
		return nil, err
	}
	for j, i := range moves {
		c := a.p.Changes[i]
		src, _ := explorer.FromID(c.FromID)
		dst, _ := explorer.FromID(c.KeyID)
		kvs := resp.Responses[j].GetResponseRange().Kvs
		if len(kvs) == 0 {
			a.fail(i, domain.NewError(domain.CodeNotFound, "a origem foi excluída depois da prévia"))
			continue
		}
		kv := kvs[0]
		if kv.ModRevision != c.rev {
			a.fail(i, domain.NewError(domain.CodeConflict, "a origem mudou depois da prévia"))
			continue
		}
		var putOpts []clientv3.OpOption
		if a.p.Options.PreserveLease && kv.Lease != 0 {
			putOpts = append(putOpts, clientv3.WithLease(clientv3.LeaseID(kv.Lease)))
		}
		dstCmp := clientv3.Compare(clientv3.CreateRevision(dst), "=", 0)
		if c.Action == Update {
			dstCmp = clientv3.Compare(clientv3.ModRevision(dst), "=", c.dstRev)
		}
		out = append(out, prepared{idx: i,
			cmps: []clientv3.Cmp{clientv3.Compare(clientv3.ModRevision(src), "=", c.rev), dstCmp},
			ops:  []clientv3.Op{clientv3.OpPut(dst, string(kv.Value), putOpts...), clientv3.OpDelete(src)}})
	}
	return out, nil
}

// done marca a linha como concluída e guarda o valor excluído (se houver).
func (a *applier) done(it prepared, resps []*etcdserverpb.ResponseOp) {
	r := &a.rep.Results[it.idx]
	r.Status = Done
	if r.FromID != "" || len(resps) == 0 {
		return
	}
	var prev []byte
	has := false
	if dr := resps[0].GetResponseDeleteRange(); dr != nil && len(dr.PrevKvs) > 0 {
		prev, has = dr.PrevKvs[0].Value, true
	} else if pr := resps[0].GetResponsePut(); pr != nil && pr.PrevKv != nil {
		prev, has = pr.PrevKv.Value, true
	} else if r.Action == Create {
		return // criou: não havia valor anterior
	}
	if has && int64(len(prev)) <= a.budget {
		r.Before = prev
		a.budget -= int64(len(prev))
		return
	}
	if a.p.KeepValues > 0 {
		a.rep.ValuesNotKept++
	}
}

func (a *applier) commit(ctx context.Context, cmps []clientv3.Cmp, ops []clientv3.Op) (*clientv3.TxnResponse, error) {
	tctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	return a.w.Txn(tctx).If(cmps...).Then(ops...).Commit()
}

func (a *applier) fail(i int, err error) {
	ce := classify(err)
	r := &a.rep.Results[i]
	r.Status, r.ErrorCode, r.Error = Failed, string(domain.CodeOf(ce)), errMessage(ce)
}

// failTransport marca as linhas como falha e conta a sequência; depois de
// abortAfter falhas seguidas o resto do lote é pulado.
func (a *applier) failTransport(ctx context.Context, idx []int, err error) {
	if ctx.Err() != nil {
		a.skipRest(idx, ctx)
		return
	}
	for _, i := range idx {
		a.fail(i, err)
	}
	a.transport++
	if a.transport >= abortAfter {
		a.aborted = err
	}
}

func (a *applier) skipRest(idx []int, ctx context.Context) {
	code, msg := string(domain.CodeCanceled), "cancelado antes de aplicar"
	if ctx.Err() == nil && a.aborted != nil {
		ce := classify(a.aborted)
		code, msg = string(domain.CodeOf(ce)), "interrompido: "+errMessage(ce)
	}
	for _, i := range idx {
		r := &a.rep.Results[i]
		if r.Status == "" {
			r.Status, r.ErrorCode, r.Error = Skipped, code, msg
		}
	}
}

// fatal: erros que não dependem da chave (sem conexão, prazo esgotado,
// cancelado) — refazer chave a chave não ajudaria. Permissão negada NÃO é
// fatal: o RBAC do etcd é por prefixo, então algumas chaves do grupo podem
// passar. Erro do servidor para o grupo (limite de operações ou de bytes)
// também não: o grupo é refeito chave a chave.
func fatal(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	if domain.CodeOf(err) == domain.CodeReadOnly {
		return true
	}
	if st, ok := status.FromError(err); ok {
		switch st.Code() {
		case codes.Unavailable, codes.DeadlineExceeded, codes.Unauthenticated, codes.Canceled:
			return true
		}
		return false
	}
	var ne net.Error
	return errors.As(err, &ne)
}

// classify dá código ao erro de uma chave. Erros de transporte usam o
// classificador do diagnóstico; o resto não é "falha de conexão" (o
// fallback de etcd.Classify), é erro interno com a mensagem original.
func classify(err error) error {
	var de *domain.Error
	if errors.As(err, &de) {
		return err
	}
	if _, ok := status.FromError(err); ok || fatal(context.Background(), err) {
		return etcd.Classify(err)
	}
	return domain.Wrap(domain.CodeInternal, "erro ao aplicar", err)
}

func indexes(items []prepared) []int {
	out := make([]int, len(items))
	for i, it := range items {
		out[i] = it.idx
	}
	return out
}

func errMessage(err error) string {
	var de *domain.Error
	if errors.As(err, &de) {
		return de.Error()
	}
	return err.Error()
}

// Groups conta as transações que o plano usará (1 = atômico, se nenhum
// grupo precisar ser refeito chave a chave).
func Groups(p *Plan) int {
	var work []int
	for i, c := range p.Changes {
		if c.Action != Skip {
			work = append(work, i)
		}
	}
	return len(split(p, work))
}
