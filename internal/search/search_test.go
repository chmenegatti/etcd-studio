package search

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/testutil/etcdtest"
)

func put(t testing.TB, c *clientv3.Client, kv map[string]string) {
	t.Helper()
	for k, v := range kv {
		if _, err := c.Put(context.Background(), k, v); err != nil {
			t.Fatal(err)
		}
	}
}

// fill grava n chaves em transações de 100 (abaixo do max-txn-ops).
func fill(t testing.TB, c *clientv3.Client, n int, key func(int) string, val func(int) string) {
	t.Helper()
	for i := 0; i < n; i += 100 {
		var ops []clientv3.Op
		for j := i; j < min(i+100, n); j++ {
			ops = append(ops, clientv3.OpPut(key(j), val(j)))
		}
		if _, err := c.Txn(context.Background()).Then(ops...).Commit(); err != nil {
			t.Fatal(err)
		}
	}
}

func collect(t *testing.T, r explorer.Reader, q Query) ([]Result, Progress) {
	t.Helper()
	var all []Result
	p, err := Run(context.Background(), r, '/', q, func(rs []Result, _ Progress) { all = append(all, rs...) })
	if err != nil {
		t.Fatal(err)
	}
	return all, p
}

func keys(rs []Result) string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Key)
	}
	return strings.Join(out, " ")
}

// countingReader conta leituras (prova a busca por prefixo por intervalo).
type countingReader struct {
	explorer.Reader
	n atomic.Int64
}

func (c *countingReader) Get(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.GetResponse, error) {
	c.n.Add(1)
	return c.Reader.Get(ctx, key, opts...)
}

func TestFieldsAndMatches(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	put(t, c, map[string]string{
		"/app/prod/Database": `{"host":"db-prod.internal","port":5432}`,
		"/app/prod/redis":    "redis://cache:6379",
		"/app/dev/database":  `{"host":"localhost"}`,
		"/app/dev/bin":       "\x00\x01db-prod\xff",
		"/other/database":    "x",
		"/app/dev/":          "chave que termina com barra",
	})
	scope := explorer.ID("/app/")
	cases := []struct {
		q    Query
		want string
	}{
		{Query{Text: "database", Field: FieldName, Match: MatchExact, PrefixID: scope}, "/app/dev/database /app/prod/Database"},
		{Query{Text: "database", Field: FieldName, Match: MatchExact, PrefixID: scope, CaseSensitive: true}, "/app/dev/database"},
		{Query{Text: "dev", Field: FieldName, Match: MatchExact, PrefixID: scope}, "/app/dev/"},
		{Query{Text: "prod/", Field: FieldKey, Match: MatchContains}, "/app/prod/Database /app/prod/redis"},
		{Query{Text: `^/app/(dev|prod)/[a-z]+$`, Field: FieldKey, Match: MatchRegex, CaseSensitive: true}, "/app/dev/bin /app/dev/database /app/prod/redis"},
		{Query{Text: "db-prod", Field: FieldValue, Match: MatchContains}, "/app/prod/Database"}, // binário não entra
		{Query{Text: "6379", Field: FieldAny, Match: MatchContains}, "/app/prod/redis"},
		{Query{Text: "/app/dev/", Field: FieldKey, Match: MatchStartsWith, CaseSensitive: true}, "/app/dev/ /app/dev/bin /app/dev/database"},
	}
	for _, tc := range cases {
		got, _ := collect(t, c, tc.q)
		if keys(got) != tc.want {
			t.Errorf("%+v:\n got %s\nwant %s", tc.q, keys(got), tc.want)
		}
	}
	rs, _ := collect(t, c, Query{Text: "PORT", Field: FieldValue, Match: MatchContains})
	if len(rs) != 1 || rs[0].MatchIn != "value" || !strings.Contains(rs[0].Snippet, `"port"`) || rs[0].Size == 0 {
		t.Fatalf("trecho: %+v", rs)
	}
	sn := []rune(rs[0].Snippet)
	if string(sn[rs[0].Start:rs[0].End]) != "port" {
		t.Fatalf("destaque no trecho: %q [%d:%d]", rs[0].Snippet, rs[0].Start, rs[0].End)
	}
	rs, _ = collect(t, c, Query{Text: "redis", Field: FieldKey, Match: MatchContains})
	if k := []rune(rs[0].Key); string(k[rs[0].Start:rs[0].End]) != "redis" {
		t.Fatalf("destaque na chave: %+v", rs[0])
	}
}

func TestPrefixSearchIsARangeRead(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	fill(t, c, 3000, func(i int) string { return fmt.Sprintf("/big/k%05d", i) }, func(int) string { return "v" })
	put(t, c, map[string]string{"/alvo/a": "1", "/alvo/b": "2"})
	cr := &countingReader{Reader: c}
	rs, p := collect(t, cr, Query{Text: "/alvo/", Field: FieldKey, Match: MatchStartsWith, CaseSensitive: true})
	if len(rs) != 2 || p.Scanned != 2 || cr.n.Load() != 1 {
		t.Fatalf("prefixo deveria ler só o intervalo: %d resultados, %d varridas, %d leituras", len(rs), p.Scanned, cr.n.Load())
	}
}

func TestLimitsAndValidation(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	fill(t, c, 500, func(i int) string { return fmt.Sprintf("/l/k%03d", i) }, func(int) string { return "v" })
	rs, p := collect(t, c, Query{Text: "k", Field: FieldName, Match: MatchContains, MaxResults: 10})
	if len(rs) != 10 || !p.Truncated {
		t.Fatalf("teto de resultados: %d %+v", len(rs), p)
	}
	_, p = collect(t, c, Query{Text: "nada", Field: FieldName, Match: MatchContains, MaxScanned: 120})
	if p.Scanned != 120 || !p.Truncated {
		t.Fatalf("teto de varredura: %+v", p)
	}
	_, p = collect(t, c, Query{Text: "nada", Field: FieldName, Match: MatchContains})
	if p.Scanned != 500 || p.Truncated {
		t.Fatalf("varredura completa: %+v", p)
	}
	for _, q := range []Query{
		{Text: "(", Field: FieldKey, Match: MatchRegex},
		{Text: "", Field: FieldKey, Match: MatchContains},
		{Text: "x", Field: "outro", Match: MatchContains},
		{Text: "x", Field: FieldKey, Match: "glob"},
		{Text: strings.Repeat("a", MaxPattern+1), Field: FieldKey, Match: MatchContains},
	} {
		if _, err := Run(context.Background(), c, '/', q, func([]Result, Progress) {}); domain.CodeOf(err) != domain.CodeInvalidArgument {
			t.Errorf("%q/%s/%s: quer invalid_argument, veio %v", q.Text[:min(len(q.Text), 10)], q.Field, q.Match, err)
		}
	}
}

// Critério da E6: 100 mil chaves; cancelar para a varredura em < 200 ms.
func TestHundredThousandKeysAndCancel(t *testing.T) {
	if testing.Short() {
		t.Skip("100 mil chaves")
	}
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	val := strings.Repeat("configuração ", 20)
	fill(t, c, 100_000, func(i int) string { return fmt.Sprintf("/registry/ns-%03d/cm-%06d", i%300, i) }, func(int) string { return val })
	put(t, c, map[string]string{"/registry/ns-999/agulha": "palheiro com AGULHA dentro"})

	start := time.Now()
	rs, p := collect(t, c, Query{Text: "agulha", Field: FieldName, Match: MatchContains})
	t.Logf("nome em 100 mil chaves: %s, %d varridas", time.Since(start), p.Scanned)
	if len(rs) != 1 || p.Scanned != 100_001 {
		t.Fatalf("nome: %d resultados, %+v", len(rs), p)
	}
	start = time.Now()
	rs, p = collect(t, c, Query{Text: "agulha dentro", Field: FieldValue, Match: MatchContains})
	t.Logf("conteúdo em 100 mil chaves: %s", time.Since(start))
	if len(rs) != 1 || p.Scanned != 100_001 {
		t.Fatalf("conteúdo: %d resultados, %+v", len(rs), p)
	}

	// Cancelamento vindo de fora (o botão), com leitura em andamento.
	for _, delay := range []time.Duration{30 * time.Millisecond, 150 * time.Millisecond, 400 * time.Millisecond} {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, err := Run(ctx, c, '/', Query{Text: "não existe", Field: FieldValue, Match: MatchContains}, func([]Result, Progress) {})
			done <- err
		}()
		time.Sleep(delay)
		canceledAt := time.Now()
		cancel()
		select {
		case err := <-done:
			took := time.Since(canceledAt)
			t.Logf("cancelar após %s → parou em %s", delay, took)
			if err == nil || took > 200*time.Millisecond {
				t.Fatalf("cancelamento: err=%v em %s", err, took)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("não parou")
		}
	}
}

func FuzzMatcher(f *testing.F) {
	for _, s := range []string{"İstanbul", "a/b/c", "\xff\xfe", "ǅ", "ẞ"} {
		f.Add(s, "i", false)
	}
	f.Fuzz(func(t *testing.T, text, needle string, cs bool) {
		if needle == "" || len(needle) > MaxPattern {
			return
		}
		for _, m := range []string{MatchContains, MatchExact, MatchStartsWith} {
			fn, err := Compile(Query{Text: needle, Field: FieldKey, Match: m, CaseSensitive: cs})
			if err != nil {
				t.Fatal(err)
			}
			s, e, ok := fn(text)
			if ok && (s < 0 || e > len(text) || s > e) {
				t.Fatalf("posição fora do texto: %q %q %d:%d", text, needle, s, e)
			}
			if ok {
				runeSpan(text, s, e)
				snippet(text, s, e)
			}
		}
		// check nunca entra em pânico (nome, chave, conteúdo)
		fn, _ := Compile(Query{Text: needle, Field: FieldAny, Match: MatchContains, CaseSensitive: cs})
		for _, fld := range []string{FieldName, FieldKey, FieldAny} {
			check([]byte(text), []byte(text), '/', fld, fn)
		}
	})
}

// Compactação no meio de uma varredura paginada (revisão fixa): erro
// próprio ("refaça a operação"), não "servidor indisponível".
func TestCompactedMidScan(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	fill(t, c, 2500, func(i int) string { return fmt.Sprintf("/z/k%05d", i) }, func(int) string { return "v" })
	pages := 0
	_, err := Run(ctx, c, '/', Query{Text: "nada", Field: FieldName, Match: MatchContains}, func(_ []Result, p Progress) {
		if pages++; pages == 1 {
			// alguém grava e compacta além da revisão fixa da varredura
			r, _ := c.Put(ctx, "/z/novo", "x")
			if _, err := c.Compact(ctx, r.Header.Revision); err != nil {
				t.Fatal(err)
			}
		}
	})
	if domain.CodeOf(etcd.Classify(err)) != domain.CodeCompacted {
		t.Fatalf("quer compacted, veio %v (%s)", err, domain.CodeOf(etcd.Classify(err)))
	}
}

func TestLimitCaps(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	put(t, c, map[string]string{"/a": "1"})
	var got Progress
	// pedir "infinito" é limitado no backend (resultados ficam em memória)
	_, err := Run(context.Background(), c, '/', Query{Text: "a", Field: FieldKey, Match: MatchContains, MaxResults: 1 << 40, MaxScanned: 1 << 40},
		func(_ []Result, p Progress) { got = p })
	if err != nil || got.Found != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}
