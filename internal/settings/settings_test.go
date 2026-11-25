package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingGivesDefaults(t *testing.T) {
	st, err := NewStore(filepath.Join(t.TempDir(), "s.json")).Load()
	if err != nil || st != Defaults() {
		t.Fatalf("got %+v, %v", st, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg", "s.json")
	s := NewStore(path)
	want := Settings{Language: "en", Theme: "studio-light", Animations: false,
		Layout: Layout{SidebarSize: 30, SidebarCollapsed: true, PanelSize: 40}, AutoRefresh: false, TreeSort: "name", EditorIndent: "tab"}
	if _, err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || got != want {
		t.Fatalf("got %+v, %v", got, err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("permissão %v", st.Mode().Perm())
	}
}

func TestNormalize(t *testing.T) {
	got := Settings{Language: "xx", Theme: "neon", Layout: Layout{SidebarSize: 99, PanelSize: 1}}.Normalize()
	d := Defaults()
	if got.Language != d.Language || got.Theme != d.Theme ||
		got.Layout.SidebarSize != d.Layout.SidebarSize || got.Layout.PanelSize != d.Layout.PanelSize {
		t.Fatalf("got %+v", got)
	}
}

func TestCorruptedFileBackedUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := NewStore(path).Load()
	if err == nil || st != Defaults() {
		t.Fatalf("got %+v, %v", st, err)
	}
	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Fatal("sem .bak")
	}
}
