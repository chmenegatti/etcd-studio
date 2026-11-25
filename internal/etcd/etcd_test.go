package etcd

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/testutil/etcdtest"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)) }

func connFor(endpoint string) domain.Connection {
	return domain.Connection{ID: "c1", Name: "teste", Endpoints: []string{endpoint}, DialTimeoutSec: 2, RequestTimeoutSec: 3}.Normalize()
}

type events struct {
	mu  sync.Mutex
	all []StatusEvent
}

func (e *events) add(ev StatusEvent) { e.mu.Lock(); e.all = append(e.all, ev); e.mu.Unlock() }
func (e *events) has(st State) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, ev := range e.all {
		if ev.State == st {
			return true
		}
	}
	return false
}

func newManager(ev *events) *Manager {
	return NewManager(quiet(), ev.add, 200*time.Millisecond)
}

func TestConnectPlainAndInfo(t *testing.T) {
	srv := etcdtest.Start(t)
	ev := &events{}
	m := newManager(ev)
	defer m.CloseAll()
	info, err := m.Connect(context.Background(), connFor(srv.Endpoint), Credentials{})
	if err != nil {
		t.Fatal(err)
	}
	if info.Version == "" || info.ClusterID == "" || info.Revision == 0 || len(info.Members) != 1 || !info.Members[0].IsLeader || info.LeaderName == "" {
		t.Fatalf("info incompleta: %+v", info)
	}
	if len(info.Endpoints) != 1 || !info.Endpoints[0].OK {
		t.Fatalf("saúde: %+v", info.Endpoints)
	}
	if !ev.has(StateConnecting) || !ev.has(StateConnected) {
		t.Fatalf("eventos: %+v", ev.all)
	}
	// Reaproveita a sessão.
	if _, err := m.Connect(context.Background(), connFor(srv.Endpoint), Credentials{}); err != nil || len(m.Statuses()) != 1 {
		t.Fatalf("reconnect: %v %d", err, len(m.Statuses()))
	}
	m.Disconnect("c1")
	if !ev.has(StateDisconnected) || m.Get("c1") != nil {
		t.Fatal("não desconectou")
	}
	if _, err := m.Session("c1"); domain.CodeOf(err) != domain.CodeNotConnected {
		t.Fatalf("err %v", err)
	}
}

func TestDiagnosis(t *testing.T) {
	m := newManager(&events{})
	ctx := context.Background()

	// Porta fechada → recusa.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := l.Addr().String()
	_ = l.Close()
	if _, err := m.Test(ctx, connFor(closed), Credentials{}); domain.CodeOf(err) != domain.CodeConnRefused {
		t.Errorf("recusa: %v", err)
	}
	// Nome inexistente → DNS.
	if _, err := m.Test(ctx, connFor("etcd.invalid:2379"), Credentials{}); domain.CodeOf(err) != domain.CodeConnDNS {
		t.Errorf("dns: %v", err)
	}
	// Aceita TCP e nunca responde → timeout.
	hole, _ := net.Listen("tcp", "127.0.0.1:0")
	defer func() { _ = hole.Close() }()
	go func() {
		for {
			c, err := hole.Accept()
			if err != nil {
				return
			}
			defer func() { _ = c.Close() }()
		}
	}()
	c := connFor(hole.Addr().String())
	c.DialTimeoutSec, c.RequestTimeoutSec = 1, 1
	start := time.Now()
	if _, err := m.Test(ctx, c, Credentials{}); domain.CodeOf(err) != domain.CodeConnTimeout && domain.CodeOf(err) != domain.CodeConnUnavailable {
		t.Errorf("timeout: %v", err)
	}
	if time.Since(start) > 8*time.Second {
		t.Errorf("timeout não respeitado: %v", time.Since(start))
	}
}

func TestCancel(t *testing.T) {
	hole, _ := net.Listen("tcp", "127.0.0.1:0")
	defer func() { _ = hole.Close() }()
	go func() {
		for {
			c, err := hole.Accept()
			if err != nil {
				return
			}
			defer func() { _ = c.Close() }()
		}
	}()
	c := connFor(hole.Addr().String())
	c.DialTimeoutSec, c.RequestTimeoutSec = 30, 30
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(300 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := newManager(&events{}).Connect(ctx, c, Credentials{})
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("cancelamento não interrompeu: %v em %v", err, time.Since(start))
	}
	if domain.CodeOf(err) != domain.CodeCanceled {
		t.Errorf("código %v (%v)", domain.CodeOf(err), err)
	}
}

func TestAuth(t *testing.T) {
	srv := etcdtest.Start(t)
	srv.EnableAuth(t, "s3nh4")
	m := newManager(&events{})
	c := connFor(srv.Endpoint)
	c.Username = "root"
	if _, err := m.Test(context.Background(), c, Credentials{Password: "errada"}); domain.CodeOf(err) != domain.CodeConnAuth {
		t.Errorf("senha errada: %v", err)
	}
	if _, err := m.Test(context.Background(), c, Credentials{Password: "s3nh4"}); err != nil {
		t.Errorf("senha certa: %v", err)
	}
}

func TestTLS(t *testing.T) {
	srv := etcdtest.StartWith(t, etcdtest.Options{TLS: true, ClientCertAuth: true})
	m := newManager(&events{})
	ctx := context.Background()
	base := connFor(srv.Endpoint)
	base.TLS = domain.TLS{Enabled: true, CAPath: srv.Certs.CA, CertPath: srv.Certs.ClientCert, KeyPath: srv.Certs.ClientKey}

	if _, err := m.Test(ctx, base, Credentials{}); err != nil {
		t.Fatalf("mTLS correto: %v", err)
	}
	wrongCA := base
	wrongCA.TLS.CAPath = srv.Certs.OtherCA
	if _, err := m.Test(ctx, wrongCA, Credentials{}); domain.CodeOf(err) != domain.CodeConnTLS {
		t.Errorf("CA errada: %v", err)
	}
	noCert := base
	noCert.TLS.CertPath, noCert.TLS.KeyPath = "", ""
	if _, err := m.Test(ctx, noCert, Credentials{}); err == nil {
		t.Error("sem certificado de cliente deveria falhar")
	}
	missing := base
	missing.TLS.CAPath = "/nao/existe.pem"
	if _, err := m.Test(ctx, missing, Credentials{}); domain.CodeOf(err) != domain.CodeConnCertFile {
		t.Errorf("arquivo ausente: %v", err)
	}
	// Chave importada no cofre (KeyPEM) em vez de caminho.
	keyPEM, _ := os.ReadFile(srv.Certs.ClientKey)
	stored := base
	stored.TLS.KeyPath, stored.TLS.KeyStored = "", true
	if _, err := m.Test(ctx, stored, Credentials{KeyPEM: keyPEM}); err != nil {
		t.Errorf("chave do cofre: %v", err)
	}
	// TLS ligado contra servidor sem TLS → erro de TLS.
	plain := etcdtest.Start(t)
	tlsToPlain := connFor(plain.Endpoint[len("http://"):])
	tlsToPlain.TLS = domain.TLS{Enabled: true, CAPath: srv.Certs.CA}
	if _, err := m.Test(ctx, tlsToPlain, Credentials{}); domain.CodeOf(err) != domain.CodeConnTLS {
		t.Errorf("TLS contra servidor sem TLS: %v", err)
	}
}

func TestReadOnlyRejectsWrites(t *testing.T) {
	srv := etcdtest.Start(t)
	m := newManager(&events{})
	defer m.CloseAll()
	c := connFor(srv.Endpoint)
	c.ReadOnly = true
	if _, err := m.Connect(context.Background(), c, Credentials{}); err != nil {
		t.Fatal(err)
	}
	s, _ := m.Session("c1")
	ctx := context.Background()
	if _, err := s.KV.Put(ctx, "/k", "v"); domain.CodeOf(err) != domain.CodeReadOnly {
		t.Errorf("put: %v", err)
	}
	if _, err := s.KV.Delete(ctx, "/k"); domain.CodeOf(err) != domain.CodeReadOnly {
		t.Errorf("delete: %v", err)
	}
	if _, err := s.KV.Txn(ctx).Then(clientv3.OpPut("/k", "v")).Commit(); domain.CodeOf(err) != domain.CodeReadOnly {
		t.Errorf("txn put: %v", err)
	}
	if _, err := s.KV.Txn(ctx).Else(clientv3.OpDelete("/k")).Commit(); domain.CodeOf(err) != domain.CodeReadOnly {
		t.Errorf("txn delete no else: %v", err)
	}
	if _, err := s.KV.Get(ctx, "/k"); err != nil {
		t.Errorf("get: %v", err)
	}
	if _, err := s.KV.Txn(ctx).If(clientv3.Compare(clientv3.Version("/k"), "=", 0)).Then(clientv3.OpGet("/k")).Commit(); err != nil {
		t.Errorf("txn só leitura: %v", err)
	}
	// Nada foi gravado de fato.
	if r, _ := srv.Client(t).Get(ctx, "/k"); len(r.Kvs) != 0 {
		t.Fatal("escrita passou pelo modo somente leitura")
	}
}

func TestMonitorDetectsOutage(t *testing.T) {
	srv := etcdtest.Start(t)
	ev := &events{}
	m := newManager(ev)
	defer m.CloseAll()
	c := connFor(srv.Endpoint)
	c.RequestTimeoutSec = 1
	if _, err := m.Connect(context.Background(), c, Credentials{}); err != nil {
		t.Fatal(err)
	}
	srv.Stop()
	deadline := time.Now().Add(10 * time.Second)
	for !ev.has(StateReconnecting) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if !ev.has(StateReconnecting) {
		t.Fatal("queda não detectada")
	}
	if st := m.Get("c1").Status(); st.Info == nil || st.ErrorCode == "" {
		t.Fatalf("status em queda deveria manter info e trazer erro: %+v", st)
	}
}

func TestDeadEndpointDoesNotStallTest(t *testing.T) {
	srv := etcdtest.Start(t)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := l.Addr().String()
	_ = l.Close()
	c := connFor(srv.Endpoint)
	c.Endpoints = []string{srv.Endpoint, dead}
	c.RequestTimeoutSec = 10
	start := time.Now()
	info, err := newManager(&events{}).Test(context.Background(), c, Credentials{})
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("endpoint morto travou o teste por %v", time.Since(start))
	}
	if len(info.Endpoints) != 2 || !info.Endpoints[0].OK || info.Endpoints[1].OK || info.Endpoints[1].ErrorCode != string(domain.CodeConnRefused) {
		t.Fatalf("saúde: %+v", info.Endpoints)
	}
}

func TestAutoReconnectAfterOutage(t *testing.T) {
	srv := etcdtest.Start(t)
	ev := &events{}
	m := newManager(ev)
	defer m.CloseAll()
	c := connFor(srv.Endpoint)
	c.RequestTimeoutSec = 1
	if _, err := m.Connect(context.Background(), c, Credentials{}); err != nil {
		t.Fatal(err)
	}
	srv.Stop()
	deadline := time.Now().Add(10 * time.Second)
	for !ev.has(StateReconnecting) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if !ev.has(StateReconnecting) {
		t.Fatal("queda não detectada")
	}
	srv.Restart(t) // volta no mesmo endereço e diretório
	deadline = time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if st := m.Get("c1").Status(); st.State == StateConnected && st.ErrorCode == "" && ev.has(StateReconnecting) {
			// A mesma sessão (sem reconectar à mão) volta a ler.
			s, _ := m.Session("c1")
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_, err := s.KV.Get(ctx, "/x")
			cancel()
			if err != nil {
				t.Fatalf("sessão não voltou a funcionar: %v", err)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("não reconectou; eventos: %+v", ev.all)
}

func TestSeveralClustersAtOnce(t *testing.T) {
	a, b := etcdtest.Start(t), etcdtest.Start(t)
	m := newManager(&events{})
	defer m.CloseAll()
	ca, cb := connFor(a.Endpoint), connFor(b.Endpoint)
	cb.ID = "c2"
	ia, err := m.Connect(context.Background(), ca, Credentials{})
	if err != nil {
		t.Fatal(err)
	}
	ib, err := m.Connect(context.Background(), cb, Credentials{})
	if err != nil {
		t.Fatal(err)
	}
	if ia.ClusterID == ib.ClusterID || len(m.Statuses()) != 2 {
		t.Fatalf("esperava 2 clusters distintos abertos: %s %s %d", ia.ClusterID, ib.ClusterID, len(m.Statuses()))
	}
	m.Disconnect("c1")
	if len(m.Statuses()) != 1 || m.Get("c2") == nil {
		t.Fatal("desconectar uma não pode afetar a outra")
	}
}

// O Wails cancela o contexto da chamada quando o método retorna. A sessão
// aberta por Connect não pode depender desse contexto.
func TestSessionSurvivesCallerContextCancel(t *testing.T) {
	srv := etcdtest.Start(t)
	m := newManager(&events{})
	defer m.CloseAll()
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := m.Connect(ctx, connFor(srv.Endpoint), Credentials{}); err != nil {
		t.Fatal(err)
	}
	cancel() // como o Wails faz ao fim da chamada
	time.Sleep(100 * time.Millisecond)
	s, _ := m.Session("c1")
	if err := s.client.Ctx().Err(); err != nil {
		t.Fatalf("contexto do cliente da sessão foi cancelado junto com o da chamada: %v", err)
	}
	gctx, gcancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer gcancel()
	if _, err := s.KV.Get(gctx, "/x"); err != nil {
		t.Fatalf("sessão morreu junto com o contexto da chamada: %v", err)
	}
}

func TestSessionWatchSurvivesCallerContextCancel(t *testing.T) {
	srv := etcdtest.Start(t)
	m := newManager(&events{})
	defer m.CloseAll()
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := m.Connect(ctx, connFor(srv.Endpoint), Credentials{}); err != nil {
		t.Fatal(err)
	}
	cancel()
	s, _ := m.Session("c1")
	wctx, wcancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer wcancel()
	ch := s.Watch(wctx, "/w")
	go func() {
		time.Sleep(200 * time.Millisecond)
		_, _ = srv.Client(t).Put(context.Background(), "/w", "v")
	}()
	select {
	case resp, ok := <-ch:
		if !ok || resp.Err() != nil || len(resp.Events) != 1 {
			t.Fatalf("watch quebrado após cancelar o contexto da chamada: ok=%v err=%v", ok, resp.Err())
		}
	case <-wctx.Done():
		t.Fatal("watch não entregou evento")
	}
}
