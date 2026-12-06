package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/update"
)

func TestUpdateService(t *testing.T) {
	pkg := []byte("appimage nova")
	h := sha256.Sum256(pkg)
	name := "etcd-studio_0.2.0_linux_x86_64.AppImage"
	tag := "v0.2.0"
	var srv *httptest.Server
	var mu sync.Mutex
	hits := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/"+update.Repo+"/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		cur := tag
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(update.Release{Tag: cur, URL: srv.URL + "/r", Assets: []update.Asset{
			{Name: name, URL: srv.URL + "/dl/app", Size: int64(len(pkg))},
			{Name: update.SumsName, URL: srv.URL + "/dl/sums"},
		}})
	})
	mux.HandleFunc("/dl/app", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(pkg) })
	mux.HandleFunc("/dl/sums", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(h[:]), name)
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	exe := filepath.Join(dir, "ES.AppImage")
	_ = os.WriteFile(exe, []byte("velha"), 0o755)
	var restarted string
	var events []string
	enabled := false
	unsaved := 1
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	svc := NewUpdateService(UpdateDeps{
		Version: "0.1.0",
		Target:  update.Target{Kind: update.KindAppImage, OS: "linux", Arch: "amd64", Exe: exe},
		Dir:     filepath.Join(dir, "updates"),
		Client:  update.Client{HTTP: srv.Client(), API: srv.URL},
		Enabled: func() bool { return enabled },
		Emit: func(n string, _ any) {
			mu.Lock()
			events = append(events, n)
			mu.Unlock()
		},
		Restart: func(e string) error { restarted = e; return nil },
		Unsaved: func() int { return unsaved },
		Log:     quietLog(),
		Now:     func() time.Time { return now },
	})
	ctx := context.Background()

	// desligada: a agenda não acessa a rede
	svc.autoCheck()
	if hits != 0 {
		t.Fatal("verificou com a preferência desligada")
	}
	if _, err := svc.Download(ctx); domain.CodeOf(err) != domain.CodeConflict {
		t.Fatalf("baixar sem verificar: %v", err)
	}

	info, err := svc.Check(ctx)
	if err != nil || !info.Newer || !info.CanInstall || info.Asset != name || info.Latest != "0.2.0" {
		t.Fatalf("check: %+v %v", info, err)
	}
	info, err = svc.Download(ctx)
	if err != nil || info.Downloaded == "" {
		t.Fatalf("download: %+v %v", info, err)
	}
	if len(events) == 0 || events[len(events)-1] != EventUpdateProgress {
		t.Fatalf("progresso: %v", events)
	}
	// verificar de novo mantém o baixado
	if info, _ = svc.Check(ctx); info.Downloaded == "" {
		t.Fatal("perdeu o pacote baixado")
	}
	// edição não salva pergunta antes
	if err := svc.Install(ctx, false); domain.CodeOf(err) != domain.CodeConfirmation {
		t.Fatalf("sem perguntar: %v", err)
	}
	if err := svc.Install(ctx, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != string(pkg) || restarted != exe {
		t.Fatalf("instalou? %q %q", got, restarted)
	}
	// instalado: não oferece instalar de novo nesta execução
	if i := svc.Info(ctx); i.CanInstall || i.Downloaded != "" {
		t.Fatalf("estado depois de instalar: %+v", i)
	}
	if err := svc.Install(ctx, true); domain.CodeOf(err) != domain.CodeConflict {
		t.Fatalf("instalar duas vezes: %v", err)
	}
	// a última verificação vale entre aberturas: outra instância com a mesma
	// pasta e a preferência ligada não consulta antes de 20 h
	enabled = true
	mu.Lock()
	before := hits
	mu.Unlock()
	svcB := NewUpdateService(UpdateDeps{Version: "0.1.0", Target: update.Target{Kind: update.KindAppImage, Arch: "amd64", Exe: exe},
		Dir: filepath.Join(dir, "updates"), Client: update.Client{HTTP: srv.Client(), API: srv.URL},
		Enabled: func() bool { return enabled }, Emit: func(string, any) {}, Log: quietLog(), Now: func() time.Time { return now }})
	svcB.autoCheck()
	mu.Lock()
	after := hits
	mu.Unlock()
	if after != before {
		t.Fatal("consultou de novo logo depois de abrir")
	}
	// reinício que falha: a troca já aconteceu e a mensagem diz para reabrir
	_, _ = svcB.Check(ctx)
	_ = os.WriteFile(exe, []byte("velha"), 0o755)
	if _, err := svcB.Download(ctx); err != nil {
		t.Fatal(err)
	}
	svcB.d.Restart = func(string) error { return os.ErrPermission }
	if err := svcB.Install(ctx, true); domain.CodeOf(err) != domain.CodeUpdate || !strings.Contains(err.Error(), "feche e abra") {
		t.Fatalf("reinício falhou: %v", err)
	}
	if i := svcB.Info(ctx); i.CanInstall {
		t.Fatal("continua oferecendo instalar")
	}
	enabled = false

	// agenda ligada: avisa uma vez por versão e respeita o intervalo
	unsaved = 0
	enabled = true
	svc2 := NewUpdateService(UpdateDeps{Version: "0.1.0", Target: update.Target{Kind: update.KindDeb, Arch: "amd64"},
		Client: update.Client{HTTP: srv.Client(), API: srv.URL}, Enabled: func() bool { return enabled },
		Emit: func(n string, _ any) {
			mu.Lock()
			events = append(events, n)
			mu.Unlock()
		}, Log: quietLog(), Now: func() time.Time { return now }})
	events = nil
	svc2.autoCheck()
	svc2.autoCheck() // antes de 20 h: não consulta
	if len(events) != 1 || events[0] != EventUpdateAvailable {
		t.Fatalf("aviso: %v", events)
	}
	if i := svc2.Info(ctx); i.CanInstall || i.CanDownload {
		t.Fatalf("DEB sem o pacote na release não baixa nem instala: %+v", i)
	}
	now = now.Add(21 * time.Hour)
	svc2.autoCheck() // consulta de novo, mesma versão: não avisa outra vez
	if len(events) != 1 {
		t.Fatalf("avisou de novo: %v", events)
	}
	mu.Lock()
	tag = "v0.3.0"
	mu.Unlock()
	now = now.Add(21 * time.Hour)
	svc2.autoCheck()
	if len(events) != 2 {
		t.Fatalf("versão nova sem aviso: %v", events)
	}
	// versão igual: não é nova
	svc3 := NewUpdateService(UpdateDeps{Version: "0.3.0", Target: update.Target{Kind: update.KindAppImage, Arch: "amd64"},
		Client: update.Client{HTTP: srv.Client(), API: srv.URL}, Log: quietLog()})
	if i, _ := svc3.Check(ctx); i.Newer || i.CanDownload {
		t.Fatalf("mesma versão: %+v", i)
	}
}
