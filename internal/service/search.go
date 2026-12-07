package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/fsutil"
	"etcdstudio/internal/search"
	"etcdstudio/internal/store"
)

// EventSearchUpdate leva resultados parciais e o andamento de uma busca.
const EventSearchUpdate = "search:update"

// SearchUpdate é o andamento de uma conexão numa busca.
type SearchUpdate struct {
	SearchID string          `json:"searchId"`
	ConnID   string          `json:"connId"`
	Results  []search.Result `json:"results"` // só os novos desde o último evento
	Progress search.Progress `json:"progress"`
	State    string          `json:"state"`           // running | done | canceled | error
	Error    string          `json:"error,omitempty"` // código de erro
	Message  string          `json:"message,omitempty"`
}

// SearchRequest inicia uma busca em uma ou mais conexões.
type SearchRequest struct {
	Query   search.Query `json:"query"`
	ConnIDs []string     `json:"connIds"`
	Envs    []string     `json:"envs"` // filtro de ambiente usado (vai para o histórico)
}

// SearchStore guarda histórico e favoritos de pesquisa.
type SearchStore interface {
	Get() (store.Searches, error)
	AddRecent(q store.SavedSearch) (store.Searches, error)
	AddFavorite(q store.SavedSearch) (store.Searches, error)
	Remove(id string) (store.Searches, error)
	ClearRecent() (store.Searches, error)
}

// Buscas guardadas em memória para exportar (as mais antigas saem).
const (
	keepSearches    = 8
	searchEmitEvery = 200 * time.Millisecond
	maxSearchConns  = 20
)

// SearchService busca chaves em várias conexões ao mesmo tempo (cada uma com
// os mesmos tetos), envia resultados conforme chegam e guarda o resultado
// para exportar.
type SearchService struct {
	sessions SessionSource
	saved    SearchStore
	emit     func(SearchUpdate)
	log      *slog.Logger

	mu       sync.Mutex
	seq      int
	searches map[string]*runningSearch
	order    []string
}

type runningSearch struct {
	cancel context.CancelFunc
	mu     sync.Mutex
	order  []string // conexões na ordem pedida (exportação estável)
	conns  map[string]*connResults
	wg     sync.WaitGroup
}

type connResults struct {
	name, env string
	results   []search.Result
	progress  search.Progress
	state     string
}

func NewSearchService(s SessionSource, saved SearchStore, emit func(SearchUpdate), log *slog.Logger) *SearchService {
	return &SearchService{sessions: s, saved: saved, emit: emit, log: log, searches: map[string]*runningSearch{}}
}

// Start valida a busca, dispara uma varredura por conexão e devolve o ID.
// Os resultados chegam pelo evento search:update; o fim de cada conexão
// vem com state done/canceled/error.
func (s *SearchService) Start(ctx context.Context, req SearchRequest) (string, error) {
	if _, err := search.Compile(req.Query); err != nil {
		return "", err
	}
	if len(req.ConnIDs) == 0 {
		return "", domain.NewError(domain.CodeInvalidArgument, "escolha ao menos uma conexão")
	}
	if len(req.ConnIDs) > maxSearchConns {
		return "", domain.NewError(domain.CodeInvalidArgument, "conexões demais numa busca").WithDetail("max", strconv.Itoa(maxSearchConns))
	}
	if _, err := s.saved.AddRecent(store.SavedSearch{Query: req.Query, ConnIDs: req.ConnIDs, Envs: req.Envs}); err != nil {
		s.log.Warn("histórico de pesquisas", "err", err)
	}
	// A busca vive além desta chamada (o Wails cancela o ctx ao retornar).
	rctx, cancel := context.WithCancel(context.Background())
	rs := &runningSearch{cancel: cancel, conns: map[string]*connResults{}}
	s.mu.Lock()
	s.seq++
	id := strconv.Itoa(s.seq)
	s.searches[id] = rs
	s.order = append(s.order, id)
	for len(s.order) > keepSearches { // a mais antiga sai (cancelada se ainda rodar)
		old := s.order[0]
		s.order = s.order[1:]
		if o := s.searches[old]; o != nil {
			o.cancel()
		}
		delete(s.searches, old)
	}
	s.mu.Unlock()

	seen := map[string]bool{}
	for _, connID := range req.ConnIDs {
		if seen[connID] {
			continue
		}
		seen[connID] = true
		cr := &connResults{state: "running"}
		rs.conns[connID] = cr
		rs.order = append(rs.order, connID)
		sess, err := s.sessions.Session(connID)
		if err != nil {
			cr.state = "error"
			s.emit(SearchUpdate{SearchID: id, ConnID: connID, State: "error", Error: string(domain.CodeOf(err)), Message: err.Error()})
			continue
		}
		cr.name, cr.env = sess.Conn.Name, string(sess.Conn.Environment)
		rs.wg.Add(1)
		go s.run(rctx, id, connID, sess, req.Query, rs, cr)
	}
	return id, nil
}

func (s *SearchService) run(ctx context.Context, id, connID string, sess *etcd.Session, q search.Query, rs *runningSearch, cr *connResults) {
	defer rs.wg.Done()
	var pending []search.Result
	last := time.Time{}
	p, err := search.Run(ctx, sess.KV, sep(sess), q, func(found []search.Result, p search.Progress) {
		rs.mu.Lock()
		cr.results = append(cr.results, found...)
		cr.progress = p
		rs.mu.Unlock()
		pending = append(pending, found...)
		// Agrupa: evento quando há resultado novo ou a cada 200 ms (andamento).
		if len(pending) > 0 || time.Since(last) >= searchEmitEvery {
			s.emit(SearchUpdate{SearchID: id, ConnID: connID, Results: nonNil(pending), Progress: p, State: "running"})
			pending, last = nil, time.Now()
		}
	})
	up := SearchUpdate{SearchID: id, ConnID: connID, Results: nonNil(pending), Progress: p, State: "done"}
	switch {
	case ctx.Err() != nil:
		up.State = "canceled"
	case err != nil:
		ce := wrapRead(err)
		up.State, up.Error, up.Message = "error", string(domain.CodeOf(ce)), ce.Error()
	}
	rs.mu.Lock()
	cr.state, cr.progress = up.State, p
	rs.mu.Unlock()
	s.emit(up)
}

// FindResult é o resultado de uma busca rápida.
type FindResult struct {
	Results   []search.Result `json:"results"`
	Truncated bool            `json:"truncated"`
}

// maxFindResults: a busca da árvore mostra poucos resultados (é um filtro, não
// a aba de busca).
const maxFindResults = 200

// Find faz uma busca rápida numa conexão e devolve tudo de uma vez: é o
// filtro do campo da árvore. Não entra no histórico nem fica guardada para
// exportar; cancelar a chamada (o frontend cancela a promessa ao digitar de
// novo) para a varredura.
func (s *SearchService) Find(ctx context.Context, connID string, q search.Query) (FindResult, error) {
	if q.MaxResults <= 0 || q.MaxResults > maxFindResults {
		q.MaxResults = maxFindResults
	}
	if q.MaxScanned <= 0 || q.MaxScanned > search.DefaultMaxScanned {
		q.MaxScanned = search.DefaultMaxScanned
	}
	if _, err := search.Compile(q); err != nil {
		return FindResult{}, err
	}
	sess, err := s.sessions.Session(connID)
	if err != nil {
		return FindResult{}, err
	}
	out := []search.Result{}
	p, err := search.Run(ctx, sess.KV, sep(sess), q, func(found []search.Result, _ search.Progress) {
		out = append(out, found...)
	})
	if err != nil {
		if ctx.Err() != nil {
			return FindResult{}, domain.Wrap(domain.CodeCanceled, "busca cancelada", ctx.Err())
		}
		return FindResult{}, wrapRead(err)
	}
	return FindResult{Results: out, Truncated: p.Truncated}, nil
}

func nonNil(r []search.Result) []search.Result {
	if r == nil {
		return []search.Result{}
	}
	return r
}

// Cancel para uma busca (todas as conexões). O fim chega como state canceled.
func (s *SearchService) Cancel(ctx context.Context, searchID string) {
	s.mu.Lock()
	rs := s.searches[searchID]
	s.mu.Unlock()
	if rs != nil {
		rs.cancel()
	}
}

// Export grava os resultados de uma busca em JSON ou CSV (o frontend escolhe
// o arquivo). Devolve quantas linhas gravou.
func (s *SearchService) Export(ctx context.Context, searchID, path, format string) (int, error) {
	s.mu.Lock()
	rs := s.searches[searchID]
	s.mu.Unlock()
	if rs == nil {
		return 0, domain.NewError(domain.CodeNotFound, "busca não encontrada (refaça a busca)")
	}
	type row struct {
		Connection  string `json:"connection"`
		Environment string `json:"environment"`
		Key         string `json:"key"`
		MatchIn     string `json:"matchIn"`
		Snippet     string `json:"snippet,omitempty"`
		Size        int    `json:"size"`
		ModRevision int64  `json:"modRevision"`
	}
	var rows []row
	rs.mu.Lock()
	for _, id := range rs.order {
		cr := rs.conns[id]
		for _, r := range cr.results {
			rows = append(rows, row{cr.name, cr.env, r.Key, r.MatchIn, r.Snippet, r.Size, r.ModRevision})
		}
	}
	rs.mu.Unlock()
	var b bytes.Buffer
	switch format {
	case "json":
		if rows == nil {
			rows = []row{}
		}
		enc := json.NewEncoder(&b)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rows); err != nil {
			return 0, err
		}
	case "csv":
		w := csv.NewWriter(&b)
		_ = w.Write([]string{"connection", "environment", "key", "match_in", "snippet", "size", "mod_revision"})
		for _, r := range rows {
			_ = w.Write([]string{csvSafe(r.Connection), csvSafe(r.Environment), csvSafe(r.Key), r.MatchIn, csvSafe(r.Snippet), strconv.Itoa(r.Size), strconv.FormatInt(r.ModRevision, 10)})
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return 0, err
		}
	default:
		return 0, domain.NewError(domain.CodeInvalidArgument, "formato de exportação inválido").WithDetail("format", format)
	}
	if err := fsutil.WriteFileAtomic(path, b.Bytes(), 0o600); err != nil {
		return 0, domain.Wrap(domain.CodeInternal, "gravar arquivo", err).WithDetail("file", path)
	}
	return len(rows), nil
}

// csvSafe neutraliza fórmulas ao abrir o CSV numa planilha (chaves e
// valores vêm do cluster: "=cmd|..." viraria fórmula).
func csvSafe(s string) string {
	if s != "" && (s[0] == '=' || s[0] == '+' || s[0] == '-' || s[0] == '@' || s[0] == '\t' || s[0] == '\r') {
		return "'" + s
	}
	return s
}

// Saved devolve histórico e favoritos de pesquisa.
func (s *SearchService) Saved(ctx context.Context) (store.Searches, error) { return s.saved.Get() }

// SaveFavorite guarda uma pesquisa com nome.
func (s *SearchService) SaveFavorite(ctx context.Context, name string, req SearchRequest) (store.Searches, error) {
	if _, err := search.Compile(req.Query); err != nil {
		return store.Searches{}, err
	}
	return s.saved.AddFavorite(store.SavedSearch{Name: name, Query: req.Query, ConnIDs: req.ConnIDs, Envs: req.Envs})
}

// RemoveSaved apaga uma pesquisa do histórico ou dos favoritos.
func (s *SearchService) RemoveSaved(ctx context.Context, id string) (store.Searches, error) {
	return s.saved.Remove(id)
}

// ClearHistory esvazia o histórico de pesquisas.
func (s *SearchService) ClearHistory(ctx context.Context) (store.Searches, error) {
	return s.saved.ClearRecent()
}
