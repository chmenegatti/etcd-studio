package config

import (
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
	if p.SettingsFile() != filepath.Join(home, "config", "settings.json") {
		t.Fatalf("settings em %s", p.SettingsFile())
	}
	if err := p.Ensure(); err != nil {
		t.Fatal(err)
	}
}
