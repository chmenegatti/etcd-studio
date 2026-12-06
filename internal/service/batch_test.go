package service

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"etcdstudio/internal/audit"
	"etcdstudio/internal/batch"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/history"
	"etcdstudio/internal/secrets"
	"etcdstudio/internal/testutil/etcdtest"
)

func batchFixture(t *testing.T, readOnly bool) (*BatchService, *audit.Store, *etcdtest.Server) {
	svc, a, _, srv := batchFixtureH(t, readOnly)
	return svc, a, srv
}

func batchFixtureH(t *testing.T, readOnly bool) (*BatchService, *audit.Store, *history.Store, *etcdtest.Server) {
	t.Helper()
	srv := etcdtest.Start(t)
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	c := domain.Connection{ID: "c1", Name: "Pagamentos HML", Environment: "hml", Endpoints: []string{srv.Endpoint}, ReadOnly: readOnly}.Normalize()
	if _, err := m.Connect(context.Background(), c, etcd.Credentials{}); err != nil {
		t.Fatal(err)
	}
	a, err := audit.Open(context.Background(), filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	dir := t.TempDir()
	h, err := history.Open(context.Background(), filepath.Join(dir, "h.db"), secrets.New(secrets.NewMemoryKeyring(), dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	return NewBatchService(m, a, h, nil, quietLog()), a, h, srv
}

// Exclusão em lote guarda os valores no histórico local (como a simples).
func TestBatchDeleteKeepsValuesInHistory(t *testing.T) {
	svc, _, h, srv := batchFixtureH(t, false)
	c := srv.Client(t)
	ctx := context.Background()
	_, _ = c.Put(ctx, "/h/a", `{"senha":"x"}`)
	_, _ = c.Put(ctx, "/h/b", "2")
	pv, _ := svc.PlanDelete(ctx, "c1", []batch.Source{{ID: explorer.ID("/h/"), IsDir: true}})
	if rep, err := svc.Apply(ctx, pv.PlanID, ""); err != nil || rep.Done != 2 {
		t.Fatalf("%+v %v", rep, err)
	}
	l, _ := h.List(ctx, "c1", explorer.ID("/h/a"), 0)
	if len(l) != 1 || l[0].Action != history.ActionDelete || l[0].RevBefore == 0 {
		t.Fatalf("histórico: %+v", l)
	}
	v, err := h.Values(ctx, "c1", l[0].ID)
	if err != nil || v.Before != `{"senha":"x"}` {
		t.Fatalf("valor recuperável: %+v %v", v, err)
	}
}

func TestBatchServiceReportAndAudit(t *testing.T) {
	svc, a, srv := batchFixture(t, false)
	c := srv.Client(t)
	ctx := context.Background()
	for i := range 100 {
		_, _ = c.Put(ctx, fmt.Sprintf("/lote/k%03d", i), "v")
	}
	pv, err := svc.PlanDelete(ctx, "c1", []batch.Source{{ID: explorer.ID("/lote/"), IsDir: true}})
	if err != nil || pv.Counts.Delete != 100 || pv.Atomic || len(pv.Changes) != 100 {
		t.Fatalf("prévia: %+v %v", pv.Counts, err)
	}
	// Alguém altera uma chave no meio, depois da prévia.
	_, _ = c.Put(ctx, "/lote/k042", "mudou")

	rep, err := svc.Apply(ctx, pv.PlanID, "")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Done != 99 || rep.Failed != 1 || rep.OperationID == 0 {
		t.Fatalf("relatório: %+v", rep)
	}
	ops, _ := a.List(ctx, audit.Filter{ConnID: "c1"})
	if len(ops) != 1 || ops[0].Status != audit.StatusPartial || ops[0].Failed != 1 || ops[0].Done != 99 ||
		ops[0].ConnName != "Pagamentos HML" || ops[0].Environment != "hml" || ops[0].Summary != "/lote/" {
		t.Fatalf("audit: %+v", ops)
	}
	probs, _ := a.Items(ctx, rep.OperationID, true, 0)
	if len(probs) != 1 || probs[0].Key != "/lote/k042" || probs[0].ErrorCode != string(domain.CodeConflict) {
		t.Fatalf("itens com problema no audit: %+v", probs)
	}
	// Uso único.
	if _, err := svc.Apply(ctx, pv.PlanID, ""); domain.CodeOf(err) != domain.CodePlanExpired {
		t.Fatalf("reaplicar: %v", err)
	}
}

func TestBatchServiceMoveRenameAndExpiry(t *testing.T) {
	svc, _, srv := batchFixture(t, false)
	c := srv.Client(t)
	ctx := context.Background()
	_, _ = c.Put(ctx, "/a/x", "1")
	_, _ = c.Put(ctx, "/a/sub/y", "2")
	var moved map[string]string
	SetBatchMoved(svc, func(connID string, m map[string]string) { moved = m })
	pv, err := svc.PlanMove(ctx, "c1", []batch.Source{{ID: explorer.ID("/a/sub/"), IsDir: true}}, explorer.ID("/b"), batch.Options{})
	if err != nil || pv.Counts.Create != 1 || pv.Changes[0].Key != "/b/sub/y" || pv.Summary != "/a/sub/ → /b/" {
		t.Fatalf("mover: %+v %v", pv, err)
	}
	if rep, err := svc.Apply(ctx, pv.PlanID, ""); err != nil || rep.Done != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	// a documentação acompanha a chave e a pasta (esvaziada)
	if len(moved) != 2 || moved[explorer.ID("/a/sub/y")] != explorer.ID("/b/sub/y") || moved[explorer.ID("/a/sub/")] != explorer.ID("/b/sub/") {
		t.Fatalf("movidas: %v", moved)
	}
	// pasta com chave pulada (destino existe) não leva a documentação da pasta
	_, _ = c.Put(ctx, "/a/p/1", "1")
	_, _ = c.Put(ctx, "/a/p/2", "2")
	_, _ = c.Put(ctx, "/c/p/2", "x")
	pv, err = svc.PlanMove(ctx, "c1", []batch.Source{{ID: explorer.ID("/a/p/"), IsDir: true}}, explorer.ID("/c"), batch.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apply(ctx, pv.PlanID, ""); err != nil {
		t.Fatal(err)
	}
	if len(moved) != 1 || moved[explorer.ID("/a/p/1")] != explorer.ID("/c/p/1") {
		t.Fatalf("pasta parcial: %v", moved)
	}
	pv, err = svc.PlanRename(ctx, "c1", batch.Source{ID: explorer.ID("/a/x")}, "/a/renomeada", batch.Options{})
	if err != nil || !pv.Atomic || pv.Counts.Create != 1 || pv.Counts.Delete != 1 {
		t.Fatalf("renomear: %+v %v", pv, err)
	}
	svc.now = func() time.Time { return time.Now().Add(planTTL + time.Minute) }
	if _, err := svc.Apply(ctx, pv.PlanID, ""); domain.CodeOf(err) != domain.CodePlanExpired {
		t.Fatalf("expirada: %v", err)
	}
	if r, _ := c.Get(ctx, "/a/x"); len(r.Kvs) != 1 {
		t.Fatal("prévia expirada foi aplicada")
	}
}

func TestBatchServiceReadOnly(t *testing.T) {
	svc, _, srv := batchFixture(t, true)
	c := srv.Client(t)
	_, _ = c.Put(context.Background(), "/k", "v")
	_, err := svc.PlanDelete(context.Background(), "c1", []batch.Source{{ID: explorer.ID("/k")}})
	if domain.CodeOf(err) != domain.CodeReadOnly {
		t.Fatalf("somente leitura: %v", err)
	}
}

func TestEditServiceWritesAudit(t *testing.T) {
	svc, srv := editFixture(t, false)
	a, err := audit.Open(context.Background(), filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	svc.audit = a
	ctx := context.Background()
	_ = srv
	res, err := svc.Create(ctx, "c1", "/novo", "x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, "c1", res.KeyID, "y", res.ModRevision); err != nil {
		t.Fatal(err)
	}
	ops, _ := a.List(ctx, audit.Filter{})
	if len(ops) != 2 || ops[0].Kind != audit.KindSave || ops[1].Kind != audit.KindCreate || ops[0].Summary != "/novo" {
		t.Fatalf("audit das edições: %+v", ops)
	}
}

// Excluir valores grandes em lote: o histórico guarda até o teto por
// operação; o resto é contado no relatório (memória e disco limitados).
func TestBatchDeleteHistoryBudget(t *testing.T) {
	defer func(b int64) { historyBudget = b }(historyBudget)
	historyBudget = 3 << 20
	svc, _, h, srv := batchFixtureH(t, false)
	c := srv.Client(t)
	ctx := context.Background()
	v := strings.Repeat("x", 1<<20)
	for i := range 5 {
		if _, err := c.Put(ctx, fmt.Sprintf("/big/k%d", i), v); err != nil {
			t.Fatal(err)
		}
	}
	pv, _ := svc.PlanDelete(ctx, "c1", []batch.Source{{ID: explorer.ID("/big/"), IsDir: true}})
	rep, err := svc.Apply(ctx, pv.PlanID, "")
	if err != nil || rep.Done != 5 || rep.ValuesNotKept != 2 {
		t.Fatalf("relatório: done=%d naoGuardados=%d err=%v", rep.Done, rep.ValuesNotKept, err)
	}
	kept := 0
	for i := range 5 {
		l, _ := h.List(ctx, "c1", explorer.ID(fmt.Sprintf("/big/k%d", i)), 0)
		for _, e := range l {
			if e.HasBefore {
				kept += e.SizeBefore
			}
		}
	}
	if kept > 3<<20 {
		t.Fatalf("histórico passou do teto: %d bytes", kept)
	}
}
