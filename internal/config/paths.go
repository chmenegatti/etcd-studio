// Package config resolve os diretórios do app em cada sistema.
package config

import (
	"fmt"
	"os"
	"path/filepath"
)

// AppDirName é o nome da pasta do app dentro dos diretórios do usuário.
const AppDirName = "etcd-studio"

// Paths são os diretórios usados pelo app.
type Paths struct {
	ConfigDir string // workspaces (o padrão usa a raiz), known_hosts do app
	DataDir   string // bancos locais (histórico, audit trail)
	LogDir    string
	// Portable: o executável está numa pasta com PortableMarker e os dados
	// ficam ao lado dele (Windows portable; atualização troca o .exe).
	Portable bool
}

// PortableMarker, ao lado do executável, liga o modo portable: configuração,
// dados e logs ficam em <pasta do executável>/data.
const PortableMarker = "portable.txt"

// executable é trocado nos testes.
var executable = os.Executable

// PortableDir devolve a pasta do executável se ela tem o marcador.
func PortableDir() string {
	exe, err := executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	dir := filepath.Dir(exe)
	if st, err := os.Stat(filepath.Join(dir, PortableMarker)); err == nil && st.Mode().IsRegular() {
		return dir
	}
	return ""
}

func (p Paths) LogFile() string { return filepath.Join(p.LogDir, "etcd-studio.log") }
func (p Paths) KeysDir() string { return filepath.Join(p.DataDir, "keys") }

// HistoryFile é o banco do histórico local de edições (valores cifrados).
func (p Paths) HistoryFile() string { return filepath.Join(p.DataDir, "history.db") }

// AuditFile é o banco do audit trail (operações e resultado por chave; sem valores).
func (p Paths) AuditFile() string { return filepath.Join(p.DataDir, "audit.db") }

// MonitorFile é o banco das séries do monitoramento (só métricas, sem valores).
func (p Paths) MonitorFile() string { return filepath.Join(p.DataDir, "monitor.db") }

// KnownHostsFile guarda as chaves de host SSH confirmadas no app.
func (p Paths) KnownHostsFile() string { return filepath.Join(p.ConfigDir, "known_hosts") }

// Resolve calcula os diretórios. ETCD_STUDIO_HOME, se definido, concentra
// tudo numa pasta só (testes e verificações sem tocar nos dados reais). Sem
// ele, o modo portable (marcador ao lado do executável) usa <pasta>/data.
func Resolve(getenv func(string) string) (Paths, error) {
	if home := getenv("ETCD_STUDIO_HOME"); home != "" {
		return inHome(home), nil
	}
	if dir := PortableDir(); dir != "" {
		p := inHome(filepath.Join(dir, "data"))
		p.Portable = true
		return p, nil
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		return Paths{}, fmt.Errorf("diretório de configuração: %w", err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return Paths{}, fmt.Errorf("diretório de cache: %w", err)
	}
	base := filepath.Join(cfg, AppDirName)
	return Paths{
		ConfigDir: base,
		DataDir:   filepath.Join(base, "data"),
		LogDir:    filepath.Join(cache, AppDirName, "logs"),
	}, nil
}

func inHome(home string) Paths {
	return Paths{
		ConfigDir: filepath.Join(home, "config"),
		DataDir:   filepath.Join(home, "data"),
		LogDir:    filepath.Join(home, "logs"),
	}
}

// Ensure cria os diretórios com permissão restrita ao usuário.
func (p Paths) Ensure() error {
	for _, d := range []string{p.ConfigDir, p.DataDir, p.LogDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fmt.Errorf("criar %s: %w", d, err)
		}
	}
	return nil
}
