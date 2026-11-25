package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/secrets"
	"etcdstudio/internal/store"
	"etcdstudio/internal/testutil/etcdtest"
)

type fixture struct {
	svc   *ConnectionService
	vault *secrets.Vault
	mgr   *etcd.Manager
	dir   string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	dir := t.TempDir()
	v := secrets.New(secrets.NewMemoryKeyring(), filepath.Join(dir, "keys"))
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	st := store.NewConnections(filepath.Join(dir, "connections.json"))
	return fixture{svc: NewConnectionService(st, v, m, nil, quietLog()), vault: v, mgr: m, dir: dir}
}

func ptr(s string) *string { return &s }

func TestSaveConnectWithStoredPassword(t *testing.T) {
	srv := etcdtest.Start(t)
	srv.EnableAuth(t, "s3nh4-do-root")
	f := newFixture(t)
	ctx := context.Background()

	res, err := f.svc.Save(ctx, domain.Connection{Name: "Local", Endpoints: []string{srv.Endpoint}, Username: "root", Environment: domain.EnvDev},
		SecretsInput{Password: ptr("s3nh4-do-root")})
	if err != nil {
		t.Fatal(err)
	}
	if res.Connection.ID == "" || !res.Connection.HasPassword || res.PasswordSessionOnly {
		t.Fatalf("save: %+v", res)
	}
	raw, _ := os.ReadFile(filepath.Join(f.dir, "connections.json"))
	if strings.Contains(string(raw), "s3nh4") {
		t.Fatal("senha em texto puro em connections.json")
	}
	info, err := f.svc.Connect(ctx, res.Connection.ID, ConnectRequest{})
	if err != nil || info.Version == "" {
		t.Fatalf("connect: %v", err)
	}
	if got, _ := f.svc.store.Get(res.Connection.ID); got.LastUsedAt == 0 {
		t.Fatal("último uso não registrado")
	}
	// Editar a conexão derruba a sessão antiga.
	c := res.Connection
	c.Name = "Local editada"
	if _, err := f.svc.Save(ctx, c, SecretsInput{}); err != nil {
		t.Fatal(err)
	}
	if len(f.mgr.Statuses()) != 0 {
		t.Fatal("sessão deveria ter sido fechada após editar")
	}
	if p, ok, _ := f.vault.Password(c.ID); !ok || p != "s3nh4-do-root" {
		t.Fatal("editar sem informar senha deveria manter a guardada")
	}
}

func TestConnectPasswordRequired(t *testing.T) {
	srv := etcdtest.Start(t)
	srv.EnableAuth(t, "pw")
	f := newFixture(t)
	ctx := context.Background()
	res, err := f.svc.Save(ctx, domain.Connection{Name: "Sem senha", Endpoints: []string{srv.Endpoint}, Username: "root"}, SecretsInput{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Connect(ctx, res.Connection.ID, ConnectRequest{}); domain.CodeOf(err) != domain.CodePasswordRequired {
		t.Fatalf("err %v", err)
	}
	if _, err := f.svc.Connect(ctx, res.Connection.ID, ConnectRequest{Password: ptr("errada")}); domain.CodeOf(err) != domain.CodeConnAuth {
		t.Fatalf("senha errada: %v", err)
	}
	if _, err := f.svc.Connect(ctx, res.Connection.ID, ConnectRequest{Password: ptr("pw"), Remember: false}); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.store.Get(res.Connection.ID); got.HasPassword {
		t.Fatal("sem 'lembrar' não deveria marcar senha guardada")
	}
}

func TestValidationAndDelete(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.svc.Save(ctx, domain.Connection{Name: "", Endpoints: []string{"x"}}, SecretsInput{}); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("validação: %v", err)
	}
	res, err := f.svc.Save(ctx, domain.Connection{Name: "A", Endpoints: []string{"localhost:2379"}, Username: "u"}, SecretsInput{Password: ptr("x")})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, res.Connection.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := f.vault.Password(res.Connection.ID); ok {
		t.Fatal("senha ficou no cofre após excluir")
	}
	list, _ := f.svc.List(ctx)
	if len(list.Connections) != 0 || !list.SecretsAvailable {
		t.Fatalf("%+v", list)
	}
}

func TestDuplicateCopiesSecrets(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	certs := etcdtest.GenCerts(t)
	res, err := f.svc.Save(ctx, domain.Connection{
		Name: "Prod", Endpoints: []string{"etcd.prod:2379"}, Username: "u", Environment: domain.EnvProd, ReadOnly: true,
		TLS: domain.TLS{Enabled: true, CAPath: certs.CA, CertPath: certs.ClientCert},
	}, SecretsInput{Password: ptr("pw"), ImportKeyPath: certs.ClientKey})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Connection.TLS.KeyStored || res.Connection.TLS.KeyPath != "" {
		t.Fatalf("chave não importada: %+v", res.Connection.TLS)
	}
	dup, err := f.svc.Duplicate(ctx, res.Connection.ID, "Prod (cópia)")
	if err != nil {
		t.Fatal(err)
	}
	if dup.ID == res.Connection.ID || !dup.ReadOnly || dup.Environment != domain.EnvProd {
		t.Fatalf("dup %+v", dup)
	}
	if p, ok, _ := f.vault.Password(dup.ID); !ok || p != "pw" {
		t.Fatal("senha não copiada")
	}
	if _, err := f.vault.LoadKey(dup.ID); err != nil {
		t.Fatalf("chave não copiada: %v", err)
	}
	// Editar mantendo a chave importada (sem caminho novo).
	c := dup
	c.Name = "Prod 2"
	saved, err := f.svc.Save(ctx, c, SecretsInput{})
	if err != nil || !saved.Connection.TLS.KeyStored {
		t.Fatalf("edição perdeu a chave: %+v %v", saved.Connection.TLS, err)
	}
}

func TestExportImportProfiles(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, n := range []string{"Dev", "Hml"} {
		if _, err := f.svc.Save(ctx, domain.Connection{Name: n, Endpoints: []string{"localhost:2379"}, Username: "u", Group: "Projeto X"}, SecretsInput{Password: ptr("segredo-" + n)}); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(f.dir, "perfis.json")
	n, err := f.svc.ExportProfiles(ctx, nil, path)
	if err != nil || n != 2 {
		t.Fatalf("export %d %v", n, err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "segredo") {
		t.Fatal("export levou senha")
	}
	imported, err := f.svc.ImportProfiles(ctx, path)
	if err != nil || len(imported) != 2 {
		t.Fatalf("import %v %v", imported, err)
	}
	if imported[0].Name != "Dev (2)" || imported[0].HasPassword || imported[0].Group != "Projeto X" {
		t.Fatalf("import %+v", imported[0])
	}
	list, _ := f.svc.List(ctx)
	if len(list.Connections) != 4 {
		t.Fatalf("total %d", len(list.Connections))
	}
}

func TestTestUsesStoredPasswordForSavedConnection(t *testing.T) {
	srv := etcdtest.Start(t)
	srv.EnableAuth(t, "pw")
	f := newFixture(t)
	ctx := context.Background()
	res, err := f.svc.Save(ctx, domain.Connection{Name: "A", Endpoints: []string{srv.Endpoint}, Username: "root"}, SecretsInput{Password: ptr("pw")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Test(ctx, res.Connection, SecretsInput{}); err != nil {
		t.Fatalf("teste com senha guardada: %v", err)
	}
	draft := domain.Connection{Endpoints: []string{srv.Endpoint}, Username: "root"}
	if _, err := f.svc.Test(ctx, draft, SecretsInput{Password: ptr("errada")}); domain.CodeOf(err) != domain.CodeConnAuth {
		t.Fatalf("rascunho com senha errada: %v", err)
	}
}
