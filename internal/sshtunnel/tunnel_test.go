package sshtunnel

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/testutil/sshtest"
)

func genKeys(t *testing.T) map[string]crypto.Signer {
	t.Helper()
	_, ed, _ := ed25519.GenerateKey(rand.Reader)
	rk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ek, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	return map[string]crypto.Signer{"ed25519": ed, "rsa": rk, "ecdsa": ek}
}

func pubOf(t *testing.T, k crypto.Signer) ssh.PublicKey {
	t.Helper()
	p, err := ssh.NewPublicKey(k.Public())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func marshal(t *testing.T, k crypto.Signer, passphrase string) []byte {
	t.Helper()
	var b *pem.Block
	var err error
	if passphrase == "" {
		b, err = ssh.MarshalPrivateKey(k, "teste")
	} else {
		b, err = ssh.MarshalPrivateKeyWithPassphrase(k, "teste", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(b)
}

// echo é um "etcd" de mentira: devolve o que recebe.
func echo(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()
	return l.Addr().String()
}

func trusted(t *testing.T, srv *sshtest.Server) *HostKeys {
	t.Helper()
	hk := NewHostKeys(filepath.Join(t.TempDir(), "known_hosts"))
	if err := hk.Trust(srv.Addr, b64(srv.HostKey)); err != nil {
		t.Fatal(err)
	}
	return hk
}

func hop(addr, user string) domain.HostPort {
	h, p, _ := net.SplitHostPort(addr)
	port := 0
	for _, r := range p {
		port = port*10 + int(r-'0')
	}
	return domain.HostPort{User: user, Host: h, Port: port}
}

func roundTrip(t *testing.T, tun *Tunnel, target string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := tun.Dial(ctx, target)
	if err != nil {
		t.Fatalf("dial pelo túnel: %v", err)
	}
	defer func() { _ = c.Close() }()
	_, _ = c.Write([]byte("ping"))
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("eco pelo túnel: %q %v", buf, err)
	}
}

func TestKeyFormats(t *testing.T) {
	target := echo(t)
	for name, k := range genKeys(t) {
		for _, pass := range []string{"", "frase secreta"} {
			t.Run(name+map[bool]string{true: "-com-passphrase", false: ""}[pass != ""], func(t *testing.T) {
				srv, err := sshtest.Start(sshtest.Options{User: "ops", AuthorizedKeys: []ssh.PublicKey{pubOf(t, k)}})
				if err != nil {
					t.Fatal(err)
				}
				defer srv.Stop()
				tun, _ := New(Config{Hops: []domain.HostPort{hop(srv.Addr, "ops")}, Auth: domain.SSHAuthKey, KeyPEM: marshal(t, k, pass), Passphrase: pass, HostKeys: trusted(t, srv)})
				defer func() { _ = tun.Close() }()
				roundTrip(t, tun, target)
				if tun.Status().State != StateUp {
					t.Fatalf("status %+v", tun.Status())
				}
			})
		}
	}
}

func TestParseKeyPassphrase(t *testing.T) {
	k := genKeys(t)["ed25519"]
	enc := marshal(t, k, "certa")
	if _, err := ParseKey(enc, ""); domain.CodeOf(err) != domain.CodeSSHPassphraseRequired {
		t.Errorf("sem passphrase: %v", err)
	}
	if _, err := ParseKey(enc, "errada"); domain.CodeOf(err) != domain.CodeSSHKey {
		t.Errorf("passphrase errada: %v", err)
	}
	if _, err := ParseKey([]byte("lixo"), ""); domain.CodeOf(err) != domain.CodeSSHKey {
		t.Errorf("lixo: %v", err)
	}
}

func TestPasswordAuthAndWrongPassword(t *testing.T) {
	target := echo(t)
	srv, err := sshtest.Start(sshtest.Options{User: "ops", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	hk := trusted(t, srv)
	ok, _ := New(Config{Hops: []domain.HostPort{hop(srv.Addr, "ops")}, Auth: domain.SSHAuthPassword, Password: "pw", HostKeys: hk})
	defer func() { _ = ok.Close() }()
	roundTrip(t, ok, target)

	bad, _ := New(Config{Hops: []domain.HostPort{hop(srv.Addr, "ops")}, Auth: domain.SSHAuthPassword, Password: "errada", HostKeys: hk})
	defer func() { _ = bad.Close() }()
	if _, err := bad.Dial(context.Background(), target); domain.CodeOf(err) != domain.CodeSSHAuth {
		t.Fatalf("senha errada: %v", err)
	}
	if st := bad.Status(); st.State != StateDown || st.ErrorCode != string(domain.CodeSSHAuth) {
		t.Fatalf("status %+v", st)
	}
	// Backoff: nova tentativa imediata devolve o último erro sem bater no servidor.
	start := time.Now()
	if _, err := bad.Dial(context.Background(), target); domain.CodeOf(err) != domain.CodeSSHAuth || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("backoff: %v em %v", err, time.Since(start))
	}
}

func TestAgent(t *testing.T) {
	target := echo(t)
	k := genKeys(t)["ed25519"]
	kr := agent.NewKeyring()
	if err := kr.Add(agent.AddedKey{PrivateKey: k}); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(t.TempDir(), "agent.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _ = agent.ServeAgent(kr, c) }()
		}
	}()
	srv, _ := sshtest.Start(sshtest.Options{User: "ops", AuthorizedKeys: []ssh.PublicKey{pubOf(t, k)}})
	defer srv.Stop()
	tun, _ := New(Config{Hops: []domain.HostPort{hop(srv.Addr, "ops")}, Auth: domain.SSHAuthAgent, AgentSocket: sock, HostKeys: trusted(t, srv)})
	defer func() { _ = tun.Close() }()
	roundTrip(t, tun, target)

	noAgent, _ := New(Config{Hops: []domain.HostPort{hop(srv.Addr, "ops")}, Auth: domain.SSHAuthAgent, AgentSocket: filepath.Join(t.TempDir(), "nada.sock"), HostKeys: trusted(t, srv)})
	if _, err := noAgent.Dial(context.Background(), target); domain.CodeOf(err) != domain.CodeSSHAgent {
		t.Fatalf("sem agent: %v", err)
	}
}

func TestHostKeyUnknownTrustAndChanged(t *testing.T) {
	target := echo(t)
	srv, _ := sshtest.Start(sshtest.Options{User: "ops", Password: "pw"})
	defer srv.Stop()
	appFile := filepath.Join(t.TempDir(), "known_hosts")
	hk := NewHostKeys(appFile)
	tun, _ := New(Config{Hops: []domain.HostPort{hop(srv.Addr, "ops")}, Auth: domain.SSHAuthPassword, Password: "pw", HostKeys: hk})
	_, err := tun.Dial(context.Background(), target)
	_ = tun.Close()
	var de *domain.Error
	if domain.CodeOf(err) != domain.CodeSSHHostUnknown || !asDomain(err, &de) {
		t.Fatalf("host desconhecido: %v", err)
	}
	if de.Details["fingerprint"] != Fingerprint(srv.HostKey) || de.Details["key"] == "" {
		t.Fatalf("detalhes: %+v", de.Details)
	}
	if err := hk.Trust(de.Details["host"], de.Details["key"]); err != nil {
		t.Fatal(err)
	}
	ok, _ := New(Config{Hops: []domain.HostPort{hop(srv.Addr, "ops")}, Auth: domain.SSHAuthPassword, Password: "pw", HostKeys: hk})
	roundTrip(t, ok, target)
	_ = ok.Close()

	// Outro servidor no mesmo endereço (chave diferente): bloqueia, e Trust recusa sobrescrever.
	srv.Stop()
	impostor, err := sshtest.Start(sshtest.Options{Addr: srv.Addr, User: "ops", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	defer impostor.Stop()
	mitm, _ := New(Config{Hops: []domain.HostPort{hop(srv.Addr, "ops")}, Auth: domain.SSHAuthPassword, Password: "pw", HostKeys: hk})
	defer func() { _ = mitm.Close() }()
	if _, err := mitm.Dial(context.Background(), target); domain.CodeOf(err) != domain.CodeSSHHostChanged {
		t.Fatalf("chave trocada deveria bloquear: %v", err)
	}
	if err := hk.Trust(srv.Addr, b64(impostor.HostKey)); domain.CodeOf(err) != domain.CodeSSHHostChanged {
		t.Fatalf("Trust não pode sobrescrever chave conhecida: %v", err)
	}
	raw, _ := os.ReadFile(appFile)
	if strings.Count(strings.TrimSpace(string(raw)), "\n") != 0 {
		t.Fatalf("known_hosts do app deveria ter 1 linha: %s", raw)
	}
}

func TestUserKnownHostsIsReadNotWritten(t *testing.T) {
	srv, _ := sshtest.Start(sshtest.Options{User: "ops", Password: "pw"})
	defer srv.Stop()
	userFile := filepath.Join(t.TempDir(), "user_known_hosts")
	line := knownhostsLine(srv.Addr, srv.HostKey)
	if err := os.WriteFile(userFile, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	appFile := filepath.Join(t.TempDir(), "app_known_hosts")
	hk := NewHostKeys(appFile, userFile)
	tun, _ := New(Config{Hops: []domain.HostPort{hop(srv.Addr, "ops")}, Auth: domain.SSHAuthPassword, Password: "pw", HostKeys: hk})
	defer func() { _ = tun.Close() }()
	roundTrip(t, tun, echo(t))
	if _, err := os.Stat(appFile); !os.IsNotExist(err) {
		t.Fatal("host já conhecido não deveria gerar escrita")
	}
}

func TestProxyJump(t *testing.T) {
	target := echo(t)
	jump, _ := sshtest.Start(sshtest.Options{User: "ops", Password: "pw"})
	defer jump.Stop()
	bastion, _ := sshtest.Start(sshtest.Options{User: "ops", Password: "pw"})
	defer bastion.Stop()
	hk := trusted(t, jump)
	if err := hk.Trust(bastion.Addr, b64(bastion.HostKey)); err != nil {
		t.Fatal(err)
	}
	tun, _ := New(Config{Hops: []domain.HostPort{hop(jump.Addr, "ops"), hop(bastion.Addr, "ops")}, Auth: domain.SSHAuthPassword, Password: "pw", HostKeys: hk})
	defer func() { _ = tun.Close() }()
	roundTrip(t, tun, target)
	if tun.Status().Bastion != bastion.Addr {
		t.Fatalf("bastion %s", tun.Status().Bastion)
	}
}

func TestForwardDeniedAndUnreachable(t *testing.T) {
	deny, _ := sshtest.Start(sshtest.Options{User: "ops", Password: "pw", DenyForward: true})
	defer deny.Stop()
	tun, _ := New(Config{Hops: []domain.HostPort{hop(deny.Addr, "ops")}, Auth: domain.SSHAuthPassword, Password: "pw", HostKeys: trusted(t, deny)})
	defer func() { _ = tun.Close() }()
	if _, err := tun.Dial(context.Background(), echo(t)); domain.CodeOf(err) != domain.CodeSSHForward {
		t.Fatalf("encaminhamento proibido: %v", err)
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := l.Addr().String()
	_ = l.Close()
	off, _ := New(Config{Hops: []domain.HostPort{hop(closed, "ops")}, Auth: domain.SSHAuthPassword, Password: "pw", HostKeys: NewHostKeys(filepath.Join(t.TempDir(), "k"))})
	if _, err := off.Dial(context.Background(), "x:1"); domain.CodeOf(err) != domain.CodeSSHUnreachable {
		t.Fatalf("bastion fora do ar: %v", err)
	}
}

func TestReconnectAfterDrop(t *testing.T) {
	target := echo(t)
	srv, _ := sshtest.Start(sshtest.Options{User: "ops", Password: "pw"})
	defer srv.Stop()
	tun, _ := New(Config{Hops: []domain.HostPort{hop(srv.Addr, "ops")}, Auth: domain.SSHAuthPassword, Password: "pw", HostKeys: trusted(t, srv), KeepAlive: 100 * time.Millisecond})
	defer func() { _ = tun.Close() }()
	roundTrip(t, tun, target)
	srv.DropConnections()
	deadline := time.Now().Add(3 * time.Second)
	for tun.Status().State == StateUp && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if st := tun.Status(); st.State != StateDown || st.ErrorCode != string(domain.CodeSSHUnreachable) {
		t.Fatalf("queda não percebida: %+v", st)
	}
	roundTrip(t, tun, target) // reconecta sozinho no próximo uso
	if st := tun.Status(); st.State != StateUp || st.Reconnects != 1 {
		t.Fatalf("não reconectou: %+v", tun.Status())
	}
}
