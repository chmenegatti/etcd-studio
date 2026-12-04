package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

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
	diffEmitEvery = 200 * time.Millisecond
)

// EnvDiffService compara pastas entre ambientes (somente leitura).
type EnvDiffService struct {
	sessions SessionSource
	ignores  IgnoreStore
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
	files   []map[string][]byte // arquivo: chave relativa → valor (nil em conexão)
	matcher *envdiff.Matcher

	mu       sync.Mutex
	state    string
	progress envdiff.Progress
	result   *envdiff.Result
	errCode  string
	errMsg   string
}

func NewEnvDiffService(s SessionSource, ig IgnoreStore, emit func(DiffUpdate), log *slog.Logger) *EnvDiffService {
	return &EnvDiffService{sessions: s, ignores: ig, emit: emit, log: log, now: time.Now, diffs: map[string]*runningDiff{}}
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
			values = map[string][]byte{}
			for _, e := range entries {
				if strings.HasPrefix(e.Key, root) {
					values[strings.TrimPrefix(e.Key, root)] = e.Value
				}
			}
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
	s.order = append(s.order, id)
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
	up := DiffUpdate{DiffID: id, State: "done", Progress: res.Progress}
	switch {
	case ctx.Err() != nil:
		up.State = "canceled"
	case err != nil:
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
		if r.Status == envdiff.StatusIdentical {
			return false
		}
	default:
		if r.Status != q.Status {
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
	page := RowPage{Rows: []DiffRow{}}
	for _, r := range res.Rows {
		if !matchRow(r, q, text) {
			continue
		}
		if page.Total >= q.Offset && len(page.Rows) < q.Limit {
			page.Rows = append(page.Rows, d.rowOut(r))
		}
		page.Total++
	}
	return page, nil
}

func (d *runningDiff) rowOut(r envdiff.Row) DiffRow {
	disp, _ := explorer.Display(r.Rel)
	out := DiffRow{Key: disp, RelID: explorer.ID(r.Rel), Status: r.Status, Ignored: r.Ignored, Cells: make([]DiffCell, len(r.Cells))}
	for i, c := range r.Cells {
		out.Cells[i] = DiffCell{Cell: c}
		if d.files[i] == nil && c.State != envdiff.CellMissing {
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
	for i := range res.Rows {
		if res.Rows[i].Rel == rel {
			row = &res.Rows[i]
			break
		}
	}
	raws := make([][]byte, len(d.sides))
	vals := make([]SideValue, len(d.sides))
	for i, side := range d.sides {
		var v []byte
		var present bool
		if d.files[i] != nil {
			v, present = d.files[i][rel]
		} else {
			v, vals[i].ModRevision, present, vals[i].Error = s.readKey(ctx, side.ConnID, d.roots[i]+rel)
		}
		if row != nil {
			c := row.Cells[i]
			was := c.State != envdiff.CellMissing
			vals[i].Changed = was != present || (d.files[i] == nil && present && c.ModRevision != vals[i].ModRevision)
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

func structural(raws [][]byte, pats [][]string) []envdiff.Structural {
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
// relatório: só chaves, situação, revisões, tamanhos e hashes.
func (s *EnvDiffService) Export(ctx context.Context, diffID, path, kind string, onlyChanges bool) (int, error) {
	d, res, err := s.done(diffID)
	if err != nil {
		return 0, err
	}
	q := RowQuery{}
	if onlyChanges {
		q.Status = "changes"
	}
	var rows []DiffRow
	for _, r := range res.Rows {
		if matchRow(r, q, "") {
			rows = append(rows, d.rowOut(r))
		}
	}
	var b bytes.Buffer
	rep := diffReport{Created: d.created, Sides: d.sides, Progress: res.Progress, Rows: rows}
	switch kind {
	case "json":
		err = rep.json(&b)
	case "csv":
		err = rep.csv(&b)
	case "md":
		rep.markdown(&b)
	case "html":
		rep.html(&b)
	default:
		return 0, domain.NewError(domain.CodeInvalidArgument, "formato de relatório inválido").WithDetail("format", kind)
	}
	if err != nil {
		return 0, err
	}
	if err := fsutil.WriteFileAtomic(path, b.Bytes(), 0o600); err != nil {
		return 0, domain.Wrap(domain.CodeInternal, "gravar relatório", err).WithDetail("file", path)
	}
	return len(rows), nil
}

type diffReport struct {
	Created  time.Time
	Sides    []DiffSideInfo
	Progress envdiff.Progress
	Rows     []DiffRow
}

func (r diffReport) json(b *bytes.Buffer) error {
	type side struct {
		Name        string `json:"name"`
		Environment string `json:"environment"`
		Prefix      string `json:"prefix"`
		File        string `json:"file,omitempty"`
		Revision    int64  `json:"revision"`
	}
	out := struct {
		Format    string         `json:"format"`
		CreatedAt string         `json:"createdAt"`
		Sides     []side         `json:"sides"`
		Counts    envdiff.Counts `json:"counts"`
		Truncated bool           `json:"truncated"`
		Rows      []DiffRow      `json:"rows"`
	}{Format: "etcd-studio/env-diff", CreatedAt: r.Created.Format(time.RFC3339), Counts: r.Progress.Counts, Truncated: r.Progress.Truncated, Rows: r.Rows}
	if out.Rows == nil {
		out.Rows = []DiffRow{}
	}
	for i, s := range r.Sides {
		out.Sides = append(out.Sides, side{s.Name, s.Environment, s.Prefix, s.File, r.Progress.Revisions[i]})
	}
	enc := json.NewEncoder(b)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func (r diffReport) csv(b *bytes.Buffer) error {
	w := csv.NewWriter(b)
	head := []string{"key", "status", "ignored_fields_only"}
	for _, s := range r.Sides {
		n := csvSafe(s.Name)
		head = append(head, n+" state", n+" mod_revision", n+" size", n+" sha256_prefix")
	}
	_ = w.Write(head)
	for _, row := range r.Rows {
		rec := []string{csvSafe(row.Key), row.Status, strconv.FormatBool(row.Ignored)}
		for _, c := range row.Cells {
			rec = append(rec, c.State, strconv.FormatInt(c.ModRevision, 10), strconv.Itoa(c.Size), c.Hash)
		}
		_ = w.Write(rec)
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

func (r diffReport) markdown(b *bytes.Buffer) {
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
		fmt.Fprintf(b, "- **%s** (%s), revisão %d\n", md(sideTitle(s)), role, r.Progress.Revisions[i])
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
	for _, row := range r.Rows {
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
		b.WriteString("\n")
	}
}

func (r diffReport) html(b *bytes.Buffer) {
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
		fmt.Fprintf(b, "<li><strong>%s</strong> (%s), revisão %d</li>", e(sideTitle(s)), role, r.Progress.Revisions[i])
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
	for _, row := range r.Rows {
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
		b.WriteString("</tr>")
	}
	b.WriteString("</table></body></html>\n")
}
