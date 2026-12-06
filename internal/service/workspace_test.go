package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"etcdstudio/internal/audit"
	"etcdstudio/internal/batch"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/store"
	"etcdstudio/internal/testutil/etcdtest"
	"etcdstudio/internal/tmpl"
	"etcdstudio/internal/workspace"
)

func TestWorkspaceService(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	ws, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	conns := store.NewConnectionsAt(ws.File(FileConnections))
	docs := store.NewKeyDocsAt(ws.File(FileKeyDocs))
	var left, entered int
	var purged []string
	dirty := 0
	svc := NewWorkspaceService(ws, WorkspaceHooks{
		Leave:      func() { left++ },
		Entered:    func() { entered++ },
		Unsaved:    func() int { return dirty },
		Purge:      func(id string) { purged = append(purged, id) },
		Disconnect: func(string) {},
	}, func(string, any) {}, quietLog())

	a := domain.Connection{ID: "c1", Name: "Um", Endpoints: []string{"http://127.0.0.1:1"}}
	b := domain.Connection{ID: "c2", Name: "Dois", Endpoints: []string{"http://127.0.0.1:1"}}
	_ = conns.Upsert(a)
	_ = conns.Upsert(b)
	if _, err := docs.Update("c1", explorer.ID("/k"), func(d *store.KeyDoc) error { d.Owner = "time A"; return nil }); err != nil {
		t.Fatal(err)
	}
	w, err := svc.Create(ctx, "Projeto", "", true)
	if err != nil {
		t.Fatal(err)
	}

	// mover c1 para o novo: sai daqui com a documentação
	if err := svc.MoveConnection(ctx, "c1", w.ID); err != nil {
		t.Fatal(err)
	}
	if l, _, _ := conns.List(); len(l) != 1 || l[0].ID != "c2" {
		t.Fatalf("origem %+v", l)
	}
	if d, _ := docs.Connection("c1"); len(d) != 0 {
		t.Fatalf("documentação ficou %+v", d)
	}
	list, _ := svc.List(ctx)
	if list.Active != workspace.DefaultID || len(list.Workspaces) != 2 || list.Workspaces[1].Connections != 1 {
		t.Fatalf("lista %+v", list)
	}

	// trocar com edição não salva pede confirmação
	dirty = 1
	if err := svc.Switch(ctx, w.ID, false); domain.CodeOf(err) != domain.CodeConfirmation || detail(err, "reason") != "unsaved" {
		t.Fatalf("não salvo %v", err)
	}
	if err := svc.Switch(ctx, w.ID, true); err != nil || left != 1 || entered != 1 {
		t.Fatalf("trocar %v %d %d", err, left, entered)
	}
	// os stores passam a ler a pasta do novo
	if l, _, _ := conns.List(); len(l) != 1 || l[0].ID != "c1" {
		t.Fatalf("conexões do novo %+v", l)
	}
	if d, _ := docs.Connection("c1"); d[explorer.ID("/k")].Owner != "time A" {
		t.Fatalf("documentação no novo %+v", d)
	}

	// c2 restaurado também aqui (mesmo ID): compartilhado, não é apagado
	_ = conns.Upsert(b)
	if !ConnectionElsewhere(svc, "c2") || ConnectionElsewhere(svc, "c1") {
		t.Fatal("compartilhada")
	}
	_ = svc.Switch(ctx, workspace.DefaultID, true)
	if err := svc.Delete(ctx, w.ID, "errado"); domain.CodeOf(err) != domain.CodeConfirmation {
		t.Fatalf("confirmação %v", err)
	}
	if err := svc.Delete(ctx, w.ID, "Projeto"); err != nil {
		t.Fatal(err)
	}
	if len(purged) != 1 || purged[0] != "c1" {
		t.Fatalf("purge %v (c2 continua no padrão)", purged)
	}
	if err := svc.Delete(ctx, workspace.DefaultID, ""); detail(err, "reason") != "workspace_default" {
		t.Fatalf("padrão %v", err)
	}
	if _, err := filepath.Abs(root); err != nil {
		t.Fatal(err)
	}
}

func TestTemplateAndDocs(t *testing.T) {
	srv := etcdtest.Start(t)
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	ctx := context.Background()
	if _, err := m.Connect(ctx, domain.Connection{ID: "dev", Name: "Local", Environment: domain.EnvDev, Endpoints: []string{srv.Endpoint}}.Normalize(), etcd.Credentials{}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	al, err := audit.Open(ctx, filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = al.Close() })
	b := NewBatchService(m, al, nil, nil, quietLog())
	svc := NewTemplateService(store.NewTemplatesAt(func() string { return filepath.Join(dir, FileTemplates) }), m, b, quietLog())

	if _, err := svc.Save(ctx, tmpl.Template{Name: "x", Entries: []tmpl.Entry{{Key: "/{{nada}}"}}}); detail(err, "reason") != "template_undeclared" {
		t.Fatalf("não declarada %v", err)
	}
	list, err := svc.Save(ctx, tmpl.Template{Name: "Serviço", Variables: []tmpl.Variable{{Name: "service", Required: true}, {}},
		Entries: []tmpl.Entry{{Key: "/svc/{{service}}/{{env}}/config", Value: `{"name":"{{service}}"}`}, {Key: "/svc/{{service}}/conn", Value: "{{connection}}"}, {}}})
	if err != nil || len(list) != 1 || len(list[0].Entries) != 2 || len(list[0].Variables) != 1 {
		t.Fatalf("salvar %+v %v", list, err)
	}
	id := list[0].ID
	if _, err := svc.Plan(ctx, "dev", id, map[string]string{}, false); detail(err, "reason") != "template_var_required" {
		t.Fatalf("obrigatória %v", err)
	}
	r, err := svc.Render(ctx, "dev", list[0], map[string]string{"service": "api"})
	if err != nil || r[0].Key != "/svc/api/dev/config" || r[1].Value != "Local" {
		t.Fatalf("render %+v %v", r, err)
	}
	pv, err := svc.Plan(ctx, "dev", id, map[string]string{"service": "api"}, false)
	if err != nil || pv.Counts.Create != 2 || pv.Kind != "template" || pv.Summary != "Serviço" {
		t.Fatalf("plano %+v %v", pv, err)
	}
	rep, err := b.Apply(ctx, pv.PlanID, "")
	if err != nil || rep.Done != 2 {
		t.Fatalf("aplicar %+v %v", rep, err)
	}
	// de novo: as duas já existem com o mesmo valor → puladas
	pv, _ = svc.Plan(ctx, "dev", id, map[string]string{"service": "api"}, false)
	if pv.Counts.Skip != 2 || pv.Changes[0].Reason != batch.ReasonUnchanged {
		t.Fatalf("repetido %+v", pv)
	}
	// rascunho a partir da pasta
	fp, err := svc.FromPrefix(ctx, "dev", explorer.ID("/svc/api/"))
	if err != nil || fp.Template.Name != "api" || len(fp.Template.Entries) != 2 || fp.Template.Entries[0].Key != "{{base}}conn" {
		t.Fatalf("da pasta %+v %v", fp, err)
	}
	if err := tmpl.Check(fp.Template); err != nil {
		t.Fatalf("rascunho inválido %v", err)
	}

	// documentação
	ds := NewKeyDocsService(store.NewKeyDocsAt(func() string { return filepath.Join(dir, FileKeyDocs) }), quietLog())
	k := explorer.ID("/svc/api/conn")
	d, err := ds.Save(ctx, "dev", k, "Conexão do serviço\nmais texto", "Time API", []string{"infra", " Infra ", "db"}, []string{" /svc/db/url ", "/svc/db/url"})
	if err != nil || len(d.Tags) != 2 || len(d.Links) != 1 {
		t.Fatalf("salvar doc %+v %v", d, err)
	}
	d, _ = ds.AddComment(ctx, "dev", k, "trocar em março")
	if len(d.Comments) != 1 {
		t.Fatal(d)
	}
	sums, _ := ds.List(ctx, "dev")
	if len(sums) != 1 || sums[0].Summary != "Conexão do serviço" || sums[0].Comments != 1 {
		t.Fatalf("lista %+v", sums)
	}
	d, _ = ds.DeleteComment(ctx, "dev", k, d.Comments[0].ID)
	_, _ = ds.Save(ctx, "dev", k, "", "", nil, nil)
	if sums, _ := ds.List(ctx, "dev"); len(sums) != 0 {
		t.Fatalf("vazia não saiu %+v", sums)
	}
	if _, err := ds.AddComment(ctx, "dev", k, "  "); detail(err, "reason") != "doc_comment_empty" {
		t.Fatalf("comentário vazio %v", err)
	}
}
