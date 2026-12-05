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
	ConfigDir string // preferências, conexões
	DataDir   string // bancos locais (histórico, audit trail)
	LogDir    string
}

func (p Paths) SettingsFile() string    { return filepath.Join(p.ConfigDir, "settings.json") }
func (p Paths) LogFile() string         { return filepath.Join(p.LogDir, "etcd-studio.log") }
func (p Paths) ConnectionsFile() string { return filepath.Join(p.ConfigDir, "connections.json") }
func (p Paths) KeysDir() string         { return filepath.Join(p.DataDir, "keys") }

// KeyPrefsFile guarda favoritos e fixadas por conexão.
func (p Paths) KeyPrefsFile() string { return filepath.Join(p.ConfigDir, "keyprefs.json") }

// HistoryFile é o banco do histórico local de edições (valores cifrados).
func (p Paths) HistoryFile() string { return filepath.Join(p.DataDir, "history.db") }

// AuditFile é o banco do audit trail (operações e resultado por chave; sem valores).
func (p Paths) AuditFile() string { return filepath.Join(p.DataDir, "audit.db") }

// MonitorFile é o banco das séries do monitoramento (só métricas, sem valores).
func (p Paths) MonitorFile() string { return filepath.Join(p.DataDir, "monitor.db") }

// SessionFile guarda as abas e conexões da última sessão.
func (p Paths) SessionFile() string { return filepath.Join(p.ConfigDir, "session.json") }

// DiffIgnoresFile guarda os campos ignorados do Environment Diff.
func (p Paths) DiffIgnoresFile() string { return filepath.Join(p.ConfigDir, "diff-ignores.json") }

// SearchesFile guarda histórico e favoritos de pesquisa.
func (p Paths) SearchesFile() string { return filepath.Join(p.ConfigDir, "searches.json") }

// TerminalFile guarda o histórico (sem valores de put) e os favoritos do terminal.
func (p Paths) TerminalFile() string { return filepath.Join(p.ConfigDir, "terminal.json") }

// SchemasFile guarda os JSON Schemas cadastrados e as regras de associação.
func (p Paths) SchemasFile() string { return filepath.Join(p.ConfigDir, "schemas.json") }

// KnownHostsFile guarda as chaves de host SSH confirmadas no app.
func (p Paths) KnownHostsFile() string { return filepath.Join(p.ConfigDir, "known_hosts") }

// Resolve calcula os diretórios. ETCD_STUDIO_HOME, se definido, concentra
// tudo numa pasta só (testes e verificações sem tocar nos dados reais).
func Resolve(getenv func(string) string) (Paths, error) {
	if home := getenv("ETCD_STUDIO_HOME"); home != "" {
		return Paths{
			ConfigDir: filepath.Join(home, "config"),
			DataDir:   filepath.Join(home, "data"),
			LogDir:    filepath.Join(home, "logs"),
		}, nil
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

// Ensure cria os diretórios com permissão restrita ao usuário.
func (p Paths) Ensure() error {
	for _, d := range []string{p.ConfigDir, p.DataDir, p.LogDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fmt.Errorf("criar %s: %w", d, err)
		}
	}
	return nil
}
