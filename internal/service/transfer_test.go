package service

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/audit"
	"etcdstudio/internal/batch"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/transfer"
)

var exportFixture = map[string]string{
	"/app/bin":      "\x00\x01\xfe\xff",
	"/app/crlf":     "a: 1\r\nb: 2\r\n",
	"/app/json":     `{"a":[1,2]}`,
	"/app/multi":    "l1\nl2\n",
	"/app/empty":    "",
	"/app/sub/deep": "  pontas  ",
	"/app/key\xff":  "chave não-UTF-8",
}

func snapshot(t *testing.T, c *clientv3.Client, prefix string) map[string]string {
	t.Helper()
	r, err := c.Get(context.Background(), prefix, clientv3.WithPrefix())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, kv := range r.Kvs {
		out[string(kv.Key)] = string(kv.Value)
	}
	return out
}

func equalMaps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// Critério da E7: exportar → reimportar dá o mesmo conteúdo (inclusive
// binário); arquivo adulterado é recusado na validação.
func TestExportReimportSameContent(t *testing.T) {
	bsvc, a, srv := batchFixture(t, false)
	c := srv.Client(t)
	ctx := context.Background()
	for k, v := range exportFixture {
		if _, err := c.Put(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	tsvc := NewTransferService(bsvc.sessions, bsvc, a, "test", nil, nil, quietLog())
	dir := t.TempDir()
	items := []batch.Source{{ID: explorer.ID("/app/"), IsDir: true}}
	for _, format := range []string{transfer.KindStudio, transfer.KindJSON, transfer.KindYAML} {
		path := filepath.Join(dir, "export."+format)
		res, err := tsvc.Export(ctx, "c1", items, format, path)
		if err != nil || res.Keys != len(exportFixture) || res.Bytes == 0 || len(res.SHA256) != 64 {
			t.Fatalf("%s: exportar %+v %v", format, res, err)
		}
		if _, err := c.Delete(ctx, "/app/", clientv3.WithPrefix()); err != nil {
			t.Fatal(err)
		}
		info, err := tsvc.Inspect(ctx, path, transfer.ParseOptions{})
		if err != nil || !info.Valid || info.Entries != len(exportFixture) {
			t.Fatalf("%s: inspecionar %+v %v", format, info, err)
		}
		pv, err := tsvc.PlanImport(ctx, "c1", ImportRequest{Path: path})
		if err != nil || pv.Counts.Create != len(exportFixture) {
			t.Fatalf("%s: prévia %+v %v", format, pv.Counts, err)
		}
		rep, err := bsvc.Apply(ctx, pv.PlanID, "")
		if err != nil || rep.Done != len(exportFixture) {
			t.Fatalf("%s: aplicar %+v %v", format, rep, err)
		}
		if got := snapshot(t, c, "/app/"); !equalMaps(got, exportFixture) {
			t.Fatalf("%s: conteúdo diferente depois de reimportar:\n%q", format, got)
		}
		// Reimportar de novo: tudo igual, nada a aplicar.
		pv, _ = tsvc.PlanImport(ctx, "c1", ImportRequest{Path: path, Overwrite: true})
		if pv.Counts.Skip != len(exportFixture) {
			t.Fatalf("%s: segunda importação deveria pular tudo: %+v", format, pv.Counts)
		}
	}

	// Adulterado: um byte de valor trocado no .etcdstudio.
	path := filepath.Join(dir, "export."+transfer.KindStudio)
	data, _ := os.ReadFile(path)
	bad := bytes.Replace(data, []byte(`"value":"eyJhIjpbMSwyXX0="`), []byte(`"value":"eyJhIjpbMSwzXX0="`), 1)
	if bytes.Equal(bad, data) {
		t.Fatal("teste não alterou o arquivo")
	}
	badPath := filepath.Join(dir, "adulterado.etcdstudio")
	_ = os.WriteFile(badPath, bad, 0o600)
	info, err := tsvc.Inspect(ctx, badPath, transfer.ParseOptions{})
	if err != nil || info.Valid || info.ErrorCode != string(domain.CodeIntegrity) || info.ErrorKey != "/app/json" {
		t.Fatalf("inspecionar adulterado: %+v %v", info, err)
	}
	if _, err := tsvc.PlanImport(ctx, "c1", ImportRequest{Path: badPath}); domain.CodeOf(err) != domain.CodeIntegrity {
		t.Fatalf("importar adulterado: %v", err)
	}

	// Restaurar em outro prefixo.
	pv, err := tsvc.PlanImport(ctx, "c1", ImportRequest{Path: path, RemapFrom: "/app/", RemapTo: "/copia/"})
	if err != nil || pv.Kind != audit.KindRestore || pv.Counts.Create != len(exportFixture) {
		t.Fatalf("restaurar em outro prefixo: %+v %v", pv, err)
	}
	if _, err := bsvc.Apply(ctx, pv.PlanID, ""); err != nil {
		t.Fatal(err)
	}
	if got := snapshot(t, c, "/copia/"); got["/copia/bin"] != "\x00\x01\xfe\xff" || len(got) != len(exportFixture) {
		t.Fatalf("cópia: %q", got)
	}
	ops, _ := a.List(ctx, audit.Filter{})
	kinds := map[string]int{}
	for _, o := range ops {
		kinds[o.Kind]++
	}
	if kinds[audit.KindExport] != 3 || kinds[audit.KindRestore] < 2 || kinds[audit.KindImport] != 2 {
		t.Fatalf("audit: %v", kinds)
	}
}

func TestImportConfigFileStrategies(t *testing.T) {
	bsvc, a, h, srv := batchFixtureH(t, false)
	c := srv.Client(t)
	ctx := context.Background()
	_, _ = c.Put(ctx, "/env/DB_HOST", "antigo")
	_, _ = c.Put(ctx, "/env/PORT", "5432")
	tsvc := NewTransferService(bsvc.sessions, bsvc, a, "test", nil, nil, quietLog())
	path := filepath.Join(t.TempDir(), "app.env")
	_ = os.WriteFile(path, []byte("DB_HOST=novo\nPORT=5432\nNEW=1\n"), 0o600)
	req := ImportRequest{Path: path, Parse: transfer.ParseOptions{Prefix: "/env/"}}

	pv, err := tsvc.PlanImport(ctx, "c1", req) // só novas
	if err != nil || pv.Counts.Create != 1 || pv.Counts.Update != 0 || pv.Counts.Skip != 2 {
		t.Fatalf("só novas: %+v %v", pv.Counts, err)
	}
	bsvc.Discard(ctx, pv.PlanID)
	req.Overwrite = true
	pv, _ = tsvc.PlanImport(ctx, "c1", req)
	if pv.Counts.Create != 1 || pv.Counts.Update != 1 || pv.Counts.Skip != 1 {
		t.Fatalf("sobrescrever: %+v", pv.Counts)
	}
	if rep, err := bsvc.Apply(ctx, pv.PlanID, ""); err != nil || rep.Done != 2 {
		t.Fatalf("%+v %v", rep, err)
	}
	// o valor sobrescrito foi para o histórico local (antes e depois)
	l, _ := h.List(ctx, "c1", explorer.ID("/env/DB_HOST"), 0)
	if len(l) != 1 || l[0].Action != "save" {
		t.Fatalf("histórico: %+v", l)
	}
	v, _ := h.Values(ctx, "c1", l[0].ID)
	if v.Before != "antigo" || v.After != "novo" {
		t.Fatalf("valores: %+v", v)
	}
}

func TestConfigBackupRestore(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{"settings.json": filepath.Join(dir, "settings.json"), "connections.json": filepath.Join(dir, "connections.json"), "known_hosts": filepath.Join(dir, "known_hosts")}
	_ = os.WriteFile(files["settings.json"], []byte(`{"language":"pt-BR"}`), 0o600)
	_ = os.WriteFile(files["connections.json"], []byte(`{"version":1,"connections":[]}`), 0o600)
	tsvc := NewTransferService(nil, nil, nil, "test", fixedFiles(files), nil, quietLog())
	ctx := context.Background()
	backup := filepath.Join(dir, "config.etcdstudio-config")
	if n, err := tsvc.BackupConfig(ctx, backup); err != nil || n != 2 { // known_hosts não existe: fica de fora
		t.Fatalf("backup: %d %v", n, err)
	}
	_ = os.WriteFile(files["settings.json"], []byte(`{"language":"en"}`), 0o600)
	if n, err := tsvc.RestoreConfig(ctx, backup); err != nil || n != 2 {
		t.Fatalf("restaurar: %d %v", n, err)
	}
	if b, _ := os.ReadFile(files["settings.json"]); string(b) != `{"language":"pt-BR"}` {
		t.Fatalf("settings: %s", b)
	}
	if b, _ := os.ReadFile(files["settings.json"] + ".antes-da-restauracao"); string(b) != `{"language":"en"}` {
		t.Fatalf("cópia do atual: %s", b)
	}
	data, _ := os.ReadFile(backup)
	tampered := strings.Replace(string(data), `"app": "test"`, `"app": "test"`, 1)
	tampered = strings.Replace(tampered, "eyJsYW5ndWFnZSI6InB0LUJSIn0=", "eyJsYW5ndWFnZSI6ImVuIn0=", 1)
	_ = os.WriteFile(backup, []byte(tampered), 0o600)
	if _, err := tsvc.RestoreConfig(ctx, backup); domain.CodeOf(err) != domain.CodeIntegrity {
		t.Fatalf("backup adulterado: %v", err)
	}
}

// Revisão da E7: a inspeção devolve o mapeamento resolvido (a tela decide
// entre prefixo de destino e troca de prefixo) e a pasta comum; a exportação
// pagina pastas grandes sem perder chaves.
func TestInspectResolvedMappingAndPagedExport(t *testing.T) {
	bsvc, a, srv := batchFixture(t, false)
	c := srv.Client(t)
	ctx := context.Background()
	for i := 0; i < 450; i++ {
		if _, err := c.Put(ctx, fmt.Sprintf("/big/svc/%04d", i), "v"); err != nil {
			t.Fatal(err)
		}
	}
	tsvc := NewTransferService(bsvc.sessions, bsvc, a, "test", nil, nil, quietLog())
	path := filepath.Join(t.TempDir(), "big.json")
	res, err := tsvc.Export(ctx, "c1", []batch.Source{{ID: explorer.ID("/big/"), IsDir: true}, {ID: explorer.ID("/big/svc/0001")}}, transfer.KindJSON, path)
	if err != nil || res.Keys != 450 {
		t.Fatalf("exportar (pasta + chave dentro dela): %+v %v", res, err)
	}
	info, err := tsvc.Inspect(ctx, path, transfer.ParseOptions{Mapping: transfer.MapAuto})
	if err != nil || info.Mapping != transfer.MapKeys || info.CommonPrefix != "/big/svc/" || info.Entries != 450 {
		t.Fatalf("inspecionar: %+v %v", info, err)
	}
	tree := filepath.Join(t.TempDir(), "cfg.yaml")
	_ = os.WriteFile(tree, []byte("db:\n  host: x\n"), 0o600)
	if info, _ := tsvc.Inspect(ctx, tree, transfer.ParseOptions{Mapping: transfer.MapAuto}); info.Mapping != transfer.MapTree || info.CommonPrefix != "" {
		t.Fatalf("árvore: %+v", info)
	}
}

// Revisão da E7: se a cópia do arquivo atual falhar, nada é substituído.
func TestConfigRestoreAbortsWhenCopyFails(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{"settings.json": filepath.Join(dir, "settings.json")}
	_ = os.WriteFile(files["settings.json"], []byte(`{"language":"pt-BR"}`), 0o600)
	tsvc := NewTransferService(nil, nil, nil, "test", fixedFiles(files), nil, quietLog())
	ctx := context.Background()
	backup := filepath.Join(dir, "b.etcdstudio-config")
	if _, err := tsvc.BackupConfig(ctx, backup); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(files["settings.json"], []byte(`{"language":"en"}`), 0o600)
	_ = os.Mkdir(files["settings.json"]+".antes-da-restauracao", 0o700) // a cópia não tem onde ir
	if _, err := tsvc.RestoreConfig(ctx, backup); err == nil {
		t.Fatal("deveria recusar sem a cópia do atual")
	}
	if b, _ := os.ReadFile(files["settings.json"]); string(b) != `{"language":"en"}` {
		t.Fatalf("substituiu sem cópia: %s", b)
	}
}

// Pendência da revisão da E7: a exportação informa o andamento e pode ser
// cancelada sem deixar arquivo (nem temporário) para trás.
func TestExportProgressAndCancel(t *testing.T) {
	bsvc, a, srv := batchFixture(t, false)
	c := srv.Client(t)
	for i := 0; i < 450; i++ {
		if _, err := c.Put(context.Background(), fmt.Sprintf("/p/%04d", i), "v"); err != nil {
			t.Fatal(err)
		}
	}
	old := progressEvery
	progressEvery = 0
	t.Cleanup(func() { progressEvery = old })
	ctx, cancel := context.WithCancel(context.Background())
	var events []TransferProgress
	tsvc := NewTransferService(bsvc.sessions, bsvc, a, "test", nil, func(p TransferProgress) {
		events = append(events, p)
		if p.Keys == 250 {
			cancel()
		}
	}, quietLog())
	dir := t.TempDir()
	path := filepath.Join(dir, "x.json")
	items := []batch.Source{{ID: explorer.ID("/p/"), IsDir: true}}
	if _, err := tsvc.Export(ctx, "c1", items, transfer.KindJSON, path); domain.CodeOf(err) != domain.CodeCanceled {
		t.Fatalf("cancelar: %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("sobrou arquivo: %v", left)
	}
	if len(events) == 0 || events[0].Path != path {
		t.Fatalf("andamento: %+v", events)
	}
	events = nil
	res, err := tsvc.Export(context.Background(), "c1", items, transfer.KindJSON, path)
	if err != nil || res.Keys != 450 {
		t.Fatal(res, err)
	}
	last := events[len(events)-1]
	if last.Keys != 450 || last.Bytes != res.Bytes {
		t.Fatalf("último aviso: %+v (arquivo %d bytes)", last, res.Bytes)
	}
}

// fixedFiles: caminhos fixos (sem workspace) para os testes do backup.
func fixedFiles(files map[string]string) map[string]func() string {
	out := map[string]func() string{}
	for k, v := range files {
		out[k] = func() string { return v }
	}
	return out
}
