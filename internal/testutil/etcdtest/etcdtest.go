// Package etcdtest sobe um etcd real dentro do processo de teste.
// Só é importado por testes; não entra no binário do app.
package etcdtest

import (
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"go.etcd.io/etcd/client/pkg/v3/transport"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/server/v3/embed"
)

// Server é um etcd embutido de um nó.
type Server struct {
	Endpoint string // http(s)://127.0.0.1:porta
	Certs    *Certs // com TLS
	etcd     *embed.Etcd
	cfg      *embed.Config
	mu       sync.Mutex
	closed   bool
}

// Options configura StartWith.
type Options struct {
	TLS            bool // servidor HTTPS com certificados gerados
	ClientCertAuth bool // exige certificado de cliente (mTLS)
}

// Start sobe o etcd num diretório temporário e o derruba no fim do teste.
func Start(t testing.TB) *Server { return StartWith(t, Options{}) }

// StartWith sobe o etcd com opções (TLS, mTLS).
func StartWith(t testing.TB, o Options) *Server {
	t.Helper()
	cfg := embed.NewConfig()
	cfg.Dir = t.TempDir()
	cfg.LogLevel = "error"
	// Clusters reais às vezes sobem o limite padrão (1,5 MiB) para guardar
	// valores grandes; os testes de valor grande precisam disso.
	cfg.MaxRequestBytes = 8 << 20
	cfg.Logger = "zap"
	scheme := "http"
	var certs *Certs
	if o.TLS {
		c := GenCerts(t)
		certs = &c
		scheme = "https"
		cfg.ClientTLSInfo = transport.TLSInfo{CertFile: c.ServerCert, KeyFile: c.ServerKey, TrustedCAFile: c.CA, ClientCertAuth: o.ClientCertAuth}
	}
	// a porta livre é escolhida antes de o etcd abri-la: outro pacote de teste
	// em paralelo pode pegá-la no meio; tenta de novo com outras portas
	var (
		e         *embed.Etcd
		err       error
		clientURL url.URL
	)
	for attempt := 0; attempt < 5; attempt++ {
		clientURL = mustURLScheme(t, scheme, freePort(t))
		peerURL := mustURL(t, freePort(t))
		cfg.Dir = t.TempDir()
		cfg.ListenClientUrls = []url.URL{clientURL}
		cfg.AdvertiseClientUrls = []url.URL{clientURL}
		cfg.ListenPeerUrls = []url.URL{peerURL}
		cfg.AdvertisePeerUrls = []url.URL{peerURL}
		cfg.InitialCluster = fmt.Sprintf("%s=%s", cfg.Name, peerURL.String())
		if e, err = embed.StartEtcd(cfg); err == nil || !strings.Contains(err.Error(), "address already in use") {
			break
		}
	}
	if err != nil {
		t.Fatalf("subir etcd embutido: %v", err)
	}
	select {
	case <-e.Server.ReadyNotify():
	case <-time.After(30 * time.Second):
		e.Close()
		t.Fatal("etcd embutido não ficou pronto em 30s")
	}
	s := &Server{Endpoint: clientURL.String(), Certs: certs, etcd: e, cfg: cfg}
	t.Cleanup(s.Stop)
	return s
}

// Stop derruba o servidor antes do fim do teste (testa reconexão/queda).
func (s *Server) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.etcd.Close()
		s.closed = true
	}
}

// Restart derruba e sobe de novo no mesmo endereço e diretório (testa reconexão).
func (s *Server) Restart(t testing.TB) {
	t.Helper()
	s.Stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	var e *embed.Etcd
	var err error
	for i := 0; i < 50; i++ { // a porta pode demorar a liberar
		if e, err = embed.StartEtcd(s.cfg); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("reiniciar etcd: %v", err)
	}
	select {
	case <-e.Server.ReadyNotify():
	case <-time.After(30 * time.Second):
		t.Fatal("etcd reiniciado não ficou pronto")
	}
	s.etcd, s.closed = e, false
}

func (s *Server) clientConfig() clientv3.Config {
	cfg := clientv3.Config{Endpoints: []string{s.Endpoint}, DialTimeout: 5 * time.Second, MaxCallSendMsgSize: 16 << 20}
	if s.Certs != nil {
		info := transport.TLSInfo{CertFile: s.Certs.ClientCert, KeyFile: s.Certs.ClientKey, TrustedCAFile: s.Certs.CA}
		tc, err := info.ClientConfig()
		if err == nil {
			cfg.TLS = tc
		}
	}
	return cfg
}

// Client devolve um cliente conectado, fechado no fim do teste.
func (s *Server) Client(t testing.TB) *clientv3.Client {
	t.Helper()
	c, err := clientv3.New(s.clientConfig())
	if err != nil {
		t.Fatalf("cliente etcd: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func freePort(t testing.TB) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

func mustURL(t testing.TB, port int) url.URL { return mustURLScheme(t, "http", port) }

func mustURLScheme(t testing.TB, scheme string, port int) url.URL {
	t.Helper()
	u, err := url.Parse(fmt.Sprintf("%s://127.0.0.1:%d", scheme, port))
	if err != nil {
		t.Fatal(err)
	}
	return *u
}
