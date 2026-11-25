package explorer

import (
	"context"
	"testing"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/testutil/etcdtest"
)

func val(t *testing.T, c *clientv3.Client, key string) (string, *clientv3.GetResponse) {
	t.Helper()
	r, err := c.Get(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Kvs) == 0 {
		return "", r
	}
	return string(r.Kvs[0].Value), r
}

// Duas edições concorrentes da mesma revisão: a segunda vira conflito
// (com o valor atual para o diff), nunca perda da primeira.
func TestSaveConcurrentEditsConflict(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	put(t, c, map[string]string{"/cfg/app": `{"v":1}`})
	_, r := val(t, c, "/cfg/app")
	loaded := r.Kvs[0].ModRevision

	a, err := Save(ctx, c, "/cfg/app", `{"v":"ana"}`, loaded)
	if err != nil || !a.OK || a.ModRevision <= loaded {
		t.Fatalf("primeira edição: %+v, %v", a, err)
	}
	b, err := Save(ctx, c, "/cfg/app", `{"v":"bruno"}`, loaded)
	if err != nil {
		t.Fatal(err)
	}
	if b.OK || b.Conflict == nil || b.Conflict.Deleted || b.Conflict.Current == nil {
		t.Fatalf("segunda edição deveria conflitar: %+v", b)
	}
	if b.Conflict.Current.Text != `{"v":"ana"}` || b.Conflict.Current.ModRevision != a.ModRevision {
		t.Fatalf("conflito sem o valor atual: %+v", b.Conflict.Current)
	}
	if v, _ := val(t, c, "/cfg/app"); v != `{"v":"ana"}` {
		t.Fatalf("a primeira edição foi perdida: %q", v)
	}
	// "Sobrescrever" = nova tentativa com a revisão atual.
	o, err := Save(ctx, c, "/cfg/app", `{"v":"bruno"}`, b.Conflict.Current.ModRevision)
	if err != nil || !o.OK {
		t.Fatalf("sobrescrever: %+v, %v", o, err)
	}
}

func TestSaveDeletedAndLease(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	lease, err := c.Grant(ctx, 600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Put(ctx, "/l", "a", clientv3.WithLease(lease.ID)); err != nil {
		t.Fatal(err)
	}
	_, r := val(t, c, "/l")
	res, err := Save(ctx, c, "/l", "b", r.Kvs[0].ModRevision)
	if err != nil || !res.OK {
		t.Fatalf("%+v %v", res, err)
	}
	if _, r = val(t, c, "/l"); r.Kvs[0].Lease != int64(lease.ID) {
		t.Fatalf("lease perdido ao salvar: %d", r.Kvs[0].Lease)
	}
	mod := r.Kvs[0].ModRevision
	if _, err := c.Delete(ctx, "/l"); err != nil {
		t.Fatal(err)
	}
	res, err = Save(ctx, c, "/l", "c", mod)
	if err != nil || res.OK || res.Conflict == nil || !res.Conflict.Deleted {
		t.Fatalf("chave excluída por fora deveria conflitar: %+v %v", res, err)
	}
	if v, _ := val(t, c, "/l"); v != "" {
		t.Fatalf("salvar recriou a chave excluída: %q", v)
	}
}

// Binário não fica editável por acidente: o backend recusa mesmo que o
// frontend mande texto com a revisão certa.
func TestSaveRefusesBinary(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	put(t, c, map[string]string{"/bin": "\x00\x01\xfe", "/k8s": "k8s\x00\x0a\x0bpod"})
	for _, k := range []string{"/bin", "/k8s"} {
		_, r := val(t, c, k)
		_, err := Save(ctx, c, k, "texto", r.Kvs[0].ModRevision)
		if domain.CodeOf(err) != domain.CodeNotEditable {
			t.Fatalf("%s: quer not_editable, veio %v", k, err)
		}
		if v, _ := val(t, c, k); v == "texto" {
			t.Fatalf("%s: binário sobrescrito", k)
		}
	}
	if _, err := Save(ctx, c, "/bin", "x", -1); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("revisão negativa: %v", err)
	}
	// revisão 0 = recriar: só grava se a chave não existir
	if _, err := Save(ctx, c, "/bin", "x", 0); domain.CodeOf(err) != domain.CodeAlreadyExists {
		t.Fatalf("recriar sobre existente: %v", err)
	}
	if res, err := Save(ctx, c, "/recriada\xff", "x", 0); err != nil || !res.OK {
		t.Fatalf("recriar inexistente (nome não-UTF-8): %+v %v", res, err)
	}
	if _, err := Save(ctx, c, "/bin", "\xff", 1); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("texto não UTF-8: %v", err)
	}
}

func TestCreateDeleteDuplicate(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()

	if res, err := Create(ctx, c, "/n/a", "1"); err != nil || !res.OK {
		t.Fatalf("criar: %+v %v", res, err)
	}
	if _, err := Create(ctx, c, "/n/a", "2"); domain.CodeOf(err) != domain.CodeAlreadyExists {
		t.Fatalf("criar existente: %v", err)
	}
	if v, _ := val(t, c, "/n/a"); v != "1" {
		t.Fatalf("criar sobrescreveu: %q", v)
	}

	put(t, c, map[string]string{"/n/bin": "\x00\xff"})
	if res, err := Duplicate(ctx, c, "/n/bin", "/n/bin-copia"); err != nil || !res.OK {
		t.Fatalf("duplicar: %+v %v", res, err)
	}
	if v, _ := val(t, c, "/n/bin-copia"); v != "\x00\xff" {
		t.Fatalf("cópia diferente: %q", v)
	}
	if _, err := Duplicate(ctx, c, "/n/a", "/n/bin"); domain.CodeOf(err) != domain.CodeAlreadyExists {
		t.Fatalf("duplicar sobre existente: %v", err)
	}
	if _, err := Duplicate(ctx, c, "/n/nada", "/n/x"); domain.CodeOf(err) != domain.CodeNotFound {
		t.Fatalf("duplicar inexistente: %v", err)
	}

	_, r := val(t, c, "/n/a")
	old := r.Kvs[0].ModRevision
	put(t, c, map[string]string{"/n/a": "mudou"})
	res, err := Delete(ctx, c, "/n/a", old)
	if err != nil || res.OK || res.Conflict == nil || res.Conflict.Current.Text != "mudou" {
		t.Fatalf("excluir versão antiga deveria conflitar: %+v %v", res, err)
	}
	if res, err := Delete(ctx, c, "/n/a", 0); err != nil || !res.OK {
		t.Fatalf("excluir: %+v %v", res, err)
	}
	if _, err := Delete(ctx, c, "/n/a", 0); domain.CodeOf(err) != domain.CodeNotFound {
		t.Fatalf("excluir inexistente: %v", err)
	}
}

func TestWritesRefusedReadOnly(t *testing.T) {
	srv := etcdtest.Start(t)
	c := srv.Client(t)
	ctx := context.Background()
	put(t, c, map[string]string{"/ro": "v"})
	_, r := val(t, c, "/ro")
	ro := etcd.ReadOnly(c)
	checks := map[string]func() error{
		"save":      func() error { _, err := Save(ctx, ro, "/ro", "x", r.Kvs[0].ModRevision); return err },
		"create":    func() error { _, err := Create(ctx, ro, "/ro2", "x"); return err },
		"delete":    func() error { _, err := Delete(ctx, ro, "/ro", 0); return err },
		"duplicate": func() error { _, err := Duplicate(ctx, ro, "/ro", "/ro3"); return err },
	}
	for name, f := range checks {
		if err := f(); domain.CodeOf(err) != domain.CodeReadOnly {
			t.Errorf("%s: quer read_only, veio %v", name, err)
		}
	}
	if v, _ := val(t, c, "/ro"); v != "v" {
		t.Fatalf("valor mudou em conexão somente leitura: %q", v)
	}
}

func TestValidateNewKey(t *testing.T) {
	for k, ok := range map[string]bool{"/a/b": true, "a": true, "": false, "/a/": false, "a\nb": false, "\xff": false} {
		if (ValidateNewKey(k, '/') == nil) != ok {
			t.Errorf("%q: ok=%v esperado", k, ok)
		}
	}
}
