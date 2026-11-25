package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/format"
	"etcdstudio/internal/history"
	"etcdstudio/internal/secrets"
	"etcdstudio/internal/testutil/etcdtest"
)

func editFixture(t *testing.T, readOnly bool) (*EditService, *etcdtest.Server) {
	t.Helper()
	srv := etcdtest.Start(t)
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	c := domain.Connection{ID: "c1", Name: "x", Endpoints: []string{srv.Endpoint}, ReadOnly: readOnly}.Normalize()
	if _, err := m.Connect(context.Background(), c, etcd.Credentials{}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	h, err := history.Open(context.Background(), filepath.Join(dir, "h.db"), secrets.New(secrets.NewMemoryKeyring(), dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	return NewEditService(m, h, nil, quietLog()), srv
}

func TestEditServiceFlowAndHistory(t *testing.T) {
	svc, srv := editFixture(t, false)
	ctx := context.Background()
	c := srv.Client(t)

	created, err := svc.Create(ctx, "c1", "/app/cfg", `{"a":1}`)
	if err != nil || !created.OK || created.KeyID != explorer.ID("/app/cfg") {
		t.Fatalf("criar: %+v %v", created, err)
	}
	if _, err := svc.Create(ctx, "c1", "/app/", "x"); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("criar prefixo como chave: %v", err)
	}
	saved, err := svc.Save(ctx, "c1", created.KeyID, `{"a":2}`, created.ModRevision)
	if err != nil || !saved.OK {
		t.Fatalf("salvar: %+v %v", saved, err)
	}
	stale, err := svc.Save(ctx, "c1", created.KeyID, `{"a":3}`, created.ModRevision)
	if err != nil || stale.OK || stale.Conflict == nil || stale.Conflict.Current.Text != `{"a":2}` {
		t.Fatalf("conflito: %+v %v", stale, err)
	}
	dup, err := svc.Duplicate(ctx, "c1", created.KeyID, "/app/cfg-copia")
	if err != nil || !dup.OK {
		t.Fatalf("duplicar: %+v %v", dup, err)
	}
	if _, err := svc.Delete(ctx, "c1", created.KeyID, saved.ModRevision); err != nil {
		t.Fatal(err)
	}
	if r, _ := c.Get(ctx, "/app/cfg"); len(r.Kvs) != 0 {
		t.Fatal("não excluiu")
	}

	hl, err := svc.History(ctx, "c1", created.KeyID)
	if err != nil || !hl.Enabled || len(hl.Entries) != 3 {
		t.Fatalf("histórico: %+v %v", hl, err)
	}
	// mais nova primeiro: excluir, salvar, criar (o conflito não grava)
	acts := []string{hl.Entries[0].Action, hl.Entries[1].Action, hl.Entries[2].Action}
	if acts[0] != history.ActionDelete || acts[1] != history.ActionSave || acts[2] != history.ActionCreate {
		t.Fatalf("ações: %v", acts)
	}
	v, err := svc.HistoryValues(ctx, "c1", hl.Entries[1].ID)
	if err != nil || v.Before != `{"a":1}` || v.After != `{"a":2}` {
		t.Fatalf("valores do salvar: %+v %v", v, err)
	}
	v, _ = svc.HistoryValues(ctx, "c1", hl.Entries[0].ID)
	if v.Before != `{"a":2}` || v.After != "" {
		t.Fatalf("valores do excluir: %+v", v)
	}
	if _, err := svc.HistoryValues(ctx, "c2", hl.Entries[0].ID); domain.CodeOf(err) != domain.CodeNotFound {
		t.Fatalf("entrada de outra conexão: %v", err)
	}
}

func TestEditServiceReadOnly(t *testing.T) {
	svc, srv := editFixture(t, true)
	ctx := context.Background()
	c := srv.Client(t)
	r, _ := c.Put(ctx, "/k", "v")
	id := explorer.ID("/k")
	if _, err := svc.Save(ctx, "c1", id, "x", r.Header.Revision); domain.CodeOf(err) != domain.CodeReadOnly {
		t.Fatalf("salvar: %v", err)
	}
	if _, err := svc.Create(ctx, "c1", "/n", "x"); domain.CodeOf(err) != domain.CodeReadOnly {
		t.Fatalf("criar: %v", err)
	}
	if _, err := svc.Delete(ctx, "c1", id, 0); domain.CodeOf(err) != domain.CodeReadOnly {
		t.Fatalf("excluir: %v", err)
	}
	if _, err := svc.Duplicate(ctx, "c1", id, "/k2"); domain.CodeOf(err) != domain.CodeReadOnly {
		t.Fatalf("duplicar: %v", err)
	}
	if hl, _ := svc.History(ctx, "c1", id); len(hl.Entries) != 0 {
		t.Fatalf("histórico de escrita recusada: %+v", hl)
	}
}

func TestEditServiceFormatErrors(t *testing.T) {
	svc := &EditService{}
	if is := svc.Validate(format.JSON, `{"a":1}`); is == nil || len(is) != 0 {
		t.Fatalf("válido deve ser lista vazia (não null no JSON): %v", is)
	}
	if _, err := svc.Pretty(format.JSON, `{"a":`, 2); domain.CodeOf(err) != domain.CodeInvalidFormat {
		t.Fatalf("inválido: %v", err)
	}
	if _, err := svc.Minify(format.YAML, "a: 1"); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("minify yaml: %v", err)
	}
	if _, err := svc.Pretty(format.YAML, "!%21", 2); domain.CodeOf(err) != domain.CodeFormatUnsafe {
		t.Fatalf("inseguro: %v", err)
	}
}
