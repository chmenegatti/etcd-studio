package store

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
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
	if st, _ := os.Stat(path); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 { // Windows: sem bits Unix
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

func TestKeyPrefs(t *testing.T) {
	s := NewKeyPrefs(filepath.Join(t.TempDir(), "kp.json"))
	p, err := s.Get("c1")
	if err != nil || len(p.Favorites) != 0 || p.Pinned == nil {
		t.Fatalf("%+v %v", p, err)
	}
	b := Bookmark{ID: "L2E", Path: "/a", IsDir: false}
	if p, _ = s.Toggle("c1", BookmarkFavorite, b); len(p.Favorites) != 1 {
		t.Fatal("favorito não entrou")
	}
	if p, _ = s.Toggle("c1", BookmarkPinned, b); len(p.Pinned) != 1 {
		t.Fatal("fixada não entrou")
	}
	// Mesma chave como pasta é outra marcação.
	if p, _ = s.Toggle("c1", BookmarkFavorite, Bookmark{ID: "L2E", Path: "/a/", IsDir: true}); len(p.Favorites) != 2 {
		t.Fatalf("favoritos %+v", p.Favorites)
	}
	if p, _ = s.Toggle("c1", BookmarkFavorite, b); len(p.Favorites) != 1 || !p.Favorites[0].IsDir {
		t.Fatalf("desmarcar: %+v", p.Favorites)
	}
	if other, _ := s.Get("c2"); len(other.Favorites) != 0 {
		t.Fatal("marcações vazaram entre conexões")
	}
	if _, err := s.Toggle("c1", "lixo", b); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatal(err)
	}
	if err := s.DeleteConnection("c1"); err != nil {
		t.Fatal(err)
	}
	if p, _ = s.Get("c1"); len(p.Favorites)+len(p.Pinned) != 0 {
		t.Fatal("marcações sobraram após excluir a conexão")
	}
}

func TestSessionRoundTripAndLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	s := NewSession(path)
	empty, err := s.Load()
	if err != nil || len(empty.Tabs) != 0 || empty.ActiveTab != -1 || empty.Connected == nil || empty.Expanded == nil {
		t.Fatalf("vazia: %+v %v", empty, err)
	}
	ref := "/a"
	big := strings.Repeat("x", maxSessionRef+1)
	in := Session{
		Tabs: []SessionTab{
			{Kind: "welcome"},
			{Kind: "bogus"},
			{Kind: "dir", ConnID: "c1", Ref: &ref, Back: []string{"/", big}},
			{Kind: "key", ConnID: "c1", Ref: &big},
		},
		ActiveTab:  2,
		ActiveConn: "c1",
		Connected:  []string{"c1", "", big},
		Expanded:   map[string][]string{"c1": {"/", "/a/"}, big: {"/"}, "": {"/"}},
	}
	if _, err := s.Save(in); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tabs) != 2 || got.Tabs[1].Kind != "dir" || *got.Tabs[1].Ref != "/a" || got.ActiveTab != 1 {
		t.Fatalf("abas: %+v", got)
	}
	if len(got.Tabs[1].Back) != 1 || got.Expanded["c1"][1] != "/a/" || len(got.Expanded) != 1 || len(got.Connected) != 1 {
		t.Fatalf("histórico/expandidas: %+v", got)
	}
	if err := os.WriteFile(path, []byte("{x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if bad, err := s.Load(); err != nil || len(bad.Tabs) != 0 {
		t.Fatalf("corrompida: %+v %v", bad, err)
	}
}

func TestTerminalStore(t *testing.T) {
	s := NewTerminal(filepath.Join(t.TempDir(), "terminal.json"))
	for _, l := range []string{"get /a", "get /a", "member list", ""} {
		if err := s.AddHistory(TermHistoryEntry{Line: l, ConnID: "c"}); err != nil {
			t.Fatal(err)
		}
	}
	h, _ := s.History()
	if len(h) != 2 || h[0].Line != "get /a" || h[1].Line != "member list" {
		t.Fatalf("histórico sem repetir em seguida: %+v", h)
	}
	for i := 0; i < MaxTermHistory+5; i++ {
		_ = s.AddHistory(TermHistoryEntry{Line: "get /" + strconv.Itoa(i), ConnID: "c"})
	}
	if h, _ = s.History(); len(h) != MaxTermHistory || h[len(h)-1].Line != "get /"+strconv.Itoa(MaxTermHistory+4) {
		t.Fatalf("teto %d", len(h))
	}
	favs, err := s.SaveFavorite(TermFavorite{Line: " get /a --prefix "})
	if err != nil || len(favs) != 1 || favs[0].Name != "get /a --prefix" || favs[0].ID == "" {
		t.Fatalf("favorito %+v %v", favs, err)
	}
	if favs, err = s.SaveFavorite(TermFavorite{ID: favs[0].ID, Name: "Apps", Line: "get /a --prefix"}); err != nil || favs[0].Name != "Apps" {
		t.Fatalf("renomear %+v %v", favs, err)
	}
	if _, err := s.SaveFavorite(TermFavorite{ID: "nao-existe", Line: "x"}); err == nil {
		t.Fatal("editar inexistente")
	}
	if err := s.ClearHistory(); err != nil {
		t.Fatal(err)
	}
	if favs, _ = s.Favorites(); len(favs) != 1 {
		t.Fatal("limpar histórico apagou favoritos")
	}
	if favs, _ = s.DeleteFavorite(favs[0].ID); len(favs) != 0 {
		t.Fatal("favorito não removido")
	}
}

// Uma troca de workspace no meio de uma operação (o caminho muda entre a
// leitura e a gravação) não pode gravar o conteúdo de um arquivo no outro.
func TestPathPinnedPerOperation(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.json"), filepath.Join(dir, "b.json")
	calls := 0
	s := NewConnectionsAt(func() string {
		calls++
		if calls%2 == 0 {
			return b
		}
		return a
	})
	if err := s.Upsert(domain.Connection{ID: "x", Name: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b); err == nil {
		t.Fatal("gravou no arquivo do outro workspace")
	}
	if _, err := os.Stat(a); err != nil {
		t.Fatal(err)
	}
}

func TestKeyDocsRemap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kd.json")
	s := NewKeyDocsAt(func() string { return path })
	for _, id := range []string{"a", "b", "c"} {
		if _, err := s.Update("c1", id, func(d *KeyDoc) error { d.Description = id; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.Remap("c1", map[string]string{"a": "z", "b": "c", "nada": "y"})
	if err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	all, _ := s.Connection("c1")
	if all["z"].Description != "a" || all["b"].Description != "b" || all["c"].Description != "c" || len(all) != 3 {
		t.Fatalf("%+v", all)
	}
}
