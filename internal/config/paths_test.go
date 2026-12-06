package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveHomeOverride(t *testing.T) {
	home := t.TempDir()
	p, err := Resolve(func(k string) string {
		if k == "ETCD_STUDIO_HOME" {
			return home
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.KnownHostsFile() != filepath.Join(home, "config", "known_hosts") {
		t.Fatalf("known_hosts em %s", p.KnownHostsFile())
	}
	if err := p.Ensure(); err != nil {
		t.Fatal(err)
	}
}

func TestResolvePortable(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir()) // macOS: /var é link para /private/var
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "etcd-studio.exe")
	_ = os.WriteFile(exe, nil, 0o700)
	old := executable
	executable = func() (string, error) { return exe, nil }
	defer func() { executable = old }()
	none := func(string) string { return "" }
	if p, _ := Resolve(none); p.Portable {
		t.Fatal("sem marcador não é portable")
	}
	_ = os.WriteFile(filepath.Join(dir, PortableMarker), []byte("x"), 0o600)
	p, err := Resolve(none)
	if err != nil || !p.Portable || p.ConfigDir != filepath.Join(dir, "data", "config") {
		t.Fatalf("portable: %+v %v", p, err)
	}
	// ETCD_STUDIO_HOME vence o marcador
	if p, _ := Resolve(func(k string) string {
		if k == "ETCD_STUDIO_HOME" {
			return t.TempDir()
		}
		return ""
	}); p.Portable {
		t.Fatal("HOME definido não é portable")
	}
}
