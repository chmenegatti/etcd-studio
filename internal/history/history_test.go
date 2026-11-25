package history

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"etcdstudio/internal/secrets"
)

func open(t *testing.T, kr secrets.Keyring) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "history.db")
	s, err := Open(context.Background(), path, secrets.New(kr, filepath.Join(dir, "keys")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func TestRecordListValuesEncrypted(t *testing.T) {
	s, path := open(t, secrets.NewMemoryKeyring())
	ctx := context.Background()
	secret := []byte(`{"senha":"valor-muito-secreto-123"}`)
	if err := s.Record(ctx, Entry{ConnID: "c1", KeyID: "k", Action: ActionSave, RevBefore: 5, RevAfter: 9}, []byte("antes"), secret); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(ctx, Entry{ConnID: "c1", KeyID: "k", Action: ActionDelete, RevBefore: 9}, secret, nil); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx, "c1", "k", 0)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %v", list, err)
	}
	if list[0].Action != ActionDelete || list[0].HasAfter || !list[0].HasBefore || list[1].RevAfter != 9 || list[1].SizeAfter != len(secret) {
		t.Fatalf("entradas: %+v", list)
	}
	v, err := s.Values(ctx, "c1", list[1].ID)
	if err != nil || v.Before != "antes" || v.After != string(secret) {
		t.Fatalf("valores: %+v %v", v, err)
	}
	if _, err := s.Values(ctx, "outra", list[1].ID); err == nil {
		t.Fatal("leu entrada de outra conexão")
	}
	_ = s.Close()
	for _, f := range []string{path, path + "-wal"} {
		raw, _ := os.ReadFile(f)
		if bytes.Contains(raw, []byte("valor-muito-secreto")) {
			t.Fatalf("valor em claro em %s", f)
		}
	}
}

func TestDisabledWithoutKeyring(t *testing.T) {
	s, _ := open(t, brokenKeyring{})
	ctx := context.Background()
	if s.Enabled() {
		t.Fatal("habilitado sem chaveiro")
	}
	if err := s.Record(ctx, Entry{ConnID: "c", KeyID: "k", Action: ActionSave}, []byte("a"), []byte("b")); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.List(ctx, "c", "k", 0); len(l) != 0 {
		t.Fatalf("gravou sem chaveiro: %v", l)
	}
}

func TestPruneAndDeleteConnection(t *testing.T) {
	s, _ := open(t, secrets.NewMemoryKeyring())
	ctx := context.Background()
	for i := range KeepPerKey + 7 {
		if err := s.Record(ctx, Entry{ConnID: "c", KeyID: "k", Action: ActionSave, RevAfter: int64(i)}, nil, []byte("v")); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.Record(ctx, Entry{ConnID: "c", KeyID: "outra", Action: ActionCreate}, nil, []byte("v"))
	l, _ := s.List(ctx, "c", "k", 0)
	if len(l) != KeepPerKey || l[0].RevAfter != KeepPerKey+6 {
		t.Fatalf("poda: %d entradas, primeira rev %d", len(l), l[0].RevAfter)
	}
	if err := s.DeleteConnection(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.List(ctx, "c", "outra", 0); len(l) != 0 {
		t.Fatalf("sobrou histórico da conexão excluída: %v", l)
	}
}

type brokenKeyring struct{}

func (brokenKeyring) Get(string, string) (string, error) { return "", errors.New("sem dbus") }
func (brokenKeyring) Set(string, string, string) error   { return errors.New("sem dbus") }
func (brokenKeyring) Delete(string, string) error        { return errors.New("sem dbus") }

func TestRecordMany(t *testing.T) {
	s, _ := open(t, secrets.NewMemoryKeyring())
	ctx := context.Background()
	ws := []Write{
		{Entry: Entry{ConnID: "c", KeyID: "a", Action: ActionDelete, RevBefore: 3}, Before: []byte("va")},
		{Entry: Entry{ConnID: "c", KeyID: "b", Action: ActionDelete, RevBefore: 4}, Before: []byte("vb")},
	}
	for range KeepPerKey { // a poda por chave vale também no lote
		ws = append(ws, Write{Entry: Entry{ConnID: "c", KeyID: "a", Action: ActionSave}, After: []byte("x")})
	}
	if err := s.RecordMany(ctx, ws); err != nil {
		t.Fatal(err)
	}
	b, _ := s.List(ctx, "c", "b", 0)
	if len(b) != 1 || b[0].Action != ActionDelete || b[0].RevBefore != 4 {
		t.Fatalf("b: %+v", b)
	}
	if v, err := s.Values(ctx, "c", b[0].ID); err != nil || v.Before != "vb" || v.After != "" {
		t.Fatalf("valor de b: %+v %v", v, err)
	}
	if a, _ := s.List(ctx, "c", "a", 0); len(a) != KeepPerKey {
		t.Fatalf("poda de a: %d", len(a))
	}
}
