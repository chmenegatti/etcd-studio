package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.etcd.io/etcd/api/v3/version"
	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/admin"
	"etcdstudio/internal/batch"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/etcdctl"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/store"
)

// TerminalService é o terminal integrado (E14): um subconjunto do etcdctl
// interpretado pelo app, sempre na conexão da aba. Nunca executa nada no
// sistema. Leituras vão direto ao etcd; escritas e operações de cluster
// passam pelos mesmos serviços (e confirmações) do resto do app:
//   - put pelo EditService (histórico local, revisão conferida);
//   - del pelo Change Preview do lote (BatchService, no frontend);
//   - membros, compactação, desfragmentação e alarmes pelo AdminService,
//     com o nome digitado e o audit trail.
type TerminalService struct {
	sessions *etcd.Manager
	admin    *AdminService
	edit     *EditService
	store    *store.TerminalStore
	emit     func(TerminalWatchEvent)
	log      *slog.Logger

	mu      sync.Mutex
	watches map[string]*termWatch
}

type termWatch struct {
	connID string
	cancel context.CancelFunc
}

// EventTerminalWatch leva os eventos de um watch do terminal.
const EventTerminalWatch = "terminal:watch"

// TerminalWatchEvent é um lote de eventos de um watch (ou o fim dele).
type TerminalWatchEvent struct {
	ID     string           `json:"id"`
	Events []TermWatchEntry `json:"events"`
	Total  int              `json:"total"`
	Done   bool             `json:"done"`
	// Reason do fim: stopped (pedido), limit (teto de eventos), closed
	// (conexão fechou), error (ErrorCode).
	Reason    string `json:"reason,omitempty"`
	ErrorCode string `json:"errorCode,omitempty"`
}

// TermWatchEntry é um evento do watch.
type TermWatchEntry struct {
	Type        string `json:"type"` // PUT | DELETE
	Key         string `json:"key"`
	Value       string `json:"value"`
	Binary      bool   `json:"binary"`
	Truncated   bool   `json:"truncated"`
	ModRevision int64  `json:"modRevision"`
	PrevValue   string `json:"prevValue,omitempty"`
}

// Limites do watch: o terminal mostra, não grava.
const (
	maxWatchEvents     = 10000
	maxWatches         = 20
	maxWatchValueBytes = 4 << 10
	watchFlushEvery    = 150 * time.Millisecond
)

func NewTerminalService(s *etcd.Manager, a *AdminService, e *EditService, st *store.TerminalStore, emit func(TerminalWatchEvent), log *slog.Logger) *TerminalService {
	if emit == nil {
		emit = func(TerminalWatchEvent) {}
	}
	return &TerminalService{sessions: s, admin: a, edit: e, store: st, emit: emit, log: log, watches: map[string]*termWatch{}}
}

// StopTerminal encerra os watches (app fechando). Função, não método: não
// vira binding.
func StopTerminal(t *TerminalService) {
	t.mu.Lock()
	ws := t.watches
	t.watches = map[string]*termWatch{}
	t.mu.Unlock()
	for _, w := range ws {
		w.cancel()
	}
}

// TermCommand descreve um comando para a ajuda e o autocomplete.
type TermCommand struct {
	etcdctl.Command
	Usage string `json:"usage"`
}

// TermSpec é a tabela de comandos aceitos.
type TermSpec struct {
	Commands    []TermCommand  `json:"commands"`
	GlobalFlags []etcdctl.Flag `json:"globalFlags"`
	Unsupported []string       `json:"unsupported"`
}

// Spec devolve os comandos aceitos (ajuda).
func (t *TerminalService) Spec() TermSpec {
	sp := TermSpec{GlobalFlags: etcdctl.GlobalFlags}
	for _, c := range etcdctl.Commands {
		sp.Commands = append(sp.Commands, TermCommand{Command: c, Usage: c.Usage()})
	}
	for n := range etcdctl.Unsupported {
		sp.Unsupported = append(sp.Unsupported, n)
	}
	slices.Sort(sp.Unsupported)
	return sp
}

// TermCompletion é a resposta do autocomplete. From/To estão em unidades
// UTF-16 (como o JavaScript conta), o trecho que a sugestão substitui.
type TermCompletion struct {
	From    int                  `json:"from"`
	To      int                  `json:"to"`
	Items   []etcdctl.Suggestion `json:"items"`
	Context string               `json:"context"`
	// Command/Usage: comando reconhecido e o uso dele (dica de parâmetros).
	Command  string `json:"command"`
	Usage    string `json:"usage"`
	ArgIndex int    `json:"argIndex"`
	ArgName  string `json:"argName"`
	Flag     string `json:"flag"`
}

// maxSuggestions por resposta.
const maxSuggestions = 200

// Complete sugere a continuação da linha no cursor (UTF-16). Chaves,
// membros e leases vêm do etcd da conexão (se conectada); o resto é fixo.
func (t *TerminalService) Complete(ctx context.Context, connID, line string, cursor int) (TermCompletion, error) {
	bc := etcdctl.UTF16ToByte(line, cursor)
	c := etcdctl.Analyze(line, bc)
	out := TermCompletion{From: etcdctl.ByteToUTF16(line, c.From), To: etcdctl.ByteToUTF16(line, c.To), Context: c.Kind, ArgIndex: c.ArgIndex,
		Items: etcdctl.StaticSuggestions(c)}
	if c.Cmd != nil {
		out.Command, out.Usage = c.Cmd.Name, c.Cmd.Usage()
	}
	if c.Arg != nil {
		out.ArgName = c.Arg.Name
	}
	if c.Flag != nil {
		out.Flag = c.Flag.Name
	}
	if c.Kind != etcdctl.CtxArg {
		return out, nil
	}
	sess := t.sessions.Get(connID)
	if sess == nil {
		return out, nil
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var err error
	switch c.Arg.Kind {
	case etcdctl.ArgKey:
		out.Items, err = t.keySuggestions(cctx, sess, c.Partial)
	case etcdctl.ArgMember:
		out.Items, err = memberSuggestions(cctx, sess, c.Partial)
	case etcdctl.ArgLease:
		out.Items, err = leaseSuggestions(cctx, sess, c.Partial)
	}
	if err != nil {
		// sem permissão ou fora do ar: sem sugestões, sem erro (é só o autocomplete)
		t.log.Debug("terminal: autocomplete", "err", err)
	}
	if out.Items == nil {
		out.Items = []etcdctl.Suggestion{}
	}
	return out, nil
}

// keySuggestions lista os filhos do prefixo já digitado (até o último
// separador) que começam com o resto — pelo skip-scan do explorador.
func (t *TerminalService) keySuggestions(ctx context.Context, sess *etcd.Session, partial string) ([]etcdctl.Suggestion, error) {
	sp := sep(sess)
	parent := partial[:strings.LastIndexByte(partial, sp)+1]
	page, err := explorer.ListChildren(ctx, sess.KV, sp, parent, "", explorer.Options{PageSize: 1000})
	if err != nil {
		return nil, wrapRead(err)
	}
	out := []etcdctl.Suggestion{}
	for _, n := range page.Children {
		if n.IsDir {
			if p, err := explorer.FromID(n.PrefixID); err == nil && strings.HasPrefix(p, partial) {
				out = append(out, etcdctl.Suggestion{Label: p, Insert: etcdctl.Quote(p), Kind: "dir"})
			}
		}
		if n.HasValue {
			if k, err := explorer.FromID(n.ID); err == nil && strings.HasPrefix(k, partial) {
				out = append(out, etcdctl.Suggestion{Label: k, Insert: etcdctl.Quote(k) + " ", Kind: "key"})
			}
		}
		if len(out) >= maxSuggestions {
			break
		}
	}
	return out, nil
}

func memberSuggestions(ctx context.Context, sess *etcd.Session, partial string) ([]etcdctl.Suggestion, error) {
	ms, err := sess.Members(ctx)
	if err != nil {
		return nil, err
	}
	out := []etcdctl.Suggestion{}
	for _, m := range ms {
		if strings.HasPrefix(m.ID, strings.ToLower(partial)) {
			detail := MemberLabel(m)
			if m.IsLearner {
				detail += " · learner"
			}
			out = append(out, etcdctl.Suggestion{Label: m.ID, Insert: m.ID + " ", Kind: "member", Detail: detail})
		}
	}
	return out, nil
}

func leaseSuggestions(ctx context.Context, sess *etcd.Session, partial string) ([]etcdctl.Suggestion, error) {
	ls, err := sess.Leases(ctx)
	if err != nil {
		return nil, err
	}
	out := []etcdctl.Suggestion{}
	for _, l := range ls {
		h := strconv.FormatInt(l, 16)
		if strings.HasPrefix(h, strings.ToLower(partial)) {
			out = append(out, etcdctl.Suggestion{Label: h, Insert: h + " ", Kind: "lease"})
		}
		if len(out) >= maxSuggestions {
			break
		}
	}
	return out, nil
}

// Estados do resultado.
const (
	TermDone         = "done"    // terminou; Output traz a saída
	TermNeedsConfirm = "confirm" // precisa de confirmação; repetir com Confirmed
	TermBatch        = "batch"   // exclusão: o frontend abre o Change Preview
	TermWatch        = "watch"   // watch iniciado; eventos por EventTerminalWatch
)

// TermConfirm é o que o diálogo de confirmação mostra.
type TermConfirm struct {
	// Command: comando a confirmar (put, compaction, member remove…).
	Command string `json:"command"`
	// Expected: texto a digitar (nome da conexão, do membro ou a chave).
	Expected string `json:"expected"`
	Key      string `json:"key,omitempty"`
	Exists   bool   `json:"exists"`
	// ExpectRev: revisão da chave mostrada (put: grava só se continuar nela).
	ExpectRev int64         `json:"expectRev"`
	Impact    *admin.Impact `json:"impact,omitempty"`
	// Targets: o que a operação atinge (endpoints, alarmes, membro).
	Targets []string `json:"targets"`
}

// TermResult é o resultado de Run.
type TermResult struct {
	Status  string          `json:"status"`
	Command string          `json:"command"`
	Class   string          `json:"class"`
	Output  *etcdctl.Output `json:"output,omitempty"`
	Confirm *TermConfirm    `json:"confirm,omitempty"`
	Batch   []batch.Source  `json:"batch,omitempty"`
	WatchID string          `json:"watchId,omitempty"`
	// Key: chave gravada pelo put (o frontend atualiza a árvore).
	Key        string `json:"key,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// TermRunOptions: segunda chamada, depois do diálogo de confirmação.
type TermRunOptions struct {
	Confirmed bool   `json:"confirmed"`
	Confirm   string `json:"confirm"` // texto digitado
	ExpectRev int64  `json:"expectRev"`
	// Targets: os alvos mostrados no diálogo (defrag, alarm disarm). Se
	// mudaram até a execução, a operação é recusada com conflito.
	Targets []string `json:"targets"`
}

// Run interpreta e executa uma linha na conexão connID.
func (t *TerminalService) Run(ctx context.Context, connID, line string, opts TermRunOptions) (TermResult, error) {
	start := time.Now()
	p, err := etcdctl.Parse(line)
	if err != nil {
		return TermResult{}, parseError(err)
	}
	sess, err := t.sessions.Session(connID)
	if err != nil {
		return TermResult{}, err
	}
	if !opts.Confirmed {
		red, redacted := etcdctl.Redact(strings.TrimSpace(line))
		if err := t.store.AddHistory(store.TermHistoryEntry{Line: red, Redacted: redacted, ConnID: connID}); err != nil {
			t.log.Warn("terminal: histórico", "err", err)
		}
	}
	if (p.Cmd.Class == etcdctl.ClassWrite || p.Cmd.Class == etcdctl.ClassAdmin) && sess.Conn.ReadOnly {
		return TermResult{}, etcd.ErrReadOnly()
	}
	res := TermResult{Status: TermDone, Command: p.Cmd.Name, Class: string(p.Cmd.Class)}
	var out etcdctl.Output
	switch p.Cmd.Name {
	case "get":
		out, err = t.get(ctx, sess, p)
	case "put":
		var conf *TermConfirm
		out, conf, err = t.put(ctx, sess, p, opts)
		res.Confirm, res.Key = conf, p.Args[0]
	case "del":
		if len(p.Args) == 1 && p.Bool("prefix") && p.Args[0] == "" {
			return TermResult{}, parseError(&etcdctl.Error{Reason: etcdctl.ErrBadArg, Params: map[string]string{"arg": "KEY", "value": `""`}})
		}
		res.Status, res.Batch = TermBatch, []batch.Source{{ID: explorer.ID(p.Args[0]), IsDir: p.Bool("prefix")}}
		res.DurationMs = time.Since(start).Milliseconds()
		return res, nil
	case "watch":
		id, err := t.watch(sess, p)
		if err != nil {
			return TermResult{}, err
		}
		res.Status, res.WatchID = TermWatch, id
		return res, nil
	case "lease list":
		out, err = leaseList(ctx, sess, p)
	case "lease timetolive":
		out, err = leaseTTL(ctx, sess, p)
	case "member list":
		out, err = memberList(ctx, sess, p)
	case "endpoint status":
		out, err = t.endpointStatus(ctx, sess, p)
	case "endpoint health":
		out, err = t.endpointHealth(ctx, sess, p)
	case "alarm list":
		out, err = alarmList(ctx, sess, p)
	case "version":
		out = versionOut(ctx, sess, p)
	default: // operações de cluster
		var conf *TermConfirm
		out, conf, err = t.adminCmd(ctx, connID, sess, p, opts)
		res.Confirm = conf
	}
	if err != nil {
		return TermResult{}, err
	}
	if res.Confirm != nil {
		res.Status = TermNeedsConfirm
	} else {
		res.Output = &out
	}
	res.DurationMs = time.Since(start).Milliseconds()
	return res, nil
}

// parseError vira erro de domínio com o motivo e os parâmetros (i18n no frontend).
func parseError(err error) error {
	var pe *etcdctl.Error
	if !errors.As(err, &pe) {
		return err
	}
	de := domain.NewError(domain.CodeInvalidArgument, "comando inválido: "+pe.Error()).WithDetail("reason", pe.Reason)
	for k, v := range pe.Params {
		de = de.WithDetail(k, v)
	}
	return de
}

func readCtx(ctx context.Context, sess *etcd.Session) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, sessTimeout(sess))
}

func (t *TerminalService) get(ctx context.Context, sess *etcd.Session, p etcdctl.Parsed) (etcdctl.Output, error) {
	key := p.Args[0]
	var ops []clientv3.OpOption
	n := 0
	if len(p.Args) == 2 {
		ops, n = append(ops, clientv3.WithRange(p.Args[1])), n+1
	}
	if p.Bool("prefix") {
		ops, n = append(ops, clientv3.WithPrefix()), n+1
	}
	if p.Bool("from-key") {
		ops, n = append(ops, clientv3.WithFromKey()), n+1
	}
	if n > 1 {
		return etcdctl.Output{}, parseError(&etcdctl.Error{Reason: etcdctl.ErrFlagConflict, Params: map[string]string{"flags": "RANGE_END, --prefix, --from-key"}})
	}
	if p.Bool("keys-only") {
		ops = append(ops, clientv3.WithKeysOnly())
	}
	if p.Bool("count-only") {
		ops = append(ops, clientv3.WithCountOnly())
	}
	limit, capped := p.Int("limit"), false
	if limit == 0 {
		limit, capped = etcdctl.DefaultLimit, true
	}
	ops = append(ops, clientv3.WithLimit(limit))
	if r := p.Int("rev"); r > 0 {
		ops = append(ops, clientv3.WithRev(r))
	}
	if p.Has("sort-by") || p.Has("sort-order") {
		target := map[string]clientv3.SortTarget{"key": clientv3.SortByKey, "create": clientv3.SortByCreateRevision,
			"modify": clientv3.SortByModRevision, "version": clientv3.SortByVersion, "value": clientv3.SortByValue}[p.Flags["sort-by"]]
		order := map[string]clientv3.SortOrder{"": clientv3.SortAscend, "ascend": clientv3.SortAscend, "descend": clientv3.SortDescend, "none": clientv3.SortNone}[p.Flags["sort-order"]]
		ops = append(ops, clientv3.WithSort(target, order))
	}
	cctx, cancel := readCtx(ctx, sess)
	defer cancel()
	resp, err := sess.KV.Get(cctx, key, ops...)
	if err != nil {
		return etcdctl.Output{}, wrapRead(etcd.Classify(err))
	}
	raw := make([]etcdctl.RawKV, len(resp.Kvs))
	for i, kv := range resp.Kvs {
		raw[i] = etcdctl.RawKV{Key: kv.Key, Value: kv.Value, CreateRevision: kv.CreateRevision, ModRevision: kv.ModRevision, Version: kv.Version, Lease: kv.Lease}
	}
	out := etcdctl.KVOutput(raw, resp.Header.Revision, resp.Count, resp.More, etcdctl.KVOptions{Mode: p.Output,
		KeysOnly: p.Bool("keys-only"), ValuesOnly: p.Bool("print-value-only"), CountOnly: p.Bool("count-only")})
	switch {
	case resp.More && capped:
		out.Notify("default_limit", "limit", strconv.FormatInt(limit, 10), "count", strconv.FormatInt(resp.Count, 10))
	case resp.More:
		out.Notify("more", "shown", strconv.Itoa(len(resp.Kvs)), "count", strconv.FormatInt(resp.Count, 10))
	case len(resp.Kvs) == 0 && !p.Bool("count-only"):
		out.Notify("no_keys")
	}
	return out, nil
}

// put grava pelo EditService (histórico local e Txn com a revisão lida).
// Em PROD pede a chave digitada e grava só se ela continuar na revisão
// mostrada na confirmação.
func (t *TerminalService) put(ctx context.Context, sess *etcd.Session, p etcdctl.Parsed, opts TermRunOptions) (etcdctl.Output, *TermConfirm, error) {
	key, val := p.Args[0], p.Args[1]
	cctx, cancel := readCtx(ctx, sess)
	resp, err := sess.KV.Get(cctx, key)
	cancel()
	if err != nil {
		return etcdctl.Output{}, nil, wrapRead(etcd.Classify(err))
	}
	var cur []byte
	rev := int64(0)
	if len(resp.Kvs) > 0 {
		cur, rev = resp.Kvs[0].Value, resp.Kvs[0].ModRevision
	}
	if sess.Conn.Environment == domain.EnvProd {
		if !opts.Confirmed {
			return etcdctl.Output{}, &TermConfirm{Command: "put", Expected: key, Key: key, Exists: rev > 0, ExpectRev: rev, Targets: []string{key}}, nil
		}
		if opts.Confirm != key {
			return etcdctl.Output{}, nil, domain.NewError(domain.CodeConfirmation, "digite a chave para confirmar").WithDetail("expected", key)
		}
		rev = opts.ExpectRev // a revisão que o usuário viu
	}
	var res explorer.WriteResult
	if rev > 0 {
		res, err = t.edit.Save(ctx, sess.Conn.ID, explorer.ID(key), val, rev)
	} else {
		res, err = t.edit.Create(ctx, sess.Conn.ID, key, val)
	}
	if err != nil {
		return etcdctl.Output{}, nil, err
	}
	if !res.OK {
		return etcdctl.Output{}, nil, domain.NewError(domain.CodeConflict, "a chave mudou desde a confirmação").WithDetail("key", key)
	}
	text := "OK"
	if p.Bool("prev-kv") && cur != nil {
		text += "\n" + key + "\n" + string(cur)
	}
	out := etcdctl.TextOutput(text, p.Output, map[string]any{"header": map[string]any{"revision": res.Revision}, "prev_kv": prevKV(key, cur, p.Bool("prev-kv"))})
	out.Revision = res.Revision
	if rev > 0 {
		out.Notify("updated", "key", key, "rev", strconv.FormatInt(res.ModRevision, 10))
	} else {
		out.Notify("created", "key", key, "rev", strconv.FormatInt(res.ModRevision, 10))
	}
	return out, nil, nil
}

func prevKV(key string, cur []byte, want bool) any {
	if !want || cur == nil {
		return nil
	}
	return map[string]string{"key": key, "value": string(cur)}
}

// watch inicia um watch; os eventos saem em lotes por EventTerminalWatch
// até StopWatch, o teto de eventos ou a conexão fechar.
func (t *TerminalService) watch(sess *etcd.Session, p etcdctl.Parsed) (string, error) {
	var ops []clientv3.OpOption
	n := 0
	if len(p.Args) == 2 {
		ops, n = append(ops, clientv3.WithRange(p.Args[1])), n+1
	}
	if p.Bool("prefix") {
		ops, n = append(ops, clientv3.WithPrefix()), n+1
	}
	if n > 1 {
		return "", parseError(&etcdctl.Error{Reason: etcdctl.ErrFlagConflict, Params: map[string]string{"flags": "RANGE_END, --prefix"}})
	}
	if r := p.Int("rev"); r > 0 {
		ops = append(ops, clientv3.WithRev(r))
	}
	withPrev := p.Bool("prev-kv")
	if withPrev {
		ops = append(ops, clientv3.WithPrevKV())
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	id := hex.EncodeToString(b[:])
	wctx, cancel := context.WithCancel(context.Background())
	t.mu.Lock()
	if len(t.watches) >= maxWatches {
		t.mu.Unlock()
		cancel()
		return "", domain.NewError(domain.CodeInvalidArgument, "watches demais abertos no terminal").
			WithDetail("reason", "too_many_watches").WithDetail("max", strconv.Itoa(maxWatches))
	}
	t.watches[id] = &termWatch{connID: sess.Conn.ID, cancel: cancel}
	t.mu.Unlock()
	ch := sess.Watch(clientv3.WithRequireLeader(wctx), p.Args[0], ops...)
	go t.pumpWatch(wctx, id, sess, ch, withPrev)
	return id, nil
}

func (t *TerminalService) pumpWatch(ctx context.Context, id string, sess *etcd.Session, ch clientv3.WatchChan, withPrev bool) {
	defer func() {
		t.mu.Lock()
		if w := t.watches[id]; w != nil {
			w.cancel()
			delete(t.watches, id)
		}
		t.mu.Unlock()
	}()
	tick := time.NewTicker(watchFlushEvery)
	defer tick.Stop()
	var buf []TermWatchEntry
	total := 0
	flush := func(done bool, reason, code string) {
		if len(buf) == 0 && !done {
			return
		}
		t.emit(TerminalWatchEvent{ID: id, Events: buf, Total: total, Done: done, Reason: reason, ErrorCode: code})
		buf = nil
	}
	for {
		select {
		case <-ctx.Done():
			flush(true, "stopped", "")
			return
		case <-sess.Done():
			flush(true, "closed", "")
			return
		case <-tick.C:
			flush(false, "", "")
		case resp, ok := <-ch:
			if !ok {
				if ctx.Err() != nil {
					flush(true, "stopped", "")
				} else {
					flush(true, "closed", "")
				}
				return
			}
			if err := resp.Err(); err != nil {
				code := string(domain.CodeOf(etcd.Classify(err)))
				if resp.CompactRevision > 0 {
					code = string(domain.CodeCompacted)
				}
				flush(true, "error", code)
				return
			}
			for _, ev := range resp.Events {
				e := TermWatchEntry{Type: ev.Type.String(), ModRevision: ev.Kv.ModRevision}
				e.Key, _ = explorer.Display(string(ev.Kv.Key))
				e.Value, e.Binary, e.Truncated = watchValue(ev.Kv.Value)
				if withPrev && ev.PrevKv != nil {
					e.PrevValue, _, _ = watchValue(ev.PrevKv.Value)
				}
				buf = append(buf, e)
				total++
				if total >= maxWatchEvents {
					flush(true, "limit", "")
					return
				}
			}
		}
	}
}

func watchValue(v []byte) (string, bool, bool) {
	cut := len(v) > maxWatchValueBytes
	if cut {
		v = v[:maxWatchValueBytes]
	}
	o := etcdctl.KVOutput([]etcdctl.RawKV{{Key: []byte("k"), Value: v}}, 0, 1, false, etcdctl.KVOptions{})
	return o.KVs[0].Value, o.KVs[0].Binary, cut
}

// StopWatch encerra um watch do terminal.
func (t *TerminalService) StopWatch(ctx context.Context, id string) {
	t.mu.Lock()
	w := t.watches[id]
	t.mu.Unlock()
	if w != nil {
		w.cancel()
	}
}

func leaseList(ctx context.Context, sess *etcd.Session, p etcdctl.Parsed) (etcdctl.Output, error) {
	cctx, cancel := readCtx(ctx, sess)
	defer cancel()
	ls, err := sess.Leases(cctx)
	if err != nil {
		return etcdctl.Output{}, wrapRead(etcd.Classify(err))
	}
	tb := &etcdctl.Table{Columns: []string{"ID"}}
	ids := make([]string, len(ls))
	for i, l := range ls {
		ids[i] = strconv.FormatInt(l, 16)
		tb.Rows = append(tb.Rows, []string{ids[i]})
	}
	out := etcdctl.TableOutput(tb, p.Output, map[string]any{"leases": ids})
	if p.Output == "" || p.Output == etcdctl.OutSimple {
		out.Text = strings.TrimSpace(fmt.Sprintf("found %d leases\n%s", len(ls), strings.Join(ids, "\n")))
	}
	if len(ls) == 0 {
		out.Notify("no_leases")
	}
	return out, nil
}

func leaseTTL(ctx context.Context, sess *etcd.Session, p etcdctl.Parsed) (etcdctl.Output, error) {
	id, _ := strconv.ParseInt(p.Args[0], 16, 64)
	cctx, cancel := readCtx(ctx, sess)
	defer cancel()
	li, err := sess.LeaseTimeToLive(cctx, id, p.Bool("keys"))
	if err != nil {
		return etcdctl.Output{}, wrapRead(etcd.Classify(err))
	}
	h := strconv.FormatInt(id, 16)
	var text string
	switch {
	case li.TTL < 0:
		text = "lease " + h + " already expired"
	case p.Bool("keys"):
		text = fmt.Sprintf("lease %s granted with TTL(%ds), remaining(%ds), attached keys(%v)", h, li.GrantedTTL, li.TTL, li.Keys)
	default:
		text = fmt.Sprintf("lease %s granted with TTL(%ds), remaining(%ds)", h, li.GrantedTTL, li.TTL)
	}
	return etcdctl.TextOutput(text, p.Output, li), nil
}

func memberList(ctx context.Context, sess *etcd.Session, p etcdctl.Parsed) (etcdctl.Output, error) {
	cctx, cancel := readCtx(ctx, sess)
	defer cancel()
	ms, err := sess.Members(cctx)
	if err != nil {
		return etcdctl.Output{}, wrapRead(etcd.Classify(err))
	}
	tb := &etcdctl.Table{Columns: []string{"ID", "STATUS", "NAME", "PEER ADDRS", "CLIENT ADDRS", "IS LEARNER"}}
	for _, m := range ms {
		status := "started"
		if m.Name == "" {
			status = "unstarted"
		}
		tb.Rows = append(tb.Rows, []string{m.ID, status, m.Name, strings.Join(m.PeerURLs, ","), strings.Join(m.ClientURLs, ","), strconv.FormatBool(m.IsLearner)})
	}
	return etcdctl.TableOutput(tb, p.Output, map[string]any{"members": ms}), nil
}

// statuses: os endpoints da conexão ou, com --cluster, os membros — pela
// mesma regra da Administração (membro fora dos hosts da conexão não é
// discado: aparece como "não visível").
func (t *TerminalService) statuses(ctx context.Context, sess *etcd.Session, cluster bool, out *etcdctl.Output) ([]etcd.EndpointStatus, error) {
	if !cluster {
		return sess.EndpointStatuses(ctx), nil
	}
	sn, err := t.admin.snapshot(ctx, sess)
	if err != nil {
		return nil, err
	}
	if sn.membersErr != nil {
		return nil, wrapRead(etcd.Classify(sn.membersErr))
	}
	var eps []etcd.EndpointStatus
	for _, m := range sn.members {
		switch {
		case m.Status != nil:
			eps = append(eps, *m.Status)
		case len(m.ClientURLs) > 0:
			eps = append(eps, etcd.EndpointStatus{Endpoint: m.ClientURLs[0], MemberID: m.ID, ErrorCode: m.Reach})
			out.Notify("member_"+m.Reach, "member", MemberLabel(m.MemberInfo))
		}
	}
	return eps, nil
}

func (t *TerminalService) endpointStatus(ctx context.Context, sess *etcd.Session, p etcdctl.Parsed) (etcdctl.Output, error) {
	var out etcdctl.Output
	eps, err := t.statuses(ctx, sess, p.Bool("cluster"), &out)
	if err != nil {
		return out, err
	}
	notices := out.Notices
	tb := &etcdctl.Table{Columns: []string{"ENDPOINT", "ID", "VERSION", "STORAGE VERSION", "DB SIZE", "IN USE", "IS LEADER", "IS LEARNER", "RAFT TERM", "RAFT INDEX", "RAFT APPLIED INDEX", "ERRORS"}}
	for _, e := range eps {
		if !e.OK {
			tb.Rows = append(tb.Rows, []string{e.Endpoint, e.MemberID, "", "", "", "", "", "", "", "", "", e.ErrorCode})
			continue
		}
		tb.Rows = append(tb.Rows, []string{e.Endpoint, e.MemberID, e.Version, e.StorageVersion, siBytes(e.DBSize), siBytes(e.DBSizeInUse),
			strconv.FormatBool(e.IsLeader), strconv.FormatBool(e.IsLearner), strconv.FormatUint(e.RaftTerm, 10),
			strconv.FormatUint(e.RaftIndex, 10), strconv.FormatUint(e.RaftAppliedIndex, 10), strings.Join(e.Errors, ", ")})
	}
	out = etcdctl.TableOutput(tb, p.Output, eps)
	out.Notices = append(notices, out.Notices...)
	for _, e := range eps {
		if !e.OK && e.ErrorCode != ReachNotVisible && e.ErrorCode != ReachNotStarted {
			out.Notify("endpoint_failed", "endpoint", e.Endpoint, "code", e.ErrorCode)
		}
	}
	return out, nil
}

func (t *TerminalService) endpointHealth(ctx context.Context, sess *etcd.Session, p etcdctl.Parsed) (etcdctl.Output, error) {
	var out etcdctl.Output
	eps, err := t.statuses(ctx, sess, p.Bool("cluster"), &out)
	if err != nil {
		return out, err
	}
	notices := out.Notices
	var reach []etcd.EndpointStatus
	for _, e := range eps {
		if e.ErrorCode != ReachNotVisible && e.ErrorCode != ReachNotStarted {
			reach = append(reach, e)
		}
	}
	hs := t.admin.health(ctx, sess, reach)
	tb := &etcdctl.Table{Columns: []string{"ENDPOINT", "HEALTH", "TOOK", "ERROR"}}
	var lines []string
	for _, h := range hs {
		took := fmt.Sprintf("%dms", h.LatencyMs)
		tb.Rows = append(tb.Rows, []string{h.Endpoint, strconv.FormatBool(h.Healthy), took, h.Reason})
		if h.Healthy {
			lines = append(lines, fmt.Sprintf("%s is healthy: successfully committed proposal: took = %s", h.Endpoint, took))
		} else {
			lines = append(lines, fmt.Sprintf("%s is unhealthy: failed to commit proposal: %s", h.Endpoint, h.Reason))
		}
	}
	out = etcdctl.TableOutput(tb, p.Output, hs)
	if p.Output == "" || p.Output == etcdctl.OutSimple {
		out.Text = strings.Join(lines, "\n")
	}
	out.Notices = append(notices, out.Notices...)
	return out, nil
}

func alarmList(ctx context.Context, sess *etcd.Session, p etcdctl.Parsed) (etcdctl.Output, error) {
	cctx, cancel := readCtx(ctx, sess)
	defer cancel()
	as, err := sess.Alarms(cctx)
	if err != nil {
		return etcdctl.Output{}, wrapRead(etcd.Classify(err))
	}
	tb := &etcdctl.Table{Columns: []string{"MEMBER", "ALARM"}}
	var lines []string
	for _, a := range as {
		tb.Rows = append(tb.Rows, []string{a.MemberID, a.Type})
		lines = append(lines, "memberID:"+a.MemberID+" alarm:"+a.Type)
	}
	out := etcdctl.TableOutput(tb, p.Output, map[string]any{"alarms": as})
	if p.Output == "" || p.Output == etcdctl.OutSimple {
		out.Text = strings.Join(lines, "\n")
	}
	if len(as) == 0 {
		out.Notify("no_alarms")
	}
	return out, nil
}

func versionOut(ctx context.Context, sess *etcd.Session, p etcdctl.Parsed) etcdctl.Output {
	server := ""
	for _, e := range sess.EndpointStatuses(ctx) {
		if e.OK {
			server = e.Version
			break
		}
	}
	text := "client: " + version.Version + "\nAPI version: " + version.APIVersion
	if server != "" {
		text += "\nserver: " + server
	}
	return etcdctl.TextOutput(text, p.Output, map[string]string{"client": version.Version, "api": version.APIVersion, "server": server})
}

// adminCmd: operações de cluster pelo AdminService. A primeira chamada
// devolve o que confirmar (com o impacto no quorum, para membros); a
// segunda executa — o AdminService confere o texto digitado e grava o
// audit trail, como na aba Administração.
func (t *TerminalService) adminCmd(ctx context.Context, connID string, sess *etcd.Session, p etcdctl.Parsed, opts TermRunOptions) (etcdctl.Output, *TermConfirm, error) {
	name := sess.Conn.Name
	conf := &TermConfirm{Command: p.Cmd.Name, Expected: name, Targets: []string{}}
	switch p.Cmd.Name {
	case "compaction":
		rev := p.Args[0]
		if !opts.Confirmed {
			conf.Targets = []string{"rev " + rev}
			return etcdctl.Output{}, conf, nil
		}
		r, _ := strconv.ParseInt(rev, 10, 64)
		res, err := t.admin.Compact(ctx, connID, r, p.Bool("physical"), opts.Confirm)
		if err != nil {
			return etcdctl.Output{}, nil, err
		}
		out := etcdctl.TextOutput("compacted revision "+rev, p.Output, res)
		if res.PhysicalPending {
			out.Notify("physical_pending")
		}
		return out, nil, nil
	case "defrag":
		var eps []string
		if p.Bool("cluster") {
			var o etcdctl.Output
			sts, err := t.statuses(ctx, sess, true, &o)
			if err != nil {
				return etcdctl.Output{}, nil, err
			}
			for _, s := range sts {
				if s.OK {
					eps = append(eps, s.Endpoint)
				}
			}
		} else {
			eps = sess.Endpoints()
		}
		if !opts.Confirmed {
			conf.Targets = eps
			return etcdctl.Output{}, conf, nil
		}
		if err := sameTargets(eps, opts.Targets); err != nil {
			return etcdctl.Output{}, nil, err
		}
		rs, err := t.admin.Defragment(ctx, connID, eps, opts.Confirm)
		if err != nil {
			return etcdctl.Output{}, nil, err
		}
		tb := &etcdctl.Table{Columns: []string{"ENDPOINT", "RESULT", "BEFORE", "AFTER", "TOOK"}}
		var lines []string
		for _, r := range rs {
			res := "ok"
			if !r.OK {
				res = firstNonEmpty(r.ErrorCode, "skipped")
			}
			tb.Rows = append(tb.Rows, []string{r.Endpoint, res, siBytes(r.Before), siBytes(r.After), fmt.Sprintf("%dms", r.DurationMs)})
			if r.OK {
				lines = append(lines, "Finished defragmenting etcd member["+r.Endpoint+"]")
			} else {
				lines = append(lines, "Failed to defragment etcd member["+r.Endpoint+"] ("+res+")")
			}
		}
		out := etcdctl.TableOutput(tb, p.Output, rs)
		if p.Output == "" || p.Output == etcdctl.OutSimple {
			out.Text = strings.Join(lines, "\n")
		}
		return out, nil, nil
	case "alarm disarm":
		cctx, cancel := readCtx(ctx, sess)
		as, err := sess.Alarms(cctx)
		cancel()
		if err != nil {
			return etcdctl.Output{}, nil, wrapRead(etcd.Classify(err))
		}
		if len(as) == 0 {
			out := etcdctl.TextOutput("", p.Output, map[string]any{"alarms": as})
			out.Notify("no_alarms")
			return out, nil, nil
		}
		for _, a := range as {
			conf.Targets = append(conf.Targets, a.Type+" @ "+a.MemberID)
		}
		if !opts.Confirmed {
			return etcdctl.Output{}, conf, nil
		}
		if err := sameTargets(conf.Targets, opts.Targets); err != nil {
			return etcdctl.Output{}, nil, err
		}
		var lines []string
		for _, a := range as {
			if err := t.admin.DisarmAlarm(ctx, connID, a.MemberID, a.Type, opts.Confirm); err != nil {
				return etcdctl.Output{}, nil, err
			}
			lines = append(lines, "memberID:"+a.MemberID+" alarm:"+a.Type)
		}
		return etcdctl.TextOutput(strings.Join(lines, "\n"), p.Output, map[string]any{"disarmed": as}), nil, nil
	case "member add":
		urls := splitURLs(p.Flags["peer-urls"])
		if len(urls) == 0 {
			return etcdctl.Output{}, nil, parseError(&etcdctl.Error{Reason: etcdctl.ErrFlagValue, Params: map[string]string{"flag": "--peer-urls", "value": ""}})
		}
		learner := p.Bool("learner")
		if !opts.Confirmed {
			im, err := t.admin.MemberImpact(ctx, connID, "", learner)
			if err != nil {
				return etcdctl.Output{}, nil, err
			}
			conf.Impact, conf.Targets = &im, append([]string{p.Args[0]}, urls...)
			return etcdctl.Output{}, conf, nil
		}
		res, err := t.admin.AddMember(ctx, connID, p.Args[0], urls, learner, opts.Confirm)
		if err != nil {
			return etcdctl.Output{}, nil, err
		}
		kind := "Member"
		if learner {
			kind = "Learner"
		}
		return etcdctl.TextOutput(fmt.Sprintf("%s %s added to cluster\n\n%s", kind, res.Member.ID, res.Env), p.Output, res), nil, nil
	}
	// membro existente: remove, update, promote
	m, err := findMember(ctx, sess, p.Args[0])
	if err != nil {
		return etcdctl.Output{}, nil, err
	}
	conf.Targets = []string{MemberLabel(m) + " (" + m.ID + ")"}
	switch p.Cmd.Name {
	case "member remove":
		if !opts.Confirmed {
			im, err := t.admin.MemberImpact(ctx, connID, m.ID, m.IsLearner)
			if err != nil {
				return etcdctl.Output{}, nil, err
			}
			conf.Impact, conf.Expected = &im, MemberLabel(m)
			return etcdctl.Output{}, conf, nil
		}
		if _, err := t.admin.RemoveMember(ctx, connID, m.ID, opts.Confirm); err != nil {
			return etcdctl.Output{}, nil, err
		}
		return etcdctl.TextOutput("Member "+m.ID+" removed from cluster", p.Output, map[string]string{"removed": m.ID}), nil, nil
	case "member update":
		urls := splitURLs(p.Flags["peer-urls"])
		if len(urls) == 0 {
			return etcdctl.Output{}, nil, parseError(&etcdctl.Error{Reason: etcdctl.ErrFlagValue, Params: map[string]string{"flag": "--peer-urls", "value": ""}})
		}
		if !opts.Confirmed {
			conf.Targets = append(conf.Targets, urls...)
			return etcdctl.Output{}, conf, nil
		}
		if err := t.admin.UpdateMember(ctx, connID, m.ID, urls, opts.Confirm); err != nil {
			return etcdctl.Output{}, nil, err
		}
		return etcdctl.TextOutput("Member "+m.ID+" updated", p.Output, map[string]any{"updated": m.ID, "peerUrls": urls}), nil, nil
	case "member promote":
		if !opts.Confirmed {
			return etcdctl.Output{}, conf, nil
		}
		if err := t.admin.PromoteMember(ctx, connID, m.ID, opts.Confirm); err != nil {
			return etcdctl.Output{}, nil, err
		}
		return etcdctl.TextOutput("Member "+m.ID+" promoted", p.Output, map[string]string{"promoted": m.ID}), nil, nil
	}
	return etcdctl.Output{}, nil, domain.NewError(domain.CodeUnsupported, "comando sem implementação").WithDetail("command", p.Cmd.Name)
}

// sameTargets confere que os alvos de agora são os que o diálogo mostrou
// (um alarme novo ou membro trocado entre a confirmação e a execução não
// entra sem ser visto).
func sameTargets(now, shown []string) error {
	a, b := slices.Clone(now), slices.Clone(shown)
	slices.Sort(a)
	slices.Sort(b)
	if !slices.Equal(a, b) {
		return domain.NewError(domain.CodeConflict, "os alvos mudaram desde a confirmação; confirme de novo").WithDetail("reason", "targets_changed")
	}
	return nil
}

func findMember(ctx context.Context, sess *etcd.Session, id string) (etcd.MemberInfo, error) {
	want, err := etcd.ParseID(id)
	if err != nil {
		return etcd.MemberInfo{}, err
	}
	cctx, cancel := readCtx(ctx, sess)
	defer cancel()
	ms, err := sess.Members(cctx)
	if err != nil {
		return etcd.MemberInfo{}, wrapRead(etcd.Classify(err))
	}
	for _, m := range ms {
		if got, err := etcd.ParseID(m.ID); err == nil && got == want {
			return m, nil
		}
	}
	return etcd.MemberInfo{}, domain.NewError(domain.CodeNotFound, "membro não encontrado").WithDetail("id", id)
}

func splitURLs(s string) []string {
	var out []string
	for _, u := range strings.Split(s, ",") {
		if u = strings.TrimSpace(u); u != "" {
			out = append(out, u)
		}
	}
	return out
}

// siBytes formata como o etcdctl (unidades SI: kB, MB…).
func siBytes(n int64) string {
	if n < 1000 {
		return strconv.FormatInt(n, 10) + " B"
	}
	units := []string{"kB", "MB", "GB", "TB"}
	v := float64(n)
	u := -1
	for v >= 1000 && u < len(units)-1 {
		v /= 1000
		u++
	}
	if v < 10 {
		return strconv.FormatFloat(v, 'f', 1, 64) + " " + units[u]
	}
	return strconv.FormatFloat(v, 'f', 0, 64) + " " + units[u]
}

// History devolve o histórico do terminal (mais antigo primeiro).
func (t *TerminalService) History(ctx context.Context) ([]store.TermHistoryEntry, error) {
	h, err := t.store.History()
	if err != nil {
		return nil, domain.Wrap(domain.CodeInternal, "ler histórico do terminal", err)
	}
	return h, nil
}

// ClearHistory apaga o histórico do terminal.
func (t *TerminalService) ClearHistory(ctx context.Context) error {
	if err := t.store.ClearHistory(); err != nil {
		return domain.Wrap(domain.CodeInternal, "limpar histórico do terminal", err)
	}
	return nil
}

// Favorites devolve os comandos favoritos.
func (t *TerminalService) Favorites(ctx context.Context) ([]store.TermFavorite, error) {
	f, err := t.store.Favorites()
	if err != nil {
		return nil, domain.Wrap(domain.CodeInternal, "ler favoritos do terminal", err)
	}
	return f, nil
}

// SaveFavorite cria (ID vazio) ou edita um favorito.
func (t *TerminalService) SaveFavorite(ctx context.Context, f store.TermFavorite) ([]store.TermFavorite, error) {
	if _, err := etcdctl.Parse(f.Line); err != nil {
		return nil, parseError(err)
	}
	return t.store.SaveFavorite(f)
}

// DeleteFavorite remove um favorito.
func (t *TerminalService) DeleteFavorite(ctx context.Context, id string) ([]store.TermFavorite, error) {
	return t.store.DeleteFavorite(id)
}
