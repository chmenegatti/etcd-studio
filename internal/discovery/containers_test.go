package discovery

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"testing"

	"etcdstudio/internal/domain"
)

const fakeList = `[
 {"Id":"aaaaaaaaaaaaaaaa","Names":["/es-etcd"],"Image":"quay.io/coreos/etcd:v3.7.4","State":"running",
  "Ports":[{"IP":"127.0.0.1","PrivatePort":2379,"PublicPort":12379,"Type":"tcp"},{"PrivatePort":2380,"Type":"tcp"}]},
 {"Id":"bbbbbbbbbbbbbbbb","Names":["/custom"],"Image":"minha/imagem","State":"running",
  "Ports":[{"IP":"0.0.0.0","PrivatePort":2379,"PublicPort":2379,"Type":"tcp"},{"IP":"::","PrivatePort":2379,"PublicPort":2379,"Type":"tcp"}]},
 {"Id":"cccccccccccccccc","Names":["/nginx"],"Image":"nginx","State":"running","Ports":[{"PrivatePort":80,"PublicPort":8080,"Type":"tcp"}]},
 {"Id":"dddddddddddddddd","Names":["/etcd-interno"],"Image":"bitnami/etcd","State":"running","Ports":[{"PrivatePort":2379,"Type":"tcp"}]}
]`

func serveUnix(t *testing.T, body string) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/containers/json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return sock
}

func TestFind(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("descoberta de contêineres não existe no Windows")
	}
	sock := serveUnix(t, fakeList)
	got, err := Find(context.Background(), []string{"/nao/existe.sock", sock})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("esperava 3 contêineres etcd, veio %d: %+v", len(got), got)
	}
	byName := map[string]Container{}
	for _, c := range got {
		byName[c.Name] = c
	}
	if eps := byName["es-etcd"].Endpoints; len(eps) != 1 || eps[0] != "127.0.0.1:12379" {
		t.Errorf("es-etcd: %v", eps)
	}
	if eps := byName["custom"].Endpoints; len(eps) != 1 || eps[0] != "localhost:2379" {
		t.Errorf("custom: %v", eps)
	}
	if eps := byName["etcd-interno"].Endpoints; len(eps) != 0 {
		t.Errorf("sem porta publicada não sugere endpoint: %v", eps)
	}
	if byName["es-etcd"].Runtime != "docker" || byName["es-etcd"].ID != "aaaaaaaaaaaa" {
		t.Errorf("%+v", byName["es-etcd"])
	}
}

func TestFindNoSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("descoberta de contêineres não existe no Windows")
	}
	if _, err := Find(context.Background(), []string{"/nao/existe.sock"}); domain.CodeOf(err) != domain.CodeNotFound {
		t.Fatalf("err %v", err)
	}
}
