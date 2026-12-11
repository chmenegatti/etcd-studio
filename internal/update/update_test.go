package update

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.1.0", 0},
		{"v0.1.0", "0.1.1", -1},
		{"0.2.0", "0.1.9", 1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.0-rc.1", "1.0.0-rc.2", -1},
		{"1.0.0-rc.10", "1.0.0-rc.2", 1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0-1", "1.0.0-alpha", -1},
		{"0.1.0-dev", "0.1.0", -1},
		{"lixo", "0.0.1", -1},
		{"0.1.0+abc", "0.1.0", 0},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q, %q) = %d, quer %d", c.a, c.b, got, c.want)
		}
	}
}

func TestDetectAndAsset(t *testing.T) {
	env := func(goos, arch, exe string, vars map[string]string, portable bool, files ...string) Env {
		return Env{GOOS: goos, GOARCH: arch, Exe: exe, Portable: portable, Version: "0.1.0",
			Getenv: func(k string) string { return vars[k] },
			Exists: func(p string) bool {
				for _, f := range files {
					if f == p {
						return true
					}
				}
				return false
			}}
	}
	cases := []struct {
		e     Env
		kind  Kind
		asset string
	}{
		{env("linux", "amd64", "/tmp/.mount_x/etcd-studio", map[string]string{"APPIMAGE": "/home/u/ES.AppImage"}, false), KindAppImage, "etcd-studio_0.2.0_linux_x86_64.AppImage"},
		{env("linux", "arm64", "/usr/bin/etcd-studio", nil, false, "/var/lib/dpkg/info/etcd-studio.list"), KindDeb, "etcd-studio_0.2.0_arm64.deb"},
		{env("linux", "amd64", "/usr/bin/etcd-studio", nil, false, "/usr/bin/rpm"), KindRPM, "etcd-studio-0.2.0-1.x86_64.rpm"},
		{env("linux", "amd64", "/app/bin/etcd-studio", map[string]string{"FLATPAK_ID": "io.github.chmenegatti.EtcdStudio"}, false), KindFlatpak, ""},
		{env("windows", "arm64", `C:\ES\etcd-studio.exe`, nil, true), KindPortable, "etcd-studio_0.2.0_windows_arm64_portable.zip"},
		{env("windows", "amd64", `C:\ES\etcd-studio.exe`, nil, false), KindOther, ""},
		{env("darwin", "arm64", "/Applications/ETCD Studio.app/Contents/MacOS/etcd-studio", nil, false), KindDMG, "etcd-studio_0.2.0_macos_universal.dmg"},
		{env("linux", "amd64", "/home/u/bin/etcd-studio", nil, false), KindOther, ""},
		{env("linux", "amd64", "/usr/local/bin/etcd-studio", nil, false, "/usr/bin/rpm"), KindOther, ""}, // compilado do código
	}
	for i, c := range cases {
		tg := Detect(c.e)
		if tg.Kind != c.kind || AssetName(tg, "v0.2.0") != c.asset {
			t.Errorf("%d: %s %q", i, tg.Kind, AssetName(tg, "v0.2.0"))
		}
	}
	if tg := Detect(env("linux", "amd64", "/x", map[string]string{"APPIMAGE": "/a.AppImage"}, false)); tg.Exe != "/a.AppImage" {
		t.Fatalf("AppImage troca o arquivo .AppImage: %s", tg.Exe)
	}
	dev := env("linux", "amd64", "/x", map[string]string{"APPIMAGE": "/a"}, false)
	dev.Version = "0.1.0-dev"
	if Detect(dev).Kind != KindDev {
		t.Fatal("build de desenvolvimento só avisa")
	}
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func fakeGitHub(t *testing.T, tag string, files map[string][]byte, badSum string) *httptest.Server {
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/"+Repo+"/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("sem User-Agent")
		}
		rel := Release{Tag: tag, Name: tag, URL: srv.URL + "/rel", Notes: "notas"}
		for n, b := range files {
			rel.Assets = append(rel.Assets, Asset{Name: n, URL: srv.URL + "/dl/" + n, Size: int64(len(b))})
		}
		rel.Assets = append(rel.Assets, Asset{Name: SumsName, URL: srv.URL + "/dl/" + SumsName})
		_ = json.NewEncoder(w).Encode(rel)
	})
	mux.HandleFunc("/dl/", func(w http.ResponseWriter, r *http.Request) {
		n := strings.TrimPrefix(r.URL.Path, "/dl/")
		if n == SumsName {
			for f, b := range files {
				s := sum(b)
				if f == badSum {
					s = strings.Repeat("0", 64)
				}
				_, _ = fmt.Fprintf(w, "%s  %s\n", s, f)
			}
			return
		}
		_, _ = w.Write(files[n])
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestLatestDownloadInstallAppImage(t *testing.T) {
	newBin := []byte("#!/bin/sh\necho nova\n")
	name := "etcd-studio_0.2.0_linux_x86_64.AppImage"
	srv := fakeGitHub(t, "v0.2.0", map[string][]byte{name: newBin, "outro.deb": []byte("deb")}, "outro.deb")
	c := Client{HTTP: srv.Client(), API: srv.URL, UserAgent: "etcd-studio/test"}
	ctx := context.Background()
	rel, err := c.Latest(ctx)
	if err != nil || Compare(rel.Tag, "0.1.0") != 1 {
		t.Fatalf("%+v %v", rel, err)
	}
	sums, err := c.Sums(ctx, rel)
	if err != nil || len(sums) != 2 {
		t.Fatalf("sums %v %v", sums, err)
	}
	dir := t.TempDir()
	a, _ := rel.Asset(name)
	var calls int
	pkg, err := c.Download(ctx, a, sums[name], filepath.Join(dir, "updates"), func(done, total int64) { calls++ })
	if err != nil || calls == 0 {
		t.Fatalf("download: %v (%d)", err, calls)
	}
	// SHA256 errado: recusa e não deixa arquivo
	bad, _ := rel.Asset("outro.deb")
	if _, err := c.Download(ctx, bad, sums["outro.deb"], filepath.Join(dir, "updates"), nil); err == nil || !strings.Contains(err.Error(), "SHA256") {
		t.Fatalf("sha errado: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "updates")); len(left) != 1 {
		t.Fatalf("sobrou arquivo: %v", left)
	}
	exe := filepath.Join(dir, "ES.AppImage")
	_ = os.WriteFile(exe, []byte("velha"), 0o755)
	if err := Install(Target{Kind: KindAppImage, Exe: exe}, pkg); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(exe)
	st, _ := os.Stat(exe)
	if string(got) != string(newBin) || (runtime.GOOS != "windows" && st.Mode().Perm()&0o100 == 0) {
		t.Fatalf("trocou? %q %v", got, st.Mode())
	}
	if _, err := os.Stat(exe + ".old"); runtime.GOOS != "windows" && !os.IsNotExist(err) { // Windows: sai na próxima abertura (CleanupOld)
		t.Fatal("no Linux o antigo sai na hora")
	}
	if err := Install(Target{Kind: KindDeb, Exe: exe}, pkg); err == nil {
		t.Fatal("DEB não troca o executável")
	}
}

func TestInstallPortable(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "p.zip")
	f, _ := os.Create(pkg)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("etcd-studio_0.2.0_windows_amd64_portable/" + ExeName)
	_, _ = w.Write([]byte("exe novo"))
	w2, _ := zw.Create("etcd-studio_0.2.0_windows_amd64_portable/portable.txt")
	_, _ = w2.Write([]byte("x"))
	_ = zw.Close()
	_ = f.Close()
	app := filepath.Join(dir, "app")
	_ = os.MkdirAll(app, 0o700)
	exe := filepath.Join(app, ExeName)
	_ = os.WriteFile(exe, []byte("exe velho"), 0o755)
	if err := Install(Target{Kind: KindPortable, Exe: exe}, pkg); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "exe novo" {
		t.Fatalf("exe: %q", got)
	}
	// zip sem o exe: nada muda
	empty := filepath.Join(dir, "vazio.zip")
	f, _ = os.Create(empty)
	zw = zip.NewWriter(f)
	_ = zw.Close()
	_ = f.Close()
	if err := Install(Target{Kind: KindPortable, Exe: exe}, empty); err == nil {
		t.Fatal("zip sem exe")
	}
	if got, _ := os.ReadFile(exe); string(got) != "exe novo" {
		t.Fatalf("falha mexeu no exe: %q", got)
	}
	if _, err := os.Stat(exe + ".new"); !os.IsNotExist(err) {
		t.Fatal("sobrou .new")
	}
}

func TestNoRelease(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	c := Client{HTTP: srv.Client(), API: srv.URL, UserAgent: "x"}
	if _, err := c.Latest(context.Background()); err != ErrNoRelease {
		t.Fatalf("%v", err)
	}
}

func TestPruneDownloads(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"0.1.0", "0.1.0-rc.1", "0.2.0", "0.3.0"} {
		_ = os.MkdirAll(filepath.Join(dir, d), 0o700)
	}
	_ = os.WriteFile(filepath.Join(dir, "last-check"), []byte("1"), 0o600)
	ls := func() (out []string) {
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			out = append(out, e.Name())
		}
		return out
	}
	PruneDownloads(dir, "0.1.0", "") // abertura: versões até a atual saem
	if got := strings.Join(ls(), ","); got != "0.2.0,0.3.0,last-check" {
		t.Fatalf("abertura: %s", got)
	}
	PruneDownloads(dir, "0.1.0", "v0.3.0") // download: só a versão baixada fica
	if got := strings.Join(ls(), ","); got != "0.3.0,last-check" {
		t.Fatalf("download: %s", got)
	}
}

func TestInstallerDebRPM(t *testing.T) {
	has := func(files ...string) func(string) bool {
		return func(p string) bool {
			for _, f := range files {
				if f == p {
					return true
				}
			}
			return false
		}
	}
	if got := installer(KindDeb, has("/usr/bin/apt-get", "/usr/bin/dpkg")); got != nil {
		t.Fatalf("sem pkexec não instala: %v", got)
	}
	if got := installer(KindDeb, has("/usr/bin/pkexec", "/usr/bin/apt-get", "/usr/bin/dpkg")); len(got) < 3 || got[0] != "/usr/bin/pkexec" || got[1] != "/usr/bin/apt-get" {
		t.Fatalf("DEB usa apt-get: %v", got)
	}
	if got := installer(KindDeb, has("/usr/bin/pkexec", "/usr/bin/dpkg")); got[1] != "/usr/bin/dpkg" || got[len(got)-1] != "-i" {
		t.Fatalf("DEB sem apt-get usa dpkg -i: %v", got)
	}
	if got := installer(KindRPM, has("/usr/bin/pkexec", "/usr/bin/dnf", "/usr/bin/rpm")); got[1] != "/usr/bin/dnf" {
		t.Fatalf("RPM usa dnf: %v", got)
	}
	if got := installer(KindRPM, has("/usr/bin/pkexec", "/usr/bin/rpm")); got[1] != "/usr/bin/rpm" {
		t.Fatalf("RPM sem dnf usa rpm -U: %v", got)
	}
	if got := installer(KindOther, has("/usr/bin/pkexec", "/usr/bin/rpm")); got != nil {
		t.Fatalf("binário solto não instala: %v", got)
	}
	tg := Detect(Env{GOOS: "linux", GOARCH: "amd64", Exe: "/usr/bin/etcd-studio", Version: "0.1.0",
		Getenv: func(string) string { return "" }, Exists: has("/var/lib/dpkg/info/etcd-studio.list", "/usr/bin/pkexec", "/usr/bin/apt-get")})
	if tg.Kind != KindDeb || !tg.Installable() {
		t.Fatalf("DEB com pkexec instala: %+v", tg)
	}

	var ran []string
	orig := runInstaller
	t.Cleanup(func() { runInstaller = orig })
	runInstaller = func(args []string) ([]byte, error) { ran = args; return nil, nil }
	if err := Install(tg, "pkg.deb"); err != nil {
		t.Fatal(err)
	}
	if last := ran[len(ran)-1]; !filepath.IsAbs(last) || filepath.Base(last) != "pkg.deb" || ran[0] != "/usr/bin/pkexec" {
		t.Fatalf("comando: %v", ran)
	}
	if runtime.GOOS != "windows" {
		runInstaller = func([]string) ([]byte, error) { return nil, exec.Command("sh", "-c", "exit 126").Run() }
		if err := Install(tg, "pkg.deb"); !errors.Is(err, ErrAuthCanceled) {
			t.Fatalf("janela de senha fechada: %v", err)
		}
		runInstaller = func([]string) ([]byte, error) {
			return []byte("E: dependência quebrada"), exec.Command("sh", "-c", "exit 100").Run()
		}
		if err := Install(tg, "pkg.deb"); err == nil || !strings.Contains(err.Error(), "dependência quebrada") {
			t.Fatalf("saída do apt-get no erro: %v", err)
		}
	}
}
