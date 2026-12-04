package etcd

import (
	"context"
	"crypto/tls"
	"log/slog"
	"sync"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/sshtunnel"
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
	ID    string       `json:"id"`
	State State        `json:"state"`
	Info  *ClusterInfo `json:"info,omitempty"`
	// Tunnel: estado do túnel SSH (nil sem túnel).
	Tunnel       *sshtunnel.Status `json:"tunnel,omitempty"`
	ErrorCode    string            `json:"errorCode,omitempty"`
	ErrorMessage string            `json:"errorMessage,omitempty"`
	At           int64             `json:"at"` // unix ms
}

// Session é uma conexão aberta. O cliente etcd não é exposto: toda escrita
// passa por KV, que recusa escritas quando a conexão é somente leitura. Novas
// capacidades (watch, maintenance…) entram como métodos aqui, com o mesmo
// cuidado.
type Session struct {
	Conn   domain.Connection
	KV     KV // somente leitura se Conn.ReadOnly
	client *clientv3.Client

	tls    *tls.Config
	dial   DialFunc
	tunnel *sshtunnel.Tunnel // nil sem SSH

	mu     sync.Mutex
	last   StatusEvent
	cancel context.CancelFunc
	done   chan struct{}
}

// Watch observa uma chave ou prefixo (somente leitura; permitido sempre).
func (s *Session) Watch(ctx context.Context, key string, opts ...clientv3.OpOption) clientv3.WatchChan {
	return s.client.Watch(ctx, key, opts...)
}

// RequestProgress pede ao servidor o progresso dos watches deste contexto
// (varreduras do histórico MVCC sabem assim que chegaram ao fim).
func (s *Session) RequestProgress(ctx context.Context) error {
	return s.client.RequestProgress(ctx)
}

// LeaseTTL devolve os segundos restantes de um lease (somente leitura).
func (s *Session) LeaseTTL(ctx context.Context, lease int64) (int64, error) {
	r, err := s.client.TimeToLive(ctx, clientv3.LeaseID(lease))
	if err != nil {
		return 0, err
	}
	return r.TTL, nil
}

// Leases lista os leases ativos (somente leitura).
func (s *Session) Leases(ctx context.Context) ([]int64, error) {
	r, err := s.client.Leases(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]int64, len(r.Leases))
	for i, l := range r.Leases {
		out[i] = int64(l.ID)
	}
	return out, nil
}

// LeaseInfo é o "lease timetolive" de um lease.
type LeaseInfo struct {
	ID         int64    `json:"id"`
	TTL        int64    `json:"ttl"`        // segundos restantes (-1: expirado ou inexistente)
	GrantedTTL int64    `json:"grantedTtl"` // segundos concedidos
	Keys       []string `json:"keys"`
}

// LeaseTimeToLive lê o tempo restante e, se keys, as chaves do lease.
func (s *Session) LeaseTimeToLive(ctx context.Context, lease int64, keys bool) (LeaseInfo, error) {
	var opts []clientv3.LeaseOption
	if keys {
		opts = append(opts, clientv3.WithAttachedKeys())
	}
	r, err := s.client.TimeToLive(ctx, clientv3.LeaseID(lease), opts...)
	if err != nil {
		return LeaseInfo{}, err
	}
	li := LeaseInfo{ID: int64(r.ID), TTL: r.TTL, GrantedTTL: r.GrantedTTL, Keys: []string{}}
	for _, k := range r.Keys {
		li.Keys = append(li.Keys, string(k))
	}
	return li, nil
}

// Done fecha quando a sessão é encerrada (desconectar, editar a conexão).
func (s *Session) Done() <-chan struct{} { return s.done }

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
	hostKeys       *sshtunnel.HostKeys

	mu       sync.Mutex
	sessions map[string]*Session
}

// NewManager cria o gerenciador. emit recebe os eventos de status.
func NewManager(log *slog.Logger, emit func(StatusEvent), healthInterval time.Duration) *Manager {
	return &Manager{
		log: log, emit: emit, healthInterval: healthInterval,
		sessions: map[string]*Session{},
	}
}

// SetHostKeys define o verificador de chaves de host do túnel SSH.
func (m *Manager) SetHostKeys(h *sshtunnel.HostKeys) { m.hostKeys = h }

// transport decide como alcançar os endpoints: rede local ou túnel SSH.
func (m *Manager) transport(c domain.Connection, cred Credentials) (DialFunc, *sshtunnel.Tunnel, error) {
	if !c.SSH.Enabled {
		return DefaultDial(time.Duration(c.DialTimeoutSec) * time.Second), nil, nil
	}
	if m.hostKeys == nil {
		return nil, nil, domain.NewError(domain.CodeInternal, "túnel SSH sem verificador de chaves de host")
	}
	var hops []domain.HostPort
	for _, j := range c.SSH.JumpHosts {
		hp, err := domain.ParseJumpHost(j, c.SSH.User)
		if err != nil {
			return nil, nil, domain.Wrap(domain.CodeInvalidArgument, "salto SSH", err)
		}
		hops = append(hops, hp)
	}
	hops = append(hops, domain.HostPort{User: c.SSH.User, Host: c.SSH.Host, Port: c.SSH.Port})
	t, err := sshtunnel.New(sshtunnel.Config{
		Hops: hops, Auth: c.SSH.Auth, Password: cred.SSHPassword, KeyPEM: cred.SSHKeyPEM, Passphrase: cred.SSHPassphrase,
		HostKeys: m.hostKeys, DialTimeout: time.Duration(c.DialTimeoutSec) * time.Second,
		KeepAlive: time.Duration(c.KeepAliveTimeSec) * time.Second,
	})
	if err != nil {
		return nil, nil, err
	}
	return t.Dial, t, nil
}

// Test conecta sem guardar a sessão e devolve o diagnóstico completo.
func (m *Manager) Test(ctx context.Context, c domain.Connection, cred Credentials) (ClusterInfo, error) {
	cli, unreachable, _, tunnel, err := m.open(ctx, c, cred, false)
	if err != nil {
		return ClusterInfo{}, err
	}
	defer func() {
		_ = cli.Close()
		if tunnel != nil {
			_ = tunnel.Close()
		}
	}()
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
	cli, unreachable, dial, tunnel, err := m.open(ctx, c, cred, true)
	if err != nil {
		m.publish(nil, failed(c.ID, StateDisconnected, err))
		return ClusterInfo{}, err
	}
	closeAll := func() {
		_ = cli.Close()
		if tunnel != nil {
			_ = tunnel.Close()
		}
	}
	info, err := Inspect(ctx, cli, time.Duration(c.RequestTimeoutSec)*time.Second, unreachable)
	if err != nil {
		closeAll()
		m.publish(nil, failed(c.ID, StateDisconnected, err))
		return ClusterInfo{}, err
	}
	var kv KV = cli
	if c.ReadOnly {
		kv = ReadOnly(cli)
	}
	mctx, cancel := context.WithCancel(context.Background())
	tlsCfg, _ := TLSConfig(c, cred)
	s := &Session{Conn: c, KV: kv, client: cli, tls: tlsCfg, dial: dial, tunnel: tunnel, cancel: cancel, done: make(chan struct{})}
	m.mu.Lock()
	if old := m.sessions[c.ID]; old != nil { // corrida: outra chamada conectou antes
		m.mu.Unlock()
		cancel()
		closeAll()
		return info, nil
	}
	m.sessions[c.ID] = s
	m.mu.Unlock()
	m.publish(s, StatusEvent{ID: c.ID, State: StateConnected, Info: &info, Tunnel: s.tunnelStatus()})
	m.log.Info("conectado", "conn", c.ID, "endpoint", info.Endpoint, "version", info.Version)
	go m.monitor(mctx, s)
	return info, nil
}

// open sonda o transporte de todos os endpoints em paralelo (diagnóstico
// preciso e rápido) e cria o cliente. Devolve os endpoints inalcançáveis.
// longLived: o cliente vai durar além da chamada (sessão) e não pode herdar
// ctx — o Wails cancela o contexto da chamada quando o método retorna, e o
// clientv3 usa Config.Context para token, autosync e o pacote concurrency.
func (m *Manager) open(ctx context.Context, c domain.Connection, cred Credentials, longLived bool) (*clientv3.Client, map[string]error, DialFunc, *sshtunnel.Tunnel, error) {
	dial, tunnel, err := m.transport(c, cred)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	fail := func(err error) (*clientv3.Client, map[string]error, DialFunc, *sshtunnel.Tunnel, error) {
		if tunnel != nil {
			_ = tunnel.Close()
		}
		return nil, nil, nil, nil, err
	}
	cfg, err := ClientConfig(c, cred, dial)
	if err != nil {
		return fail(err)
	}
	unreachable := probeAll(ctx, cfg, dial)
	if len(unreachable) == len(cfg.Endpoints) {
		if ctx.Err() != nil {
			return fail(classify(ctx.Err()))
		}
		return fail(unreachable[cfg.Endpoints[0]])
	}
	if !longLived {
		cfg.Context = ctx
	}
	cli, err := clientv3.New(cfg)
	if err != nil {
		return fail(classify(err))
	}
	return cli, unreachable, dial, tunnel, nil
}

func (s *Session) tunnelStatus() *sshtunnel.Status {
	if s.tunnel == nil {
		return nil
	}
	st := s.tunnel.Status()
	return &st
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
			ev.Tunnel = s.tunnelStatus()
			m.publish(s, ev)
			continue
		}
		m.publish(s, StatusEvent{ID: s.Conn.ID, State: StateConnected, Info: &info, Tunnel: s.tunnelStatus()})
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
	if s.tunnel != nil {
		_ = s.tunnel.Close()
	}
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
