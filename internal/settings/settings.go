// Package settings guarda as preferências do usuário em settings.json.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"etcdstudio/internal/fsutil"
)

// Valores aceitos. "system" segue o sistema operacional.
var (
	Languages = []string{"system", "pt-BR", "en"}
	Themes    = []string{"system", "studio-dark", "studio-light"}
	TreeSorts = []string{"type", "name"}
	// Indents: indentação do editor e da formatação ("tab" = tabulação).
	Indents = []string{"2", "4", "tab"}
)

// Layout guarda tamanhos (em % da janela) e estado dos painéis.
type Layout struct {
	SidebarSize      float64 `json:"sidebarSize"`
	SidebarCollapsed bool    `json:"sidebarCollapsed"`
	PanelSize        float64 `json:"panelSize"`
	PanelCollapsed   bool    `json:"panelCollapsed"`
}

// Settings são as preferências persistidas.
type Settings struct {
	Language   string `json:"language"`
	Theme      string `json:"theme"`
	Animations bool   `json:"animations"`
	Layout     Layout `json:"layout"`
	// AutoRefresh: árvore e visualizador acompanham mudanças feitas fora do app.
	AutoRefresh bool `json:"autoRefresh"`
	// TreeSort: "type" (pastas primeiro) ou "name".
	TreeSort string `json:"treeSort"`
	// EditorIndent: "2", "4" ou "tab".
	EditorIndent string `json:"editorIndent"`
}

// DefaultLayout é o layout de "restaurar padrão".
func DefaultLayout() Layout {
	return Layout{SidebarSize: 22, PanelSize: 24, PanelCollapsed: true}
}

// Defaults são as preferências de uma instalação nova.
func Defaults() Settings {
	return Settings{Language: "system", Theme: "system", Animations: true, Layout: DefaultLayout(), AutoRefresh: true, TreeSort: "type", EditorIndent: "2"}
}

// Normalize corrige valores fora do aceito, campo a campo.
func (s Settings) Normalize() Settings {
	d := Defaults()
	if !contains(Languages, s.Language) {
		s.Language = d.Language
	}
	if !contains(Themes, s.Theme) {
		s.Theme = d.Theme
	}
	if !contains(TreeSorts, s.TreeSort) {
		s.TreeSort = d.TreeSort
	}
	if !contains(Indents, s.EditorIndent) {
		s.EditorIndent = d.EditorIndent
	}
	if s.Layout.SidebarSize < 10 || s.Layout.SidebarSize > 60 {
		s.Layout.SidebarSize = d.Layout.SidebarSize
	}
	if s.Layout.PanelSize < 10 || s.Layout.PanelSize > 70 {
		s.Layout.PanelSize = d.Layout.PanelSize
	}
	return s
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Store lê e grava settings.json.
type Store struct {
	path string
	mu   sync.Mutex
}

func NewStore(path string) *Store { return &Store{path: path} }

// Load devolve as preferências. Arquivo ausente: padrões. Arquivo
// corrompido: padrões, o arquivo vai para .bak e o erro é devolvido para log.
func (s *Store) Load() (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Defaults(), fmt.Errorf("ler preferências: %w", err)
	}
	st := Defaults()
	if err := json.Unmarshal(b, &st); err != nil {
		_ = os.Rename(s.path, s.path+".bak")
		return Defaults(), fmt.Errorf("preferências corrompidas (salvas em .bak): %w", err)
	}
	return st.Normalize(), nil
}

// Save grava de forma atômica (arquivo temporário + rename).
func (s *Store) Save(st Settings) (Settings, error) {
	st = st.Normalize()
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return st, err
	}
	return st, fsutil.WriteFileAtomic(s.path, b, 0o600)
}
