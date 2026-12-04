package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/history"
	"etcdstudio/internal/secrets"
	"etcdstudio/internal/testutil/etcdtest"
)

func TestMVCCServiceTimelineRevertExport(t *testing.T) {
	srv := etcdtest.Start(t)
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	ctx := context.Background()
	for _, c := range []domain.Connection{
		{ID: "prod", Name: "Cluster prod", Environment: domain.EnvProd, Endpoints: []string{srv.Endpoint}},
		{ID: "ro", Name: "ro", Endpoints: []string{srv.Endpoint}, ReadOnly: true},
	} {
		if _, err := m.Connect(ctx, c.Normalize(), etcd.Credentials{}); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	h, err := history.Open(ctx, filepath.Join(dir, "h.db"), secrets.New(secrets.NewMemoryKeyring(), dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	edit := NewEditService(m, h, nil, quietLog())
	svc := NewMVCCService(m, edit, quietLog())

	c := srv.Client(t)
	id := explorer.ID("/app/cfg")
	var revs []int64
	for _, v := range []string{`{"a":1,"b":true}`, `{"a":2,"b":true}`, "\xff\x00binário"} {
		r, err := c.Put(ctx, "/app/cfg", v)
		if err != nil {
			t.Fatal(err)
		}
		revs = append(revs, r.Header.Revision)
	}

	p, err := svc.Versions(ctx, "prod", id, 0, false)
	if err != nil || len(p.Versions) != 3 || p.Versions[0].Format != "binary" || p.Versions[2].ModRevision != revs[0] {
		t.Fatalf("linha do tempo %+v %v", p, err)
	}
	if v, err := svc.ValueAt(ctx, "prod", id, revs[0]); err != nil || v.Text != `{"a":1,"b":true}` || v.ModRevision != revs[0] {
		t.Fatalf("valor na revisão %+v %v", v, err)
	}
	cmp, err := svc.CompareRevisions(ctx, "prod", id, revs[0], revs[1])
	if err != nil || len(cmp.Structural[1].Changes) != 1 || cmp.Structural[1].Changes[0].Path != "/a" {
		t.Fatalf("comparar %+v %v", cmp, err)
	}

	// restaurar: PROD exige o nome digitado; somente leitura recusa
	if _, err := svc.Revert(ctx, "prod", id, revs[0], revs[2], ""); domain.CodeOf(err) != domain.CodeConfirmation {
		t.Fatalf("sem confirmação: %v", err)
	}
	if _, err := svc.Revert(ctx, "ro", id, revs[0], revs[2], ""); domain.CodeOf(err) != domain.CodeReadOnly {
		t.Fatalf("somente leitura: %v", err)
	}
	// revisão esperada velha: conflito com o valor atual, sem gravar
	res, err := svc.Revert(ctx, "prod", id, revs[0], revs[1], "Cluster prod")
	if err != nil || res.OK || res.Conflict == nil || res.Conflict.Current.ModRevision != revs[2] {
		t.Fatalf("conflito %+v %v", res, err)
	}
	res, err = svc.Revert(ctx, "prod", id, revs[0], revs[2], "Cluster prod")
	if err != nil || !res.OK {
		t.Fatalf("restaurar %+v %v", res, err)
	}
	if g, _ := c.Get(ctx, "/app/cfg"); string(g.Kvs[0].Value) != `{"a":1,"b":true}` {
		t.Fatalf("valor restaurado %q", g.Kvs[0].Value)
	}
	if _, err := svc.Revert(ctx, "prod", id, revs[0], res.ModRevision, "Cluster prod"); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("igual ao atual: %v", err)
	}
	hl, _ := edit.History(ctx, "prod", id)
	if len(hl.Entries) != 1 || hl.Entries[0].Action != history.ActionRevert || hl.Entries[0].RevBefore != revs[2] {
		t.Fatalf("histórico local %+v", hl)
	}
	// o binário volta byte a byte
	if r, err := svc.Revert(ctx, "prod", id, revs[2], res.ModRevision, "Cluster prod"); err != nil || !r.OK {
		t.Fatalf("restaurar binário %+v %v", r, err)
	}
	if g, _ := c.Get(ctx, "/app/cfg"); string(g.Kvs[0].Value) != "\xff\x00binário" {
		t.Fatalf("binário %q", g.Kvs[0].Value)
	}
	// chave excluída: recria só se continuar excluída
	if _, err := c.Delete(ctx, "/app/cfg"); err != nil {
		t.Fatal(err)
	}
	if r, err := svc.Revert(ctx, "prod", id, revs[1], 0, "Cluster prod"); err != nil || !r.OK {
		t.Fatalf("recriar %+v %v", r, err)
	}

	// exportar: todas as incarnações, binário em base64
	path := filepath.Join(t.TempDir(), "v.json")
	n, err := svc.ExportVersions(ctx, "prod", id, path)
	if err != nil || n != 7 { // 3 + 2 restaurações + exclusão + recriação
		t.Fatalf("exportar %d %v", n, err)
	}
	b, _ := os.ReadFile(path)
	var doc struct {
		Key       string `json:"key"`
		Truncated bool   `json:"truncated"`
		Versions  []struct {
			Deleted     bool   `json:"deleted"`
			Value       string `json:"value"`
			ValueBase64 string `json:"valueBase64"`
			SHA256      string `json:"sha256"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("json: %v\n%s", err, b)
	}
	if doc.Key != "/app/cfg" || doc.Truncated || !doc.Versions[1].Deleted || doc.Versions[2].ValueBase64 == "" || doc.Versions[0].Value != `{"a":2,"b":true}` || doc.Versions[0].SHA256 == "" {
		t.Fatalf("arquivo %s", b)
	}

	// alterações da pasta
	cp, err := svc.Changes(ctx, "prod", explorer.ID("/app/"), 0)
	if err != nil || len(cp.Changes) != 7 || !cp.Changes[5].Deleted || cp.Changes[0].KeyID != id {
		t.Fatalf("alterações %+v %v", cp, err)
	}

	// compactado: mensagem com a revisão
	if _, err := c.Compact(ctx, revs[2]); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ValueAt(ctx, "prod", id, revs[0]); domain.CodeOf(err) != domain.CodeCompacted || err.Error() == "" {
		t.Fatalf("compactado: %v", err)
	}
	if p, err := svc.Versions(ctx, "prod", id, revs[1], false); err != nil || p.Compacted != revs[2] {
		t.Fatalf("aviso de compactação %+v %v", p, err)
	}
}
