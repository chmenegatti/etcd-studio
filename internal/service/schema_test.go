package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"etcdstudio/internal/batch"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/history"
	"etcdstudio/internal/schema"
	"etcdstudio/internal/secrets"
	"etcdstudio/internal/store"
	"etcdstudio/internal/testutil/etcdtest"
)

func TestSchemaService(t *testing.T) {
	srv := etcdtest.Start(t)
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	ctx := context.Background()
	for _, c := range []domain.Connection{
		{ID: "dev", Name: "Dev", Environment: domain.EnvDev, Endpoints: []string{srv.Endpoint}},
		{ID: "prod", Name: "Prod", Environment: domain.EnvProd, Endpoints: []string{srv.Endpoint}},
	} {
		if _, err := m.Connect(ctx, c.Normalize(), etcd.Credentials{}); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "schemas.json")
	svc := NewSchemaService(store.NewSchemas(path), func() string { return path }, m, quietLog())

	// cadastro: campos e documento conferidos
	if _, err := svc.Save(ctx, schema.Schema{Name: "", Text: `{}`}); detail(err, "reason") != "schema_name" {
		t.Fatalf("sem nome %v", err)
	}
	if _, err := svc.Save(ctx, schema.Schema{Name: "x", Text: `{"type": 3}`}); detail(err, "reason") != "schema_compile" || detail(err, "error") == "" {
		t.Fatalf("não compila %v", err)
	}
	if _, err := svc.Save(ctx, schema.Schema{Name: "x", Text: `{}`, Rules: []schema.Rule{{Pattern: "/a/***"}}}); detail(err, "reason") != "schema_pattern" {
		t.Fatalf("padrão %v", err)
	}
	list, err := svc.Save(ctx, schema.Schema{Name: "Serviço", Mode: schema.ModeBlock, Text: `{"type":"object","required":["port"],"properties":{"port":{"type":"integer"}}}`,
		Rules: []schema.Rule{{Pattern: "/svc/*"}, {}}})
	if err != nil || len(list) != 1 || list[0].ID == "" || len(list[0].Rules) != 1 || list[0].Rules[0].Environments == nil {
		t.Fatalf("salvar %+v %v", list, err)
	}
	if _, err := svc.Save(ctx, schema.Schema{Name: "serviço", Text: `{}`}); detail(err, "reason") != "schema_name_taken" {
		t.Fatalf("nome repetido %v", err)
	}
	list, err = svc.Save(ctx, schema.Schema{Name: "Só prod", Mode: schema.ModeWarn, Text: `{"type":"object","properties":{"port":{"maximum":100}}}`,
		Rules: []schema.Rule{{Pattern: "/svc/**", Environments: []string{"prod"}}}})
	if err != nil || len(list) != 2 {
		t.Fatal(err)
	}

	// validar no editor: os schemas da chave, por ambiente
	key := explorer.ID("/svc/a")
	res, err := svc.Validate(ctx, "dev", key, "json", `{"port":"80"}`)
	if err != nil || len(res.Schemas) != 1 || len(res.Issues) != 1 || !res.Blocked || res.Issues[0].Code != "type" {
		t.Fatalf("validate dev %+v %v", res, err)
	}
	res, _ = svc.Validate(ctx, "prod", key, "json", `{"port":800}`)
	if len(res.Schemas) != 2 || len(res.Issues) != 1 || res.Blocked || res.Issues[0].Code != "maximum" {
		t.Fatalf("validate prod %+v", res)
	}
	if ms, _ := svc.Matches(ctx, "prod", "/svc/a/b"); len(ms) != 1 || ms[0].Name != "Só prod" {
		t.Fatalf("matches %+v", ms)
	}
	tr, err := svc.Test(ctx, schema.Schema{Name: "rascunho", Text: `{"type":"array"}`}, "a: 1", "yaml")
	if err != nil || len(tr.Issues) != 1 {
		t.Fatalf("test %+v %v", tr, err)
	}

	// gravar pelo editor: modo bloquear recusa no backend
	dir := t.TempDir()
	h, err := history.Open(ctx, filepath.Join(dir, "h.db"), secrets.New(secrets.NewMemoryKeyring(), dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	edit := NewEditService(m, h, nil, quietLog())
	SetEditSchemaCheck(edit, SchemaWriteCheck(svc))
	if _, err := edit.Create(ctx, "dev", "/svc/a", `{"port":"80"}`); domain.CodeOf(err) != domain.CodeSchemaInvalid || detail(err, "schema") != "Serviço" || detail(err, "pointer") != "/port" {
		t.Fatalf("create bloqueado %v", err)
	}
	if _, err := edit.Create(ctx, "dev", "/svc/a", `{"port":80}`); err != nil {
		t.Fatal(err)
	}
	if _, err := edit.Create(ctx, "prod", "/svc/b", `{"port":800}`); err != nil {
		t.Fatalf("aviso não bloqueia %v", err)
	}
	if _, err := edit.Create(ctx, "dev", "/outra", `não é json`); err != nil {
		t.Fatalf("fora das regras %v", err)
	}

	// lote: aviso marca a linha; bloqueio vira pulo
	b := NewBatchService(m, nil, nil, nil, quietLog())
	SetBatchSchemaCheck(b, SchemaPlanCheck(svc))
	sess := m.Get("prod")
	p, err := batch.PlanPut(ctx, sess.KV, []batch.Put{
		{Key: "/svc/c", Value: []byte(`{"port":"x"}`)},
		{Key: "/svc/d", Value: []byte(`{"port":900}`)},
		{Key: "/svc/e", Value: []byte(`{"port":1}`)},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	pv, err := b.store(ctx, "prod", p)
	if err != nil || pv.SchemaBlocked != 1 || pv.SchemaWarnings != 1 || pv.Counts.Skip != 1 || pv.Counts.Create != 2 {
		t.Fatalf("prévia %+v", pv)
	}
	if c := pv.Changes[0]; c.Key != "/svc/c" || c.Reason != batch.ReasonSchema || c.Schema == nil || !c.Schema.Block || c.Schema.First.Code != "type" {
		t.Fatalf("pulada %+v", c)
	}
	if c := pv.Changes[1]; c.Key != "/svc/d" || c.Schema == nil || c.Schema.Block || c.Schema.Issues != 1 {
		t.Fatalf("aviso %+v", c)
	}

	// duplicar para dentro do schema: o valor da origem é validado
	if _, err := edit.Duplicate(ctx, "dev", explorer.ID("/outra"), "/svc/copia"); domain.CodeOf(err) != domain.CodeSchemaInvalid {
		t.Fatalf("duplicar bloqueado %v", err)
	}
	if _, err := edit.Duplicate(ctx, "dev", explorer.ID("/svc/a"), "/svc/a2"); err != nil {
		t.Fatalf("duplicar válido %v", err)
	}

	// mover/renomear para dentro do schema: lê a origem e pula a inválida
	sess = m.Get("dev")
	p, err = batch.PlanMove(ctx, sess.KV, []batch.Source{{ID: explorer.ID("/outra")}, {ID: explorer.ID("/svc/a2")}},
		func(k string) string {
			if k == "/outra" {
				return "/svc/outra"
			}
			return "/svc/a3"
		}, batch.Options{})
	if err != nil {
		t.Fatal(err)
	}
	pv, err = b.store(ctx, "dev", p)
	if err != nil || pv.SchemaBlocked != 1 || pv.Counts.Create != 1 {
		t.Fatalf("mover %+v %v", pv, err)
	}
	if c := pv.Changes[0]; c.Key != "/svc/outra" || c.Reason != batch.ReasonSchema || c.Schema.ParseError == "" && c.Schema.Issues == 0 {
		t.Fatalf("mover pulada %+v", c)
	}

	// arquivo trocado por fora (restauração de backup): recarrega
	if err := os.WriteFile(path, []byte(`{"version":1,"schemas":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(path, future, future)
	if res, _ := svc.Validate(ctx, "dev", key, "json", `{"port":"80"}`); len(res.Schemas) != 0 {
		t.Fatalf("não recarregou %+v", res)
	}
	if l, _ := svc.List(ctx); len(l) != 0 {
		t.Fatalf("list %+v", l)
	}
	list, _ = svc.Save(ctx, schema.Schema{Name: "a", Text: `{}`})
	if l, err := svc.Delete(ctx, list[0].ID); err != nil || len(l) != 0 {
		t.Fatalf("delete %+v %v", l, err)
	}
}
