package logging

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedaction(t *testing.T) {
	var buf bytes.Buffer
	log, c, err := New(Options{Level: slog.LevelDebug, Console: &buf})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	log.Info("conectar",
		"password", "s3nh4-secreta",
		"private_key", "-----BEGIN KEY-----",
		slog.Group("tls", slog.String("keyPEM", "pem-secreto")),
		"value", "valor-da-chave",
		"args", `[{"password":"pw-do-wails"}]`,
		"result", "resultado-sensivel",
		"endpoint", "10.0.0.1:2379",
	)
	out := buf.String()
	for _, leak := range []string{"s3nh4-secreta", "BEGIN KEY", "pem-secreto", "valor-da-chave", "pw-do-wails", "resultado-sensivel"} {
		if strings.Contains(out, leak) {
			t.Fatalf("vazou %q no log: %s", leak, out)
		}
	}
	if !strings.Contains(out, "10.0.0.1:2379") {
		t.Fatalf("atributo comum sumiu: %s", out)
	}
}

func TestIsSensitive(t *testing.T) {
	for _, k := range []string{"Password", "ssh_passphrase", "authToken", "privateKey", "client-key-pem"} {
		if !IsSensitive(k) {
			t.Errorf("%s deveria ser sensível", k)
		}
	}
	for _, k := range []string{"endpoint", "user", "timeout"} {
		if IsSensitive(k) {
			t.Errorf("%s não deveria ser sensível", k)
		}
	}
}

func TestFileAndRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "app.log")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), maxLogBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	log, c, err := New(Options{FilePath: path})
	if err != nil {
		t.Fatal(err)
	}
	log.Info("ok")
	_ = c.Close()
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatal("log grande não foi rotacionado")
	}
	st, _ := os.Stat(path)
	if st.Size() == 0 || st.Size() > 1000 {
		t.Fatalf("log novo com %d bytes", st.Size())
	}
}
