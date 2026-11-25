package service

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/format"
	"etcdstudio/internal/store"
	"etcdstudio/internal/testutil/etcdtest"
)

type keyEvents struct {
	mu  sync.Mutex
	all []KeysChanged
}

func (k *keyEvents) add(e KeysChanged) { k.mu.Lock(); k.all = append(k.all, e); k.mu.Unlock() }
func (k *keyEvents) snapshot() []KeysChanged {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]KeysChanged{}, k.all...)
}

func keysFixture(t *testing.T, readOnly bool) (*KeysService, *etcd.Manager, *clientv3.Client, *keyEvents) {
	t.Helper()
	srv := etcdtest.Start(t)
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	c := domain.Connection{ID: "c1", Name: "x", Endpoints: []string{srv.Endpoint}, ReadOnly: readOnly}.Normalize()
	if _, err := m.Connect(context.Background(), c, etcd.Credentials{}); err != nil {
		t.Fatal(err)
	}
	ev := &keyEvents{}
	svc := NewKeysService(m, store.NewKeyPrefs(filepath.Join(t.TempDir(), "kp.json")), ev.add, quietLog())
	svc.flushEvery = 50 * time.Millisecond
	return svc, m, srv.Client(t), ev
}

func TestKeysServiceReadsThroughReadOnlySession(t *testing.T) {
	svc, _, c, _ := keysFixture(t, true) // somente leitura não impede navegar
	ctx := context.Background()
	_, _ = c.Put(ctx, "/app/db", `{"host":"x"}`)
	_, _ = c.Put(ctx, "/app/cache/ttl", "30")
	page, err := svc.ListChildren(ctx, "c1", explorer.ID("/app/"), "")
	if err != nil || len(page.Children) != 2 {
		t.Fatalf("%+v %v", page, err)
	}
	kv, err := svc.GetKey(ctx, "c1", explorer.ID("/app/db"))
	if err != nil || kv.Format != format.JSON {
		t.Fatalf("%+v %v", kv, err)
	}
	info, err := svc.ResolvePath(ctx, "c1", "/app/cache")
	if err != nil || !info.IsDir || info.Exists {
		t.Fatalf("%+v %v", info, err)
	}
	if _, err := svc.ListChildren(ctx, "outra", explorer.ID(""), ""); domain.CodeOf(err) != domain.CodeNotConnected {
		t.Fatalf("sem sessão: %v", err)
	}
	if _, err := svc.GetKey(ctx, "c1", "%%%"); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("id inválido: %v", err)
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("esperando: %s", what)
}

func TestAutoRefreshEmitsBatchedChanges(t *testing.T) {
	svc, m, c, ev := keysFixture(t, false)
	ctx := context.Background()
	if err := svc.SetAutoRefresh(ctx, "c1", true); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetAutoRefresh(ctx, "c1", true); err != nil { // idempotente
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // watch estabelecido
	_, _ = c.Put(ctx, "/w/a", "1")
	_, _ = c.Put(ctx, "/w/b", "2")
	_, _ = c.Delete(ctx, "/w/a")
	waitFor(t, "evento com /w/a e /w/b", func() bool {
		seen := map[string]bool{}
		for _, e := range ev.snapshot() {
			for _, k := range e.Keys {
				seen[k] = true
			}
		}
		return seen[explorer.ID("/w/a")] && seen[explorer.ID("/w/b")]
	})
	if n := len(ev.snapshot()); n > 2 {
		t.Errorf("3 mudanças seguidas deveriam vir agrupadas, vieram %d eventos", n)
	}
	// Desligar para o watch; desconectar encerra o que estiver ligado.
	if err := svc.SetAutoRefresh(ctx, "c1", false); err != nil {
		t.Fatal(err)
	}
	before := len(ev.snapshot())
	_, _ = c.Put(ctx, "/w/depois", "x")
	time.Sleep(200 * time.Millisecond)
	if len(ev.snapshot()) != before {
		t.Fatal("watch desligado ainda emitiu")
	}
	_ = svc.SetAutoRefresh(ctx, "c1", true)
	m.Disconnect("c1")
	waitFor(t, "watch encerrado com a sessão", func() bool {
		svc.mu.Lock()
		defer svc.mu.Unlock()
		return len(svc.watchers) == 0
	})
}

func TestBookmarksViaService(t *testing.T) {
	svc, _, _, _ := keysFixture(t, false)
	ctx := context.Background()
	p, err := svc.ToggleBookmark(ctx, "c1", store.BookmarkFavorite, store.Bookmark{ID: explorer.ID("/a"), Path: "/a"})
	if err != nil || len(p.Favorites) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	got, _ := svc.KeyPrefs(ctx, "c1")
	if len(got.Favorites) != 1 || got.Favorites[0].Path != "/a" {
		t.Fatalf("%+v", got)
	}
}

func TestAutoRefreshOverflow(t *testing.T) {
	svc, _, c, ev := keysFixture(t, false)
	svc.maxKeys = 10 // antes de ligar o watch (sem corrida com a goroutine)
	ctx := context.Background()
	if err := svc.SetAutoRefresh(ctx, "c1", true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	ops := make([]clientv3.Op, 0, 50)
	for i := 0; i < 50; i++ {
		ops = append(ops, clientv3.OpPut(fmt.Sprintf("/burst/%d", i), "x"))
	}
	if _, err := c.Txn(ctx).Then(ops...).Commit(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "overflow", func() bool {
		for _, e := range ev.snapshot() {
			if e.Overflow && len(e.Keys) == 0 {
				return true
			}
		}
		return false
	})
}
