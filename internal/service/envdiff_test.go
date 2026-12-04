package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/envdiff"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/store"
	"etcdstudio/internal/testutil/etcdtest"
	"etcdstudio/internal/transfer"
)

type diffUpdates struct {
	mu  sync.Mutex
	all []DiffUpdate
}

func (u *diffUpdates) add(x DiffUpdate) { u.mu.Lock(); u.all = append(u.all, x); u.mu.Unlock() }

func (u *diffUpdates) final(t *testing.T, id string) DiffUpdate {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		u.mu.Lock()
		for _, x := range u.all {
			if x.DiffID == id && x.State != "running" {
				u.mu.Unlock()
				return x
			}
		}
		u.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("comparação %s não terminou", id)
	return DiffUpdate{}
}

func TestEnvDiffServiceFlow(t *testing.T) {
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	ctx := context.Background()
	data := map[string]map[string]string{
		"dev": {"/app/dev/db": `{"host":"a","updatedAt":"1"}`, "/app/dev/port": "8080", "/app/dev/<script>|=x": "só dev", "/app/dev/same": "v"},
		"hml": {"/app/hml/db": `{"host":"b","updatedAt":"2"}`, "/app/hml/port": "8080", "/app/hml/new": "só hml", "/app/hml/same": "v"},
	}
	for _, env := range []string{"dev", "hml"} {
		srv := etcdtest.Start(t)
		c := srv.Client(t)
		for k, v := range data[env] {
			if _, err := c.Put(ctx, k, v); err != nil {
				t.Fatal(err)
			}
		}
		conn := domain.Connection{ID: env, Name: "Cluster " + env, Environment: domain.Environment(env), Endpoints: []string{srv.Endpoint}}.Normalize()
		if _, err := m.Connect(ctx, conn, etcd.Credentials{}); err != nil {
			t.Fatal(err)
		}
	}
	u := &diffUpdates{}
	ig := store.NewDiffIgnores(filepath.Join(t.TempDir(), "ig.json"))
	svc := NewEnvDiffService(m, ig, nil, u.add, quietLog())
	req := DiffRequest{Sides: []DiffSide{{ConnID: "dev", PrefixID: explorer.ID("/app/dev/")}, {ConnID: "hml", PrefixID: explorer.ID("/app/hml/")}}}

	start, err := svc.Start(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if start.Sides[1].Name != "Cluster hml" || start.Sides[0].Prefix != "/app/dev/" {
		t.Fatalf("lados %+v", start.Sides)
	}
	fin := u.final(t, start.DiffID)
	c := fin.Progress.Counts
	if fin.State != "done" || c.Identical != 2 || c.Different != 1 || c.OnlySource != 1 || c.OnlyTarget != 1 {
		t.Fatalf("fim %+v", fin)
	}
	page, err := svc.Rows(ctx, start.DiffID, RowQuery{Status: "changes"})
	if err != nil || page.Total != 3 {
		t.Fatalf("linhas %+v %v", page, err)
	}
	if r := page.Rows[0]; r.Key != "<script>|=x" || r.Cells[0].KeyID != explorer.ID("/app/dev/<script>|=x") || r.Cells[1].KeyID != "" {
		t.Fatalf("linha %+v", r)
	}
	if p, _ := svc.Rows(ctx, start.DiffID, RowQuery{Text: "DB"}); p.Total != 1 || p.Rows[0].Status != envdiff.StatusDifferent {
		t.Fatalf("filtro %+v", p)
	}

	// valores só quando a linha é aberta; diff estrutural; "mudou desde a comparação"
	vc, err := svc.Values(ctx, start.DiffID, explorer.ID("db"))
	if err != nil {
		t.Fatal(err)
	}
	if vc.Values[0].Text != data["dev"]["/app/dev/db"] || vc.Values[0].Format != "json" || vc.Values[1].Changed {
		t.Fatalf("valores %+v", vc.Values)
	}
	if s := vc.Structural[1]; !s.OK || len(s.Changes) != 2 || !s.Differs {
		t.Fatalf("estrutural %+v", s)
	}
	hml, _ := m.Session("hml")
	if _, err := hml.KV.Put(ctx, "/app/hml/db", `{"host":"c"}`); err != nil {
		t.Fatal(err)
	}
	if vc, _ = svc.Values(ctx, start.DiffID, explorer.ID("db")); !vc.Values[1].Changed {
		t.Fatal("deveria marcar mudança desde a comparação")
	}

	// relatórios: escapados, sem valores
	dir := t.TempDir()
	for _, kind := range []string{"html", "json", "csv", "md"} {
		path := filepath.Join(dir, "r."+kind)
		n, err := svc.Export(ctx, start.DiffID, path, kind, true)
		if err != nil || n != 3 {
			t.Fatalf("%s: %d %v", kind, n, err)
		}
		b, _ := os.ReadFile(path)
		s := string(b)
		if strings.Contains(s, "só dev") || strings.Contains(s, `"host"`) {
			t.Fatalf("%s: valor no relatório", kind)
		}
		switch kind {
		case "html":
			if strings.Contains(s, "<script>") || !strings.Contains(s, "&lt;script&gt;") {
				t.Fatal("html sem escape")
			}
		case "md":
			if !strings.Contains(s, `<script>\|=x`) {
				t.Fatal("md: | não escapado")
			}
		}
	}
	if _, err := svc.Export(ctx, start.DiffID, filepath.Join(dir, "x"), "pdf", false); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("formato inválido: %v", err)
	}

	// campo ignorado: db volta a ser idêntica (ignorando host e updatedAt)
	if _, err := hml.KV.Put(ctx, "/app/hml/db", `{"host":"a","updatedAt":"9"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveIgnoreRules(ctx, []envdiff.Rule{{Pattern: "/updatedAt"}}); err != nil {
		t.Fatal(err)
	}
	st2, _ := svc.Start(ctx, req)
	if c := u.final(t, st2.DiffID).Progress.Counts; c.Different != 0 || c.Ignored != 1 || c.Identical != 3 {
		t.Fatalf("campos ignorados %+v", c)
	}

	// comparar chaves avulsas, com nomes diferentes
	kc, err := svc.CompareKeys(ctx, []KeyRef{{"dev", explorer.ID("/app/dev/db")}, {"hml", explorer.ID("/app/hml/db")}})
	if err != nil || !kc.Structural[1].OK || kc.Structural[1].Differs {
		t.Fatalf("chaves %+v %v", kc, err)
	}

	// backup × cluster atual
	path := filepath.Join(dir, "b.etcdstudio")
	f, _ := os.Create(path)
	bw := bufio.NewWriter(f)
	w, _ := transfer.NewWriter(bw, transfer.KindStudio, transfer.StudioMeta{Connection: "dev", Environment: "dev"})
	_ = w.Write(transfer.Entry{Key: "/app/dev/port", Value: []byte("8080"), ModRevision: 2})
	_ = w.Write(transfer.Entry{Key: "/app/dev/same", Value: []byte("antigo"), ModRevision: 3})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	_ = bw.Flush()
	_ = f.Close()
	st3, err := svc.Start(ctx, DiffRequest{Sides: []DiffSide{{File: path, PrefixID: explorer.ID("/app/dev/")}, {ConnID: "dev", PrefixID: explorer.ID("/app/dev/")}}})
	if err != nil {
		t.Fatal(err)
	}
	if c := u.final(t, st3.DiffID).Progress.Counts; c.Identical != 1 || c.Different != 1 || c.OnlyTarget != 2 || st3.Sides[0].Environment != "dev" {
		t.Fatalf("backup %+v %+v", c, st3.Sides)
	}
	if vc, _ := svc.Values(ctx, st3.DiffID, explorer.ID("same")); vc.Values[0].Text != "antigo" || vc.Values[1].Text != "v" {
		t.Fatalf("valores do backup %+v", vc.Values)
	}

	// arquivo grande: valores não ficam na memória; abrir a linha relê o arquivo
	d3 := svc.get(st3.DiffID)
	saved := d3.files[0]
	d3.files[0] = nil
	if vc, _ := svc.Values(ctx, st3.DiffID, explorer.ID("same")); vc.Values[0].Text != "antigo" || !vc.Values[0].Present {
		t.Fatalf("relendo o backup %+v", vc.Values)
	}
	d3.files[0] = saved
	if fileValues([]envdiff.Entry{{Key: "/a/x", Value: make([]byte, maxFileValues)}}, "/a/") != nil {
		t.Fatal("acima do teto não deveria guardar valores")
	}

	// retomar em outra janela: lados e andamento pelo ID
	if stt, err := svc.Status(ctx, st3.DiffID); err != nil || stt.Update.State != "done" || stt.Sides[0].File != path || stt.Update.Progress.Counts.Different != 1 {
		t.Fatalf("status %+v %v", stt, err)
	}
	if _, err := svc.Status(ctx, "999"); domain.CodeOf(err) != domain.CodeNotFound {
		t.Fatalf("status inexistente: %v", err)
	}
	// relatório do backup: o lado arquivo não tem revisão
	if _, err := svc.Export(ctx, st3.DiffID, filepath.Join(dir, "b.md"), "md", false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "b.md")); !strings.Contains(string(b), "(origem), arquivo") {
		t.Fatalf("md do backup:\n%s", b)
	}
	// JSON em fluxo continua JSON válido
	if b, _ := os.ReadFile(filepath.Join(dir, "r.json")); !json.Valid(b) {
		t.Fatalf("json inválido:\n%s", b)
	}

	// um lado que falha libera a leitura dos outros (sem goroutine presa)
	rctx, rcancel := context.WithCancel(ctx)
	d := &runningDiff{cancel: rcancel, state: "running"}
	devSess, _ := m.Session("dev")
	svc.run(rctx, "x", d, []envdiff.Source{envdiff.NewEtcdSource(rctx, devSess.KV, "/app/dev/", nil), failSource{}})
	if rctx.Err() == nil || d.state != "error" {
		t.Fatalf("contexto deveria ser cancelado ao fim: %v %s", rctx.Err(), d.state)
	}

	// validação
	if _, err := svc.Start(ctx, DiffRequest{Sides: req.Sides[:1]}); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("um lado: %v", err)
	}
	if _, err := svc.Start(ctx, DiffRequest{Sides: []DiffSide{req.Sides[0], {ConnID: "nao-conectada"}}}); domain.CodeOf(err) != domain.CodeNotConnected {
		t.Fatalf("desconectada: %v", err)
	}
	if _, err := svc.Rows(ctx, "999", RowQuery{}); domain.CodeOf(err) != domain.CodeNotFound {
		t.Fatalf("inexistente: %v", err)
	}
}

type failSource struct{}

func (failSource) Next(context.Context) (envdiff.Item, bool, error) {
	return envdiff.Item{}, false, errors.New("falhou")
}
func (failSource) Revision() int64 { return 0 }
