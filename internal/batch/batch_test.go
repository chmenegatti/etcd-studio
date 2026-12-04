package batch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/testutil/etcdtest"
)

func put(t *testing.T, c *clientv3.Client, kv map[string]string) {
	t.Helper()
	for k, v := range kv {
		if _, err := c.Put(context.Background(), k, v); err != nil {
			t.Fatal(err)
		}
	}
}

func get(t *testing.T, c *clientv3.Client, k string) (string, bool) {
	t.Helper()
	r, err := c.Get(context.Background(), k)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Kvs) == 0 {
		return "", false
	}
	return string(r.Kvs[0].Value), true
}

func dir(p string) Source { return Source{ID: explorer.ID(p), IsDir: true} }
func key(k string) Source { return Source{ID: explorer.ID(k)} }

// faultyWriter falha a transação que tocar a chave envenenada (como um
// erro do servidor só para ela), para provar o relatório exato.
type faultyWriter struct {
	*clientv3.Client
	poison string
	err    error // nil: erro genérico
	reads  bool  // também falha leituras da chave
}

func (f faultyWriter) Txn(ctx context.Context) clientv3.Txn {
	return &faultyTxn{Txn: f.Client.Txn(ctx), poison: f.poison, err: f.err, reads: f.reads}
}

type faultyTxn struct {
	clientv3.Txn
	poison string
	err    error
	reads  bool
	hit    bool
}

func (t *faultyTxn) Then(ops ...clientv3.Op) clientv3.Txn {
	for _, op := range ops {
		if (t.reads || !op.IsGet()) && string(op.KeyBytes()) == t.poison {
			t.hit = true
		}
	}
	t.Txn = t.Txn.Then(ops...)
	return t
}

func (t *faultyTxn) If(cs ...clientv3.Cmp) clientv3.Txn { t.Txn = t.Txn.If(cs...); return t }

func (t *faultyTxn) Commit() (*clientv3.TxnResponse, error) {
	if t.hit {
		if t.err != nil {
			return nil, t.err
		}
		return nil, errors.New("falha injetada")
	}
	return t.Txn.Commit()
}

// Critério da E5: falha injetada no meio do lote aparece exatamente no
// relatório; as outras chaves do mesmo grupo são aplicadas.
func TestDeleteBatchInjectedFailureIsExact(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	kv := map[string]string{}
	for i := range 150 { // 3 grupos de exclusão
		kv[fmt.Sprintf("/app/k%03d", i)] = "v"
	}
	kv["/app/sub/a"] = "v"
	kv["/solta"] = "v"
	put(t, c, kv)

	p, err := PlanDelete(ctx, c, []Source{dir("/app/"), key("/solta"), key("/app/k000"), key("/nao-existe")})
	if err != nil {
		t.Fatal(err)
	}
	if p.Counts.Delete != 152 || p.Counts.Skip != 1 || p.Counts.Total != 153 {
		t.Fatalf("prévia: %+v", p.Counts) // k000 não repete; /nao-existe vira pulo
	}
	// Mudança depois da prévia: vira conflito, não exclusão às cegas.
	put(t, c, map[string]string{"/app/k120": "mudou"})

	var progress []int
	rep := Apply(ctx, faultyWriter{Client: c, poison: "/app/k077"}, p, func(done, total int) { progress = append(progress, done) })
	if rep.Done != 150 || rep.Failed != 2 || rep.Skipped != 1 || rep.Total != 153 {
		t.Fatalf("relatório: done=%d failed=%d skipped=%d", rep.Done, rep.Failed, rep.Skipped)
	}
	failed := map[string]string{}
	for _, r := range rep.Results {
		if r.Status == Failed {
			failed[r.Key] = r.ErrorCode
		}
	}
	if failed["/app/k077"] != string(domain.CodeInternal) || failed["/app/k120"] != string(domain.CodeConflict) || len(failed) != 2 {
		t.Fatalf("falhas: %v", failed)
	}
	if _, ok := get(t, c, "/app/k077"); !ok {
		t.Fatal("chave com falha injetada foi excluída")
	}
	if v, _ := get(t, c, "/app/k120"); v != "mudou" {
		t.Fatal("chave alterada depois da prévia foi excluída")
	}
	if _, ok := get(t, c, "/app/k076"); ok {
		t.Fatal("vizinha do mesmo grupo não foi excluída")
	}
	if len(progress) != 3 || progress[2] != 152 {
		t.Fatalf("progresso: %v", progress)
	}
}

func TestMoveAndRename(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	lease, _ := c.Grant(ctx, 600)
	put(t, c, map[string]string{"/src/cfg/a": "1", "/src/cfg/b/c": "2", "/src/solo": "3", "/dst/cfg/a": "existente"})
	if _, err := c.Put(ctx, "/src/leased", "L", clientv3.WithLease(lease.ID)); err != nil {
		t.Fatal(err)
	}

	tgt, err := MoveTarget([]Source{dir("/src/cfg/"), key("/src/solo"), key("/src/leased")}, "/dst/", '/')
	if err != nil {
		t.Fatal(err)
	}
	p, err := PlanMove(ctx, c, []Source{dir("/src/cfg/"), key("/src/solo"), key("/src/leased")}, tgt, Options{PreserveLease: true})
	if err != nil {
		t.Fatal(err)
	}
	byFrom := map[string]Change{}
	for _, ch := range p.Changes {
		byFrom[ch.From] = ch
	}
	if ch := byFrom["/src/cfg/a"]; ch.Action != Skip || ch.Reason != ReasonExists || ch.Key != "/dst/cfg/a" {
		t.Fatalf("destino existente deveria pular: %+v", ch)
	}
	if ch := byFrom["/src/cfg/b/c"]; ch.Action != Create || ch.Key != "/dst/cfg/b/c" {
		t.Fatalf("pasta mantém a estrutura: %+v", ch)
	}
	if p.Counts.Create != 3 || p.Counts.Delete != 3 || p.Counts.Skip != 1 {
		t.Fatalf("contagem: %+v", p.Counts)
	}
	rep := Apply(ctx, c, p, nil)
	if rep.Done != 3 || rep.Skipped != 1 {
		t.Fatalf("relatório: %+v", rep)
	}
	if v, _ := get(t, c, "/dst/cfg/a"); v != "existente" {
		t.Fatal("destino existente sobrescrito com política pular")
	}
	if _, ok := get(t, c, "/src/cfg/a"); !ok {
		t.Fatal("origem pulada foi excluída")
	}
	if _, ok := get(t, c, "/src/solo"); ok {
		t.Fatal("origem movida continua lá")
	}
	r, _ := c.Get(ctx, "/dst/leased")
	if len(r.Kvs) != 1 || r.Kvs[0].Lease != int64(lease.ID) {
		t.Fatalf("lease não preservado: %+v", r.Kvs)
	}

	// Sobrescrever + renomear pasta.
	tgt, _ = RenameTarget(dir("/src/cfg/"), "/dst/cfg", '/')
	p, _ = PlanMove(ctx, c, []Source{dir("/src/cfg/")}, tgt, Options{Overwrite: true})
	if p.Counts.Update != 1 || p.Counts.Delete != 1 {
		t.Fatalf("renomear com sobrescrita: %+v", p.Counts)
	}
	if rep := Apply(ctx, c, p, nil); rep.Done != 1 {
		t.Fatalf("%+v", rep)
	}
	if v, _ := get(t, c, "/dst/cfg/a"); v != "1" {
		t.Fatalf("sobrescrita: %q", v)
	}

	// Destino criado depois da prévia: conflito (nada sobrescrito).
	put(t, c, map[string]string{"/x/k": "x"})
	tgt, _ = RenameTarget(key("/x/k"), "/x/novo", '/')
	p, _ = PlanMove(ctx, c, []Source{key("/x/k")}, tgt, Options{})
	put(t, c, map[string]string{"/x/novo": "chegou antes"})
	rep = Apply(ctx, c, p, nil)
	if rep.Failed != 1 || rep.Results[0].ErrorCode != string(domain.CodeConflict) {
		t.Fatalf("destino criado depois: %+v", rep.Results)
	}
	if v, _ := get(t, c, "/x/novo"); v != "chegou antes" {
		t.Fatal("destino sobrescrito")
	}
}

func TestMoveValidation(t *testing.T) {
	if _, err := MoveTarget([]Source{dir("/a/")}, "/a/b/", '/'); domain.CodeOf(err) != domain.CodeInvalidMove {
		t.Fatalf("para dentro de si: %v", err)
	}
	if _, err := RenameTarget(dir("/a/"), "/a/b", '/'); domain.CodeOf(err) != domain.CodeInvalidMove {
		t.Fatalf("renomear para dentro de si: %v", err)
	}
	if _, err := RenameTarget(key("/a/k"), "/a/", '/'); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("chave com nome de pasta: %v", err)
	}
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	if _, err := PlanDelete(context.Background(), c, []Source{dir("")}); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("raiz inteira: %v", err)
	}
}

func TestApplyCanceledAndUnavailable(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	kv := map[string]string{}
	for i := range 200 {
		kv[fmt.Sprintf("/c/k%03d", i)] = "v"
	}
	put(t, c, kv)
	p, _ := PlanDelete(context.Background(), c, []Source{dir("/c/")})
	ctx, cancel := context.WithCancel(context.Background())
	rep := Apply(ctx, c, p, func(done, _ int) {
		if done >= 64 {
			cancel()
		}
	})
	if !rep.Canceled || rep.Done != 64 || rep.Skipped != 136 || rep.Failed != 0 {
		t.Fatalf("cancelado: done=%d skipped=%d failed=%d", rep.Done, rep.Skipped, rep.Failed)
	}
	for _, r := range rep.Results {
		if r.Status == Skipped && r.ErrorCode != string(domain.CodeCanceled) {
			t.Fatalf("pulo sem motivo: %+v", r)
		}
	}

	// Cluster fora do ar: interrompe depois de poucas falhas, o resto vira pulo.
	more := map[string]string{}
	for i := range 200 {
		more[fmt.Sprintf("/c/z%03d", i)] = "v"
	}
	put(t, c, more)
	p, _ = PlanDelete(context.Background(), c, []Source{dir("/c/")}) // 336 chaves, 6 grupos
	srv.Stop()
	defer func(d time.Duration) { opTimeout = d }(opTimeout)
	opTimeout = 500 * time.Millisecond
	start := time.Now()
	rep = Apply(context.Background(), c, p, nil)
	if time.Since(start) > 10*time.Second {
		t.Fatalf("demorou %s com o cluster fora do ar", time.Since(start))
	}
	// 3 grupos falham (abortAfter) e o resto é pulado com o motivo
	if rep.Done != 0 || rep.Failed != 3*deleteGroup || rep.Skipped != rep.Total-3*deleteGroup || rep.Results[rep.Total-1].ErrorCode == "" {
		t.Fatalf("indisponível: done=%d failed=%d skipped=%d", rep.Done, rep.Failed, rep.Skipped)
	}
}

// RBAC do etcd é por prefixo: permissão negada numa chave não interrompe o
// lote nem derruba as vizinhas; leitura negada no grupo de mover falha só a
// origem recusada.
func TestPermissionDeniedIsPerKey(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	kv := map[string]string{}
	for i := range 10 {
		kv[fmt.Sprintf("/p/k%d", i)] = "v"
	}
	put(t, c, kv)
	denied := status.Error(codes.PermissionDenied, "etcdserver: permission denied")

	p, _ := PlanDelete(ctx, c, []Source{dir("/p/")})
	rep := Apply(ctx, faultyWriter{Client: c, poison: "/p/k3", err: denied}, p, nil)
	if rep.Done != 9 || rep.Failed != 1 || rep.Skipped != 0 {
		t.Fatalf("excluir: done=%d failed=%d skipped=%d", rep.Done, rep.Failed, rep.Skipped)
	}
	for _, r := range rep.Results {
		if r.Status == Failed && (r.Key != "/p/k3" || r.ErrorCode != string(domain.CodePermissionDenied)) {
			t.Fatalf("falha errada: %+v", r)
		}
	}

	put(t, c, map[string]string{"/m/a": "1", "/m/b": "2", "/m/c": "3"})
	tgt, _ := MoveTarget([]Source{dir("/m/")}, "/n/", '/')
	p, _ = PlanMove(ctx, c, []Source{dir("/m/")}, tgt, Options{})
	rep = Apply(ctx, faultyWriter{Client: c, poison: "/m/b", err: denied, reads: true}, p, nil)
	if rep.Done != 2 || rep.Failed != 1 {
		t.Fatalf("mover com leitura negada: done=%d failed=%d", rep.Done, rep.Failed)
	}
	if v, _ := get(t, c, "/n/m/a"); v != "1" { // a pasta vai junto: /m/a → /n/m/a
		t.Fatal("vizinha não foi movida")
	}
	if _, ok := get(t, c, "/m/b"); !ok {
		t.Fatal("origem recusada sumiu")
	}
}

func TestPlanPutImport(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	put(t, c, map[string]string{"/i/igual": "v", "/i/difere": "antigo", "/i/muda-depois": "a"})
	puts := []Put{
		{Key: "/i/nova", Value: []byte{0, 0xff, 1}},
		{Key: "/i/igual", Value: []byte("v")},
		{Key: "/i/difere", Value: []byte("novo")},
		{Key: "/i/muda-depois", Value: []byte("b")},
		{Key: "", Value: []byte("x")},
		{Key: "/i/nova", Value: []byte("repetida")},
	}
	p, err := PlanPut(ctx, c, puts, false)
	if err != nil {
		t.Fatal(err)
	}
	if p.Counts.Create != 1 || p.Counts.Update != 0 || p.Counts.Skip != 5 {
		t.Fatalf("só novas: %+v", p.Counts)
	}
	p, _ = PlanPut(ctx, c, puts, true)
	reasons := map[string]string{}
	for _, ch := range p.Changes {
		reasons[ch.Key+"|"+ch.Action] = ch.Reason
	}
	if p.Counts.Create != 1 || p.Counts.Update != 2 || reasons["/i/igual|skip"] != ReasonUnchanged || reasons["|skip"] != ReasonInvalid {
		t.Fatalf("sobrescrever: %+v %v", p.Counts, reasons)
	}
	put(t, c, map[string]string{"/i/muda-depois": "alguém mudou"})
	p.KeepValues = 1 << 20
	rep := Apply(ctx, c, p, nil)
	if rep.Done != 2 || rep.Failed != 1 {
		t.Fatalf("relatório: done=%d failed=%d", rep.Done, rep.Failed)
	}
	if v, _ := get(t, c, "/i/nova"); v != "\x00\xff\x01" {
		t.Fatalf("binário: %q", v)
	}
	if v, _ := get(t, c, "/i/muda-depois"); v != "alguém mudou" {
		t.Fatal("sobrescreveu chave alterada depois da prévia")
	}
	for _, r := range rep.Results {
		if r.Key == "/i/difere" && string(r.Before) != "antigo" {
			t.Fatalf("valor anterior para o histórico: %q", r.Before)
		}
		if r.Key == "/i/nova" && r.Status == Done && r.Before != nil {
			t.Fatal("criar não tem valor anterior")
		}
	}
}

// Revisão da E7: gravações com valores grandes vão em grupos abaixo do
// limite de bytes do servidor (sem falhar e refazer chave a chave).
func TestPutGroupsBoundedByBytes(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	big := bytes.Repeat([]byte("x"), 400<<10)
	var puts []Put
	for i := 0; i < 10; i++ {
		puts = append(puts, Put{Key: fmt.Sprintf("/g/%02d", i), Value: big})
	}
	for i := 0; i < 100; i++ {
		puts = append(puts, Put{Key: fmt.Sprintf("/g/small/%03d", i), Value: []byte("v")})
	}
	p, err := PlanPut(ctx, c, puts, false)
	if err != nil {
		t.Fatal(err)
	}
	if g := Groups(p); g < 5 || g > 7 {
		t.Fatalf("grupos: %d", g)
	}
	cw := &countingWriter{Client: c}
	rep := Apply(ctx, cw, p, nil)
	commits := cw.writes
	if rep.Done != len(puts) || rep.Failed != 0 {
		t.Fatalf("done=%d failed=%d", rep.Done, rep.Failed)
	}
	if commits != Groups(p) {
		t.Fatalf("transações: %d, esperado %d (algum grupo foi refeito)", commits, Groups(p))
	}
}

// countingWriter conta as transações com gravação.
type countingWriter struct {
	*clientv3.Client
	writes int
}

func (w *countingWriter) Txn(ctx context.Context) clientv3.Txn {
	return &countingTxn{Txn: w.Client.Txn(ctx), w: w}
}

type countingTxn struct {
	clientv3.Txn
	w *countingWriter
}

func (t *countingTxn) If(cs ...clientv3.Cmp) clientv3.Txn { t.Txn = t.Txn.If(cs...); return t }

func (t *countingTxn) Then(ops ...clientv3.Op) clientv3.Txn {
	for _, op := range ops {
		if op.IsPut() {
			t.w.writes++
			break
		}
	}
	t.Txn = t.Txn.Then(ops...)
	return t
}

// A leitura da origem para no teto de bytes (não acumula tudo para depois
// recusar), e a revisão mudada desde a comparação pula a chave.
func TestPlanSyncBudgetAndRevisions(t *testing.T) {
	ctx := context.Background()
	c := etcdtest.Start(t).Client(t)
	put(t, c, map[string]string{"/s/a": "aaaa", "/s/b": "bbbb", "/d/b": "x"})
	ga, _ := c.Get(ctx, "/s/a")
	gb, _ := c.Get(ctx, "/s/b")
	gd, _ := c.Get(ctx, "/d/b")
	items := []SyncItem{
		{Src: "/s/a", Dst: "/d/a", SrcRev: ga.Kvs[0].ModRevision},
		{Src: "/s/b", Dst: "/d/b", SrcRev: gb.Kvs[0].ModRevision + 1, DstRev: gd.Kvs[0].ModRevision}, // origem "mudou"
	}
	saved := MaxSyncBytes
	MaxSyncBytes = 5
	if _, err := PlanSync(ctx, c, c, items); domain.CodeOf(err) != domain.CodeValueTooLarge {
		t.Fatalf("teto: %v", err)
	}
	MaxSyncBytes = saved
	p, err := PlanSync(ctx, c, c, items)
	if err != nil {
		t.Fatal(err)
	}
	if p.Changes[0].Action != Create || p.Changes[1].Reason != ReasonSourceChanged || p.Changes[0].Source != "/s/a" {
		t.Fatalf("plano %+v", p.Changes)
	}
}
