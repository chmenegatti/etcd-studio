package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"etcdstudio/internal/audit"
	"etcdstudio/internal/batch"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/envdiff"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/format"
	"etcdstudio/internal/fsutil"
	"etcdstudio/internal/transfer"
)

// EventEnvDiffUpdate leva o andamento e o fim de uma comparação.
const EventEnvDiffUpdate = "envdiff:update"

// DiffSide é um lado da comparação: uma conexão aberta (ConnID) ou um
// arquivo de backup (File), com a pasta comparada (PrefixID, ID de chave).
// As pastas podem diferir entre os lados (/app/dev/ × /app/hml/).
type DiffSide struct {
	ConnID   string `json:"connId"`
	File     string `json:"file"`
	PrefixID string `json:"prefixId"`
}

// DiffRequest pede uma comparação; o primeiro lado é a origem.
type DiffRequest struct {
	Sides []DiffSide `json:"sides"`
}

// DiffSideInfo descreve um lado já resolvido (cabeçalho das colunas).
type DiffSideInfo struct {
	ConnID      string `json:"connId"`
	File        string `json:"file"`
	Name        string `json:"name"`
	Environment string `json:"environment"`
	Prefix      string `json:"prefix"` // exibível
	PrefixID    string `json:"prefixId"`
}

// DiffUpdate é o andamento de uma comparação.
type DiffUpdate struct {
	DiffID   string           `json:"diffId"`
	State    string           `json:"state"` // running | done | canceled | error
	Progress envdiff.Progress `json:"progress"`
	Error    string           `json:"error,omitempty"`
	Message  string           `json:"message,omitempty"`
}

// DiffStart é a resposta de Start: o ID e os lados resolvidos.
type DiffStart struct {
	DiffID string         `json:"diffId"`
	Sides  []DiffSideInfo `json:"sides"`
}

// RowQuery filtra as linhas de uma comparação. Status: "" (todas),
// "changes" (todas menos as idênticas) ou uma situação (envdiff.Status*).
type RowQuery struct {
	Status string `json:"status"`
	Text   string `json:"text"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

// DiffCell é uma célula com o ID da chave naquele lado (abrir no explorador).
type DiffCell struct {
	envdiff.Cell
	KeyID string `json:"keyId,omitempty"` // vazio em arquivo
}

// DiffRow é uma linha devolvida à tela (sem valores).
type DiffRow struct {
	Key     string     `json:"key"`   // relativa, exibível
	RelID   string     `json:"relId"` // relativa, ID
	Status  string     `json:"status"`
	Ignored bool       `json:"ignored"`
	Cells   []DiffCell `json:"cells"`
}

// RowPage é uma página de linhas.
type RowPage struct {
	Rows  []DiffRow `json:"rows"`
	Total int       `json:"total"` // linhas que passam no filtro
	// Targets: por lado (o 0 fica zerado), o que sincronizar as linhas do
	// filtro faria nesse destino — com 3+ ambientes, uma linha "diferente"
	// pode já estar igual num dos destinos.
	Targets []SyncCount `json:"targets"`
}

// SyncCount: escritas (criar/alterar) e chaves que só existem no destino
// (excluídas só com a opção "excluir as que sobram").
type SyncCount struct {
	Writes int `json:"writes"`
	Extra  int `json:"extra"`
}

// countSync soma, para cada destino, o que a sincronização da linha faria
// (mesma regra de PlanSync sem marcação: idênticas não entram).
func countSync(r envdiff.Row, out []SyncCount) {
	if r.Status() == envdiff.StatusIdentical {
		return
	}
	src := r.Present(0)
	for i := 1; i < len(out); i++ {
		dst := r.Present(i)
		switch {
		case src && (!dst || !r.SameBytes(0, i)):
			out[i].Writes++
		case !src && dst:
			out[i].Extra++
		}
	}
}

// SideValue é o valor de um lado, lido quando o usuário abre uma linha.
type SideValue struct {
	Present     bool   `json:"present"`
	Text        string `json:"text"`
	Binary      bool   `json:"binary"`
	Truncated   bool   `json:"truncated"`
	Format      string `json:"format"`
	Size        int    `json:"size"`
	ModRevision int64  `json:"modRevision"`
	// Changed: a chave mudou (ou sumiu) desde a comparação.
	Changed bool   `json:"changed"`
	Error   string `json:"error,omitempty"`
}

// ValueCompare são os valores de uma chave em todos os lados e o diff
// estrutural de cada destino contra a origem (Structural[0] fica vazio).
type ValueCompare struct {
	Values     []SideValue          `json:"values"`
	Structural []envdiff.Structural `json:"structural"`
}

// KeyRef é uma chave numa conexão (comparar chaves individuais).
type KeyRef struct {
	ConnID string `json:"connId"`
	KeyID  string `json:"keyId"`
}

// IgnoreStore guarda os campos ignorados.
type IgnoreStore interface {
	Get() ([]envdiff.Rule, error)
	Save(rules []envdiff.Rule) ([]envdiff.Rule, error)
}

const (
	maxDiffSides  = 6
	keepDiffs     = 4
	maxRowPage    = 1000
	maxShownValue = 1 << 20 // valores maiores aparecem cortados
	// maxFileValues: valores de um lado arquivo guardados para abrir linhas.
	// Acima disso, abrir uma linha relê o arquivo (lento, mas sem prender
	// centenas de MB por comparação).
	maxFileValues = 64 << 20
	diffEmitEvery = 200 * time.Millisecond
)

// EnvDiffService compara pastas entre ambientes (somente leitura).
type EnvDiffService struct {
	sessions SessionSource
	ignores  IgnoreStore
	batch    *BatchService // sincronizar: prévia e aplicação pelo Change Preview
	emit     func(DiffUpdate)
	log      *slog.Logger
	now      func() time.Time

	mu    sync.Mutex
	seq   int
	diffs map[string]*runningDiff
	order []string
}

type runningDiff struct {
	cancel  context.CancelFunc
	created time.Time
	sides   []DiffSideInfo
	roots   []string            // pasta de cada lado (bytes crus)
	files   []map[string][]byte // arquivo: chave relativa → valor (nil em conexão ou arquivo grande)
	matcher *envdiff.Matcher

	mu       sync.Mutex
	state    string
	progress envdiff.Progress
	result   *envdiff.Result
	errCode  string
	errMsg   string
}

func NewEnvDiffService(s SessionSource, ig IgnoreStore, b *BatchService, emit func(DiffUpdate), log *slog.Logger) *EnvDiffService {
	return &EnvDiffService{sessions: s, ignores: ig, batch: b, emit: emit, log: log, now: time.Now, diffs: map[string]*runningDiff{}}
}

// IgnoreRules devolve os campos ignorados salvos.
func (s *EnvDiffService) IgnoreRules(ctx context.Context) ([]envdiff.Rule, error) {
	return s.ignores.Get()
}

// SaveIgnoreRules grava os campos ignorados (valem na próxima comparação).
func (s *EnvDiffService) SaveIgnoreRules(ctx context.Context, rules []envdiff.Rule) ([]envdiff.Rule, error) {
	return s.ignores.Save(rules)
}

// Start resolve os lados, dispara a comparação e devolve o ID. O andamento
// e o fim chegam pelo evento envdiff:update.
func (s *EnvDiffService) Start(ctx context.Context, req DiffRequest) (DiffStart, error) {
	return s.start(req, true)
}

// StartBackgroundDiff compara para uma rotina (E17): não ocupa as vagas das
// comparações da tela nem tira nenhuma delas. Quem chama descarta com
// DiscardDiff. Função, não método: não vira binding.
func StartBackgroundDiff(s *EnvDiffService, req DiffRequest) (DiffStart, error) {
	return s.start(req, false)
}

// DiscardDiff cancela e esquece uma comparação.
func DiscardDiff(s *EnvDiffService, id string) {
	s.mu.Lock()
	d := s.diffs[id]
	delete(s.diffs, id)
	for i, x := range s.order {
		if x == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	s.mu.Unlock()
	if d != nil {
		d.cancel()
	}
}

func (s *EnvDiffService) start(req DiffRequest, kept bool) (DiffStart, error) {
	if len(req.Sides) < 2 || len(req.Sides) > maxDiffSides {
		return DiffStart{}, domain.NewError(domain.CodeInvalidArgument, "escolha de 2 a 6 lados para comparar").WithDetail("max", strconv.Itoa(maxDiffSides))
	}
	rules, err := s.ignores.Get()
	if err != nil {
		s.log.Warn("campos ignorados", "err", err)
	}
	m := envdiff.NewMatcher(rules)
	rctx, cancel := context.WithCancel(context.Background()) // vive além desta chamada
	d := &runningDiff{cancel: cancel, created: s.now(), matcher: m, state: "running"}
	sources := make([]envdiff.Source, 0, len(req.Sides))
	for i, side := range req.Sides {
		root, err := explorer.FromID(side.PrefixID)
		if err != nil {
			cancel()
			return DiffStart{}, err
		}
		disp, _ := explorer.Display(root)
		info := DiffSideInfo{ConnID: side.ConnID, File: side.File, Prefix: disp, PrefixID: side.PrefixID}
		var src envdiff.Source
		var values map[string][]byte
		switch {
		case side.ConnID != "" && side.File == "":
			sess, err := s.sessions.Session(side.ConnID)
			if err != nil {
				cancel()
				return DiffStart{}, err
			}
			info.Name, info.Environment = sess.Conn.Name, string(sess.Conn.Environment)
			src = envdiff.NewEtcdSource(rctx, sess.KV, root, m)
		case side.File != "" && side.ConnID == "":
			entries, meta, err := readDiffFile(side.File)
			if err != nil {
				cancel()
				return DiffStart{}, domain.Wrap(domain.CodeOf(err), "lado "+strconv.Itoa(i+1), err).WithDetail("file", side.File)
			}
			info.Name = filepath.Base(side.File)
			if meta != nil {
				info.Environment = meta.Environment
			}
			values = fileValues(entries, root)
			src = envdiff.NewEntriesSource(entries, root, m)
		default:
			cancel()
			return DiffStart{}, domain.NewError(domain.CodeInvalidArgument, "cada lado é uma conexão ou um arquivo")
		}
		d.sides = append(d.sides, info)
		d.roots = append(d.roots, root)
		d.files = append(d.files, values)
		sources = append(sources, src)
	}
	s.mu.Lock()
	s.seq++
	id := strconv.Itoa(s.seq)
	s.diffs[id] = d
	if kept {
		s.order = append(s.order, id)
	}
	for len(s.order) > keepDiffs { // a mais antiga sai (cancelada se ainda rodar)
		old := s.order[0]
		s.order = s.order[1:]
		if o := s.diffs[old]; o != nil {
			o.cancel()
		}
		delete(s.diffs, old)
	}
	s.mu.Unlock()
	go s.run(rctx, id, d, sources)
	return DiffStart{DiffID: id, Sides: d.sides}, nil
}

// fileValues guarda os valores do arquivo sob root para abrir linhas, se
// couberem em maxFileValues; senão nil (Values relê o arquivo).
func fileValues(entries []envdiff.Entry, root string) map[string][]byte {
	total := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Key, root) {
			total += len(e.Key) + len(e.Value)
		}
	}
	if total > maxFileValues {
		return nil
	}
	values := make(map[string][]byte)
	for _, e := range entries {
		if strings.HasPrefix(e.Key, root) {
			values[strings.TrimPrefix(e.Key, root)] = e.Value
		}
	}
	return values
}

// fileValue lê uma chave relativa de um lado arquivo (do mapa ou relendo).
func (d *runningDiff) fileValue(i int, rel string) ([]byte, bool, string) {
	if d.files[i] != nil {
		v, ok := d.files[i][rel]
		return v, ok, ""
	}
	entries, _, err := readDiffFile(d.sides[i].File)
	if err != nil {
		return nil, false, string(domain.CodeOf(err))
	}
	var v []byte
	found := false
	for _, e := range entries {
		if e.Key == d.roots[i]+rel {
			v, found = e.Value, true // repetida: vale a última, como na comparação
		}
	}
	return v, found, ""
}

// readDiffFile lê um backup (.etcdstudio, com integridade conferida) ou
// outro formato de importação.
func readDiffFile(path string) ([]envdiff.Entry, *transfer.StudioMeta, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, nil, domain.Wrap(domain.CodeNotFound, "arquivo não encontrado", err)
	}
	if st.Size() > transfer.MaxFile {
		return nil, nil, domain.NewError(domain.CodeValueTooLarge, "arquivo grande demais para comparar")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, domain.Wrap(domain.CodeInternal, "ler arquivo", err)
	}
	var entries []transfer.Entry
	var meta *transfer.StudioMeta
	if kind := transfer.DetectKind(path, data); kind == transfer.KindStudio {
		f, err := transfer.ReadStudio(data)
		if err != nil {
			return nil, nil, err
		}
		entries, meta = f.Entries, &f.Meta
	} else if entries, _, err = transfer.ParseMapping(kind, data, transfer.ParseOptions{}); err != nil {
		return nil, nil, err
	}
	out := make([]envdiff.Entry, len(entries))
	for i, e := range entries {
		out[i] = envdiff.Entry{Key: e.Key, Value: e.Value, ModRevision: e.ModRevision, Version: e.Version}
	}
	return out, meta, nil
}

func (s *EnvDiffService) run(ctx context.Context, id string, d *runningDiff, sources []envdiff.Source) {
	last := time.Time{}
	res, err := envdiff.Run(ctx, sources, func(p envdiff.Progress) {
		d.mu.Lock()
		d.progress = p
		d.mu.Unlock()
		if time.Since(last) >= diffEmitEvery {
			last = time.Now()
			s.emit(DiffUpdate{DiffID: id, State: "running", Progress: p})
		}
	})
	canceled := ctx.Err() != nil
	// Libera os leitores dos outros lados (erro num lado deixaria os demais
	// presos tentando entregar a próxima página).
	d.cancel()
	up := DiffUpdate{DiffID: id, State: "done", Progress: res.Progress}
	switch {
	case err == nil:
	case canceled:
		up.State = "canceled"
	default:
		ce := wrapRead(err)
		up.State, up.Error, up.Message = "error", string(domain.CodeOf(ce)), ce.Error()
	}
	d.mu.Lock()
	d.state, d.progress, d.errCode, d.errMsg = up.State, res.Progress, up.Error, up.Message
	if up.State == "done" {
		d.result = res
	}
	d.mu.Unlock()
	s.emit(up)
}

// DiffStatus é o estado de uma comparação já começada (outra janela, ou a
// aba que voltou para a principal, retoma por ele).
type DiffStatus struct {
	DiffStart
	Update DiffUpdate `json:"update"`
}

// Status devolve os lados e o andamento de uma comparação guardada.
func (s *EnvDiffService) Status(ctx context.Context, diffID string) (DiffStatus, error) {
	d := s.get(diffID)
	if d == nil {
		return DiffStatus{}, domain.NewError(domain.CodeNotFound, "comparação não encontrada (compare de novo)")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.progress
	p.Scanned = append([]int(nil), p.Scanned...)
	p.Revisions = append([]int64(nil), p.Revisions...)
	return DiffStatus{
		DiffStart: DiffStart{DiffID: diffID, Sides: d.sides},
		Update:    DiffUpdate{DiffID: diffID, State: d.state, Progress: p, Error: d.errCode, Message: d.errMsg},
	}, nil
}

// Cancel para uma comparação. O fim chega como state canceled.
func (s *EnvDiffService) Cancel(ctx context.Context, diffID string) {
	if d := s.get(diffID); d != nil {
		d.cancel()
	}
}

func (s *EnvDiffService) get(id string) *runningDiff {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.diffs[id]
}

func (s *EnvDiffService) done(id string) (*runningDiff, *envdiff.Result, error) {
	d := s.get(id)
	if d == nil {
		return nil, nil, domain.NewError(domain.CodeNotFound, "comparação não encontrada (compare de novo)")
	}
	d.mu.Lock()
	res := d.result
	d.mu.Unlock()
	if res == nil {
		return nil, nil, domain.NewError(domain.CodeNotFound, "comparação ainda não terminou")
	}
	return d, res, nil
}

func matchRow(r envdiff.Row, q RowQuery, text string) bool {
	switch q.Status {
	case "":
	case "changes":
		if r.Status() == envdiff.StatusIdentical {
			return false
		}
	default:
		if r.Status() != q.Status {
			return false
		}
	}
	if text == "" {
		return true
	}
	disp, _ := explorer.Display(r.Rel)
	return strings.Contains(strings.ToLower(disp), text)
}

// Rows devolve uma página das linhas que passam no filtro.
func (s *EnvDiffService) Rows(ctx context.Context, diffID string, q RowQuery) (RowPage, error) {
	d, res, err := s.done(diffID)
	if err != nil {
		return RowPage{}, err
	}
	if q.Limit <= 0 || q.Limit > maxRowPage {
		q.Limit = maxRowPage
	}
	q.Offset = max(q.Offset, 0)
	text := strings.ToLower(strings.TrimSpace(q.Text))
	page := RowPage{Rows: []DiffRow{}, Targets: make([]SyncCount, len(d.sides))}
	for _, r := range res.Rows {
		if !matchRow(r, q, text) {
			continue
		}
		countSync(r, page.Targets)
		if page.Total >= q.Offset && len(page.Rows) < q.Limit {
			page.Rows = append(page.Rows, d.rowOut(r))
		}
		page.Total++
	}
	return page, nil
}

func (d *runningDiff) rowOut(r envdiff.Row) DiffRow {
	disp, _ := explorer.Display(r.Rel)
	cells := r.Cells()
	out := DiffRow{Key: disp, RelID: explorer.ID(r.Rel), Status: r.Status(), Ignored: r.Ignored, Cells: make([]DiffCell, len(cells))}
	for i, c := range cells {
		out.Cells[i] = DiffCell{Cell: c}
		if d.sides[i].File == "" && c.State != envdiff.CellMissing {
			out.Cells[i].KeyID = explorer.ID(d.roots[i] + r.Rel)
		}
	}
	return out
}

// Values lê os valores atuais de uma chave em todos os lados (só quando o
// usuário abre a linha) e calcula o diff estrutural contra a origem.
func (s *EnvDiffService) Values(ctx context.Context, diffID, relID string) (ValueCompare, error) {
	d, res, err := s.done(diffID)
	if err != nil {
		return ValueCompare{}, err
	}
	rel, err := explorer.FromID(relID)
	if err != nil {
		return ValueCompare{}, err
	}
	var row *envdiff.Row
	if i := sort.Search(len(res.Rows), func(i int) bool { return res.Rows[i].Rel >= rel }); i < len(res.Rows) && res.Rows[i].Rel == rel {
		row = &res.Rows[i]
	}
	raws := make([][]byte, len(d.sides))
	vals := make([]SideValue, len(d.sides))
	for i, side := range d.sides {
		var v []byte
		var present bool
		if side.File != "" {
			v, present, vals[i].Error = d.fileValue(i, rel)
		} else {
			v, vals[i].ModRevision, present, vals[i].Error = s.readKey(ctx, side.ConnID, d.roots[i]+rel)
		}
		if row != nil {
			was := row.Present(i)
			vals[i].Changed = was != present || (side.File == "" && present && row.ModRevision(i) != vals[i].ModRevision)
		}
		vals[i].Present = present
		if present {
			raws[i] = v
			fillShown(&vals[i], v)
		}
	}
	return ValueCompare{Values: vals, Structural: structural(raws, d.matcher.For(rel))}, nil
}

// CompareKeys compara chaves avulsas (podem ter nomes diferentes em cada
// conexão). Valem os campos ignorados sem prefixo.
func (s *EnvDiffService) CompareKeys(ctx context.Context, keys []KeyRef) (ValueCompare, error) {
	if len(keys) < 2 || len(keys) > maxDiffSides {
		return ValueCompare{}, domain.NewError(domain.CodeInvalidArgument, "escolha de 2 a 6 chaves para comparar")
	}
	rules, _ := s.ignores.Get()
	var global []envdiff.Rule
	for _, r := range rules {
		if r.Prefix == "" {
			global = append(global, r)
		}
	}
	raws := make([][]byte, len(keys))
	vals := make([]SideValue, len(keys))
	for i, k := range keys {
		key, err := explorer.FromID(k.KeyID)
		if err != nil {
			return ValueCompare{}, err
		}
		v, rev, present, errCode := s.readKey(ctx, k.ConnID, key)
		vals[i] = SideValue{Present: present, ModRevision: rev, Error: errCode}
		if present {
			raws[i] = v
			fillShown(&vals[i], v)
		}
	}
	return ValueCompare{Values: vals, Structural: structural(raws, envdiff.NewMatcher(global).For(""))}, nil
}

func (s *EnvDiffService) readKey(ctx context.Context, connID, key string) (v []byte, rev int64, present bool, errCode string) {
	sess, err := s.sessions.Session(connID)
	if err != nil {
		return nil, 0, false, string(domain.CodeOf(err))
	}
	resp, err := sess.KV.Get(ctx, key)
	if err != nil {
		return nil, 0, false, string(domain.CodeOf(wrapRead(err)))
	}
	if len(resp.Kvs) == 0 {
		return nil, 0, false, ""
	}
	kv := resp.Kvs[0]
	return kv.Value, kv.ModRevision, true, ""
}

func fillShown(sv *SideValue, v []byte) {
	sv.Size = len(v)
	sv.Format = string(format.Detect(v))
	if format.IsKubernetes(v) || !format.IsText(v) {
		sv.Binary = true
		return
	}
	if len(v) > maxShownValue {
		v, sv.Truncated = v[:maxShownValue], true
	}
	sv.Text = string(bytes.ToValidUTF8(v, []byte("�")))
}

func structural(raws [][]byte, pats []envdiff.Pattern) []envdiff.Structural {
	out := make([]envdiff.Structural, len(raws))
	out[0] = envdiff.Structural{Changes: []envdiff.Change{}}
	for i := 1; i < len(raws); i++ {
		if raws[0] == nil || raws[i] == nil {
			out[i] = envdiff.Structural{Changes: []envdiff.Change{}}
			continue
		}
		out[i] = envdiff.Diff(raws[0], raws[i], pats)
	}
	return out
}

// ---- relatório --------------------------------------------------------------

// Export grava o relatório (html, json, csv ou md). onlyChanges deixa de
// fora as idênticas. Devolve quantas linhas gravou. Valores não entram no
// relatório: só chaves, situação, revisões, tamanhos e hashes. Gravado em
// fluxo (centenas de milhares de linhas não viram um buffer na memória).
func (s *EnvDiffService) Export(ctx context.Context, diffID, path, kind string, onlyChanges bool) (int, error) {
	d, res, err := s.done(diffID)
	if err != nil {
		return 0, err
	}
	q := RowQuery{}
	if onlyChanges {
		q.Status = "changes"
	}
	rep := diffReport{Created: d.created, Sides: d.sides, Progress: res.Progress}
	rep.each = func(f func(DiffRow) error) error {
		for _, r := range res.Rows {
			if !matchRow(r, q, "") {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := f(d.rowOut(r)); err != nil {
				return err
			}
			rep.count++
			if err := rep.flush(64 << 10); err != nil {
				return err
			}
		}
		return nil
	}
	var write func() error
	switch kind {
	case "json":
		write = rep.json
	case "csv":
		write = rep.csv
	case "md":
		write = rep.markdown
	case "html":
		write = rep.html
	default:
		return 0, domain.NewError(domain.CodeInvalidArgument, "formato de relatório inválido").WithDetail("format", kind)
	}
	err = fsutil.WriteAtomic(path, 0o600, func(w io.Writer) error {
		rep.out = w
		if err := write(); err != nil {
			return err
		}
		return rep.flush(0)
	})
	if ctx.Err() != nil {
		return 0, domain.Wrap(domain.CodeCanceled, "relatório cancelado", ctx.Err())
	}
	if err != nil {
		return 0, domain.Wrap(domain.CodeInternal, "gravar relatório", err).WithDetail("file", path)
	}
	return rep.count, nil
}

type diffReport struct {
	Created  time.Time
	Sides    []DiffSideInfo
	Progress envdiff.Progress
	each     func(func(DiffRow) error) error // linhas do relatório, uma a uma
	count    int
	buf      bytes.Buffer // pedaço ainda não gravado
	out      io.Writer
}

// flush grava o pedaço acumulado quando passa de atLeast bytes (0 = sempre).
func (r *diffReport) flush(atLeast int) error {
	if r.buf.Len() == 0 || r.buf.Len() < atLeast {
		return nil
	}
	_, err := r.out.Write(r.buf.Bytes())
	r.buf.Reset()
	return err
}

// revision: revisão lida do lado, ou "arquivo" (backup não tem revisão).
func (r diffReport) revision(i int) string {
	if r.Sides[i].File != "" {
		return "arquivo"
	}
	return "revisão " + strconv.FormatInt(r.Progress.Revisions[i], 10)
}

func (r *diffReport) json() error {
	b := &r.buf
	type side struct {
		Name        string `json:"name"`
		Environment string `json:"environment"`
		Prefix      string `json:"prefix"`
		File        string `json:"file,omitempty"`
		Revision    int64  `json:"revision"`
	}
	head := struct {
		Format    string         `json:"format"`
		CreatedAt string         `json:"createdAt"`
		Sides     []side         `json:"sides"`
		Counts    envdiff.Counts `json:"counts"`
		Truncated bool           `json:"truncated"`
	}{Format: "etcd-studio/env-diff", CreatedAt: r.Created.Format(time.RFC3339), Counts: r.Progress.Counts, Truncated: r.Progress.Truncated}
	for i, s := range r.Sides {
		head.Sides = append(head.Sides, side{s.Name, s.Environment, s.Prefix, s.File, r.Progress.Revisions[i]})
	}
	hb, err := json.Marshal(head)
	if err != nil {
		return err
	}
	// cabeçalho + "rows" em fluxo: {"format":...,"rows":[\n{...},\n{...}\n]}
	b.Write(hb[:len(hb)-1])
	b.WriteString(`,"rows":[`)
	first := true
	err = r.each(func(row DiffRow) error {
		rb, err := json.Marshal(row)
		if err != nil {
			return err
		}
		if !first {
			b.WriteByte(',')
		}
		first = false
		b.WriteString("\n")
		_, err = b.Write(rb)
		return err
	})
	if err != nil {
		return err
	}
	_, err = b.WriteString("\n]}\n")
	return err
}

func (r *diffReport) csv() error {
	b := &r.buf
	w := csv.NewWriter(b)
	head := []string{"key", "status", "ignored_fields_only"}
	for _, s := range r.Sides {
		n := csvSafe(s.Name)
		head = append(head, n+" state", n+" mod_revision", n+" size", n+" sha256_prefix")
	}
	if err := w.Write(head); err != nil {
		return err
	}
	if err := r.each(func(row DiffRow) error {
		rec := []string{csvSafe(row.Key), row.Status, strconv.FormatBool(row.Ignored)}
		for _, c := range row.Cells {
			rec = append(rec, c.State, strconv.FormatInt(c.ModRevision, 10), strconv.Itoa(c.Size), c.Hash)
		}
		return w.Write(rec)
	}); err != nil {
		return err
	}
	w.Flush()
	return w.Error()
}

var statusLabel = map[string]string{
	envdiff.StatusIdentical:  "idêntica",
	envdiff.StatusDifferent:  "diferente",
	envdiff.StatusOnlySource: "só na origem",
	envdiff.StatusOnlyTarget: "só no destino",
}

var cellLabel = map[string]string{
	envdiff.CellBase: "origem", envdiff.CellSame: "igual", envdiff.CellDiffers: "diferente",
	envdiff.CellMissing: "ausente", envdiff.CellOnly: "só aqui",
}

func sideTitle(s DiffSideInfo) string {
	t := s.Name
	if s.Environment != "" {
		t += " (" + strings.ToUpper(s.Environment) + ")"
	}
	return t + " " + s.Prefix
}

func (r *diffReport) markdown() error {
	b := &r.buf
	md := func(s string) string {
		return strings.NewReplacer("|", "\\|", "\n", " ", "\r", " ", "`", "\\`").Replace(s)
	}
	c := r.Progress.Counts
	fmt.Fprintf(b, "# Environment Diff — ETCD Studio\n\n%s\n\n", r.Created.Format("2006-01-02 15:04:05"))
	for i, s := range r.Sides {
		role := "destino"
		if i == 0 {
			role = "origem"
		}
		fmt.Fprintf(b, "- **%s** (%s), %s\n", md(sideTitle(s)), role, r.revision(i))
	}
	fmt.Fprintf(b, "\n| Idênticas | Diferentes | Só na origem | Só no destino | Iguais ignorando campos |\n|---|---|---|---|---|\n| %d | %d | %d | %d | %d |\n\n",
		c.Identical, c.Different, c.OnlySource, c.OnlyTarget, c.Ignored)
	if r.Progress.Truncated {
		b.WriteString("> Linhas além do limite foram contadas, mas não estão no relatório.\n\n")
	}
	b.WriteString("| Chave | Situação |")
	for _, s := range r.Sides {
		b.WriteString(" " + md(s.Name) + " |")
	}
	b.WriteString("\n|---|---|" + strings.Repeat("---|", len(r.Sides)) + "\n")
	return r.each(func(row DiffRow) error {
		st := statusLabel[row.Status]
		if row.Ignored {
			st += " (campos ignorados)"
		}
		fmt.Fprintf(b, "| `%s` | %s |", md(row.Key), st)
		for _, cell := range row.Cells {
			if cell.State == envdiff.CellMissing {
				b.WriteString(" — |")
			} else {
				fmt.Fprintf(b, " %s (rev %d) |", cellLabel[cell.State], cell.ModRevision)
			}
		}
		_, err := b.WriteString("\n")
		return err
	})
}

func (r *diffReport) html() error {
	b := &r.buf
	e := html.EscapeString
	c := r.Progress.Counts
	b.WriteString(`<!DOCTYPE html><html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Environment Diff — ETCD Studio</title><style>
body{font:14px/1.5 system-ui,sans-serif;margin:24px;color:#1b2333;background:#fff}h1{font-size:20px}table{border-collapse:collapse;width:100%;margin:12px 0}
th,td{border:1px solid #d5dae3;padding:4px 8px;text-align:left;vertical-align:top}th{background:#f1f3f7}code{font-family:ui-monospace,monospace;word-break:break-all}
.identical{color:#2f6b3a}.different{color:#9a5b00}.onlySource,.onlyTarget{color:#a8322d}.differs{background:#fff4e0}.missing{background:#fde8e7}.only{background:#e7f0fd}
@media (prefers-color-scheme:dark){body{background:#101624;color:#e3e8f2}th{background:#1b2333}th,td{border-color:#2d3850}.differs{background:#3a2c12}.missing{background:#3d1d1c}.only{background:#16284a}.identical{color:#7fd08c}.different{color:#f0b35a}.onlySource,.onlyTarget{color:#f08a85}}
</style></head><body><h1>Environment Diff — ETCD Studio</h1>`)
	fmt.Fprintf(b, "<p>%s</p><ul>", e(r.Created.Format("2006-01-02 15:04:05")))
	for i, s := range r.Sides {
		role := "destino"
		if i == 0 {
			role = "origem"
		}
		fmt.Fprintf(b, "<li><strong>%s</strong> (%s), %s</li>", e(sideTitle(s)), role, r.revision(i))
	}
	fmt.Fprintf(b, "</ul><table><tr><th>Idênticas</th><th>Diferentes</th><th>Só na origem</th><th>Só no destino</th><th>Iguais ignorando campos</th></tr><tr><td>%d</td><td>%d</td><td>%d</td><td>%d</td><td>%d</td></tr></table>",
		c.Identical, c.Different, c.OnlySource, c.OnlyTarget, c.Ignored)
	if r.Progress.Truncated {
		b.WriteString("<p><em>Linhas além do limite foram contadas, mas não estão no relatório.</em></p>")
	}
	b.WriteString("<table><tr><th>Chave</th><th>Situação</th>")
	for _, s := range r.Sides {
		fmt.Fprintf(b, "<th>%s</th>", e(s.Name))
	}
	b.WriteString("</tr>")
	if err := r.each(func(row DiffRow) error {
		st := statusLabel[row.Status]
		if row.Ignored {
			st += " (campos ignorados)"
		}
		fmt.Fprintf(b, `<tr><td><code>%s</code></td><td class="%s">%s</td>`, e(row.Key), row.Status, e(st))
		for _, cell := range row.Cells {
			if cell.State == envdiff.CellMissing {
				b.WriteString(`<td class="missing">—</td>`)
			} else {
				fmt.Fprintf(b, `<td class="%s">%s · rev %d · %d B</td>`, cell.State, e(cellLabel[cell.State]), cell.ModRevision, cell.Size)
			}
		}
		_, err := b.WriteString("</tr>")
		return err
	}); err != nil {
		return err
	}
	_, err := b.WriteString("</table></body></html>\n")
	return err
}

// ---- sincronização (E10) ------------------------------------------------------

// SyncRequest pede a prévia de sincronizar a origem (lado 0) para um destino.
// Linhas: as marcadas (RelIDs) ou, sem marcação, as que passam no filtro
// (Filter; Status vazio = todas as diferenças).
type SyncRequest struct {
	DiffID  string        `json:"diffId"`
	Target  int           `json:"target"` // índice do lado de destino (≥ 1)
	RelIDs  []string      `json:"relIds"`
	Filter  RowQuery      `json:"filter"`
	Options batch.Options `json:"options"`
}

// PlanSync monta o Change Preview da sincronização unidirecional origem →
// destino. As revisões vistas na comparação entram no plano: chave que mudou
// desde então (em qualquer lado) sai como pulada, e mudança depois da prévia
// vira conflito na aplicação. A prévia é aplicada por BatchService.Apply.
func (s *EnvDiffService) PlanSync(ctx context.Context, req SyncRequest) (Preview, error) {
	d, res, err := s.done(req.DiffID)
	if err != nil {
		return Preview{}, err
	}
	if req.Target < 1 || req.Target >= len(d.sides) {
		return Preview{}, domain.NewError(domain.CodeInvalidArgument, "destino inválido")
	}
	ti := req.Target
	tgt := d.sides[ti]
	if tgt.File != "" {
		return Preview{}, domain.NewError(domain.CodeInvalidArgument, "o destino precisa ser uma conexão (backup não recebe escrita)")
	}
	if tgt.ConnID == d.sides[0].ConnID && (strings.HasPrefix(d.roots[ti], d.roots[0]) || strings.HasPrefix(d.roots[0], d.roots[ti])) {
		// mesma pasta, ou uma dentro da outra: a escrita cairia dentro da origem
		return Preview{}, domain.NewError(domain.CodeInvalidArgument, "origem e destino são a mesma pasta (ou uma está dentro da outra) na mesma conexão")
	}
	dstSess, err := s.batch.writable(tgt.ConnID) // somente leitura bloqueia aqui
	if err != nil {
		return Preview{}, err
	}
	var src explorer.Writer
	srcFile := d.sides[0].File != ""
	if !srcFile {
		sess, err := s.sessions.Session(d.sides[0].ConnID)
		if err != nil {
			return Preview{}, err
		}
		src = sess.KV
	}

	explicit := len(req.RelIDs) > 0
	var rows []*envdiff.Row
	if explicit {
		if len(req.RelIDs) > batch.MaxKeys {
			return Preview{}, domain.NewError(domain.CodeTooManyKeys, "chaves demais para sincronizar de uma vez").WithDetail("max", strconv.Itoa(batch.MaxKeys))
		}
		seen := make(map[string]bool, len(req.RelIDs))
		for _, id := range req.RelIDs {
			rel, err := explorer.FromID(id)
			if err != nil {
				return Preview{}, err
			}
			if seen[rel] {
				continue // marcada duas vezes: uma escrita só
			}
			seen[rel] = true
			i := sort.Search(len(res.Rows), func(i int) bool { return res.Rows[i].Rel >= rel })
			if i < len(res.Rows) && res.Rows[i].Rel == rel {
				rows = append(rows, &res.Rows[i])
			}
		}
	} else {
		q := req.Filter
		if q.Status == "" {
			q.Status = "changes"
		}
		text := strings.ToLower(strings.TrimSpace(q.Text))
		for i := range res.Rows {
			if matchRow(res.Rows[i], q, text) {
				rows = append(rows, &res.Rows[i])
			}
		}
	}

	// Pela comparação já se sabe o tamanho dos valores: recusa antes de ler.
	total := 0
	for _, r := range rows {
		if r.Present(0) {
			total += r.Size(0)
		}
	}
	if total > batch.MaxSyncBytes {
		return Preview{}, domain.NewError(domain.CodeValueTooLarge, "valores demais para sincronizar de uma vez (escolha menos chaves)").WithDetail("max", strconv.Itoa(batch.MaxSyncBytes))
	}

	var file []envdiff.Entry // backup grande: relido uma vez para a prévia
	items := make([]batch.SyncItem, 0, len(rows))
	for _, r := range rows {
		srcHas, dstHas := r.Present(0), r.Present(ti)
		it := batch.SyncItem{Dst: d.roots[ti] + r.Rel, DstRev: r.ModRevision(ti)}
		switch {
		case !srcHas && !dstHas:
			continue // a chave é de outro destino
		case !srcHas:
			if !req.Options.DeleteExtra {
				if !explicit {
					continue // sem "excluir as que sobram", nem aparece
				}
				it.Skip = batch.ReasonKeptExtra
			}
			it.Delete = true
		case dstHas && r.SameBytes(0, ti):
			if !explicit {
				continue
			}
			it.Skip = batch.ReasonUnchanged
		}
		if srcHas {
			it.Src = d.roots[0] + r.Rel
			it.SrcRev = r.ModRevision(0)
			if srcFile && it.Skip == "" {
				v, ok, code := d.fileValueFrom(&file, r.Rel)
				if code != "" {
					return Preview{}, domain.NewError(domain.Code(code), "ler o backup de origem")
				}
				it.Value, it.HasValue = v, ok
			}
		}
		items = append(items, it)
	}
	p, err := batch.PlanSync(ctx, src, dstSess.KV, items)
	if err != nil {
		return Preview{}, wrapRead(err)
	}
	p.Kind = audit.KindSync
	p.Options = batch.Options{DeleteExtra: req.Options.DeleteExtra}
	p.Summary = sideTitle(d.sides[0]) + " → " + sideTitle(tgt)
	return s.batch.store(ctx, tgt.ConnID, p)
}

// fileValueFrom: valor de um lado arquivo para a sincronização. Sem o mapa
// em memória (backup grande), relê o arquivo uma vez e indexa em *cache.
func (d *runningDiff) fileValueFrom(cache *[]envdiff.Entry, rel string) ([]byte, bool, string) {
	if d.files[0] != nil {
		v, ok := d.files[0][rel]
		return v, ok, ""
	}
	if *cache == nil {
		entries, _, err := readDiffFile(d.sides[0].File)
		if err != nil {
			return nil, false, string(domain.CodeOf(err))
		}
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].Key < entries[j].Key })
		*cache = entries
	}
	key := d.roots[0] + rel
	es := *cache
	i := sort.Search(len(es), func(i int) bool { return es[i].Key > key }) - 1 // última repetida vale
	if i >= 0 && es[i].Key == key {
		return es[i].Value, true, ""
	}
	return nil, false, ""
}
