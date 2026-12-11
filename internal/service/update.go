package service

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/update"
)

// Eventos de atualização.
const (
	EventUpdateAvailable = "update:available" // dados: UpdateInfo
	EventUpdateProgress  = "update:progress"  // dados: UpdateProgress
)

// WaitPIDEnv: a versão nova, aberta pela atualização, espera o processo antigo
// sair antes de pegar a instância única.
const WaitPIDEnv = "ETCD_STUDIO_WAIT_PID"

const (
	updateFirstCheck = 30 * time.Second
	updateEvery      = 6 * time.Hour
	updateMinGap     = 20 * time.Hour
	updateTimeout    = 20 * time.Second
)

// UpdateInfo é o estado da verificação.
type UpdateInfo struct {
	Current     string `json:"current"`
	Kind        string `json:"kind"` // update.Kind
	Checked     bool   `json:"checked"`
	CheckedAt   int64  `json:"checkedAt"`
	Latest      string `json:"latest"`
	Newer       bool   `json:"newer"`
	URL         string `json:"url"`
	Notes       string `json:"notes"`
	PublishedAt int64  `json:"publishedAt"`
	Asset       string `json:"asset"`
	Size        int64  `json:"size"`
	CanDownload bool   `json:"canDownload"`
	CanInstall  bool   `json:"canInstall"`
	Downloaded  string `json:"downloaded"` // pacote baixado e conferido
	NoRelease   bool   `json:"noRelease"`
}

// UpdateProgress acompanha o download.
type UpdateProgress struct {
	Done  int64 `json:"done"`
	Total int64 `json:"total"`
}

// UpdateDeps é o que o serviço usa do resto do app.
type UpdateDeps struct {
	Version  string
	Target   update.Target
	Dir      string // onde os pacotes baixados ficam
	Client   update.Client
	Enabled  func() bool // preferência "verificar atualizações"
	Emit     func(name string, data any)
	Restart  func(exe string) error
	Unsaved  func() int // editores com alteração não salva (pergunta antes de reiniciar)
	Log      *slog.Logger
	Now      func() time.Time
	Interval time.Duration // 0 = updateEvery
}

// UpdateService verifica, baixa e instala versões novas (E18). Nunca acessa a
// rede sem a preferência ligada ou um pedido explícito do usuário.
type UpdateService struct {
	d UpdateDeps

	mu          sync.Mutex
	info        UpdateInfo
	rel         update.Release
	downloading bool
	installing  bool
	lastCheck   int64 // última verificação bem-sucedida (ms), gravada em Dir/last-check
	notified    string
	stop        chan struct{}
}

// NewUpdateService monta o serviço.
func NewUpdateService(d UpdateDeps) *UpdateService {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Interval == 0 {
		d.Interval = updateEvery
	}
	if d.Client.HTTP == nil {
		d.Client.HTTP = &http.Client{Timeout: 10 * time.Minute}
	}
	if d.Client.API == "" {
		d.Client.API = update.DefaultAPI
	}
	if d.Client.UserAgent == "" {
		d.Client.UserAgent = "etcd-studio/" + d.Version
	}
	s := &UpdateService{d: d}
	s.info = UpdateInfo{Current: d.Version, Kind: string(d.Target.Kind)}
	if b, err := os.ReadFile(s.lastCheckFile()); err == nil {
		s.lastCheck, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	}
	return s
}

func (s *UpdateService) lastCheckFile() string { return filepath.Join(s.d.Dir, "last-check") }

// markChecked guarda a hora da verificação (o intervalo mínimo vale entre
// aberturas do app). Chamar com s.mu.
func (s *UpdateService) markChecked(now int64) {
	s.lastCheck = now
	if s.d.Dir == "" || os.MkdirAll(s.d.Dir, 0o700) != nil {
		return
	}
	_ = os.WriteFile(s.lastCheckFile(), []byte(strconv.FormatInt(now, 10)), 0o600)
}

// SetUpdateUnsaved liga a contagem de edições não salvas (o WindowService
// nasce depois).
func SetUpdateUnsaved(s *UpdateService, f func() int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Unsaved = f
}

// Info devolve o último estado conhecido (sem rede).
func (s *UpdateService) Info(ctx context.Context) UpdateInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info
}

func updateErr(op string, err error) error {
	if errors.Is(err, context.Canceled) {
		return domain.NewError(domain.CodeCanceled, op+": cancelado")
	}
	return domain.Wrap(domain.CodeUpdate, op, err)
}

// Check consulta a última release agora (pedido do usuário ou agenda).
func (s *UpdateService) Check(ctx context.Context) (UpdateInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()
	rel, err := s.d.Client.Latest(ctx)
	now := s.d.Now().UnixMilli()
	s.mu.Lock()
	defer s.mu.Unlock()
	if errors.Is(err, update.ErrNoRelease) {
		s.info = UpdateInfo{Current: s.d.Version, Kind: string(s.d.Target.Kind), Checked: true, CheckedAt: now, NoRelease: true}
		s.markChecked(now)
		return s.info, nil
	}
	if err != nil {
		return s.info, updateErr("verificar atualizações", err)
	}
	info := UpdateInfo{
		Current: s.d.Version, Kind: string(s.d.Target.Kind), Checked: true, CheckedAt: now,
		Latest: strings.TrimPrefix(rel.Tag, "v"), Newer: update.Compare(rel.Tag, s.d.Version) > 0,
		URL: rel.URL, Notes: rel.Notes, PublishedAt: rel.PublishedAt.UnixMilli(),
	}
	if name := update.AssetName(s.d.Target, rel.Tag); name != "" {
		if a, ok := rel.Asset(name); ok {
			info.Asset, info.Size = a.Name, a.Size
			info.CanDownload = info.Newer && s.d.Target.Kind.Downloadable()
			info.CanInstall = info.Newer && s.d.Target.Installable()
		}
	}
	// pacote já baixado desta mesma versão continua valendo
	if s.info.Downloaded != "" && s.info.Latest == info.Latest {
		if _, err := os.Stat(s.info.Downloaded); err == nil {
			info.Downloaded = s.info.Downloaded
		}
	}
	s.info, s.rel = info, rel
	s.markChecked(now)
	return info, nil
}

// Download baixa o pacote da plataforma e confere o SHA256 da release.
func (s *UpdateService) Download(ctx context.Context) (UpdateInfo, error) {
	s.mu.Lock()
	info, rel := s.info, s.rel
	if !info.CanDownload {
		s.mu.Unlock()
		return info, domain.NewError(domain.CodeConflict, "nada para baixar").WithDetail("reason", "update_none")
	}
	if s.downloading {
		s.mu.Unlock()
		return info, domain.NewError(domain.CodeConflict, "download em andamento").WithDetail("reason", "update_busy")
	}
	if info.Downloaded != "" {
		s.mu.Unlock()
		return info, nil
	}
	s.downloading = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.downloading = false
		s.mu.Unlock()
	}()
	sums, err := s.d.Client.Sums(ctx, rel)
	if err != nil {
		return info, updateErr("ler SHA256SUMS", err)
	}
	a, _ := rel.Asset(info.Asset)
	update.PruneDownloads(s.d.Dir, s.d.Version, rel.Tag) // pacotes de outras versões saem
	dir := filepath.Join(s.d.Dir, update.SafeDir(rel.Tag))
	path, err := s.d.Client.Download(ctx, a, sums[a.Name], dir, func(done, total int64) {
		s.d.Emit(EventUpdateProgress, UpdateProgress{Done: done, Total: total})
	})
	if err != nil {
		return info, updateErr("baixar "+a.Name, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.info.Latest == info.Latest {
		s.info.Downloaded = path
	}
	s.d.Log.Info("atualização baixada", "version", info.Latest, "file", path)
	return s.info, nil
}

// Install instala a versão baixada (troca o executável no AppImage/portable,
// gerenciador de pacotes via pkexec no DEB/RPM) e reabre o app. Com edição não
// salva devolve confirmation_required (reason unsaved) até force.
func (s *UpdateService) Install(ctx context.Context, force bool) error {
	s.mu.Lock()
	info, unsaved := s.info, s.d.Unsaved
	switch {
	case !info.CanInstall || info.Downloaded == "":
		s.mu.Unlock()
		return domain.NewError(domain.CodeConflict, "nada para instalar").WithDetail("reason", "update_none")
	case s.installing:
		s.mu.Unlock()
		return domain.NewError(domain.CodeConflict, "instalação em andamento").WithDetail("reason", "update_busy")
	}
	s.installing = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.installing = false
		s.mu.Unlock()
	}()
	if !force && unsaved != nil {
		if n := unsaved(); n > 0 {
			return domain.NewError(domain.CodeConfirmation, "há edições não salvas").WithDetail("reason", "unsaved").WithDetail("windows", strconv.Itoa(n))
		}
	}
	if err := update.Install(s.d.Target, info.Downloaded); err != nil {
		if errors.Is(err, update.ErrAuthCanceled) {
			return domain.NewError(domain.CodeCanceled, "instalar a atualização: senha de administrador não informada")
		}
		return domain.Wrap(domain.CodeInternal, "instalar a atualização", err)
	}
	s.d.Log.Info("atualização instalada", "from", s.d.Version, "to", info.Latest)
	_ = os.RemoveAll(filepath.Dir(info.Downloaded))
	// o executável já é o novo: nada mais para baixar ou instalar nesta execução
	s.mu.Lock()
	s.info.Downloaded, s.info.CanInstall, s.info.CanDownload = "", false, false
	s.mu.Unlock()
	if err := s.d.Restart(s.d.Target.Exe); err != nil {
		return domain.Wrap(domain.CodeUpdate, "versão "+info.Latest+" instalada, mas não reabriu: feche e abra o ETCD Studio", err)
	}
	return nil
}

// StartUpdateChecks verifica sozinho, com a preferência ligada: 30 s depois
// de abrir e a cada 6 h, sem repetir antes de 20 h. Versão nova avisa uma vez.
func StartUpdateChecks(s *UpdateService) {
	s.mu.Lock()
	if s.stop != nil {
		s.mu.Unlock()
		return
	}
	s.stop = make(chan struct{})
	stop := s.stop
	s.mu.Unlock()
	go func() {
		t := time.NewTimer(updateFirstCheck)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
			}
			s.autoCheck()
			t.Reset(s.d.Interval)
		}
	}()
}

// StopUpdateChecks para a agenda.
func StopUpdateChecks(s *UpdateService) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop != nil {
		close(s.stop)
		s.stop = nil
	}
}

func (s *UpdateService) autoCheck() {
	if s.d.Enabled == nil || !s.d.Enabled() {
		return
	}
	s.mu.Lock()
	last := s.lastCheck
	s.mu.Unlock()
	if last > 0 && s.d.Now().Sub(time.UnixMilli(last)) < updateMinGap {
		return
	}
	info, err := s.Check(context.Background())
	if err != nil {
		s.d.Log.Warn("verificar atualizações", "err", err)
		return
	}
	s.mu.Lock()
	notify := info.Newer && s.notified != info.Latest
	if notify {
		s.notified = info.Latest
	}
	s.mu.Unlock()
	if notify {
		s.d.Emit(EventUpdateAvailable, info)
	}
}

// RelaunchCommand monta o processo da versão nova, que espera este sair.
func RelaunchCommand(exe string) *exec.Cmd {
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), WaitPIDEnv+"="+strconv.Itoa(os.Getpid()))
	return cmd
}
