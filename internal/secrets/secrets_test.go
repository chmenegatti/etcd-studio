package secrets

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"etcdstudio/internal/domain"
)

func TestPasswordRoundTrip(t *testing.T) {
	kr := NewMemoryKeyring()
	v := New(kr, t.TempDir())
	if !v.Available() {
		t.Fatal("chaveiro em memória deveria estar disponível")
	}
	if len(kr.m) != 0 {
		t.Fatalf("a sondagem não deve gravar no chaveiro do usuário: %v", kr.m)
	}
	persisted, err := v.SetPassword("c1", "s3nh4")
	if err != nil || !persisted {
		t.Fatalf("persisted=%v err=%v", persisted, err)
	}
	if p, ok, _ := v.Password("c1"); !ok || p != "s3nh4" {
		t.Fatalf("got %q %v", p, ok)
	}
	if err := v.DeletePassword("c1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := v.Password("c1"); ok {
		t.Fatal("senha deveria ter sido apagada")
	}
	if err := v.DeletePassword("c1"); err != nil {
		t.Fatalf("apagar o que não existe não é erro: %v", err)
	}
}

type brokenKeyring struct{}

func (brokenKeyring) Get(string, string) (string, error) { return "", errors.New("sem dbus") }
func (brokenKeyring) Set(string, string, string) error   { return errors.New("sem dbus") }
func (brokenKeyring) Delete(string, string) error        { return errors.New("sem dbus") }

func TestWithoutKeyringPasswordsStayInSession(t *testing.T) {
	dir := t.TempDir()
	v := New(brokenKeyring{}, dir)
	if v.Available() {
		t.Fatal("deveria estar indisponível")
	}
	persisted, err := v.SetPassword("c1", "s3nh4")
	if err != nil || persisted {
		t.Fatalf("persisted=%v err=%v", persisted, err)
	}
	if p, ok, _ := v.Password("c1"); !ok || p != "s3nh4" {
		t.Fatal("senha da sessão sumiu")
	}
	if err := v.StoreKey("c1", []byte("PEM")); domain.CodeOf(err) != domain.CodeSecretsUnavailable {
		t.Fatalf("importar chave sem chaveiro: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatal("nada sensível deveria ir para o disco")
	}
}

func TestStoredKeyIsEncrypted(t *testing.T) {
	dir := t.TempDir()
	v := New(NewMemoryKeyring(), dir)
	pem := []byte("-----BEGIN PRIVATE KEY-----\nsegredo\n-----END PRIVATE KEY-----\n")
	if err := v.StoreKey("c1", pem); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "c1.key.enc"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("segredo")) || bytes.Contains(raw, []byte("PRIVATE KEY")) {
		t.Fatal("chave privada em texto puro no disco")
	}
	if st, _ := os.Stat(filepath.Join(dir, "c1.key.enc")); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 { // Windows: sem bits Unix
		t.Fatalf("permissão %v", st.Mode().Perm())
	}
	got, err := v.LoadKey("c1")
	if err != nil || !bytes.Equal(got, pem) {
		t.Fatalf("got %q %v", got, err)
	}
	// Outro cofre (outra chave de dados) não decifra.
	other := New(NewMemoryKeyring(), dir)
	if _, err := other.LoadKey("c1"); err == nil {
		t.Fatal("decifrou com chave de dados errada")
	}
	if err := v.DeleteAll("c1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "c1.key.enc")); !os.IsNotExist(err) {
		t.Fatal("arquivo cifrado não foi apagado")
	}
}

func TestNamedSecretsAndKeysAreIndependent(t *testing.T) {
	dir := t.TempDir()
	v := New(NewMemoryKeyring(), dir)
	for _, n := range []string{SecretPassword, SecretSSHPassword, SecretSSHPassphrase} {
		if _, err := v.SetSecret("c1", n, "valor-"+n); err != nil {
			t.Fatal(err)
		}
	}
	if err := v.StoreKeyAs("c1", KeySSH, []byte("ssh")); err != nil {
		t.Fatal(err)
	}
	if err := v.StoreKey("c1", []byte("tls")); err != nil {
		t.Fatal(err)
	}
	if p, _, _ := v.Secret("c1", SecretSSHPassphrase); p != "valor-ssh-passphrase" {
		t.Fatalf("got %q", p)
	}
	if k, _ := v.LoadKeyAs("c1", KeySSH); string(k) != "ssh" {
		t.Fatalf("ssh key %q", k)
	}
	if k, _ := v.LoadKey("c1"); string(k) != "tls" {
		t.Fatalf("tls key %q", k)
	}
	if err := v.DeleteAll("c1"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{SecretPassword, SecretSSHPassword, SecretSSHPassphrase} {
		if _, ok, _ := v.Secret("c1", n); ok {
			t.Errorf("%s sobrou", n)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("arquivos sobraram: %v", entries)
	}
}
