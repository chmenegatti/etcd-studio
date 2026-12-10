// Package update consulta a última release no GitHub, escolhe o pacote da
// plataforma, baixa conferindo o SHA256 e troca o executável quando o app foi
// instalado como AppImage ou Windows portable. DEB e RPM são instalados pelo
// gerenciador de pacotes via pkexec (o sistema pede a senha de administrador);
// Flatpak e DMG ficam com o usuário.
package update

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Repo é o repositório das releases.
const Repo = "chmenegatti/etcd-studio"

// DefaultAPI é a API do GitHub (ETCD_STUDIO_UPDATE_API troca, para testes).
const DefaultAPI = "https://api.github.com"

// Tetos.
const (
	MaxAsset    = 512 << 20 // pacote maior que isso é recusado
	MaxMetadata = 4 << 20   // JSON da release e SHA256SUMS
	SumsName    = "SHA256SUMS"
	ExeName     = "etcd-studio.exe"
)

// Kind é como o app foi instalado.
type Kind string

const (
	KindAppImage Kind = "appimage" // troca automática
	KindPortable Kind = "portable" // troca automática
	KindDeb      Kind = "deb"      // baixa e mostra o arquivo
	KindRPM      Kind = "rpm"      // baixa e mostra o arquivo
	KindDMG      Kind = "dmg"      // baixa e mostra o arquivo
	KindFlatpak  Kind = "flatpak"  // só avisa (flatpak update)
	KindDev      Kind = "dev"      // build de desenvolvimento: só avisa
	KindOther    Kind = "other"    // binário solto: só avisa
)

// Installable: o app troca o próprio executável (sem privilégio).
func (k Kind) Installable() bool { return k == KindAppImage || k == KindPortable }

// Downloadable: há um pacote da plataforma para baixar.
func (k Kind) Downloadable() bool {
	return k.Installable() || k == KindDeb || k == KindRPM || k == KindDMG
}

// Target descreve a instalação atual.
type Target struct {
	Kind Kind
	OS   string
	Arch string
	Exe  string // arquivo a trocar (o .AppImage ou o .exe)
	// Installer instala o pacote baixado com privilégio (DEB e RPM): o
	// comando, sem o caminho do pacote, já com pkexec na frente. Vazio sem
	// pkexec ou sem gerenciador de pacotes conhecido.
	Installer []string
}

// Installable: o app instala a versão nova sozinho (trocando o executável ou
// pelo gerenciador de pacotes).
func (t Target) Installable() bool { return t.Kind.Installable() || len(t.Installer) > 0 }

// Env é o que Detect consulta (trocado nos testes).
type Env struct {
	GOOS, GOARCH string
	Getenv       func(string) string
	Exe          string
	Portable     bool
	Version      string
	Exists       func(string) bool
}

// Detect descobre a forma de instalação.
func Detect(e Env) Target {
	t := Target{OS: e.GOOS, Arch: e.GOARCH, Exe: e.Exe}
	exists := e.Exists
	if exists == nil {
		exists = func(p string) bool { _, err := os.Stat(p); return err == nil }
	}
	switch {
	case strings.Contains(e.Version, "-dev"):
		t.Kind = KindDev
	case e.Getenv("APPIMAGE") != "":
		t.Kind, t.Exe = KindAppImage, e.Getenv("APPIMAGE")
	case e.Getenv("FLATPAK_ID") != "":
		t.Kind = KindFlatpak
	case e.GOOS == "windows" && e.Portable:
		t.Kind = KindPortable
	case e.GOOS == "darwin":
		t.Kind = KindDMG
	case e.GOOS == "linux" && e.Exe == "/usr/bin/etcd-studio": // caminho dos pacotes DEB e RPM
		switch {
		case exists("/var/lib/dpkg/info/etcd-studio.list"):
			t.Kind = KindDeb
		case exists("/usr/bin/rpm") || exists("/bin/rpm"):
			t.Kind = KindRPM
		default:
			t.Kind = KindOther
		}
		t.Installer = installer(t.Kind, exists)
	default:
		t.Kind = KindOther
	}
	return t
}

// installer escolhe o comando que instala o pacote baixado. apt-get e dnf
// resolvem dependências novas; dpkg e rpm ficam de reserva. As opções do dpkg
// mantêm arquivos de configuração alterados localmente sem perguntar (não há
// terminal).
func installer(k Kind, exists func(string) bool) []string {
	const pkexec = "/usr/bin/pkexec"
	if !exists(pkexec) {
		return nil
	}
	switch k {
	case KindDeb:
		if exists("/usr/bin/apt-get") {
			return []string{pkexec, "/usr/bin/apt-get", "install", "-y", "--allow-downgrades",
				"-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold"}
		}
		if exists("/usr/bin/dpkg") {
			return []string{pkexec, "/usr/bin/dpkg", "--force-confdef", "--force-confold", "-i"}
		}
	case KindRPM:
		if exists("/usr/bin/dnf") {
			return []string{pkexec, "/usr/bin/dnf", "install", "-y"}
		}
		if exists("/usr/bin/zypper") {
			return []string{pkexec, "/usr/bin/zypper", "--non-interactive", "install", "--allow-unsigned-rpm"}
		}
		if exists("/usr/bin/rpm") {
			return []string{pkexec, "/usr/bin/rpm", "-U"}
		}
	}
	return nil
}

// ErrAuthCanceled: o usuário fechou a janela de senha do pkexec.
var ErrAuthCanceled = errors.New("autenticação cancelada")

// runInstaller roda o gerenciador de pacotes (trocado nos testes).
var runInstaller = func(args []string) ([]byte, error) {
	return exec.Command(args[0], args[1:]...).CombinedOutput()
}

// installPackage instala o DEB/RPM baixado. pkexec sai com 126 quando a
// janela de senha é fechada e 127 quando a autorização é negada.
func installPackage(t Target, pkg string) error {
	abs, err := filepath.Abs(pkg) // apt-get só trata como arquivo local com caminho
	if err != nil {
		return err
	}
	out, err := runInstaller(append(append([]string{}, t.Installer...), abs))
	if err == nil {
		return nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		switch ee.ExitCode() {
		case 126:
			return ErrAuthCanceled
		case 127:
			return errors.New("autorização negada pelo sistema")
		}
	}
	msg := strings.TrimSpace(string(out))
	if len(msg) > 600 {
		msg = "…" + msg[len(msg)-600:]
	}
	if msg != "" {
		return fmt.Errorf("%s: %w\n%s", filepath.Base(t.Installer[1]), err, msg)
	}
	return fmt.Errorf("%s: %w", filepath.Base(t.Installer[1]), err)
}

// Local monta o Env da máquina.
func Local(version string, portable bool) Env {
	exe, _ := os.Executable()
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return Env{GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Getenv: os.Getenv, Exe: exe, Portable: portable, Version: version}
}

// AssetName é o nome do pacote da versão para o alvo ("" se não há).
func AssetName(t Target, version string) string {
	v := strings.TrimPrefix(version, "v")
	linuxArch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[t.Arch]
	switch t.Kind {
	case KindAppImage:
		if linuxArch != "" {
			return fmt.Sprintf("etcd-studio_%s_linux_%s.AppImage", v, linuxArch)
		}
	case KindPortable:
		return fmt.Sprintf("etcd-studio_%s_windows_%s_portable.zip", v, t.Arch)
	case KindDeb:
		return fmt.Sprintf("etcd-studio_%s_%s.deb", v, t.Arch)
	case KindRPM:
		if linuxArch != "" {
			return fmt.Sprintf("etcd-studio-%s-1.%s.rpm", v, linuxArch)
		}
	case KindDMG:
		return fmt.Sprintf("etcd-studio_%s_macos_universal.dmg", v)
	}
	return ""
}

// ---- versões ----

type semver struct {
	n   [3]int
	pre string
}

func parse(v string) (semver, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	var s semver
	if i := strings.IndexByte(v, '-'); i >= 0 {
		s.pre, v = v[i+1:], v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return s, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return s, false
		}
		s.n[i] = n
	}
	return s, true
}

// Compare compara versões semânticas (-1, 0, 1). Pré-release vem antes da
// final; identificadores comparados em ordem (numéricos como número).
// Inválida conta como menor.
func Compare(a, b string) int {
	x, okA := parse(a)
	y, okB := parse(b)
	switch {
	case !okA && !okB:
		return 0
	case !okA:
		return -1
	case !okB:
		return 1
	}
	for i := 0; i < 3; i++ {
		if x.n[i] != y.n[i] {
			if x.n[i] < y.n[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case x.pre == y.pre:
		return 0
	case x.pre == "":
		return 1
	case y.pre == "":
		return -1
	}
	pa, pb := strings.Split(x.pre, "."), strings.Split(y.pre, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		na, errA := strconv.Atoi(pa[i])
		nb, errB := strconv.Atoi(pb[i])
		switch {
		case errA == nil && errB == nil:
			if na != nb {
				if na < nb {
					return -1
				}
				return 1
			}
		case errA == nil:
			return -1
		case errB == nil:
			return 1
		default:
			if c := strings.Compare(pa[i], pb[i]); c != 0 {
				return c
			}
		}
	}
	switch {
	case len(pa) < len(pb):
		return -1
	case len(pa) > len(pb):
		return 1
	}
	return 0
}

// ---- GitHub ----

// Asset é um arquivo da release.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

// Release é a última release publicada.
type Release struct {
	Tag         string    `json:"tag_name"`
	Name        string    `json:"name"`
	Notes       string    `json:"body"`
	URL         string    `json:"html_url"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []Asset   `json:"assets"`
}

// Asset procura um arquivo pelo nome.
func (r Release) Asset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// Client fala com a API (sem token; sem dados do usuário no pedido).
type Client struct {
	HTTP      *http.Client
	API       string
	UserAgent string
}

// ErrNoRelease: o repositório ainda não tem release publicada.
var ErrNoRelease = errors.New("nenhuma release publicada")

func (c Client) get(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", c.UserAgent)
	return c.HTTP.Do(req)
}

// Latest lê a última release (rascunhos e pré-releases não entram: a API
// /latest já os ignora).
func (c Client) Latest(ctx context.Context) (Release, error) {
	api := strings.TrimRight(c.API, "/")
	resp, err := c.get(ctx, api+"/repos/"+Repo+"/releases/latest", "application/vnd.github+json")
	if err != nil {
		return Release{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return Release{}, ErrNoRelease
	}
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("API de releases: HTTP %d", resp.StatusCode)
	}
	var r Release
	if err := json.NewDecoder(io.LimitReader(resp.Body, MaxMetadata)).Decode(&r); err != nil {
		return Release{}, fmt.Errorf("API de releases: %w", err)
	}
	if _, ok := parse(r.Tag); !ok {
		return Release{}, fmt.Errorf("tag sem versão semântica: %q", r.Tag)
	}
	return r, nil
}

// Sums lê o SHA256SUMS da release (formato do sha256sum: "<hex>  <nome>").
func (c Client) Sums(ctx context.Context, r Release) (map[string]string, error) {
	a, ok := r.Asset(SumsName)
	if !ok {
		return nil, errors.New("release sem " + SumsName)
	}
	resp, err := c.get(ctx, a.URL, "application/octet-stream")
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", SumsName, resp.StatusCode)
	}
	out := map[string]string{}
	sc := bufio.NewScanner(io.LimitReader(resp.Body, MaxMetadata))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && len(f[0]) == 64 {
			out[strings.TrimPrefix(f[1], "*")] = strings.ToLower(f[0])
		}
	}
	return out, sc.Err()
}

// Download baixa o pacote para dir conferindo tamanho e SHA256. progress
// recebe (baixado, total). Em caso de erro o arquivo parcial é apagado.
func (c Client) Download(ctx context.Context, a Asset, sum, dir string, progress func(done, total int64)) (string, error) {
	if sum == "" {
		return "", errors.New("pacote sem SHA256 na release")
	}
	if a.Size > MaxAsset {
		return "", fmt.Errorf("pacote grande demais (%d bytes)", a.Size)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	resp, err := c.get(ctx, a.URL, "application/octet-stream")
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	dst := filepath.Join(dir, filepath.Base(a.Name))
	f, err := os.CreateTemp(dir, ".baixando-*")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	h := sha256.New()
	total := a.Size
	if total <= 0 {
		total = resp.ContentLength
	}
	var done int64
	buf := make([]byte, 256<<10)
	last := time.Time{}
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			done += int64(n)
			if done > MaxAsset {
				return "", errors.New("pacote grande demais")
			}
			if _, err := f.Write(buf[:n]); err != nil {
				return "", err
			}
			h.Write(buf[:n])
			if progress != nil && time.Since(last) > 150*time.Millisecond {
				progress(done, total)
				last = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return "", rerr
		}
	}
	if a.Size > 0 && done != a.Size {
		return "", fmt.Errorf("download incompleto: %d de %d bytes", done, a.Size)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != strings.ToLower(sum) {
		return "", fmt.Errorf("SHA256 não confere: %s", got)
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return "", err
	}
	ok = true
	if progress != nil {
		progress(done, total)
	}
	return dst, nil
}

// SafeDir transforma a tag num nome de pasta seguro.
func SafeDir(tag string) string {
	b := []byte(strings.TrimPrefix(tag, "v"))
	for i, c := range b {
		if (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && c != '.' && c != '-' {
			b[i] = '_'
		}
	}
	if len(b) == 0 || string(b) == "." || string(b) == ".." {
		return "versao"
	}
	return string(b)
}

// PruneDownloads apaga, em dir, as pastas de pacotes baixados que não servem
// mais: de versão igual ou anterior à atual e, com keep, todas menos a de keep.
func PruneDownloads(dir, current, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if keep != "" && name == SafeDir(keep) {
			continue
		}
		if keep != "" || Compare(name, current) <= 0 {
			_ = os.RemoveAll(filepath.Join(dir, name))
		}
	}
}

// ---- troca do executável ----

// Install instala o pacote baixado. DEB/RPM: pelo gerenciador de pacotes
// (Target.Installer). AppImage: troca o arquivo inteiro. Portable: o
// etcd-studio.exe de dentro do zip. O antigo vira <exe>.old (no Windows não se
// apaga um .exe em uso; CleanupOld remove na próxima abertura).
func Install(t Target, pkg string) error {
	if len(t.Installer) > 0 && (t.Kind == KindDeb || t.Kind == KindRPM) {
		return installPackage(t, pkg)
	}
	if !t.Kind.Installable() {
		return fmt.Errorf("instalação %s não troca o executável", t.Kind)
	}
	if t.Exe == "" {
		return errors.New("executável desconhecido")
	}
	dir := filepath.Dir(t.Exe)
	next := t.Exe + ".new"
	_ = os.Remove(next)
	var err error
	if t.Kind == KindAppImage {
		err = copyFile(pkg, next, 0o755)
	} else {
		err = extractExe(pkg, next)
	}
	if err != nil {
		_ = os.Remove(next)
		return fmt.Errorf("preparar a versão nova em %s: %w", dir, err)
	}
	old := t.Exe + ".old"
	_ = os.Remove(old)
	if err := os.Rename(t.Exe, old); err != nil {
		_ = os.Remove(next)
		return fmt.Errorf("separar a versão atual: %w", err)
	}
	if err := os.Rename(next, t.Exe); err != nil {
		_ = os.Rename(old, t.Exe) // volta a atual
		_ = os.Remove(next)
		return fmt.Errorf("colocar a versão nova: %w", err)
	}
	if runtime.GOOS != "windows" {
		_ = os.Remove(old)
	}
	return nil
}

// CleanupOld apaga o <exe>.old de uma atualização anterior.
func CleanupOld(exe string) {
	if exe != "" {
		_ = os.Remove(exe + ".old")
	}
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func extractExe(zipPath, dst string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()
	for _, f := range zr.File {
		if filepath.Base(f.Name) != ExeName || f.FileInfo().IsDir() {
			continue
		}
		if f.UncompressedSize64 > MaxAsset {
			return errors.New("executável grande demais no pacote")
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer func() { _ = rc.Close() }()
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, io.LimitReader(rc, MaxAsset)); err != nil {
			_ = out.Close()
			return err
		}
		return out.Close()
	}
	return errors.New(ExeName + " não está no pacote")
}
