package service

import (
	"context"
	"log/slog"
	"sync"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/store"
)

// EventKeysChanged avisa o frontend de chaves alteradas fora do app
// (atualização automática da árvore e do visualizador).
const EventKeysChanged = "keys:changed"

// KeysChanged agrupa as mudanças de um intervalo curto. Overflow: mudanças
// demais para listar — o frontend recarrega tudo o que tem aberto.
type KeysChanged struct {
	ConnID   string   `json:"connId"`
	Keys     []string `json:"keys"` // IDs (explorer.ID)
	Overflow bool     `json:"overflow"`
	// Error: a atualização automática parou (código de erro, ex.
	// permission_denied quando o usuário não pode observar o keyspace).
	Error string `json:"error,omitempty"`
}

// SessionSource dá acesso às sessões abertas.
type SessionSource interface {
	Session(id string) (*etcd.Session, error)
}

// KeyPrefs é o armazenamento de favoritos e fixadas.
type KeyPrefs interface {
	Get(connID string) (store.KeyPrefs, error)
	Toggle(connID, kind string, b store.Bookmark) (store.KeyPrefs, error)
}

// KeysService navega e lê chaves (somente leitura nesta etapa).
type KeysService struct {
	sessions SessionSource
	prefs    KeyPrefs
	emit     func(KeysChanged)
	log      *slog.Logger

	// Agrupamento dos eventos do watch.
	flushEvery time.Duration
	maxKeys    int

	mu       sync.Mutex
	watchers map[string]*watcher
}

type watcher struct {
	session *etcd.Session
	cancel  context.CancelFunc
}

func NewKeysService(s SessionSource, p KeyPrefs, emit func(KeysChanged), log *slog.Logger) *KeysService {
	return &KeysService{sessions: s, prefs: p, emit: emit, log: log, flushEvery: 250 * time.Millisecond, maxKeys: 500, watchers: map[string]*watcher{}}
}

func (s *KeysService) session(connID string) (*etcd.Session, error) {
	return s.sessions.Session(connID)
}

func sep(sess *etcd.Session) byte {
	if sess.Conn.Separator == "" {
		return '/'
	}
	return sess.Conn.Separator[0]
}

// ListChildren devolve uma página de filhos imediatos do prefixo.
func (s *KeysService) ListChildren(ctx context.Context, connID, prefixID, cursor string) (explorer.Page, error) {
	sess, err := s.session(connID)
	if err != nil {
		return explorer.Page{}, err
	}
	prefix, err := explorer.FromID(prefixID)
	if err != nil {
		return explorer.Page{}, err
	}
	p, err := explorer.ListChildren(ctx, sess.KV, sep(sess), prefix, cursor, explorer.Options{})
	if err != nil {
		return p, wrapRead(err)
	}
	return p, nil
}

// GetKey lê uma chave para o visualizador.
func (s *KeysService) GetKey(ctx context.Context, connID, keyID string) (explorer.KeyValue, error) {
	sess, err := s.session(connID)
	if err != nil {
		return explorer.KeyValue{}, err
	}
	key, err := explorer.FromID(keyID)
	if err != nil {
		return explorer.KeyValue{}, err
	}
	kv, err := explorer.GetKey(ctx, sess.KV, key, sess.LeaseTTL)
	if err != nil {
		return kv, wrapRead(err)
	}
	return kv, nil
}

// ResolvePath diz se um caminho digitado é chave, pasta ou os dois.
func (s *KeysService) ResolvePath(ctx context.Context, connID, path string) (explorer.PathInfo, error) {
	sess, err := s.session(connID)
	if err != nil {
		return explorer.PathInfo{}, err
	}
	info, err := explorer.ResolvePath(ctx, sess.KV, sep(sess), path)
	if err != nil {
		return info, wrapRead(err)
	}
	return info, nil
}

// KeyPrefs devolve favoritos e fixadas da conexão.
func (s *KeysService) KeyPrefs(ctx context.Context, connID string) (store.KeyPrefs, error) {
	p, err := s.prefs.Get(connID)
	if err != nil {
		return p, domain.Wrap(domain.CodeInternal, "ler marcações", err)
	}
	return p, nil
}

// ToggleBookmark liga/desliga favorito ("favorite") ou fixada ("pinned").
func (s *KeysService) ToggleBookmark(ctx context.Context, connID, kind string, b store.Bookmark) (store.KeyPrefs, error) {
	return s.prefs.Toggle(connID, kind, b)
}

// SetAutoRefresh liga/desliga o watch que alimenta a atualização automática.
func (s *KeysService) SetAutoRefresh(ctx context.Context, connID string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.watchers[connID]
	if !enabled {
		if cur != nil {
			cur.cancel()
			delete(s.watchers, connID)
		}
		return nil
	}
	sess, err := s.session(connID)
	if err != nil {
		return err
	}
	if cur != nil && cur.session == sess {
		return nil // já observando esta sessão
	}
	if cur != nil {
		cur.cancel()
	}
	wctx, cancel := context.WithCancel(context.Background())
	w := &watcher{session: sess, cancel: cancel}
	s.watchers[connID] = w
	go s.watch(wctx, connID, w)
	return nil
}

// watch observa o keyspace inteiro e emite as mudanças agrupadas. Um único
// watch por sessão: a árvore sempre mostra a raiz, e qualquer prefixo
// observado cobriria os descendentes de qualquer jeito.
func (s *KeysService) watch(ctx context.Context, connID string, w *watcher) {
	defer func() {
		s.mu.Lock()
		if s.watchers[connID] == w {
			delete(s.watchers, connID)
		}
		s.mu.Unlock()
	}()
	var rev int64
	pending := map[string]struct{}{}
	overflow := false
	backoff := time.Second
	lastErr := ""
	flush := time.NewTicker(s.flushEvery)
	defer flush.Stop()
	for {
		// WithKeysOnly não vale para watch: os eventos trazem os valores.
		opts := []clientv3.OpOption{clientv3.WithFromKey()}
		if rev > 0 {
			opts = append(opts, clientv3.WithRev(rev))
		}
		ch := w.session.Watch(clientv3.WithRequireLeader(ctx), "\x00", opts...)
	stream:
		for {
			select {
			case <-ctx.Done():
				return
			case <-w.session.Done():
				return
			case <-flush.C:
				if overflow || len(pending) > 0 {
					ev := KeysChanged{ConnID: connID, Overflow: overflow}
					if !overflow {
						for k := range pending {
							ev.Keys = append(ev.Keys, k)
						}
					}
					s.emit(ev)
					pending, overflow = map[string]struct{}{}, false
				}
			case resp, ok := <-ch:
				if !ok {
					break stream // canal fechou (sessão encerrada ou erro): reabre ou sai
				}
				if resp.CompactRevision > 0 {
					rev = resp.CompactRevision // histórico compactado: continua do mais antigo disponível
					overflow = true
					break stream
				}
				if err := resp.Err(); err != nil {
					ce := etcd.Classify(err)
					if domain.CodeOf(ce) == domain.CodePermissionDenied {
						// Tentar de novo não adianta: avisa e para.
						s.log.Info("atualização automática sem permissão", "conn", connID)
						s.emit(KeysChanged{ConnID: connID, Error: string(domain.CodePermissionDenied)})
						return
					}
					if err.Error() != lastErr { // não repete o mesmo aviso a cada tentativa
						s.log.Warn("watch de chaves", "conn", connID, "err", err)
						lastErr = err.Error()
					}
					overflow = true
					break stream
				}
				backoff, lastErr = time.Second, ""
				for _, e := range resp.Events {
					rev = e.Kv.ModRevision + 1
					if !overflow {
						pending[explorer.ID(string(e.Kv.Key))] = struct{}{}
						if len(pending) > s.maxKeys {
							overflow, pending = true, map[string]struct{}{}
						}
					}
				}
			}
		}
		select { // espera crescente (1 s a 30 s) se o watch cair em sequência
		case <-ctx.Done():
			return
		case <-w.session.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

// wrapRead mantém códigos de domínio e classifica o resto (permissão,
// timeout, indisponibilidade…) como no diagnóstico de conexão.
func wrapRead(err error) error {
	if domain.CodeOf(err) != domain.CodeInternal {
		return err
	}
	return etcd.Classify(err)
}
