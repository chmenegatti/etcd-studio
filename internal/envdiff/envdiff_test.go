package envdiff

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/testutil/etcdtest"
)

func TestMatchPathAndPrune(t *testing.T) {
	cases := []struct {
		pat, path string
		want      bool
	}{
		{"/a/b", "/a/b", true},
		{"/a/b", "/a/c", false},
		{"/a/*/id", "/a/0/id", true},
		{"/a/*/id", "/a/0/x/id", false},
		{"/**/ts", "/ts", true},
		{"/**/ts", "/a/b/ts", true},
		{"/a/**", "/a/b/c", true},
		{"/x~1y", "/x~1y", true},   // "/" escapado no nome do campo
		{"/~2/id", "/~2/id", true}, // campo chamado "*"
		{"/~2/id", "/a/id", false}, // ~2 não é curinga
	}
	for _, c := range cases {
		if got := matchPath(compilePattern(c.pat), pathOf(c.path)); got != c.want {
			t.Errorf("%s × %s = %v", c.pat, c.path, got)
		}
	}
	pats := NewMatcher([]Rule{{Pattern: "/meta/updatedAt"}, {Prefix: "svc/", Pattern: "/**/ts"}}).For("svc/a")
	a, _ := normHash([]byte(`{"n":1,"meta":{"updatedAt":"x"},"list":[{"ts":1}]}`), pats)
	b, _ := normHash([]byte("n: 1\nmeta:\n  updatedAt: y\nlist:\n  - ts: 2\n"), pats) // YAML vira a mesma árvore
	if a != b {
		t.Fatal("campos ignorados deveriam igualar JSON e YAML")
	}
	c, _ := normHash([]byte(`{"n":2,"meta":{"updatedAt":"x"},"list":[{"ts":1}]}`), pats)
	if a == c {
		t.Fatal("campo não ignorado precisa diferenciar")
	}
	if _, ok := normHash([]byte("texto"), pats); ok {
		t.Fatal("texto puro não é estruturado")
	}
	if NewMatcher([]Rule{{Prefix: "svc/", Pattern: "/x"}}).For("outro/a") != nil {
		t.Fatal("regra fora do prefixo")
	}
	if _, err := ValidateRules([]Rule{{Pattern: "sem-barra"}}); err == nil {
		t.Fatal("padrão sem / deveria falhar")
	}
}

func TestStructuralDiff(t *testing.T) {
	a := []byte(`{"name":"svc","port":8080,"tags":["a","b"],"meta":{"updatedAt":"1"},"old":true,"n":1}`)
	b := []byte(`{"name":"svc","port":9090,"tags":["a"],"meta":{"updatedAt":"2"},"new":1,"n":1.0}`)
	s := Diff(a, b, []Pattern{compilePattern("/meta/updatedAt")})
	if !s.OK || !s.Differs {
		t.Fatalf("%+v", s)
	}
	got := map[string]string{}
	for _, c := range s.Changes {
		got[c.Path] = fmt.Sprintf("%s %s→%s %v", c.Kind, c.Left, c.Right, c.Ignored)
	}
	want := map[string]string{
		"/port":           "changed 8080→9090 false",
		"/tags/1":         `removed "b"→ false`,
		"/meta/updatedAt": `changed "1"→"2" true`,
		"/old":            "removed true→ false",
		"/new":            "added →1 false",
	}
	if len(got) != len(want) {
		t.Fatalf("mudanças: %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, quero %q", k, got[k], v)
		}
	}
	// só campo ignorado mudou: não há diferença
	only := Diff([]byte(`{"a":1,"ts":1}`), []byte(`{"a":1,"ts":2}`), []Pattern{compilePattern("/ts")})
	if only.Differs || len(only.Changes) != 1 || !only.Changes[0].Ignored {
		t.Fatalf("%+v", only)
	}
	if Diff([]byte("texto"), []byte(`{}`), nil).OK {
		t.Fatal("texto não é estruturado")
	}
}

func TestRunClassifiesNSides(t *testing.T) {
	m := NewMatcher([]Rule{{Pattern: "/ts"}})
	src := func(kv ...string) Source {
		var es []Entry
		for i := 0; i < len(kv); i += 2 {
			es = append(es, Entry{Key: "/env/" + kv[i], Value: []byte(kv[i+1])})
		}
		return NewEntriesSource(es, "/env/", m)
	}
	res, err := Run(context.Background(), []Source{
		src("a", "1", "b", "x", "c", `{"v":1,"ts":1}`, "d", "só aqui", "f", "1"),
		src("a", "1", "b", "y", "c", `{"v":1,"ts":2}`, "e", "só no destino", "f", "1"),
		src("a", "1", "b", "x", "c", `{"v":1,"ts":3}`, "d", "também", "f", "2"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, r := range res.Rows {
		cells := []string{}
		for _, c := range r.Cells() {
			cells = append(cells, c.State)
		}
		got = append(got, fmt.Sprintf("%s:%s:%v:%s", r.Rel, r.Status(), r.Ignored, strings.Join(cells, ",")))
	}
	want := []string{
		"a:identical:false:base,same,same",
		"b:different:false:base,differs,same",
		"c:identical:true:base,same,same",
		"d:onlySource:false:base,missing,differs",
		"e:onlyTarget:false:missing,only,missing",
		"f:different:false:base,same,differs",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("linhas:\n%s", strings.Join(got, "\n"))
	}
	c := res.Progress.Counts
	if c.Identical != 2 || c.Ignored != 1 || c.Different != 2 || c.OnlySource != 1 || c.OnlyTarget != 1 {
		t.Fatalf("totais %+v", c)
	}
}

// Critério da E9: 10 mil chaves em 2 clusters; valores iguais não saem do
// motor (linhas e andamento não carregam valores), campos ignorados não
// geram diferença.
func TestRunTenThousandKeysTwoClusters(t *testing.T) {
	if testing.Short() {
		t.Skip("integração")
	}
	a, b := etcdtest.Start(t), etcdtest.Start(t)
	ca, cb := a.Client(t), b.Client(t)
	ctx := context.Background()
	const n = 10_000
	secret := "VALOR-QUE-NAO-PODE-SAIR"
	put := func(c *clientv3.Client, root string, f func(i int) (string, bool)) {
		var wg sync.WaitGroup
		sem := make(chan struct{}, 32)
		for i := 0; i < n; i++ {
			v, ok := f(i)
			if !ok {
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				if _, err := c.Put(ctx, fmt.Sprintf("%skey-%05d", root, i), v); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
	}
	val := func(i int, env string) string {
		return fmt.Sprintf(`{"id":%d,"secret":%q,"deployedAt":%q}`, i, secret, env)
	}
	// dev: 0..9999; hml: sem 0..9 (só na origem), 10..19 diferentes, 10000..10004 só no destino.
	put(ca, "/app/dev/", func(i int) (string, bool) { return val(i, "dev"), true })
	put(cb, "/app/hml/", func(i int) (string, bool) {
		switch {
		case i < 10:
			return "", false
		case i < 20:
			return fmt.Sprintf(`{"id":%d,"secret":"outro","deployedAt":"hml"}`, i), true
		}
		return val(i, "hml"), true // difere só no campo ignorado
	})
	for i := n; i < n+5; i++ {
		if _, err := cb.Put(ctx, fmt.Sprintf("/app/hml/key-%05d", i), "x"); err != nil {
			t.Fatal(err)
		}
	}

	m := NewMatcher([]Rule{{Pattern: "/deployedAt"}})
	var progress []Progress
	start := time.Now()
	res, err := Run(ctx, []Source{NewEtcdSource(ctx, ca, "/app/dev/", m), NewEtcdSource(ctx, cb, "/app/hml/", m)}, func(p Progress) { progress = append(progress, p) })
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("10 mil × 2 em %v", time.Since(start))
	c := res.Progress.Counts
	if c.OnlySource != 10 || c.Different != 10 || c.OnlyTarget != 5 || c.Identical != n-20 || c.Ignored != n-20 {
		t.Fatalf("totais %+v", c)
	}
	if res.Progress.Scanned[0] != n || res.Progress.Scanned[1] != n-10+5 || res.Progress.Revisions[0] == 0 {
		t.Fatalf("andamento %+v", res.Progress)
	}
	if len(progress) < 2 {
		t.Fatal("sem avisos de andamento")
	}
	cells := make([][]Cell, len(res.Rows))
	for i, r := range res.Rows {
		cells[i] = r.Cells()
	}
	blob, _ := json.Marshal(struct {
		Cells    [][]Cell
		Progress []Progress
	}{cells, progress})
	if strings.Contains(string(blob), secret) {
		t.Fatal("valor vazou nas linhas ou no andamento")
	}
}

func TestRunCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Run(ctx, []Source{NewEntriesSource([]Entry{{Key: "a"}}, "", nil), NewEntriesSource(nil, "", nil)}, nil)
	if err == nil {
		t.Fatal("deveria parar no cancelamento")
	}
}

// Números iguais pelo valor igualam a linha com campos ignorados e não
// aparecem no diff estrutural; inteiros grandes diferentes não se confundem.
func TestNumbersByExactValue(t *testing.T) {
	for in, want := range map[string]string{
		"1": "1e0", "1.0": "1e0", "1e0": "1e0", "10": "1e1", "1.50": "15e-1", "15e-1": "15e-1",
		"-0.0": "0", "0": "0", "-2E+3": "-2e3", "12345678901234567890": "1234567890123456789e1", "1e": "1e",
	} {
		if got := canonNumber(in); got != want {
			t.Errorf("canonNumber(%s) = %s, quer %s", in, got, want)
		}
	}
	pats := NewMatcher([]Rule{{Pattern: "/ts"}}).For("x")
	a, _ := normHash([]byte(`{"n":1,"ts":"a"}`), pats)
	b, _ := normHash([]byte(`{"n":1.0,"ts":"b"}`), pats)
	if a != b {
		t.Fatal("1 e 1.0 deveriam igualar com o campo ignorado")
	}
	if s := Diff([]byte(`{"n":1,"ts":"a"}`), []byte(`{"n":1.0,"ts":"b"}`), pats); s.Differs {
		t.Fatalf("estrutural deveria concordar com o hash: %+v", s)
	}
	big := Diff([]byte(`{"id":12345678901234567890}`), []byte(`{"id":12345678901234567891}`), nil)
	if !big.Differs || len(big.Changes) != 1 {
		t.Fatalf("IDs grandes diferentes viraram iguais (float64): %+v", big)
	}
	if _, err := ValidateRules([]Rule{{Pattern: "/**/**/**/**/**/x"}}); err == nil {
		t.Fatal("\"**\" demais deveria ser recusado")
	}
}

type failingSource struct{}

func (failingSource) Next(context.Context) (Item, bool, error) {
	return Item{}, false, fmt.Errorf("falhou")
}
func (failingSource) Revision() int64 { return 0 }

// Um lado que falha devolve o erro e não trava em outro lado.
func TestRunSideError(t *testing.T) {
	ctx := context.Background()
	ok := NewEntriesSource([]Entry{{Key: "/a/x", Value: []byte("1")}}, "/a/", nil)
	if _, err := Run(ctx, []Source{ok, failingSource{}}, nil); err == nil || err.Error() != "falhou" {
		t.Fatalf("erro esperado: %v", err)
	}
}

// pathOf: caminho de teste no formato que pointer() gera.
func pathOf(p string) []string {
	if p == "" {
		return []string{}
	}
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	for i, s := range parts {
		parts[i] = unescapeSeg.Replace(s)
	}
	return parts
}

// "Ignorar este campo" num campo chamado "*" ignora só ele, não os irmãos.
func TestLiteralStarField(t *testing.T) {
	s := Diff([]byte(`{"m":{"*":1,"b":1}}`), []byte(`{"m":{"*":2,"b":2}}`), nil)
	var star string
	for _, c := range s.Changes {
		if strings.HasSuffix(c.Path, "/~2") {
			star = c.Path
		}
	}
	if star != "/m/~2" {
		t.Fatalf("caminho do campo *: %+v", s.Changes)
	}
	s = Diff([]byte(`{"m":{"*":1,"b":1}}`), []byte(`{"m":{"*":2,"b":2}}`), []Pattern{compilePattern(star)})
	if !s.Differs || s.Changes[0].Ignored == s.Changes[1].Ignored {
		t.Fatalf("só o campo * deveria ser ignorado: %+v", s.Changes)
	}
}

// Linha guardada compacta: célula de tamanho fixo, sem textos.
func TestCompactRow(t *testing.T) {
	if n := unsafe.Sizeof(cell{}); n != 32 {
		t.Fatalf("célula com %d bytes", n)
	}
	if n := unsafe.Sizeof(Row{}); n > 48 {
		t.Fatalf("linha com %d bytes", n)
	}
}
