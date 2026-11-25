package explorer

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/format"
	"etcdstudio/internal/testutil/etcdtest"
)

func put(t testing.TB, c *clientv3.Client, kvs map[string]string) {
	t.Helper()
	for k, v := range kvs {
		if _, err := c.Put(context.Background(), k, v); err != nil {
			t.Fatal(err)
		}
	}
}

func names(p Page) []string {
	var out []string
	for _, n := range p.Children {
		s := n.Name
		if n.IsDir {
			s += "/"
		}
		if n.IsDir && n.HasValue {
			s += "+v"
		}
		out = append(out, s)
	}
	return out
}

func TestListChildrenEdgeCases(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	put(t, c, map[string]string{
		"/app/config/db":    "{}",
		"/app/config/redis": "x",
		"/app/settings":     "s",
		"app":               "sem barra inicial",
		"app/x":             "chave 'app' e pasta 'app/' convivem",
		"app-legacy":        "entre 'app' e 'app/' na ordem de bytes",
		"a//b":              "segmento vazio",
		"bin\xffkey":        "nome não-UTF-8",
		"solo":              "folha na raiz",
	})
	ctx := context.Background()
	root, err := ListChildren(ctx, c, '/', "", "", Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(names(root), " | ")
	want := "// | a/ | app/+v | app-legacy | bin\\xffkey | solo"
	if got != want {
		t.Fatalf("raiz:\n got  %s\n want %s", got, want)
	}
	// "/" (chaves com barra inicial) → pasta cujo nome é o separador.
	slash, _ := FromID(root.Children[0].PrefixID)
	if slash != "/" {
		t.Fatalf("prefixo da pasta '/': %q", slash)
	}
	app, _ := ListChildren(ctx, c, '/', "/app/", "", Options{})
	if g := strings.Join(names(app), " | "); g != "config/ | settings" {
		t.Fatalf("/app/: %s", g)
	}
	// "a//b": pasta "a/" contém pasta de nome vazio (exibida como o separador).
	a, _ := ListChildren(ctx, c, '/', "a/", "", Options{})
	if g := strings.Join(names(a), " | "); g != "// " && g != "//" {
		t.Fatalf("a/: %q", g)
	}
	// Chave + pasta: IDs corretos para os dois.
	var appNode Node
	for _, n := range root.Children {
		if n.Name == "app" {
			appNode = n
		}
	}
	k, _ := FromID(appNode.ID)
	d, _ := FromID(appNode.PrefixID)
	if k != "app" || d != "app/" || appNode.Version != 1 || appNode.ModRevision == 0 {
		t.Fatalf("nó app: %+v (%q %q)", appNode, k, d)
	}
	// Nome não-UTF-8: ID preserva os bytes.
	for _, n := range root.Children {
		if n.Binary {
			raw, _ := FromID(n.ID)
			if raw != "bin\xffkey" {
				t.Fatalf("bytes perdidos: %q", raw)
			}
		}
	}
	// Separador diferente.
	put(t, c, map[string]string{"cfg:svc:a": "1", "cfg:svc:b": "2", "cfg:top": "3"})
	colon, _ := ListChildren(ctx, c, ':', "cfg:", "", Options{})
	if g := strings.Join(names(colon), " | "); g != "svc/ | top" {
		t.Fatalf("separador ':': %s", g)
	}
}

// countingReader conta leituras para provar o custo do skip-scan.
type countingReader struct {
	r Reader
	n int
}

func (c *countingReader) Get(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.GetResponse, error) {
	c.n++
	return c.r.Get(ctx, key, opts...)
}

func TestSkipScanCostFollowsChildrenNotSubtree(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	// 3 pastas com 3000 chaves cada + 2 folhas: listar a raiz não pode ler as 9000 chaves.
	for _, d := range []string{"a", "b", "c"} {
		ops := make([]clientv3.Op, 0, 100)
		for i := 0; i < 3000; i++ {
			ops = append(ops, clientv3.OpPut(fmt.Sprintf("/big/%s/%05d", d, i), "v"))
			if len(ops) == 100 {
				if _, err := c.Txn(ctx).Then(ops...).Commit(); err != nil {
					t.Fatal(err)
				}
				ops = ops[:0]
			}
		}
	}
	put(t, c, map[string]string{"/big/z1": "1", "/big/z2": "2"})
	cr := &countingReader{r: c}
	p, err := ListChildren(ctx, cr, '/', "/big/", "", Options{BatchSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	if g := strings.Join(names(p), " | "); g != "a/ | b/ | c/ | z1 | z2" {
		t.Fatalf("filhos: %s", g)
	}
	// Sem skip-scan seriam 90 lotes de 100; com ele, ~1 leitura por pasta.
	if cr.n > 5 {
		t.Fatalf("skip-scan fez %d leituras para 5 filhos", cr.n)
	}
}

func TestPaginationPinsRevision(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	for i := 0; i < 25; i++ {
		put(t, c, map[string]string{fmt.Sprintf("/p/k%02d", i): "v"})
	}
	p1, err := ListChildren(ctx, c, '/', "/p/", "", Options{PageSize: 10, BatchSize: 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(p1.Children) != 10 || p1.Cursor == "" {
		t.Fatalf("p1: %d %q", len(p1.Children), p1.Cursor)
	}
	// Chave nova entre as páginas não aparece: a listagem mostra um instante só.
	put(t, c, map[string]string{"/p/k10a": "nova"})
	var all []string
	all = append(all, names(p1)...)
	cur := p1.Cursor
	for cur != "" {
		p, err := ListChildren(ctx, c, '/', "/p/", cur, Options{PageSize: 10, BatchSize: 4})
		if err != nil {
			t.Fatal(err)
		}
		if p.Revision != p1.Revision {
			t.Fatalf("revisão mudou entre páginas: %d → %d", p1.Revision, p.Revision)
		}
		all = append(all, names(p)...)
		cur = p.Cursor
	}
	if len(all) != 25 || strings.Contains(strings.Join(all, ","), "k10a") {
		t.Fatalf("paginação: %d itens %v", len(all), all)
	}
	if _, err := ListChildren(ctx, c, '/', "/p/", "lixo", Options{}); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("cursor inválido: %v", err)
	}
}

func TestTenThousandChildrenFirstPage(t *testing.T) {
	if testing.Short() {
		t.Skip("carga de 10 mil chaves")
	}
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	ops := make([]clientv3.Op, 0, 100)
	for i := 0; i < 10000; i++ {
		ops = append(ops, clientv3.OpPut(fmt.Sprintf("/flat/item-%05d", i), `{"i":1}`))
		if len(ops) == 100 {
			if _, err := c.Txn(ctx).Then(ops...).Commit(); err != nil {
				t.Fatal(err)
			}
			ops = ops[:0]
		}
	}
	start := time.Now()
	p, err := ListChildren(ctx, c, '/', "/flat/", "", Options{})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Children) != 500 || p.Cursor == "" {
		t.Fatalf("primeira página: %d", len(p.Children))
	}
	t.Logf("10 mil filhos: primeira página (500) em %v", elapsed)
	if elapsed > 300*time.Millisecond {
		t.Fatalf("meta do PLAN §6 (300 ms) estourada: %v", elapsed)
	}
}

func TestGetKey(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	lease, err := c.Grant(ctx, 120)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c.Put(ctx, "/k/json", `{"a":1}`)
	_, _ = c.Put(ctx, "/k/bin", "\x00\x01\x02\xff")
	_, _ = c.Put(ctx, "/k/leased", "x", clientv3.WithLease(lease.ID))
	if _, err := c.Put(ctx, "/k/big", strings.Repeat("é", PreviewLimit)); err != nil { // 2 bytes por runa
		t.Fatal(err)
	}

	ttl := func(ctx context.Context, id int64) (int64, error) {
		r, err := c.TimeToLive(ctx, clientv3.LeaseID(id))
		if err != nil {
			return 0, err
		}
		return r.TTL, nil
	}
	j, err := GetKey(ctx, c, "/k/json", ttl)
	if err != nil || j.Format != format.JSON || j.Text != `{"a":1}` || j.Size != 7 || j.Version != 1 || j.LeaseTTL != -1 {
		t.Fatalf("json: %+v %v", j, err)
	}
	b, _ := GetKey(ctx, c, "/k/bin", ttl)
	if b.Format != format.Binary || b.Text != "" || b.Base64 != "AAEC/w==" || !strings.HasPrefix(b.Hex, "00000000  00 01 02 ff") {
		t.Fatalf("bin: %+v", b)
	}
	l, _ := GetKey(ctx, c, "/k/leased", ttl)
	if l.Lease != int64(lease.ID) || l.LeaseTTL <= 0 || l.LeaseTTL > 120 {
		t.Fatalf("lease: %+v", l)
	}
	big, _ := GetKey(ctx, c, "/k/big", ttl)
	if !big.Truncated || big.Size != 2*PreviewLimit || len(big.Text) > PreviewLimit || !strings.HasSuffix(big.Text, "é") {
		t.Fatalf("grande: truncated=%v size=%d len=%d", big.Truncated, big.Size, len(big.Text))
	}
	if _, err := GetKey(ctx, c, "/k/nada", ttl); domain.CodeOf(err) != domain.CodeNotFound {
		t.Fatalf("inexistente: %v", err)
	}
}

func TestResolvePath(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	put(t, c, map[string]string{"/svc": "v", "/svc/a": "1", "/only/dir/x": "1", "/leaf": "1"})
	ctx := context.Background()
	cases := []struct {
		path          string
		exists, isDir bool
	}{
		{"/svc", true, true},
		{"/svc/", true, true},
		{"/only/dir", false, true},
		{"/leaf", true, false},
		{"/", false, true},
	}
	for _, cs := range cases {
		info, err := ResolvePath(ctx, c, '/', cs.path)
		if err != nil || info.Exists != cs.exists || info.IsDir != cs.isDir {
			t.Errorf("%s: %+v %v", cs.path, info, err)
		}
	}
	if _, err := ResolvePath(ctx, c, '/', "/nada"); domain.CodeOf(err) != domain.CodeNotFound {
		t.Errorf("inexistente: %v", err)
	}
}

func TestIDRoundTrip(t *testing.T) {
	for _, k := range []string{"", "/a/b", "bin\xff\x00", "ç/日本"} {
		got, err := FromID(ID(k))
		if err != nil || got != k {
			t.Fatalf("%q → %q %v", k, got, err)
		}
	}
	if d, bin := Display("ok/é"); d != "ok/é" || bin {
		t.Fatal(d)
	}
	if d, bin := Display("x\xff"); d != `x\xff` || !bin {
		t.Fatal(d)
	}
}

// keyCounter soma as chaves transferidas (custo real de rede).
type keyCounter struct {
	r          Reader
	reqs, keys int
}

func (c *keyCounter) Get(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.GetResponse, error) {
	resp, err := c.r.Get(ctx, key, opts...)
	c.reqs++
	if err == nil {
		c.keys += len(resp.Kvs)
	}
	return resp, err
}

// Padrão /registry do Kubernetes: poucas pastas, cada uma com milhares de
// chaves. Listar a raiz não pode transferir milhares de chaves por pasta.
func TestSkipScanTransfersFewKeysPerBigDir(t *testing.T) {
	if testing.Short() {
		t.Skip("carga")
	}
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	for d := 0; d < 20; d++ {
		ops := make([]clientv3.Op, 0, 100)
		for i := 0; i < 2000; i++ {
			ops = append(ops, clientv3.OpPut(fmt.Sprintf("/registry/res%02d/ns/obj-%05d", d, i), "v"))
			if len(ops) == 100 {
				if _, err := c.Txn(ctx).Then(ops...).Commit(); err != nil {
					t.Fatal(err)
				}
				ops = ops[:0]
			}
		}
	}
	kc := &keyCounter{r: c}
	p, err := ListChildren(ctx, kc, '/', "/registry/", "", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Children) != 20 {
		t.Fatalf("filhos: %d", len(p.Children))
	}
	t.Logf("20 pastas × 2000 chaves: %d leituras, %d chaves transferidas", kc.reqs, kc.keys)
	if kc.keys > 20*50 {
		t.Fatalf("transferiu %d chaves para listar 20 pastas", kc.keys)
	}
}

// Muitas pastas pequenas: o lote adaptativo não pode virar uma leitura por pasta.
func TestSkipScanManySmallDirs(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	ops := make([]clientv3.Op, 0, 100)
	for d := 0; d < 200; d++ {
		for i := 0; i < 5; i++ {
			ops = append(ops, clientv3.OpPut(fmt.Sprintf("/small/svc-%03d/k%d", d, i), "v"))
			if len(ops) == 100 {
				if _, err := c.Txn(ctx).Then(ops...).Commit(); err != nil {
					t.Fatal(err)
				}
				ops = ops[:0]
			}
		}
	}
	kc := &keyCounter{r: c}
	p, err := ListChildren(ctx, kc, '/', "/small/", "", Options{})
	if err != nil || len(p.Children) != 200 {
		t.Fatalf("%d %v", len(p.Children), err)
	}
	t.Logf("200 pastas × 5 chaves: %d leituras, %d chaves", kc.reqs, kc.keys)
	if kc.reqs > 10 {
		t.Fatalf("%d leituras para 200 pastas pequenas", kc.reqs)
	}
}

// Pastas médias (20 chaves): o lote cresce e cobre várias por leitura.
func TestSkipScanMediumDirs(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	ops := make([]clientv3.Op, 0, 100)
	for d := 0; d < 200; d++ {
		for i := 0; i < 20; i++ {
			ops = append(ops, clientv3.OpPut(fmt.Sprintf("/mid/svc-%03d/k%02d", d, i), "v"))
			if len(ops) == 100 {
				if _, err := c.Txn(ctx).Then(ops...).Commit(); err != nil {
					t.Fatal(err)
				}
				ops = ops[:0]
			}
		}
	}
	kc := &keyCounter{r: c}
	p, err := ListChildren(ctx, kc, '/', "/mid/", "", Options{})
	if err != nil || len(p.Children) != 200 {
		t.Fatalf("%d %v", len(p.Children), err)
	}
	t.Logf("200 pastas × 20 chaves: %d leituras, %d chaves", kc.reqs, kc.keys)
	if kc.reqs > 12 {
		t.Fatalf("%d leituras para 200 pastas médias", kc.reqs)
	}
}
