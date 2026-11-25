package etcd

import (
	"context"
	"crypto/tls"
	"log/slog"
	"sync"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
)

// State é o estado de uma sessão de conexão.
type State string

const (
	StateConnecting   State = "connecting"
	StateConnected    State = "connected"
	StateReconnecting State = "reconnecting"
	StateDisconnected State = "disconnected"
)

// StatusEvent é emitido a cada mudança de estado ou nova leitura de saúde.
type StatusEvent struct {
	ID           string       `json:"id"`
	State        State        `json:"state"`
	Info         *ClusterInfo `json:"info,omitempty"`
	ErrorCode    string       `json:"errorCode,omitempty"`
	ErrorMessage string       `json:"errorMessage,omitempty"`
	At           int64        `json:"at"` // unix ms
}

// Session é uma conexão aberta. O cliente etcd não é exposto: toda escrita
// passa por KV, que recusa escritas quando a conexão é somente leitura. Novas
// capacidades (watch, maintenance…) entram como métodos aqui, com o mesmo
// cuidado.
type Session struct {
	Conn   domain.Connection
	KV     KV // somente leitura se Conn.ReadOnly
	client *clientv3.Client

	tls  *tls.Config
	dial DialFunc

	mu     sync.Mutex
	last   StatusEvent
	cancel context.CancelFunc
	done   chan struct{}
}

// Watch observa uma chave ou prefixo (somente leitura; permitido sempre).
func (s *Session) Watch(ctx context.Context, key string, opts ...clientv3.OpOption) clientv3.WatchChan {
	return s.client.Watch(ctx, key, opts...)
}

// Status devolve o último estado conhecido.
func (s *Session) Status() StatusEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// Manager mantém as sessões abertas (várias ao mesmo tempo).
type Manager struct {
	log            *slog.Logger
	emit           func(StatusEvent)
	healthInterval time.Duration
	dialer         func(domain.Connection) DialFunc

	mu       sync.Mutex
	sessions map[string]*Session
}

// NewManager cria o gerenciador. emit recebe os eventos de status.
func NewManager(log *slog.Logger, emit func(StatusEvent), healthInterval time.Duration) *Manager {
	return &Manager{
		log: log, emit: emit, healthInterval: healthInterval,
		dialer: func(c domain.Connection) DialFunc {
			return DefaultDial(time.Duration(c.DialTimeoutSec) * time.Second)
		},
		sessions: map[string]*Session{},
	}
}

// SetDialer troca a forma de discar (o túnel SSH usa isto na E2).
func (m *Manager) SetDialer(f func(domain.Connection) DialFunc) { m.dialer = f }

// Test conecta sem guardar a sessão e devolve o diagnóstico completo.
func (m *Manager) Test(ctx context.Context, c domain.Connection, cred Credentials) (ClusterInfo, error) {
	cli, unreachable, err := m.open(ctx, c, cred, false)
	if err != nil {
		return ClusterInfo{}, err
	}
	defer func() { _ = cli.Close() }()
	return Inspect(ctx, cli, time.Duration(c.RequestTimeoutSec)*time.Second, unreachable)
}

// Connect abre (ou reaproveita) a sessão da conexão.
func (m *Manager) Connect(ctx context.Context, c domain.Connection, cred Credentials) (ClusterInfo, error) {
	if s := m.Get(c.ID); s != nil {
		if st := s.Status(); st.Info != nil {
			return *st.Info, nil
		}
	}
	m.publish(nil, StatusEvent{ID: c.ID, State: StateConnecting})
	cli, unreachable, err := m.open(ctx, c, cred, true)
	if err != nil {
		m.publish(nil, failed(c.ID, StateDisconnected, err))
		return ClusterInfo{}, err
	}
	info, err := Inspect(ctx, cli, time.Duration(c.RequestTimeoutSec)*time.Second, unreachable)
	if err != nil {
		_ = cli.Close()
		m.publish(nil, failed(c.ID, StateDisconnected, err))
		return ClusterInfo{}, err
	}
	var kv KV = cli
	if c.ReadOnly {
		kv = ReadOnly(cli)
	}
	mctx, cancel := context.WithCancel(context.Background())
	tlsCfg, _ := TLSConfig(c, cred)
	s := &Session{Conn: c, KV: kv, client: cli, tls: tlsCfg, dial: m.dialer(c), cancel: cancel, done: make(chan struct{})}
	m.mu.Lock()
	if old := m.sessions[c.ID]; old != nil { // corrida: outra chamada conectou antes
		m.mu.Unlock()
		cancel()
		_ = cli.Close()
		return info, nil
	}
	m.sessions[c.ID] = s
	m.mu.Unlock()
	m.publish(s, StatusEvent{ID: c.ID, State: StateConnected, Info: &info})
	m.log.Info("conectado", "conn", c.ID, "endpoint", info.Endpoint, "version", info.Version)
	go m.monitor(mctx, s)
	return info, nil
}

// open sonda o transporte de todos os endpoints em paralelo (diagnóstico
// preciso e rápido) e cria o cliente. Devolve os endpoints inalcançáveis.
// longLived: o cliente vai durar além da chamada (sessão) e não pode herdar
// ctx — o Wails cancela o contexto da chamada quando o método retorna, e o
// clientv3 usa Config.Context para token, autosync e o pacote concurrency.
func (m *Manager) open(ctx context.Context, c domain.Connection, cred Credentials, longLived bool) (*clientv3.Client, map[string]error, error) {
	dial := m.dialer(c)
	cfg, err := ClientConfig(c, cred, dial)
	if err != nil {
		return nil, nil, err
	}
	unreachable := probeAll(ctx, cfg, dial)
	if len(unreachable) == len(cfg.Endpoints) {
		if ctx.Err() != nil {
			return nil, nil, classify(ctx.Err())
		}
		return nil, nil, unreachable[cfg.Endpoints[0]]
	}
	if !longLived {
		cfg.Context = ctx
	}
	cli, err := clientv3.New(cfg)
	if err != nil {
		return nil, nil, classify(err)
	}
	return cli, unreachable, nil
}

// probeAll testa TCP/TLS de cada endpoint em paralelo, com o timeout de conexão.
func probeAll(ctx context.Context, cfg clientv3.Config, dial DialFunc) map[string]error {
	pctx, cancel := context.WithTimeout(ctx, cfg.DialTimeout)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	out := map[string]error{}
	for _, ep := range cfg.Endpoints {
		wg.Add(1)
		go func(ep string) {
			defer wg.Done()
			if err := probeTransport(pctx, ep, cfg.TLS, dial); err != nil {
				mu.Lock()
				out[ep] = err
				mu.Unlock()
			}
		}(ep)
	}
	wg.Wait()
	return out
}

func (m *Manager) monitor(ctx context.Context, s *Session) {
	defer close(s.done)
	t := time.NewTicker(m.healthInterval)
	defer t.Stop()
	timeout := time.Duration(s.Conn.RequestTimeoutSec) * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		// Sondagem de transporte (TCP+TLS) só para endpoints que falharam na
		// última checagem: evita um handshake TLS por endpoint a cada 5 s.
		unreachable := probeAll(ctx, clientv3.Config{Endpoints: unhealthy(s.Status().Info), TLS: s.tls, DialTimeout: time.Duration(s.Conn.DialTimeoutSec) * time.Second}, s.dial)
		info, err := Inspect(ctx, s.client, timeout, unreachable)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			ev := failed(s.Conn.ID, StateReconnecting, err)
			if prev := s.Status(); prev.Info != nil {
				ev.Info = prev.Info // mantém a última informação conhecida
			}
			m.publish(s, ev)
			continue
		}
		m.publish(s, StatusEvent{ID: s.Conn.ID, State: StateConnected, Info: &info})
	}
}

// unhealthy lista endpoints que falharam na última leitura de saúde.
func unhealthy(info *ClusterInfo) []string {
	if info == nil {
		return nil
	}
	var out []string
	for _, e := range info.Endpoints {
		if !e.OK {
			out = append(out, e.Endpoint)
		}
	}
	return out
}

// Disconnect fecha a sessão (sem erro se não houver).
func (m *Manager) Disconnect(id string) {
	m.mu.Lock()
	s := m.sessions[id]
	delete(m.sessions, id)
	m.mu.Unlock()
	if s == nil {
		return
	}
	s.cancel()
	<-s.done
	_ = s.client.Close()
	m.publish(nil, StatusEvent{ID: id, State: StateDisconnected})
	m.log.Info("desconectado", "conn", id)
}

// Get devolve a sessão aberta, ou nil.
func (m *Manager) Get(id string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[id]
}

// Session devolve a sessão ou erro not_connected.
func (m *Manager) Session(id string) (*Session, error) {
	if s := m.Get(id); s != nil {
		return s, nil
	}
	return nil, domain.NewError(domain.CodeNotConnected, "conexão não está aberta").WithDetail("id", id)
}

// Statuses devolve o estado de todas as sessões abertas.
func (m *Manager) Statuses() []StatusEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]StatusEvent, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s.Status())
	}
	return out
}

// CloseAll fecha tudo (encerramento do app).
func (m *Manager) CloseAll() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.Disconnect(id)
	}
}

func (m *Manager) publish(s *Session, ev StatusEvent) {
	ev.At = time.Now().UnixMilli()
	if s != nil {
		s.mu.Lock()
		s.last = ev
		s.mu.Unlock()
	}
	if m.emit != nil {
		m.emit(ev)
	}
}

func failed(id string, st State, err error) StatusEvent {
	ce := classify(err)
	return StatusEvent{ID: id, State: st, ErrorCode: string(domain.CodeOf(ce)), ErrorMessage: ce.Error()}
}
