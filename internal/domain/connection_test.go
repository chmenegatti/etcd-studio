package domain

import (
	"strings"
	"testing"
)

func TestNormalizeEndpoint(t *testing.T) {
	ok := []struct {
		in   string
		tls  bool
		want string
	}{
		{"localhost:2379", false, "http://localhost:2379"},
		{"10.0.0.5", false, "http://10.0.0.5:2379"},
		{"etcd.prod.internal:2379", true, "https://etcd.prod.internal:2379"},
		{"http://127.0.0.1:12379", false, "http://127.0.0.1:12379"},
		{"https://h:2379/", true, "https://h:2379"},
		{"[::1]:2379", false, "http://[::1]:2379"},
		{"[fe80::1]", false, "http://[fe80::1]:2379"},
	}
	for _, c := range ok {
		got, err := NormalizeEndpoint(c.in, c.tls)
		if err != nil || got != c.want {
			t.Errorf("%q tls=%v: got %q, %v; want %q", c.in, c.tls, got, err, c.want)
		}
	}
	bad := []struct {
		in  string
		tls bool
	}{
		{"http://h:2379", true},   // contradiz TLS
		{"https://h:2379", false}, // idem
		{"ftp://h:21", false},
		{"h:99999", false},
		{"h:abc", false},
		{"", false},
		{"http://h:2379/v3", false},
		{"fe80::1", false}, // IPv6 sem colchetes
	}
	for _, c := range bad {
		if got, err := NormalizeEndpoint(c.in, c.tls); err == nil {
			t.Errorf("%q tls=%v deveria falhar, got %q", c.in, c.tls, got)
		}
	}
}

func TestConnectionValidate(t *testing.T) {
	base := Connection{Name: "dev", Endpoints: []string{"localhost:2379"}}.Normalize()
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(c *Connection){
		"name":        func(c *Connection) { c.Name = "" },
		"endpoints":   func(c *Connection) { c.Endpoints = nil },
		"bad ep":      func(c *Connection) { c.Endpoints = []string{"x:0"} },
		"environment": func(c *Connection) { c.Environment = "staging" },
		"cert sem key": func(c *Connection) {
			c.TLS = TLS{Enabled: true, CertPath: "/c.pem"}
		},
		"separator": func(c *Connection) { c.Separator = "::" },
	}
	for name, mut := range cases {
		c := base
		mut(&c)
		if err := c.Validate(); CodeOf(err) != CodeInvalidArgument {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	withStoredKey := base
	withStoredKey.TLS = TLS{Enabled: true, CertPath: "/c.pem", KeyStored: true}
	if err := withStoredKey.Validate(); err != nil {
		t.Errorf("chave no cofre deveria valer: %v", err)
	}
}

func TestNormalizeDefaults(t *testing.T) {
	c := Connection{Name: "  x ", Endpoints: []string{" a:1 ", ""}, TLS: TLS{CAPath: "/ca"}}.Normalize()
	if c.Name != "x" || len(c.Endpoints) != 1 || c.Separator != "/" || c.DialTimeoutSec != DefaultDialTimeoutSec || c.TLS.CAPath != "" || c.Kind != KindRemote {
		t.Fatalf("got %+v", c)
	}
}

func TestNormalizeEndpointRejectsCredentialsAndJunk(t *testing.T) {
	for _, in := range []string{
		"http://root:s3nh4@h:2379", // senha iria em texto puro para connections.json
		"http://root@h:2379",
		"http://h:2379?x=1",
		"http://h:2379#frag",
		"user@h:2379",
		"h\t:2379",
	} {
		if got, err := NormalizeEndpoint(in, false); err == nil {
			t.Errorf("%q deveria ser recusado, virou %q", in, got)
		}
	}
}

func FuzzNormalizeEndpoint(f *testing.F) {
	for _, s := range []string{"localhost:2379", "http://[::1]:2379", "https://h", "h:65535", "::", "http://u:p@h:1", "[", "h:"} {
		f.Add(s, false)
		f.Add(s, true)
	}
	f.Fuzz(func(t *testing.T, raw string, tls bool) {
		out, err := NormalizeEndpoint(raw, tls)
		if err != nil {
			return
		}
		// Saída válida é estável (normalizar de novo dá o mesmo) e não carrega credenciais.
		again, err := NormalizeEndpoint(out, tls)
		if err != nil || again != out {
			t.Fatalf("instável: %q -> %q -> %q (%v)", raw, out, again, err)
		}
		if strings.Contains(out, "@") {
			t.Fatalf("credenciais na saída: %q", out)
		}
	})
}

func TestSSHValidateAndJumpHosts(t *testing.T) {
	base := Connection{Name: "x", Endpoints: []string{"etcd-private:2379"},
		SSH: SSH{Enabled: true, Host: "bastion.empresa.com", User: "ops", Auth: SSHAuthAgent, JumpHosts: []string{"jump1", "adm@jump2:2222"}}}.Normalize()
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	if base.SSH.Port != 22 {
		t.Fatalf("porta padrão %d", base.SSH.Port)
	}
	hp, err := ParseJumpHost("adm@jump2:2222", "ops")
	if err != nil || hp != (HostPort{User: "adm", Host: "jump2", Port: 2222}) {
		t.Fatalf("%+v %v", hp, err)
	}
	if hp, _ := ParseJumpHost("jump1", "ops"); hp.User != "ops" || hp.Port != 22 {
		t.Fatalf("%+v", hp)
	}
	bad := map[string]func(*SSH){
		"host":  func(s *SSH) { s.Host = "x y" },
		"user":  func(s *SSH) { s.User = "" },
		"key":   func(s *SSH) { s.Auth, s.KeyPath = SSHAuthKey, "" },
		"auth":  func(s *SSH) { s.Auth = "kerberos" },
		"jump":  func(s *SSH) { s.JumpHosts = []string{"a@b@c:x"} },
		"porta": func(s *SSH) { s.Port = 70000 },
	}
	for name, mut := range bad {
		c := base
		c.SSH.JumpHosts = append([]string{}, base.SSH.JumpHosts...)
		mut(&c.SSH)
		if err := c.Validate(); CodeOf(err) != CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Desligado: limpa tudo.
	off := Connection{SSH: SSH{Host: "h", User: "u"}}.Normalize()
	if off.SSH.Host != "" {
		t.Fatal("SSH desligado deveria ser limpo")
	}
	// Troca de autenticação limpa segredos de outro método.
	k := SSH{Enabled: true, Host: "h", User: "u", Auth: SSHAuthAgent, KeyPath: "/k", HasPassword: true}.normalize()
	if k.KeyPath != "" || k.HasPassword {
		t.Fatalf("%+v", k)
	}
}
