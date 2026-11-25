package service

import (
	"context"
	"testing"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/store"
	"etcdstudio/internal/testutil/etcdtest"
)

// Usuário que só lê /allowed/: o resto deve dar "sem permissão", não
// "servidor indisponível"; e o watch não pode ficar tentando para sempre.
func rbacFixture(t *testing.T) (*KeysService, *keyEvents) {
	t.Helper()
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	_, _ = c.Put(ctx, "/allowed/a", "1")
	_, _ = c.Put(ctx, "/secret/x", "2")
	must := func(_ any, err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(c.RoleAdd(ctx, "reader"))
	must(c.RoleGrantPermission(ctx, "reader", "/allowed/", clientv3.GetPrefixRangeEnd("/allowed/"), clientv3.PermissionType(clientv3.PermRead)))
	must(c.UserAdd(ctx, "leitor", "pw"))
	must(c.UserGrantRole(ctx, "leitor", "reader"))
	srv.EnableAuth(t, "rootpw")
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	conn := domain.Connection{ID: "c1", Name: "x", Endpoints: []string{srv.Endpoint}, Username: "leitor"}.Normalize()
	if _, err := m.Connect(ctx, conn, etcd.Credentials{Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	ev := &keyEvents{}
	svc := NewKeysService(m, store.NewKeyPrefs(t.TempDir()+"/kp.json"), ev.add, quietLog())
	svc.flushEvery = 50 * time.Millisecond
	return svc, ev
}

func TestPermissionDeniedIsReportedAsSuch(t *testing.T) {
	svc, _ := rbacFixture(t)
	ctx := context.Background()
	if p, err := svc.ListChildren(ctx, "c1", explorer.ID("/allowed/"), ""); err != nil || len(p.Children) != 1 {
		t.Fatalf("prefixo permitido: %+v %v", p, err)
	}
	for name, call := range map[string]func() error{
		"listar /secret/": func() error { _, err := svc.ListChildren(ctx, "c1", explorer.ID("/secret/"), ""); return err },
		"listar raiz":     func() error { _, err := svc.ListChildren(ctx, "c1", explorer.ID(""), ""); return err },
		"ler /secret/x":   func() error { _, err := svc.GetKey(ctx, "c1", explorer.ID("/secret/x")); return err },
	} {
		if err := call(); domain.CodeOf(err) != domain.CodePermissionDenied {
			t.Errorf("%s: código %v (%v)", name, domain.CodeOf(err), err)
		}
	}
}

func TestAutoRefreshWithoutPermissionStopsAndSaysWhy(t *testing.T) {
	svc, ev := rbacFixture(t)
	if err := svc.SetAutoRefresh(context.Background(), "c1", true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "aviso de atualização automática indisponível", func() bool {
		for _, e := range ev.snapshot() {
			if e.Error == string(domain.CodePermissionDenied) {
				return true
			}
		}
		return false
	})
	waitFor(t, "watch encerrado (sem tentar de novo para sempre)", func() bool {
		svc.mu.Lock()
		defer svc.mu.Unlock()
		return len(svc.watchers) == 0
	})
	n := len(ev.snapshot())
	time.Sleep(1500 * time.Millisecond)
	if len(ev.snapshot()) != n {
		t.Fatal("continuou emitindo depois de desistir")
	}
}
