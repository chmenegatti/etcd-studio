package service

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"etcdstudio/internal/audit"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/etcdctl"
	"etcdstudio/internal/history"
	"etcdstudio/internal/secrets"
	"etcdstudio/internal/store"
	"etcdstudio/internal/testutil/etcdtest"
)

func TestTerminalService(t *testing.T) {
	srv := etcdtest.Start(t)
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	ctx := context.Background()
	for _, c := range []domain.Connection{
		{ID: "dev", Name: "Dev", Endpoints: []string{srv.Endpoint}},
		{ID: "prod", Name: "Prod", Environment: domain.EnvProd, Endpoints: []string{srv.Endpoint}},
		{ID: "ro", Name: "ro", Endpoints: []string{srv.Endpoint}, ReadOnly: true},
	} {
		if _, err := m.Connect(ctx, c.Normalize(), etcd.Credentials{}); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	a, err := audit.Open(ctx, filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	h, err := history.Open(ctx, filepath.Join(dir, "h.db"), secrets.New(secrets.NewMemoryKeyring(), dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	edit := NewEditService(m, h, nil, quietLog())
	adm := NewAdminService(m, NewMVCCService(m, nil, quietLog()), a, nil, quietLog())
	st := store.NewTerminal(filepath.Join(dir, "terminal.json"))
	var mu sync.Mutex
	var events []TerminalWatchEvent
	term := NewTerminalService(m, adm, edit, st, func(e TerminalWatchEvent) {
		mu.Lock()
		events = append(events, e)
		mu.Unlock()
	}, quietLog())
	t.Cleanup(func() { StopTerminal(term) })
	run := func(conn, line string, o ...TermRunOptions) TermResult {
		t.Helper()
		var opts TermRunOptions
		if len(o) > 0 {
			opts = o[0]
		}
		r, err := term.Run(ctx, conn, line, opts)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		return r
	}

	// put em dev: grava direto, pelo EditService (vai para o histórico local)
	if r := run("dev", "put /app/a 'valor 1'"); r.Status != TermDone || r.Output.Text != "OK" || r.Output.Notices[0].Code != "created" {
		t.Fatalf("put %+v", r)
	}
	run("dev", "put /app/b 2")
	run("dev", "put /app/a 'valor 2' --prev-kv")
	if hl, _ := edit.History(ctx, "dev", "L2FwcC9h"); len(hl.Entries) != 2 {
		t.Fatalf("histórico local %+v", hl)
	}

	// get com prefixo, json, table, count, limite padrão
	r := run("dev", "get /app --prefix")
	if r.Output.Kind != etcdctl.KindKVs || len(r.Output.KVs) != 2 || r.Output.KVs[0].Value != "valor 2" || r.Output.Text != "/app/a\nvalor 2\n/app/b\n2" {
		t.Fatalf("get %+v", r.Output)
	}
	if r := run("dev", "etcdctl get /app --prefix -w json --keys-only"); r.Output.Kind != etcdctl.KindJSON || !strings.Contains(r.Output.Text, `"key": "/app/b"`) || strings.Contains(r.Output.Text, "valor") {
		t.Fatalf("json %s", r.Output.Text)
	}
	if r := run("dev", "get /app --prefix --count-only"); r.Output.Text != "2" {
		t.Fatalf("count %q", r.Output.Text)
	}
	if r := run("dev", "get /app --prefix --limit 1 --sort-order descend"); len(r.Output.KVs) != 1 || r.Output.KVs[0].Key != "/app/b" || r.Output.Notices[0].Code != "more" {
		t.Fatalf("limite %+v", r.Output)
	}
	if r := run("dev", "get /nada"); r.Output.Notices[0].Code != "no_keys" {
		t.Fatalf("vazio %+v", r.Output)
	}

	// erros de leitura viram invalid_argument com motivo
	if _, err := term.Run(ctx, "dev", "get /a --endpoints=x:1", TermRunOptions{}); domain.CodeOf(err) != domain.CodeInvalidArgument || detail(err, "reason") != etcdctl.ErrContextFlag {
		t.Fatalf("flag de contexto %v", err)
	}
	if _, err := term.Run(ctx, "dev", "get /a --prefix --from-key", TermRunOptions{}); detail(err, "reason") != etcdctl.ErrFlagConflict {
		t.Fatalf("conflito %v", err)
	}

	// del vira Change Preview (lote); raiz inteira recusada
	if r := run("dev", "del /app --prefix"); r.Status != TermBatch || len(r.Batch) != 1 || !r.Batch[0].IsDir || r.Batch[0].ID != "L2FwcA" {
		t.Fatalf("del %+v", r)
	}
	if _, err := term.Run(ctx, "dev", `del "" --prefix`, TermRunOptions{}); detail(err, "reason") != etcdctl.ErrBadArg {
		t.Fatalf("raiz %v", err)
	}

	// somente leitura: escrita e admin recusadas no backend; leitura passa
	for _, line := range []string{"put /x 1", "del /x", "compaction 1"} {
		if _, err := term.Run(ctx, "ro", line, TermRunOptions{}); domain.CodeOf(err) != domain.CodeReadOnly {
			t.Fatalf("ro %s: %v", line, err)
		}
	}
	run("ro", "get /app --prefix")

	// PROD: put pede a chave digitada e grava só na revisão mostrada
	r = run("prod", "put /app/a 3")
	if r.Status != TermNeedsConfirm || r.Confirm.Expected != "/app/a" || !r.Confirm.Exists || r.Confirm.ExpectRev == 0 {
		t.Fatalf("confirmação prod %+v", r)
	}
	if _, err := term.Run(ctx, "prod", "put /app/a 3", TermRunOptions{Confirmed: true, Confirm: "errado", ExpectRev: r.Confirm.ExpectRev}); domain.CodeOf(err) != domain.CodeConfirmation {
		t.Fatalf("texto errado %v", err)
	}
	run("dev", "put /app/a mudou") // alguém mudou depois da confirmação
	if _, err := term.Run(ctx, "prod", "put /app/a 3", TermRunOptions{Confirmed: true, Confirm: "/app/a", ExpectRev: r.Confirm.ExpectRev}); domain.CodeOf(err) != domain.CodeConflict {
		t.Fatalf("conflito prod %v", err)
	}
	r = run("prod", "put /app/a 3")
	run("prod", "put /app/a 3", TermRunOptions{Confirmed: true, Confirm: "/app/a", ExpectRev: r.Confirm.ExpectRev})
	if r := run("dev", "get /app/a --print-value-only"); r.Output.Text != "3" {
		t.Fatalf("valor prod %q", r.Output.Text)
	}

	// admin: confirmação com o nome da conexão (o AdminService confere)
	r = run("dev", "compaction 3")
	if r.Status != TermNeedsConfirm || r.Confirm.Expected != "Dev" {
		t.Fatalf("compaction %+v", r)
	}
	if _, err := term.Run(ctx, "dev", "compaction 3", TermRunOptions{Confirmed: true, Confirm: "dev"}); domain.CodeOf(err) != domain.CodeConfirmation {
		t.Fatalf("compaction texto errado %v", err)
	}
	if r := run("dev", "compaction 3", TermRunOptions{Confirmed: true, Confirm: "Dev"}); r.Output.Text != "compacted revision 3" {
		t.Fatalf("compactou %+v", r.Output)
	}
	ops, _ := a.List(ctx, audit.Filter{ConnID: "dev"})
	if len(ops) == 0 || ops[0].Kind != audit.KindCompact {
		t.Fatalf("audit %+v", ops)
	}

	// defrag: executa só nos alvos que o diálogo mostrou
	r = run("dev", "defrag")
	if r.Status != TermNeedsConfirm || len(r.Confirm.Targets) != 1 {
		t.Fatalf("defrag %+v", r.Confirm)
	}
	shown := r.Confirm.Targets
	if _, err := term.Run(ctx, "dev", "defrag", TermRunOptions{Confirmed: true, Confirm: "Dev", Targets: []string{"http://outro:2379"}}); domain.CodeOf(err) != domain.CodeConflict || detail(err, "reason") != "targets_changed" {
		t.Fatalf("defrag alvos trocados %v", err)
	}
	if r := run("dev", "defrag", TermRunOptions{Confirmed: true, Confirm: "Dev", Targets: shown}); r.Output.Kind != etcdctl.KindTable || r.Output.Table.Rows[0][1] != "ok" {
		t.Fatalf("defrag %+v", r.Output)
	}
	if _, err := term.Run(ctx, "dev", "lease timetolive ffffffffffffffff", TermRunOptions{}); detail(err, "reason") != "bad_arg" {
		t.Fatalf("lease fora de int64 %v", err)
	}
	if r := run("dev", "put -w json /app/k 1"); r.Key != "/app/k" {
		t.Fatalf("put key %+v", r)
	}

	// leituras de cluster
	if r := run("dev", "member list"); r.Output.Kind != etcdctl.KindTable || len(r.Output.Table.Rows) != 1 || r.Output.Table.Rows[0][1] != "started" {
		t.Fatalf("member list %+v", r.Output)
	}
	if r := run("dev", "endpoint status -w table"); !strings.Contains(r.Output.Text, "| ENDPOINT") || r.Output.Table.Rows[0][6] != "true" {
		t.Fatalf("endpoint status %+v", r.Output)
	}
	if r := run("dev", "endpoint health"); !strings.Contains(r.Output.Text, "is healthy") {
		t.Fatalf("health %q", r.Output.Text)
	}
	if r := run("dev", "alarm list"); r.Output.Notices[0].Code != "no_alarms" {
		t.Fatalf("alarmes %+v", r.Output)
	}
	if r := run("dev", "alarm disarm"); r.Status != TermDone || r.Output.Notices[0].Code != "no_alarms" {
		t.Fatalf("disarm sem alarmes %+v", r)
	}
	if r := run("dev", "version"); !strings.Contains(r.Output.Text, "server: 3.") {
		t.Fatalf("version %q", r.Output.Text)
	}
	cli := srv.Client(t)
	lease, err := cli.Grant(ctx, 60)
	if err != nil {
		t.Fatal(err)
	}
	if r := run("dev", "lease list"); !strings.HasPrefix(r.Output.Text, "found 1 leases") {
		t.Fatalf("lease list %q", r.Output.Text)
	}
	if r := run("dev", "lease timetolive "+strconv.FormatInt(int64(lease.ID), 16)+" --keys"); !strings.Contains(r.Output.Text, "granted with TTL(60s)") {
		t.Fatalf("timetolive %q", r.Output.Text)
	}

	// member remove: confirma com o nome do membro e mostra o impacto
	members, _ := m.Get("dev").Members(ctx)
	r = run("dev", "member remove "+members[0].ID)
	if r.Status != TermNeedsConfirm || r.Confirm.Impact == nil || !r.Confirm.Impact.LastVoter || r.Confirm.Expected != MemberLabel(members[0]) {
		t.Fatalf("member remove %+v", r.Confirm)
	}

	// watch: eventos em lote até parar
	r = run("dev", "watch /w --prefix")
	if r.Status != TermWatch || r.WatchID == "" {
		t.Fatalf("watch %+v", r)
	}
	for i := 0; i < 3; i++ {
		if _, err := cli.Put(ctx, "/w/"+string(rune('a'+i)), "v"); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "3 eventos", func() bool {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, e := range events {
			n += len(e.Events)
		}
		return n == 3
	})
	term.StopWatch(ctx, r.WatchID)
	waitFor(t, "fim do watch", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(events) > 0 && events[len(events)-1].Done && events[len(events)-1].Reason == "stopped"
	})
	// teto de watches abertos
	var ids []string
	for i := 0; i < maxWatches; i++ {
		ids = append(ids, run("dev", "watch /teto").WatchID)
	}
	if _, err := term.Run(ctx, "dev", "watch /teto", TermRunOptions{}); detail(err, "reason") != "too_many_watches" {
		t.Fatalf("teto de watches %v", err)
	}
	for _, id := range ids {
		term.StopWatch(ctx, id)
	}
	mu.Lock()
	if events[0].Events[0].Type != "PUT" || events[0].Events[0].Key != "/w/a" {
		t.Fatalf("eventos %+v", events)
	}
	mu.Unlock()

	// autocomplete: comandos, filhos do prefixo, membros; offsets em UTF-16
	c, _ := term.Complete(ctx, "dev", "get /ap", 7)
	if len(c.Items) != 1 || c.Items[0].Label != "/app/" || c.Items[0].Kind != "dir" || c.From != 4 || c.To != 7 || c.Usage != "get KEY [RANGE_END] [flags]" {
		t.Fatalf("complete dir %+v", c)
	}
	run("dev", "put /ção/x 1")
	c, _ = term.Complete(ctx, "dev", "get /ção/", 9)
	if len(c.Items) != 1 || c.Items[0].Label != "/ção/x" || c.From != 4 || c.To != 9 {
		t.Fatalf("complete utf16 %+v", c)
	}
	c, _ = term.Complete(ctx, "dev", "member promote ", 15)
	if len(c.Items) != 1 || c.Items[0].Kind != "member" || c.Items[0].Detail == "" {
		t.Fatalf("complete membro %+v", c)
	}
	c, _ = term.Complete(ctx, "offline", "get /a --pre", 12)
	if len(c.Items) != 1 || c.Items[0].Label != "--prefix" {
		t.Fatalf("complete sem conexão %+v", c)
	}

	// histórico: put sem o valor; favoritos validados
	hist, _ := term.History(ctx)
	var puts []store.TermHistoryEntry
	for _, e := range hist {
		if strings.HasPrefix(e.Line, "put /app/a") {
			puts = append(puts, e)
		}
		if strings.Contains(e.Line, "valor") || strings.Contains(e.Line, "mudou") {
			t.Fatalf("valor no histórico: %q", e.Line)
		}
	}
	if len(puts) == 0 || !puts[0].Redacted {
		t.Fatalf("histórico %+v", hist)
	}
	if _, err := term.SaveFavorite(ctx, store.TermFavorite{Name: "x", Line: "rm -rf /"}); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("favorito inválido %v", err)
	}
	favs, err := term.SaveFavorite(ctx, store.TermFavorite{Name: "Apps", Line: "get /app --prefix"})
	if err != nil || len(favs) != 1 || favs[0].ID == "" {
		t.Fatalf("favorito %+v %v", favs, err)
	}
	if favs, _ = term.DeleteFavorite(ctx, favs[0].ID); len(favs) != 0 {
		t.Fatal("favorito não removido")
	}
	if err := term.ClearHistory(ctx); err != nil {
		t.Fatal(err)
	}
	if hist, _ = term.History(ctx); len(hist) != 0 {
		t.Fatal("histórico não limpo")
	}
}

func detail(err error, k string) string {
	var de *domain.Error
	if e, ok := err.(*domain.Error); ok {
		de = e
	}
	if de == nil {
		return ""
	}
	return de.Details[k]
}
