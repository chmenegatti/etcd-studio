package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/search"
	"etcdstudio/internal/store"
	"etcdstudio/internal/testutil/etcdtest"
)

type updates struct {
	mu  sync.Mutex
	all []SearchUpdate
}

func (u *updates) add(x SearchUpdate) { u.mu.Lock(); u.all = append(u.all, x); u.mu.Unlock() }

// final espera o evento de fim de cada conexão.
func (u *updates) final(t *testing.T, id string, n int) map[string]SearchUpdate {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		u.mu.Lock()
		out := map[string]SearchUpdate{}
		for _, x := range u.all {
			if x.SearchID == id && x.State != "running" {
				out[x.ConnID] = x
			}
		}
		u.mu.Unlock()
		if len(out) == n {
			return out
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("busca %s não terminou", id)
	return nil
}

func (u *updates) results(id, conn string) []search.Result {
	u.mu.Lock()
	defer u.mu.Unlock()
	var out []search.Result
	for _, x := range u.all {
		if x.SearchID == id && x.ConnID == conn {
			out = append(out, x.Results...)
		}
	}
	return out
}

// Critério da E6: busca em 3 clusters retorna agrupada por conexão.
func TestSearchThreeClustersGrouped(t *testing.T) {
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	envs := []domain.Environment{"dev", "hml", "prod"}
	for i, env := range envs {
		srv := etcdtest.Start(t)
		c := srv.Client(t)
		for j := range 50 {
			_, _ = c.Put(context.Background(), fmt.Sprintf("/svc/%s/k%02d", env, j), "v")
		}
		_, _ = c.Put(context.Background(), "/svc/=cmd|calc", "valor com DB_HOST=x")
		conn := domain.Connection{ID: fmt.Sprintf("c%d", i), Name: "Cluster " + string(env), Environment: env, Endpoints: []string{srv.Endpoint}}.Normalize()
		if _, err := m.Connect(context.Background(), conn, etcd.Credentials{}); err != nil {
			t.Fatal(err)
		}
	}
	u := &updates{}
	saved := store.NewSearches(filepath.Join(t.TempDir(), "s.json"))
	svc := NewSearchService(m, saved, u.add, quietLog())
	ctx := context.Background()

	q := search.Query{Text: "k0", Field: search.FieldName, Match: search.MatchStartsWith, PrefixID: ""}
	id, err := svc.Start(ctx, SearchRequest{Query: q, ConnIDs: []string{"c0", "c1", "c2", "nao-conectada"}, Envs: []string{"dev", "hml", "prod"}})
	if err != nil {
		t.Fatal(err)
	}
	fin := u.final(t, id, 4)
	for i, env := range envs {
		c := fmt.Sprintf("c%d", i)
		if fin[c].State != "done" || fin[c].Progress.Found != 10 {
			t.Fatalf("%s: %+v", c, fin[c])
		}
		rs := u.results(id, c)
		if len(rs) != 10 || !strings.HasPrefix(rs[0].Key, "/svc/"+string(env)+"/") {
			t.Fatalf("%s: resultados de outra conexão misturados: %v", c, rs)
		}
	}
	if fin["nao-conectada"].State != "error" || fin["nao-conectada"].Error != string(domain.CodeNotConnected) {
		t.Fatalf("desconectada: %+v", fin["nao-conectada"])
	}

	// Exportar: JSON com conexão/ambiente; CSV sem fórmula executável.
	id2, _ := svc.Start(ctx, SearchRequest{Query: search.Query{Text: "DB_HOST", Field: search.FieldAny, Match: search.MatchContains}, ConnIDs: []string{"c0", "c2"}})
	u.final(t, id2, 2)
	dir := t.TempDir()
	n, err := svc.Export(ctx, id2, filepath.Join(dir, "r.json"), "json")
	if err != nil || n != 2 {
		t.Fatalf("json: %d %v", n, err)
	}
	var rows []map[string]any
	b, _ := os.ReadFile(filepath.Join(dir, "r.json"))
	if json.Unmarshal(b, &rows) != nil || rows[0]["environment"] == "" || rows[0]["key"] != "/svc/=cmd|calc" {
		t.Fatalf("json: %s", b)
	}
	if _, err := svc.Export(ctx, id2, filepath.Join(dir, "r.csv"), "csv"); err != nil {
		t.Fatal(err)
	}
	csv, _ := os.ReadFile(filepath.Join(dir, "r.csv"))
	if !strings.Contains(string(csv), "'/svc/=cmd|calc") && !strings.Contains(string(csv), ",/svc/=cmd|calc") {
		t.Fatalf("csv: %s", csv)
	}
	if strings.Contains(string(csv), "\n=") || strings.Contains(string(csv), ",=") {
		t.Fatalf("csv com célula iniciando em '=': %s", csv)
	}
	if _, err := svc.Export(ctx, id2, filepath.Join(dir, "r.x"), "xml"); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("formato inválido: %v", err)
	}

	// Histórico e favoritos.
	got, _ := svc.Saved(ctx)
	if len(got.Recent) != 2 || got.Recent[0].Query.Text != "DB_HOST" || len(got.Recent[1].Envs) != 3 {
		t.Fatalf("histórico: %+v", got.Recent)
	}
	_, _ = svc.Start(ctx, SearchRequest{Query: q, ConnIDs: []string{"c0", "c1", "c2", "nao-conectada"}})
	if got, _ = svc.Saved(ctx); len(got.Recent) != 2 || got.Recent[0].Query.Text != "k0" {
		t.Fatalf("repetida deve subir, não duplicar: %+v", got.Recent)
	}
	got, err = svc.SaveFavorite(ctx, "Chaves k0", SearchRequest{Query: q, ConnIDs: []string{"c0"}})
	if err != nil || len(got.Favorites) != 1 || got.Favorites[0].Name != "Chaves k0" {
		t.Fatalf("favorito: %+v %v", got.Favorites, err)
	}
	if got, _ = svc.RemoveSaved(ctx, got.Favorites[0].ID); len(got.Favorites) != 0 {
		t.Fatalf("remover: %+v", got)
	}
	if _, err := svc.Start(ctx, SearchRequest{Query: search.Query{Text: "(", Field: search.FieldKey, Match: search.MatchRegex}, ConnIDs: []string{"c0"}}); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("regex inválida: %v", err)
	}
}

func TestSearchCancel(t *testing.T) {
	svc0, srv := editFixture(t, false) // conexão c1 aberta
	_ = svc0
	c := srv.Client(t)
	for i := 0; i < 20000; i += 100 {
		var ops []string
		for j := i; j < i+100; j++ {
			ops = append(ops, fmt.Sprintf("/c/k%05d", j))
		}
		for _, k := range ops {
			_, _ = c.Put(context.Background(), k, strings.Repeat("x", 300))
		}
	}
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	conn := domain.Connection{ID: "c", Name: "x", Endpoints: []string{srv.Endpoint}}.Normalize()
	if _, err := m.Connect(context.Background(), conn, etcd.Credentials{}); err != nil {
		t.Fatal(err)
	}
	u := &updates{}
	svc := NewSearchService(m, store.NewSearches(filepath.Join(t.TempDir(), "s.json")), u.add, quietLog())
	id, err := svc.Start(context.Background(), SearchRequest{Query: search.Query{Text: "não existe", Field: search.FieldValue, Match: search.MatchContains}, ConnIDs: []string{"c"}})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	start := time.Now()
	svc.Cancel(context.Background(), id)
	fin := u.final(t, id, 1)
	if fin["c"].State != "canceled" || time.Since(start) > 500*time.Millisecond {
		t.Fatalf("cancelar: %+v em %s", fin["c"], time.Since(start))
	}
}

// Filtro da árvore: busca rápida devolve tudo de uma vez, com teto, sem
// entrar no histórico.
func TestSearchFind(t *testing.T) {
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	for j := range 250 {
		_, _ = c.Put(context.Background(), fmt.Sprintf("/rubrik/k%03d", j), "v")
	}
	_, _ = c.Put(context.Background(), "/apps/Rubrik-sync", "v")
	_, _ = c.Put(context.Background(), "/apps/outra", "v")
	conn := domain.Connection{ID: "c", Name: "C", Environment: "dev", Endpoints: []string{srv.Endpoint}}.Normalize()
	if _, err := m.Connect(context.Background(), conn, etcd.Credentials{}); err != nil {
		t.Fatal(err)
	}
	saved := store.NewSearches(filepath.Join(t.TempDir(), "s.json"))
	svc := NewSearchService(m, saved, func(SearchUpdate) {}, quietLog())
	ctx := context.Background()

	r, err := svc.Find(ctx, "c", search.Query{Text: "sync", Field: search.FieldKey, Match: search.MatchContains})
	if err != nil || len(r.Results) != 1 || r.Results[0].Key != "/apps/Rubrik-sync" || r.Truncated {
		t.Fatalf("find: %+v %v", r, err)
	}
	r, err = svc.Find(ctx, "c", search.Query{Text: "rubrik", Field: search.FieldKey, Match: search.MatchContains, MaxResults: 10_000})
	if err != nil || len(r.Results) != maxFindResults || !r.Truncated {
		t.Fatalf("teto: %d %v %v", len(r.Results), r.Truncated, err)
	}
	if _, err := svc.Find(ctx, "nao-conectada", search.Query{Text: "x", Field: search.FieldKey, Match: search.MatchContains}); domain.CodeOf(err) != domain.CodeNotConnected {
		t.Fatalf("desconectada: %v", err)
	}
	if s, _ := saved.Get(); len(s.Recent) != 0 {
		t.Fatalf("entrou no histórico: %+v", s.Recent)
	}
}
