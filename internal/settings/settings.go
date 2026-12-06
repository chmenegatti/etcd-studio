// Package settings guarda as preferências do usuário em settings.json.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"regexp"
	"slices"
	"sync"

	"etcdstudio/internal/fsutil"
)

// Valores aceitos. "system" segue o sistema operacional.
var (
	Languages = []string{"system", "pt-BR", "en"}
	// Themes: 10 escuros e 5 claros (mesma lista de frontend/src/lib/themes.ts).
	Themes = []string{"system",
		"studio-dark", "midnight", "graphite", "forest", "ember", "amethyst", "ocean", "carbon", "dusk", "slate",
		"studio-light", "paper", "sand", "mint", "daylight"}
	TreeSorts = []string{"type", "name"}
	// Indents: indentação do editor e da formatação ("tab" = tabulação).
	Indents      = []string{"2", "4", "tab"}
	Densities    = []string{"compact", "normal", "comfortable"}
	IconSizes    = []string{"small", "normal", "large"}
	SidebarSides = []string{"left", "right"}
	PanelSides   = []string{"bottom", "right"}
	// MonitorIntervals: segundos entre coletas do monitoramento.
	MonitorIntervals = []int{5, 10, 15, 30, 60, 120, 300}
)

var (
	hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	// fontName: nome de família de fonte, sem aspas nem ponto e vírgula (vai para o CSS).
	fontName = regexp.MustCompile(`^[\p{L}\p{N} ._-]{1,64}$`)
	// commandID e combo dos atalhos personalizados.
	commandID = regexp.MustCompile(`^[a-z][a-zA-Z0-9.-]{0,63}$`)
	combo     = regexp.MustCompile(`^((Ctrl|Shift|Alt|Meta)\+){0,4}[A-Za-z0-9,./;'\[\]\\=\-` + "`" + `]$|^((Ctrl|Shift|Alt|Meta)\+){0,4}(F[1-9]|F1[0-2]|Enter|Escape|Tab|Space|Backspace|Delete|Insert|Home|End|PageUp|PageDown|ArrowUp|ArrowDown|ArrowLeft|ArrowRight)$`)
)

// maxKeybindings limita o mapa de atalhos (arquivo editado à mão).
const maxKeybindings = 200

// Layout guarda tamanhos (em % da janela) e estado dos painéis.
type Layout struct {
	SidebarSize      float64 `json:"sidebarSize"`
	SidebarCollapsed bool    `json:"sidebarCollapsed"`
	PanelSize        float64 `json:"panelSize"`
	PanelCollapsed   bool    `json:"panelCollapsed"`
	// SidebarSide: barra lateral à esquerda ou à direita.
	SidebarSide string `json:"sidebarSide"`
	// PanelSide: painel de atividade embaixo ou à direita.
	PanelSide string `json:"panelSide"`
}

// Appearance são as personalizações visuais por cima do tema.
type Appearance struct {
	// AccentColor e Accent2Color (#rrggbb): vazio usa a cor do tema.
	AccentColor  string `json:"accentColor"`
	Accent2Color string `json:"accent2Color"`
	// UIFont e MonoFont: família da fonte; vazio usa Inter e JetBrains Mono.
	UIFont   string `json:"uiFont"`
	MonoFont string `json:"monoFont"`
	// FontSize: tamanho base da interface (px).
	FontSize int `json:"fontSize"`
	// EditorFontSize (px) e LineHeight: editor de valores e diffs.
	EditorFontSize int     `json:"editorFontSize"`
	LineHeight     float64 `json:"lineHeight"`
	Density        string  `json:"density"`
	IconSize       string  `json:"iconSize"`
	// Transparency: transparência dos painéis em vidro (%).
	Transparency int `json:"transparency"`
}

// Monitor configura a coleta do monitoramento (E13). Coleta só enquanto o
// app está aberto, das conexões conectadas.
type Monitor struct {
	Enabled       bool `json:"enabled"`
	IntervalSec   int  `json:"intervalSec"`
	RetentionDays int  `json:"retentionDays"` // 1 a 90
}

// DefaultMonitor: coleta a cada 15 s, guarda 7 dias.
func DefaultMonitor() Monitor { return Monitor{Enabled: true, IntervalSec: 15, RetentionDays: 7} }

// Tray: ícone na bandeja do sistema (E17). Com ele, fechar a janela
// principal só a esconde: o app segue aberto e as rotinas agendadas rodam.
type Tray struct {
	Enabled bool `json:"enabled"`
	// StartHidden: abre direto na bandeja, sem mostrar a janela.
	StartHidden bool `json:"startHidden"`
}

// Updates: verificação de atualizações (E18). Desligada por padrão: o app
// não acessa a rede por conta própria (requisito offline).
type Updates struct {
	Check bool `json:"check"`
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
	EditorIndent string     `json:"editorIndent"`
	Appearance   Appearance `json:"appearance"`
	// Keybindings: atalhos trocados pelo usuário (comando → combinação; "" = sem atalho).
	Keybindings map[string]string `json:"keybindings"`
	// RestoreSession: reabre abas e conexões da última sessão.
	RestoreSession bool    `json:"restoreSession"`
	Monitor        Monitor `json:"monitor"`
	Tray           Tray    `json:"tray"`
	Updates        Updates `json:"updates"`
}

// DefaultLayout é o layout de "restaurar padrão".
func DefaultLayout() Layout {
	return Layout{SidebarSize: 22, PanelSize: 24, PanelCollapsed: true, SidebarSide: "left", PanelSide: "bottom"}
}

// DefaultAppearance é a aparência de fábrica.
func DefaultAppearance() Appearance {
	return Appearance{FontSize: 13, EditorFontSize: 13, LineHeight: 1.55, Density: "normal", IconSize: "normal", Transparency: 25}
}

// Defaults são as preferências de uma instalação nova.
func Defaults() Settings {
	return Settings{Language: "system", Theme: "system", Animations: true, Layout: DefaultLayout(), AutoRefresh: true,
		TreeSort: "type", EditorIndent: "2", Appearance: DefaultAppearance(), Keybindings: map[string]string{}, RestoreSession: true,
		Monitor: DefaultMonitor()}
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
	if !contains(SidebarSides, s.Layout.SidebarSide) {
		s.Layout.SidebarSide = d.Layout.SidebarSide
	}
	if !contains(PanelSides, s.Layout.PanelSide) {
		s.Layout.PanelSide = d.Layout.PanelSide
	}
	s.Appearance = s.Appearance.normalize()
	s.Keybindings = normalizeKeybindings(s.Keybindings)
	if !slices.Contains(MonitorIntervals, s.Monitor.IntervalSec) {
		s.Monitor.IntervalSec = d.Monitor.IntervalSec
	}
	if s.Monitor.RetentionDays < 1 || s.Monitor.RetentionDays > 90 {
		s.Monitor.RetentionDays = d.Monitor.RetentionDays
	}
	if !s.Tray.Enabled {
		s.Tray.StartHidden = false
	}
	return s
}

func (a Appearance) normalize() Appearance {
	d := DefaultAppearance()
	if a.AccentColor != "" && !hexColor.MatchString(a.AccentColor) {
		a.AccentColor = ""
	}
	if a.Accent2Color != "" && !hexColor.MatchString(a.Accent2Color) {
		a.Accent2Color = ""
	}
	if a.UIFont != "" && !fontName.MatchString(a.UIFont) {
		a.UIFont = ""
	}
	if a.MonoFont != "" && !fontName.MatchString(a.MonoFont) {
		a.MonoFont = ""
	}
	if a.FontSize < 11 || a.FontSize > 18 {
		a.FontSize = d.FontSize
	}
	if a.EditorFontSize < 10 || a.EditorFontSize > 24 {
		a.EditorFontSize = d.EditorFontSize
	}
	if math.IsNaN(a.LineHeight) || a.LineHeight < 1.2 || a.LineHeight > 2.2 {
		a.LineHeight = d.LineHeight
	}
	if !contains(Densities, a.Density) {
		a.Density = d.Density
	}
	if !contains(IconSizes, a.IconSize) {
		a.IconSize = d.IconSize
	}
	if a.Transparency < 0 || a.Transparency > 60 {
		a.Transparency = d.Transparency
	}
	return a
}

// normalizeKeybindings descarta entradas inválidas; nunca devolve nil (o
// frontend recebe sempre um objeto).
func normalizeKeybindings(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for id, c := range in {
		if len(out) >= maxKeybindings {
			break
		}
		if commandID.MatchString(id) && (c == "" || combo.MatchString(c)) {
			out[id] = c
		}
	}
	return out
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
	path func() string // caminho do arquivo no workspace ativo (lido a cada operação)
	pin  string        // caminho fixado do Lock ao fim da operação: uma troca de workspace no meio não mistura arquivos
	mu   sync.Mutex
}

// file é o caminho da operação em curso (fixado com mu) ou o do workspace ativo.
func (s *Store) file() string {
	if s.pin != "" {
		return s.pin
	}
	return s.path()
}

func NewStore(path string) *Store { return NewStoreAt(func() string { return path }) }

// NewStoreAt lê o caminho a cada operação (muda com o workspace ativo).
func NewStoreAt(path func() string) *Store { return &Store{path: path} }

// Load devolve as preferências. Arquivo ausente: padrões. Arquivo
// corrompido: padrões, o arquivo vai para .bak e o erro é devolvido para log.
func (s *Store) Load() (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	b, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Defaults(), fmt.Errorf("ler preferências: %w", err)
	}
	st := Defaults()
	if err := json.Unmarshal(b, &st); err != nil {
		_ = os.Rename(s.file(), s.file()+".bak")
		return Defaults(), fmt.Errorf("preferências corrompidas (salvas em .bak): %w", err)
	}
	return st.Normalize(), nil
}

// Save grava de forma atômica (arquivo temporário + rename).
func (s *Store) Save(st Settings) (Settings, error) {
	st = st.Normalize()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return st, err
	}
	return st, fsutil.WriteFileAtomic(s.file(), b, 0o600)
}
