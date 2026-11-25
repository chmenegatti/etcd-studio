// Package sshtunnel leva conexões TCP até o etcd através de um ou mais
// servidores SSH (bastion e saltos ProxyJump). Não abre porta local: o
// gRPC disca pela conexão SSH (canal direct-tcpip).
package sshtunnel

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"etcdstudio/internal/domain"
)

var errNoAgent = errors.New("ssh-agent não encontrado (SSH_AUTH_SOCK vazio ou agent parado)")

// Config descreve o túnel. Hops: saltos na ordem (o último é o bastion
// que alcança o etcd).
type Config struct {
	Hops        []domain.HostPort
	Auth        domain.SSHAuth
	Password    string
	KeyPEM      []byte
	Passphrase  string
	AgentSocket string // vazio: SSH_AUTH_SOCK (ou o pipe padrão no Windows)
	HostKeys    *HostKeys
	DialTimeout time.Duration
	KeepAlive   time.Duration // 0: sem keepalive
}

// State do túnel.
type State string

const (
	StateDown       State = "down"
	StateConnecting State = "connecting"
	StateUp         State = "up"
)

// Status é o estado do túnel exibido na interface.
type Status struct {
	State   State  `json:"state"`
	Bastion string `json:"bastion"`
	// Reconnects: quantas vezes a conexão SSH caiu e foi refeita nesta sessão.
	Reconnects int    `json:"reconnects"`
	ErrorCode  string `json:"errorCode,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Tunnel mantém a conexão SSH, reconectando sob demanda com backoff.
type Tunnel struct {
	cfg Config

	mu       sync.Mutex
	clients  []*ssh.Client // um por salto; o último é o bastion
	agentRW  io.Closer
	state    State
	lastErr  error
	failures int
	nextTry  time.Time
	stopKA   chan struct{}
	closed   bool
	connects int
}

// New cria o túnel (a conexão SSH só abre no primeiro Dial).
func New(cfg Config) (*Tunnel, error) {
	if len(cfg.Hops) == 0 {
		return nil, domain.NewError(domain.CodeInvalidArgument, "túnel sem servidor SSH")
	}
	if cfg.HostKeys == nil {
		return nil, domain.NewError(domain.CodeInvalidArgument, "túnel sem verificação de host")
	}
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = 10 * time.Second
	}
	return &Tunnel{cfg: cfg, state: StateDown}, nil
}

// Status devolve o estado atual.
func (t *Tunnel) Status() Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := Status{State: t.state, Bastion: t.cfg.Hops[len(t.cfg.Hops)-1].Addr(), Reconnects: max(t.connects-1, 0)}
	if t.lastErr != nil && t.state != StateUp {
		st.ErrorCode, st.Error = string(domain.CodeOf(t.lastErr)), t.lastErr.Error()
	}
	return st
}

// Dial abre uma conexão TCP até addr, do lado do bastion.
func (t *Tunnel) Dial(ctx context.Context, addr string) (net.Conn, error) {
	for attempt := 0; attempt < 2; attempt++ {
		c, err := t.ensure(ctx)
		if err != nil {
			return nil, err
		}
		conn, err := c.DialContext(ctx, "tcp", addr)
		if err == nil {
			return conn, nil
		}
		var oce *ssh.OpenChannelError
		if errors.As(err, &oce) {
			// O bastion respondeu, mas não alcança (ou não pode alcançar) o destino.
			return nil, domain.Wrap(domain.CodeSSHForward, "o servidor SSH não conseguiu abrir caminho até o etcd", err).
				WithDetail("target", addr)
		}
		if ctx.Err() != nil {
			return nil, domain.Wrap(domain.CodeCanceled, "cancelado", ctx.Err())
		}
		// Conexão SSH morreu (queda de rede, bastion reiniciou): refaz uma vez.
		t.reset(c, err)
	}
	return nil, t.lastError()
}

func (t *Tunnel) lastError() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lastErr != nil {
		return t.lastErr
	}
	return domain.NewError(domain.CodeSSHUnreachable, "túnel SSH indisponível")
}

// ensure devolve o cliente do bastion, conectando se preciso. Falhas
// seguidas esperam (backoff de 1 s a 30 s) para não martelar o bastion
// com as tentativas automáticas do gRPC.
func (t *Tunnel) ensure(ctx context.Context) (*ssh.Client, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, domain.NewError(domain.CodeSSHUnreachable, "túnel encerrado")
	}
	if n := len(t.clients); n > 0 {
		return t.clients[n-1], nil
	}
	if t.lastErr != nil && time.Now().Before(t.nextTry) {
		return nil, t.lastErr
	}
	t.state = StateConnecting
	clients, agentRW, err := t.connect(ctx)
	if err != nil {
		t.state, t.lastErr = StateDown, err
		t.failures++
		backoff := time.Second << min(t.failures-1, 5)
		t.nextTry = time.Now().Add(min(backoff, 30*time.Second))
		return nil, err
	}
	t.clients, t.agentRW = clients, agentRW
	t.state, t.lastErr, t.failures = StateUp, nil, 0
	t.connects++
	bastion := clients[len(clients)-1]
	go t.watch(bastion)
	if t.cfg.KeepAlive > 0 {
		t.stopKA = make(chan struct{})
		go t.keepAlive(bastion, t.stopKA)
	}
	return bastion, nil
}

func (t *Tunnel) connect(ctx context.Context) ([]*ssh.Client, io.Closer, error) {
	auth, agentRW, err := t.authMethods()
	if err != nil {
		return nil, nil, err
	}
	var clients []*ssh.Client
	fail := func(err error) ([]*ssh.Client, io.Closer, error) {
		for i := len(clients) - 1; i >= 0; i-- {
			_ = clients[i].Close()
		}
		if agentRW != nil {
			_ = agentRW.Close()
		}
		return nil, nil, err
	}
	for i, hop := range t.cfg.Hops {
		cctx, cancel := context.WithTimeout(ctx, t.cfg.DialTimeout)
		var conn net.Conn
		if i == 0 {
			conn, err = (&net.Dialer{}).DialContext(cctx, "tcp", hop.Addr())
			if err != nil {
				cancel()
				return fail(unreachable(hop.Addr(), err))
			}
		} else {
			conn, err = clients[i-1].DialContext(cctx, "tcp", hop.Addr())
			if err != nil {
				cancel()
				return fail(domain.Wrap(domain.CodeSSHUnreachable, "o salto anterior não alcança o próximo servidor SSH", err).WithDetail("host", hop.Addr()))
			}
		}
		cfg := &ssh.ClientConfig{
			User:            hop.User,
			Auth:            auth,
			HostKeyCallback: t.cfg.HostKeys.Callback(),
			Timeout:         t.cfg.DialTimeout,
		}
		if dl, ok := cctx.Deadline(); ok {
			_ = conn.SetDeadline(dl)
		}
		c, chans, reqs, err := ssh.NewClientConn(conn, hop.Addr(), cfg)
		cancel()
		if err != nil {
			_ = conn.Close()
			return fail(handshakeError(hop.Addr(), err))
		}
		_ = conn.SetDeadline(time.Time{})
		clients = append(clients, ssh.NewClient(c, chans, reqs))
	}
	return clients, agentRW, nil
}

func (t *Tunnel) authMethods() ([]ssh.AuthMethod, io.Closer, error) {
	switch t.cfg.Auth {
	case domain.SSHAuthPassword:
		pw := t.cfg.Password
		return []ssh.AuthMethod{
			ssh.Password(pw),
			// Muitos servidores pedem a senha por keyboard-interactive.
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range answers {
					answers[i] = pw
				}
				return answers, nil
			}),
		}, nil, nil
	case domain.SSHAuthKey:
		signer, err := ParseKey(t.cfg.KeyPEM, t.cfg.Passphrase)
		if err != nil {
			return nil, nil, err
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil, nil
	case domain.SSHAuthAgent:
		rw, err := dialAgent(t.cfg.AgentSocket)
		if err != nil {
			return nil, nil, domain.Wrap(domain.CodeSSHAgent, "ssh-agent indisponível", err)
		}
		return []ssh.AuthMethod{ssh.PublicKeysCallback(agent.NewClient(rw).Signers)}, rw, nil
	}
	return nil, nil, domain.NewError(domain.CodeInvalidArgument, "autenticação SSH inválida")
}

// ParseKey lê uma chave privada (OpenSSH, PKCS#1/#8, EC), com ou sem passphrase.
func ParseKey(pem []byte, passphrase string) (ssh.Signer, error) {
	signer, err := ssh.ParsePrivateKey(pem)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		if passphrase == "" {
			return nil, domain.NewError(domain.CodeSSHPassphraseRequired, "a chave SSH tem passphrase")
		}
		signer, err = ssh.ParsePrivateKeyWithPassphrase(pem, []byte(passphrase))
		if err != nil {
			return nil, domain.Wrap(domain.CodeSSHKey, "passphrase incorreta ou chave inválida", err)
		}
		return signer, nil
	}
	if err != nil {
		return nil, domain.Wrap(domain.CodeSSHKey, "chave SSH inválida", err)
	}
	return signer, nil
}

func unreachable(addr string, err error) error {
	var dnsErr *net.DNSError
	msg := "servidor SSH inalcançável"
	switch {
	case errors.As(err, &dnsErr):
		msg = "nome do servidor SSH não encontrado"
	case errors.Is(err, syscall.ECONNREFUSED):
		msg = "servidor SSH recusou a conexão"
	case errors.Is(err, context.DeadlineExceeded):
		msg = "tempo esgotado ao alcançar o servidor SSH"
	case errors.Is(err, context.Canceled):
		return domain.Wrap(domain.CodeCanceled, "cancelado", err)
	}
	return domain.Wrap(domain.CodeSSHUnreachable, msg, err).WithDetail("host", addr)
}

func handshakeError(addr string, err error) error {
	var de *domain.Error
	if errors.As(err, &de) { // verificação de host (desconhecido/trocado)
		return de
	}
	if strings.Contains(err.Error(), "unable to authenticate") || strings.Contains(err.Error(), "no supported methods remain") {
		return domain.Wrap(domain.CodeSSHAuth, "o servidor SSH recusou a autenticação", err).WithDetail("host", addr)
	}
	return domain.Wrap(domain.CodeSSHUnreachable, "falha no handshake SSH", err).WithDetail("host", addr)
}

// watch percebe o fim da conexão SSH (queda, bastion reiniciado).
func (t *Tunnel) watch(c *ssh.Client) {
	err := c.Wait()
	t.reset(c, err)
}

func (t *Tunnel) keepAlive(c *ssh.Client, stop chan struct{}) {
	tk := time.NewTicker(t.cfg.KeepAlive)
	defer tk.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tk.C:
		}
		done := make(chan error, 1)
		go func() {
			_, _, err := c.SendRequest("keepalive@openssh.com", true, nil)
			done <- err
		}()
		select {
		case <-stop:
			return
		case err := <-done:
			if err != nil {
				t.reset(c, err)
				return
			}
		case <-time.After(t.cfg.KeepAlive):
			t.reset(c, errors.New("keepalive sem resposta"))
			return
		}
	}
}

// reset descarta a conexão SSH se ela ainda for a atual.
func (t *Tunnel) reset(bastion *ssh.Client, cause error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(t.clients)
	if n == 0 || t.clients[n-1] != bastion {
		return
	}
	t.closeLocked()
	if !t.closed {
		t.state = StateDown
		if cause == nil {
			cause = io.EOF
		}
		t.lastErr = domain.Wrap(domain.CodeSSHUnreachable, "conexão SSH caiu", cause)
		t.nextTry = time.Time{} // primeira tentativa após queda é imediata
	}
}

func (t *Tunnel) closeLocked() {
	if t.stopKA != nil {
		close(t.stopKA)
		t.stopKA = nil
	}
	for i := len(t.clients) - 1; i >= 0; i-- {
		_ = t.clients[i].Close()
	}
	t.clients = nil
	if t.agentRW != nil {
		_ = t.agentRW.Close()
		t.agentRW = nil
	}
}

// Close encerra o túnel de vez.
func (t *Tunnel) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	t.closeLocked()
	t.state = StateDown
	return nil
}
