package mvcc

import (
	"context"
	"fmt"
	"testing"

	"etcdstudio/internal/testutil/etcdtest"
)

func name(k string) (string, string, bool) { return k, "id:" + k, false }

func TestVersionsAcrossIncarnationsAndCompaction(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	put := func(k, v string) int64 {
		r, err := c.Put(ctx, k, v)
		if err != nil {
			t.Fatal(err)
		}
		return r.Header.Revision
	}
	r1 := put("/k", "v1")
	put("/outra", "x")
	r2 := put("/k", "v2")
	r3 := put("/k", "v3")
	del, err := c.Delete(ctx, "/k")
	if err != nil {
		t.Fatal(err)
	}
	rd := del.Header.Revision
	put("/outra", "y")
	r4 := put("/k", "nova")
	r5 := put("/k", "nova2")

	// incarnação atual: para na criação pedindo varredura
	p, err := Versions(ctx, c, "/k", WalkOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Versions) != 2 || p.Versions[0].ModRevision != r5 || p.Versions[1].ModRevision != r4 || !p.NeedsScan || p.Next != r4-1 {
		t.Fatalf("página 1 %+v", p)
	}
	if p.Versions[0].Version != 2 || p.Versions[0].Size != 5 || p.Versions[0].Hash == "" {
		t.Fatalf("versão %+v", p.Versions[0])
	}
	// continuar com varredura: exclusão e a incarnação anterior inteira
	p2, err := Versions(ctx, c, "/k", WalkOptions{Before: p.Next, Scans: 1})
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{rd, r3, r2, r1}
	if len(p2.Versions) != 4 || !p2.Versions[0].Deleted || !p2.NeedsScan || p2.Next != r1-1 {
		t.Fatalf("página 2 %+v", p2)
	}
	for i, w := range want {
		if p2.Versions[i].ModRevision != w {
			t.Fatalf("página 2 [%d] = %d, quer %d", i, p2.Versions[i].ModRevision, w)
		}
	}
	// a primeira incarnação começa em r1: nova varredura não acha nada antes
	p3, err := Versions(ctx, c, "/k", WalkOptions{Before: p2.Next, Scans: 1})
	if err != nil || len(p3.Versions) != 0 || p3.Next != 0 || p3.NeedsScan || p3.Compacted != 0 {
		t.Fatalf("antes da primeira %+v %v", p3, err)
	}
	// paginação
	if pp, _ := Versions(ctx, c, "/k", WalkOptions{Limit: 1}); len(pp.Versions) != 1 || pp.Next != r5-1 || pp.NeedsScan {
		t.Fatalf("limite %+v", pp)
	}

	// chave excluída agora: a primeira página precisa da varredura
	if _, err := c.Delete(ctx, "/k"); err != nil {
		t.Fatal(err)
	}
	if pd, _ := Versions(ctx, c, "/k", WalkOptions{}); len(pd.Versions) != 0 || !pd.NeedsScan {
		t.Fatalf("excluída sem varredura %+v", pd)
	}
	pd, err := Versions(ctx, c, "/k", WalkOptions{Scans: 1})
	if err != nil || len(pd.Versions) != 3 || !pd.Versions[0].Deleted || pd.Versions[1].ModRevision != r5 {
		t.Fatalf("excluída %+v %v", pd, err)
	}

	// compactação: o aviso diz a revisão, nunca um erro genérico
	if _, err := c.Compact(ctx, r3); err != nil {
		t.Fatal(err)
	}
	if cr, err := CompactRevision(ctx, c, "/k", 0); err != nil || cr != r3 {
		t.Fatalf("revisão compactada %d %v", cr, err)
	}
	pc, err := Versions(ctx, c, "/k", WalkOptions{Before: rd - 1})
	if err != nil {
		t.Fatal(err)
	}
	// r3 ainda é legível (é o estado na revisão compactada); r2 não
	if len(pc.Versions) != 1 || pc.Versions[0].ModRevision != r3 || pc.Compacted != r3 || pc.Next != 0 {
		t.Fatalf("compactada %+v", pc)
	}
}

func TestChanges(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	first := int64(0)
	for i := 0; i < 5; i++ {
		r, err := c.Put(ctx, fmt.Sprintf("/app/k%d", i), "v")
		if err != nil {
			t.Fatal(err)
		}
		if first == 0 {
			first = r.Header.Revision
		}
	}
	if _, err := c.Put(ctx, "/fora", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Delete(ctx, "/app/k0"); err != nil {
		t.Fatal(err)
	}
	p, err := Changes(ctx, c, "/app/", 0, 100, name)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Changes) != 6 || !p.Changes[0].Created || !p.Changes[5].Deleted || p.Changes[5].Key != "/app/k0" || p.Next != 0 {
		t.Fatalf("alterações %+v", p)
	}
	// teto: para numa fronteira de revisão e diz onde continuar
	p2, err := Changes(ctx, c, "/app/", first, 2, name)
	if err != nil || len(p2.Changes) != 2 || p2.Next != first+2 {
		t.Fatalf("teto %+v %v", p2, err)
	}
	// compactado: começa depois da compactação e avisa
	if _, err := c.Compact(ctx, first+2); err != nil {
		t.Fatal(err)
	}
	p3, err := Changes(ctx, c, "/app/", first, 100, name)
	if err != nil || p3.Compacted != first+2 || p3.From != first+3 || len(p3.Changes) != 3 {
		t.Fatalf("compactado %+v %v", p3, err)
	}
}
