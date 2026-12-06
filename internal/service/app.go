package service

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"etcdstudio/internal/domain"
)

// AppInfo descreve a instalação, para a tela Sobre e a barra de status.
type AppInfo struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	ConfigDir string `json:"configDir"`
	LogDir    string `json:"logDir"`
}

// FileManager abre uma pasta no gerenciador de arquivos do sistema.
type FileManager interface {
	OpenFileManager(path string, selectFile bool) error
}

// AppService expõe informações do app e o registro de erros do frontend.
type AppService struct {
	info  AppInfo
	files FileManager
	log   *slog.Logger
}

func NewAppService(info AppInfo, files FileManager, log *slog.Logger) *AppService {
	info.OS, info.Arch = runtime.GOOS, runtime.GOARCH
	return &AppService{info: info, files: files, log: log}
}

func (s *AppService) Info() AppInfo { return s.info }

// OpenLogDir abre a pasta de logs (para anexar a um relato de problema).
func (s *AppService) OpenLogDir(ctx context.Context) error {
	return s.files.OpenFileManager(s.info.LogDir, false)
}

// RevealFile mostra um arquivo gerado pelo app (rotina) no gerenciador de
// arquivos. Só caminho absoluto de arquivo que existe.
func (s *AppService) RevealFile(ctx context.Context, path string) error {
	if !filepath.IsAbs(path) {
		return domain.NewError(domain.CodeInvalidArgument, "caminho inválido")
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return domain.NewError(domain.CodeNotFound, "o arquivo não existe mais")
	}
	return s.files.OpenFileManager(path, true)
}

// ReportError registra no log um erro ocorrido no frontend. Mensagem e pilha
// são truncadas; o frontend nunca envia valores de chaves nem credenciais.
func (s *AppService) ReportError(ctx context.Context, source, message, stack string) {
	s.log.Error("erro no frontend", "source", trunc(source, 200), "msg", trunc(message, 2000), "stack", trunc(stack, 8000))
}

func trunc(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
