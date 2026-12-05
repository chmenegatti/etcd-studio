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
	if p.KnownHostsFile() != filepath.Join(home, "config", "known_hosts") {
		t.Fatalf("known_hosts em %s", p.KnownHostsFile())
	}
	if err := p.Ensure(); err != nil {
		t.Fatal(err)
	}
}
