package service

import (
	"bufio"
	"context"
	"os"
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
	"etcdstudio/internal/transfer"
)

// Pronto quando (E10): alteração no destino entre o diff e a sincronização
// vira conflito — na prévia (pulada) e depois dela (falha na transação).
func TestEnvDiffSyncDetectsConflicts(t *testing.T) {
	ctx := context.Background()
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	data := map[string]map[string]string{
		"dev": {"/app/dev/a": "1", "/app/dev/b": "novo", "/app/dev/c": "igual", "/app/dev/s": "s1", "/app/dev/z": "z1", "/app/dev/port": "8080"},
		"hml": {"/app/hml/a": "0", "/app/hml/c": "igual", "/app/hml/s": "s0", "/app/hml/z": "z0", "/app/hml/x": "só hml", "/app/hml/port": "8080"},
	}
	var hmlEndpoint string
	for _, env := range []string{"dev", "hml"} {
		srv := etcdtest.Start(t)
		c := srv.Client(t)
		for k, v := range data[env] {
			if _, err := c.Put(ctx, k, v); err != nil {
				t.Fatal(err)
			}
		}
		if env == "hml" {
			hmlEndpoint = srv.Endpoint
		}
		conn := domain.Connection{ID: env, Name: "Cluster " + env, Environment: domain.Environment(env), Endpoints: []string{srv.Endpoint}}.Normalize()
		if _, err := m.Connect(ctx, conn, etcd.Credentials{}); err != nil {
			t.Fatal(err)
		}
	}
	ro := domain.Connection{ID: "ro", Name: "HML (leitura)", Environment: "prod", Endpoints: []string{hmlEndpoint}, ReadOnly: true}.Normalize()
	if _, err := m.Connect(ctx, ro, etcd.Credentials{}); err != nil {
		t.Fatal(err)
	}
	a, err := audit.Open(ctx, filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	bs := NewBatchService(m, a, nil, nil, quietLog())
	u := &diffUpdates{}
	svc := NewEnvDiffService(m, store.NewDiffIgnores(filepath.Join(t.TempDir(), "ig.json")), bs, u.add, quietLog())
	compare := func(src DiffSide, tgtConn string) string {
		t.Helper()
		st, err := svc.Start(ctx, DiffRequest{Sides: []DiffSide{src, {ConnID: tgtConn, PrefixID: explorer.ID("/app/hml/")}}})
		if err != nil {
			t.Fatal(err)
		}
		if f := u.final(t, st.DiffID); f.State != "done" {
			t.Fatalf("comparação %+v", f)
		}
		return st.DiffID
	}
	devSide := DiffSide{ConnID: "dev", PrefixID: explorer.ID("/app/dev/")}
	id := compare(devSide, "hml")
	// contagem por destino na página de linhas: a, b, s, z escritas; x só no destino
	if pg, _ := svc.Rows(ctx, id, RowQuery{Status: "changes"}); len(pg.Targets) != 2 || pg.Targets[1] != (SyncCount{Writes: 4, Extra: 1}) {
		t.Fatalf("contagem por destino %+v", pg.Targets)
	}
	dev, _ := m.Session("dev")
	hml, _ := m.Session("hml")

	// depois do diff: destino z e origem s mudam
	_, _ = hml.KV.Put(ctx, "/app/hml/z", "mudou no destino")
	_, _ = dev.KV.Put(ctx, "/app/dev/s", "mudou na origem")

	pv, err := svc.PlanSync(ctx, SyncRequest{DiffID: id, Target: 1})
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]string{}
	for _, c := range pv.Changes {
		actions[c.Key] = c.Action + ":" + c.Reason
	}
	want := map[string]string{
		"/app/hml/a": "update:", "/app/hml/b": "create:",
		"/app/hml/z": "skip:target_changed", "/app/hml/s": "skip:source_changed",
	}
	if len(actions) != len(want) {
		t.Fatalf("prévia %v", actions)
	}
	for k, v := range want {
		if actions[k] != v {
			t.Fatalf("prévia %s = %q, quer %q (%v)", k, actions[k], v, actions)
		}
	}
	if pv.Kind != audit.KindSync || pv.Changes[len(pv.Changes)-1].Source == "" {
		t.Fatalf("prévia %+v", pv)
	}

	// depois da prévia: destino a muda → conflito na aplicação, b continua
	_, _ = hml.KV.Put(ctx, "/app/hml/a", "mudou depois da prévia")
	// sem o nome do destino (ou errado): recusado no backend, e a prévia continua valendo
	for _, typed := range []string{"", "cluster hml"} {
		if _, err := bs.Apply(ctx, pv.PlanID, typed); domain.CodeOf(err) != domain.CodeConfirmation {
			t.Fatalf("confirmação %q: %v", typed, err)
		}
	}
	rep, err := bs.Apply(ctx, pv.PlanID, "Cluster hml")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Done != 1 || rep.Failed != 1 || rep.Skipped != 2 {
		t.Fatalf("relatório %+v", rep)
	}
	for _, r := range rep.Results {
		if r.Key == "/app/hml/a" && (r.Status != batch.Failed || r.ErrorCode != string(domain.CodeConflict)) {
			t.Fatalf("a deveria ser conflito: %+v", r)
		}
	}
	if g, _ := hml.KV.Get(ctx, "/app/hml/a"); string(g.Kvs[0].Value) != "mudou depois da prévia" {
		t.Fatal("conflito não pode sobrescrever")
	}
	if g, _ := hml.KV.Get(ctx, "/app/hml/b"); len(g.Kvs) != 1 || string(g.Kvs[0].Value) != "novo" {
		t.Fatal("b deveria ser criada")
	}
	if g, _ := hml.KV.Get(ctx, "/app/hml/x"); len(g.Kvs) != 1 {
		t.Fatal("x não deveria ser excluída sem a opção")
	}
	ops, _ := a.List(ctx, audit.Filter{})
	if len(ops) != 1 || ops[0].Kind != audit.KindSync || ops[0].ConnID != "hml" || ops[0].Failed != 1 || ops[0].Status != audit.StatusOf(4, 1, 1, 2, false) {
		t.Fatalf("audit %+v", ops)
	}
	items, _ := a.Items(ctx, ops[0].ID, true, 10)
	found := false
	for _, it := range items {
		found = found || (it.Key == "/app/hml/a" && it.ErrorCode == string(domain.CodeConflict))
	}
	if !found {
		t.Fatalf("conflito fora do audit trail: %+v", items)
	}

	// comparação nova: excluir as que sobram; marcadas avulsas
	id = compare(devSide, "hml")
	pv, err = svc.PlanSync(ctx, SyncRequest{DiffID: id, Target: 1, RelIDs: []string{explorer.ID("x"), explorer.ID("c")}})
	if err != nil {
		t.Fatal(err)
	}
	if pv.Counts.Skip != 2 || pv.Changes[0].Reason == "" {
		t.Fatalf("marcadas sem a opção: %+v", pv.Changes)
	}
	bs.Discard(ctx, pv.PlanID)
	pv, _ = svc.PlanSync(ctx, SyncRequest{DiffID: id, Target: 1, Options: batch.Options{DeleteExtra: true}})
	if pv.Counts.Delete != 1 || !pv.Options.DeleteExtra {
		t.Fatalf("excluir as que sobram: %+v", pv)
	}
	if rep, _ := bs.Apply(ctx, pv.PlanID, "Cluster hml"); rep.Failed != 0 {
		t.Fatalf("aplicar %+v", rep)
	}
	if g, _ := hml.KV.Get(ctx, "/app/hml/x"); len(g.Kvs) != 0 {
		t.Fatal("x deveria ser excluída")
	}

	// audit: a chave de origem fica registrada (From)
	if items, _ := a.Items(ctx, ops[0].ID, false, 10); func() bool {
		for _, it := range items {
			if it.Key == "/app/hml/b" {
				return it.From != "/app/dev/b"
			}
		}
		return true
	}() {
		t.Fatalf("origem fora do audit: %+v", items)
	}

	// teto de bytes: recusado pelo tamanho visto na comparação, antes de ler
	saved := batch.MaxSyncBytes
	batch.MaxSyncBytes = 3
	if _, err := svc.PlanSync(ctx, SyncRequest{DiffID: id, Target: 1}); domain.CodeOf(err) != domain.CodeValueTooLarge {
		t.Fatalf("teto de bytes: %v", err)
	}
	batch.MaxSyncBytes = saved

	// mesma conexão, uma pasta dentro da outra: recusado
	idSelf, err := svc.Start(ctx, DiffRequest{Sides: []DiffSide{{ConnID: "hml", PrefixID: explorer.ID("/app/")}, {ConnID: "hml", PrefixID: explorer.ID("/app/hml/")}}})
	if err != nil {
		t.Fatal(err)
	}
	u.final(t, idSelf.DiffID)
	if _, err := svc.PlanSync(ctx, SyncRequest{DiffID: idSelf.DiffID, Target: 1}); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("pastas sobrepostas: %v", err)
	}

	// marcada duas vezes: uma escrita só
	if pv, _ := svc.PlanSync(ctx, SyncRequest{DiffID: id, Target: 1, RelIDs: []string{explorer.ID("x"), explorer.ID("x")}}); pv.Counts.Total != 1 {
		t.Fatalf("marcada repetida: %+v", pv.Counts)
	}

	// destino somente leitura bloqueia; destino arquivo não existe
	idRO := compare(devSide, "ro")
	if _, err := svc.PlanSync(ctx, SyncRequest{DiffID: idRO, Target: 1}); domain.CodeOf(err) != domain.CodeReadOnly {
		t.Fatalf("somente leitura: %v", err)
	}
	if _, err := svc.PlanSync(ctx, SyncRequest{DiffID: id, Target: 2}); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("destino inválido: %v", err)
	}

	// backup → cluster: o valor vem do arquivo
	path := filepath.Join(t.TempDir(), "b.etcdstudio")
	f, _ := os.Create(path)
	bw := bufio.NewWriter(f)
	w, _ := transfer.NewWriter(bw, transfer.KindStudio, transfer.StudioMeta{Connection: "dev", Environment: "dev"})
	_ = w.Write(transfer.Entry{Key: "/app/dev/port", Value: []byte("9999"), ModRevision: 2})
	_ = w.Close()
	_ = bw.Flush()
	_ = f.Close()
	idB := compare(DiffSide{File: path, PrefixID: explorer.ID("/app/dev/")}, "hml")
	pv, err = svc.PlanSync(ctx, SyncRequest{DiffID: idB, Target: 1, RelIDs: []string{explorer.ID("port")}})
	if err != nil || pv.Counts.Update != 1 {
		t.Fatalf("backup: %+v %v", pv, err)
	}
	if rep, _ := bs.Apply(ctx, pv.PlanID, "Cluster hml"); rep.Done != 1 {
		t.Fatalf("backup aplicar %+v", rep)
	}
	if g, _ := hml.KV.Get(ctx, "/app/hml/port"); string(g.Kvs[0].Value) != "9999" {
		t.Fatal("valor do backup não gravado")
	}
}
