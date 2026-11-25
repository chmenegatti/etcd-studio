package sshtunnel

import (
	"strings"
	"testing"

	"etcdstudio/internal/domain"
)

func FuzzParseConfig(f *testing.F) {
	f.Add(sample)
	f.Add("Host a\n HostName=b\n Port 99999\n ProxyJump ,,x@y:z\n")
	f.Add("Host !* *\nIdentityFile ~/\n")
	f.Fuzz(func(t *testing.T, in string) {
		for _, e := range ParseConfig(strings.NewReader(in), "/h") {
			if e.Alias == "" || strings.ContainsAny(e.Alias, "*?!") {
				t.Fatalf("alias inválido listado: %q", e.Alias)
			}
			if e.Port < 1 || e.Port > 65535 {
				t.Fatalf("porta fora do intervalo: %d", e.Port)
			}
		}
	})
}

func FuzzParseJumpHost(f *testing.F) {
	for _, s := range []string{"ops@j:22", "j", "[::1]:2222", "a@b@c", "@:", "u@[fe80::1]", "h:0"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		hp, err := domain.ParseJumpHost(in, "ops")
		if err != nil {
			return
		}
		if !domain.ValidHost(hp.Host) || hp.Port < 1 || hp.Port > 65535 || hp.User == "" || strings.ContainsAny(hp.User, " @:/") {
			t.Fatalf("aceitou salto inválido %q → %+v", in, hp)
		}
	})
}
