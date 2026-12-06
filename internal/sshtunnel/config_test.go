package sshtunnel

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const sample = `
# comentário
User padrao

Host bastion-prod prod
    HostName 10.0.0.10
    Port 2222
    IdentityFile ~/.ssh/prod_ed25519

Host interno
  HostName=etcd-gw.interno
  ProxyJump ops@bastion-prod,jump2:2200

Host *.lab !excluido.lab
  User labuser

Host semproxy
  ProxyJump none
  User=dono

Match host x
  User ignorado

Host *
  User geral
  IdentityFile ~/.ssh/id_rsa
`

func TestParseConfig(t *testing.T) {
	got := ParseConfig(strings.NewReader(sample), "/home/u")
	byAlias := map[string]HostEntry{}
	var aliases []string
	for _, e := range got {
		byAlias[e.Alias] = e
		aliases = append(aliases, e.Alias)
	}
	if !reflect.DeepEqual(aliases, []string{"bastion-prod", "prod", "interno", "semproxy"}) {
		t.Fatalf("aliases %v", aliases)
	}
	if e := byAlias["bastion-prod"]; e.HostName != "10.0.0.10" || e.Port != 2222 || e.User != "padrao" || e.IdentityFile != filepath.Join("/home/u", ".ssh", "prod_ed25519") {
		t.Errorf("bastion-prod %+v", e)
	}
	if e := byAlias["interno"]; e.HostName != "etcd-gw.interno" || !reflect.DeepEqual(e.ProxyJump, []string{"ops@bastion-prod", "jump2:2200"}) || e.IdentityFile != filepath.Join("/home/u", ".ssh", "id_rsa") {
		t.Errorf("interno %+v", e)
	}
	if e := byAlias["semproxy"]; e.ProxyJump != nil || e.User != "padrao" {
		t.Errorf("semproxy %+v (User global antes do primeiro Host vence)", e)
	}
}
