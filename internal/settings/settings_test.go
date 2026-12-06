package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestLoadMissingGivesDefaults(t *testing.T) {
	st, err := NewStore(filepath.Join(t.TempDir(), "s.json")).Load()
	if err != nil || !reflect.DeepEqual(st, Defaults()) {
		t.Fatalf("got %+v, %v", st, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg", "s.json")
	s := NewStore(path)
	want := Settings{Language: "en", Theme: "studio-light", Animations: false,
		Layout:      Layout{SidebarSize: 30, SidebarCollapsed: true, PanelSize: 40, SidebarSide: "right", PanelSide: "right"},
		AutoRefresh: false, TreeSort: "name", EditorIndent: "tab",
		Appearance: Appearance{AccentColor: "#ff8800", UIFont: "Noto Sans", MonoFont: "Fira Code", FontSize: 15,
			EditorFontSize: 16, LineHeight: 1.8, Density: "compact", IconSize: "large", Transparency: 40},
		Keybindings: map[string]string{"palette.open": "Ctrl+K", "layout.toggleSidebar": ""}, RestoreSession: false,
		Monitor: Monitor{Enabled: false, IntervalSec: 60, RetentionDays: 30}}
	if _, err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if st, _ := os.Stat(path); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 { // Windows: sem bits Unix
		t.Fatalf("permissão %v", st.Mode().Perm())
	}
}

func TestNormalizeMonitor(t *testing.T) {
	got := Settings{Monitor: Monitor{Enabled: true, IntervalSec: 7, RetentionDays: 365}}.Normalize().Monitor
	if got != (Monitor{Enabled: true, IntervalSec: 15, RetentionDays: 7}) {
		t.Fatalf("monitor %+v", got)
	}
	// arquivo antigo, sem "monitor": padrões ligados
	st := NewStore(filepath.Join(t.TempDir(), "s.json"))
	_ = os.WriteFile(st.path(), []byte(`{"language":"en"}`), 0o600)
	if s, _ := st.Load(); s.Monitor != DefaultMonitor() {
		t.Fatalf("antigo: %+v", s.Monitor)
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
	if err == nil || !reflect.DeepEqual(st, Defaults()) {
		t.Fatalf("got %+v, %v", st, err)
	}
	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Fatal("sem .bak")
	}
}

func TestNormalizeAppearanceAndKeybindings(t *testing.T) {
	in := Defaults()
	in.Appearance = Appearance{AccentColor: "red", Accent2Color: "#12345g", UIFont: `x"; } body {`, MonoFont: "Mono;",
		FontSize: 99, EditorFontSize: 2, LineHeight: 9, Density: "huge", IconSize: "xl", Transparency: 90}
	in.Keybindings = map[string]string{"palette.open": "Ctrl+Shift+P", "Bad Id": "Ctrl+K", "tabs.close": "Ctrl+Hyper+W", "tabs.next": ""}
	in.Layout.SidebarSide, in.Layout.PanelSide = "top", "left"
	got := in.Normalize()
	if !reflect.DeepEqual(got.Appearance, DefaultAppearance()) {
		t.Fatalf("aparência %+v", got.Appearance)
	}
	want := map[string]string{"palette.open": "Ctrl+Shift+P", "tabs.next": ""}
	if !reflect.DeepEqual(got.Keybindings, want) {
		t.Fatalf("atalhos %v", got.Keybindings)
	}
	if got.Layout.SidebarSide != "left" || got.Layout.PanelSide != "bottom" {
		t.Fatalf("layout %+v", got.Layout)
	}
	if (Settings{}).Normalize().Keybindings == nil {
		t.Fatal("atalhos nil")
	}
}

func TestOldFileGetsNewDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	if err := os.WriteFile(path, []byte(`{"language":"en","theme":"studio-light","animations":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := NewStore(path).Load()
	if err != nil || !st.RestoreSession || st.Appearance != DefaultAppearance() || st.Layout.SidebarSide != "left" {
		t.Fatalf("got %+v, %v", st, err)
	}
}
