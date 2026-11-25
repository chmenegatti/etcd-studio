package audit

import (
	"context"
	"path/filepath"
	"testing"
)

func TestRecordListItems(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	items := []Item{
		{Key: "/a/1", Action: "delete", Status: ItemDone},
		{Key: "/a/2", Action: "delete", Status: ItemFailed, ErrorCode: "conflict", Error: "mudou"},
		{Key: "/a/3", Action: "delete", Status: ItemSkipped, ErrorCode: "canceled"},
	}
	id, err := s.Record(ctx, Operation{ConnID: "c1", ConnName: "Pagamentos PROD", Environment: "prod", Kind: KindBatchDelete, Summary: "/a/"}, items)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Record(ctx, Operation{ConnID: "c2", Kind: KindSave, Summary: "/b/x_100%"}, []Item{{Key: "/b/x_100%", Action: "update", Status: ItemDone}}); err != nil {
		t.Fatal(err)
	}
	all, _ := s.List(ctx, Filter{})
	if len(all) != 2 || all[0].Kind != KindSave || all[0].Status != StatusOK {
		t.Fatalf("lista: %+v", all)
	}
	op := all[1]
	if op.ID != id || op.Total != 3 || op.Done != 1 || op.Failed != 1 || op.Skipped != 1 || op.Status != StatusPartial || op.ConnName != "Pagamentos PROD" {
		t.Fatalf("contadores: %+v", op)
	}
	if l, _ := s.List(ctx, Filter{ConnID: "c1"}); len(l) != 1 {
		t.Fatalf("filtro conexão: %v", l)
	}
	if l, _ := s.List(ctx, Filter{Query: "/a/2"}); len(l) != 1 || l[0].ID != id {
		t.Fatalf("busca por chave do item: %v", l)
	}
	if l, _ := s.List(ctx, Filter{Query: "_100%"}); len(l) != 1 {
		t.Fatalf("curinga escapado: %v", l)
	}
	if l, _ := s.List(ctx, Filter{Query: "x%1"}); len(l) != 0 {
		t.Fatalf("%% não pode virar curinga: %v", l)
	}
	probs, _ := s.Items(ctx, id, true, 0)
	if len(probs) != 2 || probs[0].Key != "/a/2" || probs[0].ErrorCode != "conflict" {
		t.Fatalf("itens com problema: %+v", probs)
	}
	if _, err := s.Items(ctx, 999, false, 0); err != ErrNotFound {
		t.Fatalf("inexistente: %v", err)
	}
}

func TestPrune(t *testing.T) {
	ctx := context.Background()
	s, _ := Open(ctx, filepath.Join(t.TempDir(), "audit.db"))
	defer func() { _ = s.Close() }()
	var first int64
	for i := range KeepOperations + 3 {
		id, err := s.Record(ctx, Operation{ConnID: "c", Kind: KindSave}, []Item{{Key: "k", Status: ItemDone}})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = id
		}
	}
	if _, err := s.Items(ctx, first, false, 0); err != ErrNotFound {
		t.Fatalf("operação antiga deveria sair: %v", err)
	}
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM items`).Scan(&n)
	if n != KeepOperations {
		t.Fatalf("itens órfãos: %d", n)
	}
}

func TestStatusOf(t *testing.T) {
	cases := map[string]string{
		StatusOf(3, 3, 0, 0, false): StatusOK,
		StatusOf(3, 0, 3, 0, false): StatusFailed,
		StatusOf(3, 2, 1, 0, false): StatusPartial,
		StatusOf(3, 1, 0, 2, true):  StatusCanceled,
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %s want %s", got, want)
		}
	}
}

func TestPruneByItems(t *testing.T) {
	ctx := context.Background()
	s, _ := Open(ctx, filepath.Join(t.TempDir(), "audit.db"))
	defer func() { _ = s.Close() }()
	big := func() []Item {
		items := make([]Item, KeepItems/3+1)
		for i := range items {
			items[i] = Item{Key: "k", Status: ItemDone}
		}
		return items
	}
	var ids []int64
	for range 4 {
		id, err := s.Record(ctx, Operation{ConnID: "c", Kind: KindBatchDelete}, big())
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	// 4 × (1/3 do teto + 1) passa do teto: as duas mais antigas saem.
	for i, want := range []bool{false, false, true, true} {
		_, err := s.Items(ctx, ids[i], true, 1)
		if (err == nil) != want {
			t.Fatalf("operação %d: presente=%v, quer %v", i, err == nil, want)
		}
	}
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM items`).Scan(&n)
	if n > KeepItems {
		t.Fatalf("itens acima do teto: %d", n)
	}
}
