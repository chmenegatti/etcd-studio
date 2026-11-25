package etcd

import (
	"context"
	"encoding/base64"
	"net"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/sshtunnel"
	"etcdstudio/internal/testutil/etcdtest"
	"etcdstudio/internal/testutil/sshtest"
)

func bastionConn(t *testing.T, endpoint string, bastion *sshtest.Server) domain.Connection {
	t.Helper()
	h, p, _ := net.SplitHostPort(bastion.Addr)
	port, _ := strconv.Atoi(p)
	c := connFor(endpoint)
	c.SSH = domain.SSH{Enabled: true, Host: h, Port: port, User: "ops", Auth: domain.SSHAuthPassword}
	return c.Normalize()
}

func managerWithHostKeys(t *testing.T, ev *events, trust ...*sshtest.Server) (*Manager, *sshtunnel.HostKeys) {
	t.Helper()
	hk := sshtunnel.NewHostKeys(filepath.Join(t.TempDir(), "known_hosts"))
	for _, s := range trust {
		if err := hk.Trust(s.Addr, base64.StdEncoding.EncodeToString(s.HostKey.Marshal())); err != nil {
			t.Fatal(err)
		}
	}
	m := newManager(ev)
	m.SetHostKeys(hk)
	return m, hk
}

func TestThroughBastion(t *testing.T) {
	srv := etcdtest.Start(t)
	bastion, err := sshtest.Start(sshtest.Options{User: "ops", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	defer bastion.Stop()
	ev := &events{}
	m, _ := managerWithHostKeys(t, ev, bastion)
	defer m.CloseAll()
	c := bastionConn(t, srv.Endpoint, bastion)

	info, err := m.Connect(context.Background(), c, Credentials{SSHPassword: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if info.Version == "" {
		t.Fatal("sem info")
	}
	st := m.Get("c1").Status()
	if st.Tunnel == nil || st.Tunnel.State != sshtunnel.StateUp || st.Tunnel.Bastion != bastion.Addr {
		t.Fatalf("status do túnel: %+v", st.Tunnel)
	}
	s, _ := m.Session("c1")
	if _, err := s.KV.Put(context.Background(), "/via-ssh", "ok"); err != nil {
		t.Fatalf("escrita pelo túnel: %v", err)
	}
	if r, _ := srv.Client(t).Get(context.Background(), "/via-ssh"); len(r.Kvs) != 1 {
		t.Fatal("escrita não chegou ao etcd")
	}

	// Queda do SSH: a mesma sessão volta a funcionar sozinha (o gRPC redisca
	// e o túnel refaz a conexão SSH, em geral rápido demais para ver "caído").
	if r := s.tunnel.Status().Reconnects; r != 0 {
		t.Fatalf("reconexões antes da queda: %d", r)
	}
	bastion.DropConnections()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_, err := s.KV.Get(ctx, "/via-ssh")
		cancel()
		if st := s.tunnel.Status(); err == nil && st.State == sshtunnel.StateUp && st.Reconnects >= 1 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("sessão pelo túnel não se recuperou da queda do SSH: %+v", s.tunnel.Status())
}

func TestTLSThroughBastion(t *testing.T) {
	srv := etcdtest.StartWith(t, etcdtest.Options{TLS: true, ClientCertAuth: true})
	bastion, _ := sshtest.Start(sshtest.Options{User: "ops", Password: "pw"})
	defer bastion.Stop()
	m, _ := managerWithHostKeys(t, &events{}, bastion)
	c := bastionConn(t, srv.Endpoint, bastion)
	c.TLS = domain.TLS{Enabled: true, CAPath: srv.Certs.CA, CertPath: srv.Certs.ClientCert, KeyPath: srv.Certs.ClientKey}
	if _, err := m.Test(context.Background(), c, Credentials{SSHPassword: "pw"}); err != nil {
		t.Fatalf("mTLS pelo túnel: %v", err)
	}
	c.TLS.CAPath = srv.Certs.OtherCA
	if _, err := m.Test(context.Background(), c, Credentials{SSHPassword: "pw"}); domain.CodeOf(err) != domain.CodeConnTLS {
		t.Fatalf("CA errada pelo túnel deveria ser erro de TLS: %v", err)
	}
}

func TestSSHPhaseErrorsSurvive(t *testing.T) {
	srv := etcdtest.Start(t)
	bastion, _ := sshtest.Start(sshtest.Options{User: "ops", Password: "pw"})
	defer bastion.Stop()
	ctx := context.Background()

	// Host desconhecido: o código e a impressão digital chegam intactos.
	m, _ := managerWithHostKeys(t, &events{})
	_, err := m.Test(ctx, bastionConn(t, srv.Endpoint, bastion), Credentials{SSHPassword: "pw"})
	if domain.CodeOf(err) != domain.CodeSSHHostUnknown {
		t.Fatalf("host desconhecido: %v", err)
	}
	// Senha SSH errada.
	m2, _ := managerWithHostKeys(t, &events{}, bastion)
	if _, err := m2.Test(ctx, bastionConn(t, srv.Endpoint, bastion), Credentials{SSHPassword: "errada"}); domain.CodeOf(err) != domain.CodeSSHAuth {
		t.Fatalf("senha SSH errada: %v", err)
	}
	// SSH ok, mas o etcd não existe do lado do bastion.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := l.Addr().String()
	_ = l.Close()
	if _, err := m2.Test(ctx, bastionConn(t, dead, bastion), Credentials{SSHPassword: "pw"}); domain.CodeOf(err) != domain.CodeSSHForward {
		t.Fatalf("etcd inalcançável a partir do bastion: %v", err)
	}
	// Sem verificador de host configurado: recusa, nunca conecta sem verificar.
	m3 := newManager(&events{})
	if _, err := m3.Test(ctx, bastionConn(t, srv.Endpoint, bastion), Credentials{SSHPassword: "pw"}); err == nil {
		t.Fatal("túnel sem verificação de host não pode conectar")
	}
}
