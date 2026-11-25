package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"etcdstudio/internal/domain"
)

func conn(id, name, group string) domain.Connection {
	return domain.Connection{ID: id, Name: name, Group: group, Endpoints: []string{"localhost:2379"}}.Normalize()
}

func TestConnectionsCRUD(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.json")
	s := NewConnections(path)
	for _, c := range []domain.Connection{conn("a", "A", "dev"), conn("b", "B", ""), conn("c", "C", "prod")} {
		if err := s.Upsert(c); err != nil {
			t.Fatal(err)
		}
	}
	list, groups, err := s.List()
	if err != nil || len(list) != 3 || list[0].ID != "a" || list[2].ID != "c" {
		t.Fatalf("list %+v %v", list, err)
	}
	if strings.Join(groups, ",") != "dev,prod" {
		t.Fatalf("groups %v", groups)
	}
	if err := s.Reorder([]string{"c", "a", "b"}); err != nil {
		t.Fatal(err)
	}
	list, _, _ = s.List()
	if list[0].ID != "c" || list[1].ID != "a" {
		t.Fatalf("ordem %v %v", list[0].ID, list[1].ID)
	}
	if _, err := s.Modify("b", func(c *domain.Connection) { c.Favorite = true }); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get("b"); !got.Favorite {
		t.Fatal("favorito não persistiu")
	}
	if err := s.RenameGroup("dev", "desenvolvimento"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get("a"); got.Group != "desenvolvimento" {
		t.Fatalf("grupo %q", got.Group)
	}
	if err := s.SetGroups([]string{"vazio", "prod"}); err != nil {
		t.Fatal(err)
	}
	if _, groups, _ = s.List(); strings.Join(groups, ",") != "vazio,prod,desenvolvimento" {
		t.Fatalf("groups %v", groups)
	}
	if err := s.Delete("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("a"); domain.CodeOf(err) != domain.CodeNotFound {
		t.Fatalf("err %v", err)
	}
	if err := s.Delete("zzz"); domain.CodeOf(err) != domain.CodeNotFound {
		t.Fatalf("err %v", err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("perm %v", st.Mode().Perm())
	}
}

func TestProfilesExportStripsSecretsAndLocalData(t *testing.T) {
	c := conn("a", "A", "grupo")
	c.Username, c.HasPassword = "root", true
	c.Environment, c.ReadOnly = domain.EnvProd, true
	c.LastUsedAt, c.CreatedAt, c.Order = 123456789, 987654321, 4
	withKey := conn("b", "B", "")
	withKey.TLS = domain.TLS{Enabled: true, CAPath: "/ca.pem", CertPath: "/c.pem", KeyStored: true}

	b, err := ExportProfiles([]domain.Connection{c, withKey})
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{`"hasPassword": true`, `"keyStored": true`, "123456789", "987654321"} {
		if strings.Contains(string(b), leak) {
			t.Fatalf("export vazou %s: %s", leak, b)
		}
	}
	// A com usuário e ambiente volta íntegra; B (cert sem chave fora do cofre) é recusada.
	if _, err := ParseProfiles(b); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("perfil com certificado sem chave deveria ser recusado: %v", err)
	}
	b, _ = ExportProfiles([]domain.Connection{c})
	got, err := ParseProfiles(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].HasPassword || got[0].Username != "root" || got[0].Environment != domain.EnvProd || !got[0].ReadOnly || got[0].Group != "grupo" {
		t.Fatalf("ida e volta: %+v", got)
	}
}

func TestCorruptedConnectionsFileIsNotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(path, []byte(`{"connections":[{"id":"x"`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewConnections(path)
	if _, _, err := s.List(); err == nil {
		t.Fatal("arquivo corrompido deveria dar erro")
	}
	if err := s.Upsert(conn("n", "Nova", "")); err == nil {
		t.Fatal("gravar sobre arquivo corrompido apagaria as conexões do usuário")
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != `{"connections":[{"id":"x"` {
		t.Fatal("arquivo corrompido foi alterado")
	}
}

func TestParseProfilesRejects(t *testing.T) {
	for _, in := range []string{`{`, `{"format":"x","version":1}`, `{"format":"etcd-studio/profiles","version":9}`,
		`{"format":"etcd-studio/profiles","version":1,"connections":[{"name":""}]}`} {
		if _, err := ParseProfiles([]byte(in)); domain.CodeOf(err) != domain.CodeInvalidArgument {
			t.Errorf("%s: err %v", in, err)
		}
	}
}
