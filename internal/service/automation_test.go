package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"etcdstudio/internal/automation"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/store"
)

func waitRun(t *testing.T, svc *AutomationService, routineID string) automation.Run {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		runs, _ := svc.Runs(context.Background(), routineID)
		if len(runs) > 0 && runs[0].Status != automation.StatusRunning {
			svc.mu.Lock()
			_, busy := svc.active[routineID]
			svc.mu.Unlock()
			if !busy {
				return runs[0]
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("a rotina não terminou")
	return automation.Run{}
}

func TestAutomationService(t *testing.T) {
	bs, a, srv := batchFixture(t, false)
	c := srv.Client(t)
	ctx := context.Background()
	for k, v := range map[string]string{"/src/a": "1", "/src/b": "2", "/dst/a": "1", "/dst/c": "9"} {
		_, _ = c.Put(ctx, k, v)
	}
	m := bs.sessions
	diff := NewEnvDiffService(m, store.NewDiffIgnores(filepath.Join(t.TempDir(), "ig.json")), bs, func(DiffUpdate) {}, quietLog())
	dir := t.TempDir()
	tr := NewTransferService(m, bs, a, "test", map[string]func() string{FileSettings: fixedPath(filepath.Join(dir, FileSettings))}, func(TransferProgress) {}, quietLog())
	_ = os.WriteFile(filepath.Join(dir, FileSettings), []byte(`{"language":"pt-BR"}`), 0o600)
	conns := map[string]domain.Connection{
		"c1":   {ID: "c1", Name: "Pagamentos HML", Environment: "hml"},
		"prod": {ID: "prod", Name: "Produção", Environment: domain.EnvProd},
	}
	var mu sync.Mutex
	var events []automation.Run
	clock := time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local)
	svc := NewAutomationService(store.NewRoutinesAt(fixedPath(filepath.Join(dir, FileAutomations))), store.NewRunsAt(fixedPath(filepath.Join(dir, FileAutomationRun))), AutomationDeps{
		Conn: func(id string) (domain.Connection, error) {
			if c, ok := conns[id]; ok {
				return c, nil
			}
			return domain.Connection{}, domain.NewError(domain.CodeNotFound, "x")
		},
		Ensure: func(ctx context.Context, id string) error { _, err := m.Session(id); return err },
		Export: tr.Export,
		Backup: tr.BackupConfig,
		Diff:   diff,
		Batch:  bs,
	}, func(_ string, d any) {
		mu.Lock()
		events = append(events, d.(automation.Run))
		mu.Unlock()
	}, quietLog())
	svc.now = func() time.Time { mu.Lock(); defer mu.Unlock(); clock = clock.Add(time.Second); return clock }

	// exportar, guardando só o arquivo mais novo
	out := t.TempDir()
	exp, err := svc.Save(ctx, automation.Routine{Name: "Exportar src", Kind: automation.KindExport, ConnID: "c1", PrefixID: explorer.ID("/src/"), Format: "json", Folder: out, KeepFiles: 1})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := svc.Run(ctx, exp.ID); err != nil {
			t.Fatal(err)
		}
		if r := waitRun(t, svc, exp.ID); r.Status != automation.StatusOK || r.Keys != 2 || r.File == "" {
			t.Fatalf("exportar: %+v", r)
		}
	}
	if files, _ := os.ReadDir(out); len(files) != 1 {
		t.Fatalf("arquivos guardados: %d", len(files))
	}

	// backup da configuração
	bk, _ := svc.Save(ctx, automation.Routine{Name: "Backup", Kind: automation.KindBackup, Folder: out})
	_, _ = svc.Run(ctx, bk.ID)
	if r := waitRun(t, svc, bk.ID); r.Status != automation.StatusOK || !strings.HasSuffix(r.File, ".etcdstudio-config") {
		t.Fatalf("backup: %+v", r)
	}

	// comparar
	cmp, err := svc.Save(ctx, automation.Routine{Name: "Comparar", Kind: automation.KindCompare, ConnID: "c1", PrefixID: explorer.ID("/src/"), TargetConnID: "c1", TargetPrefixID: explorer.ID("/dst/"), Format: "csv", Folder: out})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = svc.Run(ctx, cmp.ID)
	if r := waitRun(t, svc, cmp.ID); r.Status != automation.StatusOK || r.Identical != 1 || r.OnlySource != 1 || r.OnlyTarget != 1 || r.File == "" {
		t.Fatalf("comparar: %+v", r)
	}
	diff.mu.Lock()
	left := len(diff.diffs)
	diff.mu.Unlock()
	if left != 0 {
		t.Fatalf("comparação da rotina ficou guardada: %d", left)
	}

	// sincronizar com confirmação: fica pendente; o Change Preview aplica
	syn, _ := svc.Save(ctx, automation.Routine{Name: "Sincronizar", Kind: automation.KindSync, ConnID: "c1", PrefixID: explorer.ID("/src/"), TargetConnID: "c1", TargetPrefixID: explorer.ID("/dst/")})
	_, _ = svc.Run(ctx, syn.ID)
	r := waitRun(t, svc, syn.ID)
	if r.Status != automation.StatusPending || r.Changes != 1 {
		t.Fatalf("pendente: %+v", r)
	}
	if got, _ := c.Get(ctx, "/dst/b"); len(got.Kvs) != 0 {
		t.Fatal("pendente gravou no etcd")
	}
	pv, err := svc.PlanSync(ctx, r.ID)
	if err != nil || pv.Counts.Create != 1 || !strings.HasPrefix(pv.Summary, "Rotina Sincronizar:") {
		t.Fatalf("prévia: %+v %v", pv, err)
	}
	rep, err := bs.Apply(ctx, pv.PlanID, "Pagamentos HML")
	if err != nil || rep.Done != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	if err := svc.Applied(ctx, r.ID, rep.OperationID, rep.Done, rep.Failed, rep.Skipped); err != nil {
		t.Fatal(err)
	}
	if runs, _ := svc.Runs(ctx, syn.ID); runs[0].Status != automation.StatusApplied {
		t.Fatalf("aplicada: %+v", runs[0])
	}
	if err := svc.Dismiss(ctx, r.ID); domain.CodeOf(err) != domain.CodeConflict {
		t.Fatalf("descartar aplicada: %v", err)
	}

	// sem confirmação (HML) e excluindo o que sobra: aplica direto, com audit
	auto, _ := svc.Save(ctx, automation.Routine{Name: "Espelhar", Kind: automation.KindSync, ConnID: "c1", PrefixID: explorer.ID("/src/"), TargetConnID: "c1", TargetPrefixID: explorer.ID("/dst/"), DeleteExtra: true, NoConfirm: true})
	_, _ = svc.Run(ctx, auto.ID)
	if r := waitRun(t, svc, auto.ID); r.Status != automation.StatusOK || r.Done != 1 || r.OperationID == 0 {
		t.Fatalf("sem confirmação: %+v", r)
	}
	if got, _ := c.Get(ctx, "/dst/c"); len(got.Kvs) != 0 {
		t.Fatal("não excluiu a que sobra")
	}

	// recusas ao salvar
	bad := map[string]automation.Routine{
		"auto_noconfirm_prod": {Name: "x1", Kind: automation.KindSync, ConnID: "c1", TargetConnID: "prod", NoConfirm: true},
		"auto_same_folder":    {Name: "x2", Kind: automation.KindSync, ConnID: "c1", PrefixID: explorer.ID("/src/"), TargetConnID: "c1", TargetPrefixID: explorer.ID("/src/sub/")},
		"auto_conn_missing":   {Name: "x3", Kind: automation.KindExport, ConnID: "nada", Format: "json", Folder: out},
		"auto_name_taken":     {Name: "exportar SRC", Kind: automation.KindBackup, Folder: out},
	}
	for want, rt := range bad {
		_, err := svc.Save(ctx, rt)
		if d := (*domain.Error)(nil); err == nil || !asDomain(err, &d) || d.Details["reason"] != want {
			t.Errorf("%s: %v", want, err)
		}
	}

	// agenda: vencida roda sozinha como "schedule"
	StartAutomations(svc)
	defer StopAutomations(svc)
	sch, _ := svc.Save(ctx, automation.Routine{Name: "Agendada", Kind: automation.KindBackup, Folder: out, Enabled: true, Schedule: automation.Schedule{Mode: automation.ModeInterval, EveryMin: 10}})
	if ScheduledCount(svc) != 1 {
		t.Fatalf("agendadas: %d", ScheduledCount(svc))
	}
	svc.mu.Lock()
	svc.next[sch.ID] = time.Time{}.Add(time.Second) // vencida
	svc.mu.Unlock()
	svc.due()
	if r := waitRun(t, svc, sch.ID); r.Trigger != automation.TriggerSchedule || r.Status != automation.StatusOK {
		t.Fatalf("agendada: %+v", r)
	}
	if v, _ := svc.List(ctx); len(v) != 6 {
		t.Fatalf("lista: %d", len(v))
	}
	mu.Lock()
	n := len(events)
	mu.Unlock()
	if n < 2 {
		t.Fatal("sem eventos")
	}
}

func asDomain(err error, out **domain.Error) bool {
	d, ok := err.(*domain.Error)
	*out = d
	return ok
}

func fixedPath(p string) func() string { return func() string { return p } }
