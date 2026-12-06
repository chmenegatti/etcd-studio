package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/fsutil"
)

// TermHistoryEntry é um comando do terminal já executado.
type TermHistoryEntry struct {
	Line string `json:"line"`
	// Redacted: o valor de um put foi omitido (não vai para o disco).
	Redacted bool   `json:"redacted"`
	ConnID   string `json:"connId"`
	At       int64  `json:"at"` // unix ms
}

// TermFavorite é um comando guardado com nome.
type TermFavorite struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Line string `json:"line"`
	At   int64  `json:"at"`
}

// Limites do arquivo.
const (
	MaxTermHistory   = 1000
	MaxTermFavorites = 200
)

type terminalFile struct {
	Version   int                `json:"version"`
	History   []TermHistoryEntry `json:"history"`
	Favorites []TermFavorite     `json:"favorites"`
}

// TerminalStore guarda o histórico e os favoritos do terminal (terminal.json).
type TerminalStore struct {
	path func() string // caminho do arquivo no workspace ativo (lido a cada operação)
	pin  string        // caminho fixado do Lock ao fim da operação: uma troca de workspace no meio não mistura arquivos
	mu   sync.Mutex
	now  func() time.Time
}

// file é o caminho da operação em curso (fixado com mu) ou o do workspace ativo.
func (s *TerminalStore) file() string {
	if s.pin != "" {
		return s.pin
	}
	return s.path()
}

func NewTerminal(path string) *TerminalStore { return NewTerminalAt(func() string { return path }) }

// NewTerminalAt lê o caminho a cada operação (muda com o workspace ativo).
func NewTerminalAt(path func() string) *TerminalStore {
	return &TerminalStore{path: path, now: time.Now}
}

func (s *TerminalStore) load() (terminalFile, error) {
	f := terminalFile{Version: 1, History: []TermHistoryEntry{}, Favorites: []TermFavorite{}}
	b, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, fmt.Errorf("terminal corrompido em %s: %w", s.file(), err)
	}
	if f.History == nil {
		f.History = []TermHistoryEntry{}
	}
	if f.Favorites == nil {
		f.Favorites = []TermFavorite{}
	}
	return f, nil
}

func (s *TerminalStore) save(f terminalFile) error {
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.file(), b, 0o600)
}

func (s *TerminalStore) update(fn func(*terminalFile) error) (terminalFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	if err != nil {
		return f, err
	}
	if err := fn(&f); err != nil {
		return f, err
	}
	return f, s.save(f)
}

// History devolve o histórico, mais antigo primeiro.
func (s *TerminalStore) History() ([]TermHistoryEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	return f.History, err
}

// AddHistory acrescenta um comando (o mesmo comando repetido em seguida
// não duplica: só atualiza a hora).
func (s *TerminalStore) AddHistory(e TermHistoryEntry) error {
	if strings.TrimSpace(e.Line) == "" {
		return nil
	}
	if e.At == 0 {
		e.At = s.now().UnixMilli()
	}
	_, err := s.update(func(f *terminalFile) error {
		if n := len(f.History); n > 0 && f.History[n-1].Line == e.Line && f.History[n-1].ConnID == e.ConnID {
			f.History[n-1].At = e.At
			return nil
		}
		f.History = append(f.History, e)
		if len(f.History) > MaxTermHistory {
			f.History = f.History[len(f.History)-MaxTermHistory:]
		}
		return nil
	})
	return err
}

// ClearHistory apaga o histórico (os favoritos ficam).
func (s *TerminalStore) ClearHistory() error {
	_, err := s.update(func(f *terminalFile) error {
		f.History = []TermHistoryEntry{}
		return nil
	})
	return err
}

// Favorites devolve os favoritos na ordem em que foram criados.
func (s *TerminalStore) Favorites() ([]TermFavorite, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	return f.Favorites, err
}

// SaveFavorite cria (ID vazio) ou renomeia/edita um favorito.
func (s *TerminalStore) SaveFavorite(fav TermFavorite) ([]TermFavorite, error) {
	fav.Line = strings.TrimSpace(fav.Line)
	fav.Name = strings.TrimSpace(fav.Name)
	if fav.Line == "" {
		return nil, domain.NewError(domain.CodeInvalidArgument, "favorito sem comando")
	}
	if fav.Name == "" {
		fav.Name = fav.Line
	}
	f, err := s.update(func(f *terminalFile) error {
		if fav.ID != "" {
			for i := range f.Favorites {
				if f.Favorites[i].ID == fav.ID {
					f.Favorites[i].Name, f.Favorites[i].Line = fav.Name, fav.Line
					return nil
				}
			}
			return domain.NewError(domain.CodeNotFound, "favorito não encontrado")
		}
		if len(f.Favorites) >= MaxTermFavorites {
			return domain.NewError(domain.CodeInvalidArgument, "limite de favoritos").WithDetail("max", fmt.Sprint(MaxTermFavorites))
		}
		var b [8]byte
		_, _ = rand.Read(b[:])
		fav.ID, fav.At = hex.EncodeToString(b[:]), s.now().UnixMilli()
		f.Favorites = append(f.Favorites, fav)
		return nil
	})
	return f.Favorites, err
}

// DeleteFavorite remove um favorito.
func (s *TerminalStore) DeleteFavorite(id string) ([]TermFavorite, error) {
	f, err := s.update(func(f *terminalFile) error {
		out := f.Favorites[:0]
		for _, x := range f.Favorites {
			if x.ID != id {
				out = append(out, x)
			}
		}
		f.Favorites = out
		return nil
	})
	return f.Favorites, err
}
