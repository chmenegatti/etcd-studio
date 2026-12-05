package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"etcdstudio/internal/domain"
)

func reason(err error) string {
	if de, ok := err.(*domain.Error); ok {
		return de.Details["reason"]
	}
	return ""
}

func TestManager(t *testing.T) {
	root := t.TempDir()
	m, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if m.Active().ID != DefaultID || m.Dir() != root || len(m.List()) != 1 {
		t.Fatalf("inicial %+v %s", m.Active(), m.Dir())
	}
	w, err := m.Create(" Projeto A ", "", 1)
	if err != nil || w.Name != "Projeto A" {
		t.Fatalf("criar %+v %v", w, err)
	}
	if _, err := os.Stat(m.DirOf(w.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create("projeto a", "", 1); reason(err) != "workspace_name_taken" {
		t.Fatalf("repetido %v", err)
	}
	if _, err := m.Create(" ", "", 1); reason(err) != "workspace_name" {
		t.Fatalf("sem nome %v", err)
	}
	if _, err := m.Update(DefaultID, "", "o de sempre"); err != nil {
		t.Fatalf("padrão sem nome %v", err)
	}
	f := m.File("connections.json")
	if f() != filepath.Join(root, "connections.json") {
		t.Fatal(f())
	}
	if err := m.SetActive(w.ID); err != nil {
		t.Fatal(err)
	}
	if f() != filepath.Join(root, "workspaces", w.ID, "connections.json") {
		t.Fatalf("caminho não seguiu o ativo: %s", f())
	}
	// relido do arquivo
	m2, _ := Open(root)
	if m2.Active().ID != w.ID || len(m2.List()) != 2 {
		t.Fatalf("reaberto %+v", m2.List())
	}
	if err := m.Remove(w.ID); reason(err) != "workspace_active" {
		t.Fatalf("remover ativo %v", err)
	}
	if err := m.Remove(DefaultID); reason(err) != "workspace_default" {
		t.Fatalf("remover padrão %v", err)
	}
	_ = m.SetActive(DefaultID)
	if err := m.Remove(w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.DirOf(w.ID)); !os.IsNotExist(err) {
		t.Fatal("pasta ficou")
	}
	// ID que tentaria sair da pasta não é aceito
	if m.Remove("../x") == nil {
		t.Fatal("ID inválido aceito")
	}
	// arquivo corrompido: volta ao padrão, guarda o .bak
	_ = os.WriteFile(filepath.Join(root, "workspaces.json"), []byte("{"), 0o600)
	m3, err := Open(root)
	if err != nil || m3.Active().ID != DefaultID {
		t.Fatalf("corrompido %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "workspaces.json.bak")); err != nil {
		t.Fatal(err)
	}
}
