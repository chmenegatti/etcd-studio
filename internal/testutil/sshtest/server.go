// Package sshtest é um servidor SSH mínimo (bastion) para testes e para o
// cmd/devssh: autentica por senha ou chave pública e encaminha canais
// direct-tcpip (o que o túnel do ETCD Studio usa). Não executa comandos.
package sshtest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"

	"golang.org/x/crypto/ssh"
)

// Options configura o servidor.
type Options struct {
	Addr           string // vazio: 127.0.0.1:0
	User           string
	Password       string // vazio: senha desabilitada
	AuthorizedKeys []ssh.PublicKey
	HostKey        ssh.Signer // nil: gera ed25519
	// DenyForward recusa encaminhamentos ("administratively prohibited").
	DenyForward bool
	// Interactive: autenticação keyboard-interactive com estas perguntas
	// (a primeira sem eco espera Password; demais esperam "123456").
	Interactive []string
}

// Server é o bastion de teste.
type Server struct {
	opts    Options
	cfg     *ssh.ServerConfig
	l       net.Listener
	Addr    string
	HostKey ssh.PublicKey

	mu    sync.Mutex
	conns map[net.Conn]struct{}
	wg    sync.WaitGroup
}

// Start sobe o servidor.
func Start(o Options) (*Server, error) {
	if o.HostKey == nil {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		if o.HostKey, err = ssh.NewSignerFromKey(priv); err != nil {
			return nil, err
		}
	}
	if o.Addr == "" {
		o.Addr = "127.0.0.1:0"
	}
	cfg := &ssh.ServerConfig{}
	if o.Password != "" {
		cfg.PasswordCallback = func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if c.User() == o.User && string(pw) == o.Password {
				return nil, nil
			}
			return nil, errors.New("senha incorreta")
		}
	}
	if len(o.AuthorizedKeys) > 0 {
		cfg.PublicKeyCallback = func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() != o.User {
				return nil, errors.New("usuário")
			}
			for _, a := range o.AuthorizedKeys {
				if bytes.Equal(a.Marshal(), k.Marshal()) {
					return nil, nil
				}
			}
			return nil, errors.New("chave não autorizada")
		}
	}
	if len(o.Interactive) > 0 {
		cfg.KeyboardInteractiveCallback = func(c ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			echos := make([]bool, len(o.Interactive))
			for i := 1; i < len(echos); i++ {
				echos[i] = true
			}
			ans, err := ask(c.User(), "", o.Interactive, echos)
			if err != nil || len(ans) != len(o.Interactive) || ans[0] != o.Password {
				return nil, errors.New("interativo recusado")
			}
			for _, a := range ans[1:] {
				if a != "123456" {
					return nil, errors.New("código errado")
				}
			}
			return nil, nil
		}
	}
	cfg.AddHostKey(o.HostKey)
	s := &Server{opts: o, cfg: cfg, HostKey: o.HostKey.PublicKey(), conns: map[net.Conn]struct{}{}}
	if err := s.listen(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Server) listen() error {
	l, err := net.Listen("tcp", s.opts.Addr)
	if err != nil {
		return err
	}
	s.l, s.Addr = l, l.Addr().String()
	s.opts.Addr = s.Addr // reinício usa a mesma porta
	s.wg.Add(1)
	go s.accept(l)
	return nil
}

func (s *Server) accept(l net.Listener) {
	defer s.wg.Done()
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns[c] = struct{}{}
		s.mu.Unlock()
		go s.serve(c)
	}
}

func (s *Server) serve(c net.Conn) {
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
		_ = c.Close()
	}()
	sc, chans, reqs, err := ssh.NewServerConn(c, s.cfg)
	if err != nil {
		return
	}
	defer func() { _ = sc.Close() }()
	go func() {
		for r := range reqs {
			if r.WantReply {
				_ = r.Reply(r.Type == "keepalive@openssh.com", nil)
			}
		}
	}()
	for nc := range chans {
		if nc.ChannelType() != "direct-tcpip" {
			_ = nc.Reject(ssh.UnknownChannelType, "só direct-tcpip")
			continue
		}
		go s.forward(nc)
	}
}

// payload do direct-tcpip (RFC 4254 §7.2).
type directTCPIP struct {
	Host       string
	Port       uint32
	OriginHost string
	OriginPort uint32
}

func (s *Server) forward(nc ssh.NewChannel) {
	if s.opts.DenyForward {
		_ = nc.Reject(ssh.Prohibited, "encaminhamento proibido")
		return
	}
	var p directTCPIP
	if err := ssh.Unmarshal(nc.ExtraData(), &p); err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, "payload inválido")
		return
	}
	target, err := net.Dial("tcp", net.JoinHostPort(p.Host, fmt.Sprint(p.Port)))
	if err != nil {
		_ = nc.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := nc.Accept()
	if err != nil {
		_ = target.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	go func() { _, _ = io.Copy(ch, target); _ = ch.CloseWrite() }()
	_, _ = io.Copy(target, ch)
	_ = target.Close()
	_ = ch.Close()
}

// DropConnections derruba as sessões SSH abertas (simula queda de rede),
// mantendo o servidor no ar.
func (s *Server) DropConnections() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_ = c.Close()
	}
}

// Stop derruba o servidor e as conexões.
func (s *Server) Stop() {
	_ = s.l.Close()
	s.DropConnections()
}

// Restart sobe de novo na mesma porta (após Stop).
func (s *Server) Restart() error { return s.listen() }
