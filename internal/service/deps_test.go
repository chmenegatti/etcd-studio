package service

import (
	"context"
	"path/filepath"
	"testing"

	"etcdstudio/internal/explorer"
	"etcdstudio/internal/store"
)

func TestDependencyService(t *testing.T) {
	bs, _, srv := batchFixture(t, false)
	c := srv.Client(t)
	ctx := context.Background()
	_, _ = c.Put(ctx, "/app/api/config", `{"db":"/app/db/url","cache":"redis://cache:6379"}`)
	_, _ = c.Put(ctx, "/app/db/url", "postgres://10.0.0.5/x")
	_, _ = c.Put(ctx, "/app/cache/size", "10")
	_, _ = c.Put(ctx, "/outra/k", "/app/db/url") // fora da pasta lida
	docs := store.NewKeyDocsAt(fixedPath(filepath.Join(t.TempDir(), "kd.json")))
	_, _ = docs.Update("c1", explorer.ID("/app/db/url"), func(d *store.KeyDoc) error { d.Links = []string{"/infra/postgres/"}; return nil })
	svc := NewDependencyService(bs.sessions, docs)
	g, err := svc.Graph(ctx, "c1", explorer.ID("/app/"))
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, e := range g.Edges {
		from, _ := explorer.FromID(e.From)
		to, _ := explorer.FromID(e.To)
		kinds[from+" → "+to] = e.Kind
	}
	want := map[string]string{
		"/app/api/config → /app/db/url":  "path",
		"/app/api/config → /app/cache/":  "host",
		"/app/db/url → /infra/postgres/": "declared",
	}
	for k, v := range want {
		if kinds[k] != v {
			t.Errorf("%s: %q (todas: %v)", k, kinds[k], kinds)
		}
	}
	if g.Scanned != 3 || len(g.Edges) != 3 || g.Revision == 0 {
		t.Fatalf("%+v", g)
	}
	for _, n := range g.Nodes {
		if n.Key == "/infra/postgres/" && (!n.Outside || !n.Folder) {
			t.Fatalf("nó de fora: %+v", n)
		}
	}
	// a raiz lê tudo
	if g, err := svc.Graph(ctx, "c1", explorer.ID("")); err != nil || g.Scanned != 4 {
		t.Fatalf("raiz: %+v %v", g, err)
	}
}
