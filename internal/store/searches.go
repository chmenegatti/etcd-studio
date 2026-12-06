package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"sync"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/fsutil"
	"etcdstudio/internal/search"
)

// SavedSearch é uma pesquisa do histórico ou dos favoritos.
type SavedSearch struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"` // favoritos: nome dado pelo usuário
	Query   search.Query `json:"query"`
	ConnIDs []string     `json:"connIds"`
	Envs    []string     `json:"envs"` // filtro de ambiente usado na tela
	At      int64        `json:"at"`   // unix ms
}

// Searches são o histórico (recentes) e os favoritos de pesquisa.
type Searches struct {
	Recent    []SavedSearch `json:"recent"`
	Favorites []SavedSearch `json:"favorites"`
}

const (
	maxRecentSearches   = 30
	maxFavoriteSearches = 200
)

// SearchesStore guarda searches.json (texto das pesquisas; nada de valores).
type SearchesStore struct {
	path func() string // caminho do arquivo no workspace ativo (lido a cada operação)
	pin  string        // caminho fixado do Lock ao fim da operação: uma troca de workspace no meio não mistura arquivos
	mu   sync.Mutex
	now  func() time.Time
}

// file é o caminho da operação em curso (fixado com mu) ou o do workspace ativo.
func (s *SearchesStore) file() string {
	if s.pin != "" {
		return s.pin
	}
	return s.path()
}

func NewSearches(path string) *SearchesStore { return NewSearchesAt(func() string { return path }) }

// NewSearchesAt lê o caminho a cada operação (muda com o workspace ativo).
func NewSearchesAt(path func() string) *SearchesStore {
	return &SearchesStore{path: path, now: time.Now}
}

func (s *SearchesStore) load() (Searches, error) {
	var f Searches
	b, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		// Arquivo auxiliar: corrompido vira vazio (não impede buscar).
		return Searches{}, nil
	}
	return f, nil
}

func (s *SearchesStore) save(f Searches) error {
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(s.file(), b, 0o600); err != nil {
		return fmt.Errorf("gravar pesquisas: %w", err)
	}
	return nil
}

func normalizeSearches(f Searches) Searches {
	if f.Recent == nil {
		f.Recent = []SavedSearch{}
	}
	if f.Favorites == nil {
		f.Favorites = []SavedSearch{}
	}
	return f
}

// Get devolve histórico e favoritos.
func (s *SearchesStore) Get() (Searches, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	return normalizeSearches(f), err
}

func same(a, b SavedSearch) bool {
	return reflect.DeepEqual(a.Query, b.Query) && reflect.DeepEqual(a.ConnIDs, b.ConnIDs)
}

// AddRecent põe a pesquisa no topo do histórico (sem repetir a mesma).
func (s *SearchesStore) AddRecent(q SavedSearch) (Searches, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	if err != nil {
		return normalizeSearches(f), err
	}
	q.ID, q.Name, q.At = newID(), "", s.now().UnixMilli()
	out := []SavedSearch{q}
	for _, r := range f.Recent {
		if !same(r, q) && len(out) < maxRecentSearches {
			out = append(out, r)
		}
	}
	f.Recent = out
	return normalizeSearches(f), s.save(f)
}

// AddFavorite guarda a pesquisa com um nome (a mesma pesquisa só renomeia).
func (s *SearchesStore) AddFavorite(q SavedSearch) (Searches, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	if err != nil {
		return normalizeSearches(f), err
	}
	if q.Name == "" {
		q.Name = q.Query.Text
	}
	for i, fav := range f.Favorites {
		if same(fav, q) {
			f.Favorites[i].Name = q.Name
			return normalizeSearches(f), s.save(f)
		}
	}
	if len(f.Favorites) >= maxFavoriteSearches {
		return normalizeSearches(f), domain.NewError(domain.CodeInvalidArgument, "limite de pesquisas favoritas atingido")
	}
	q.ID, q.At = newID(), s.now().UnixMilli()
	f.Favorites = append(f.Favorites, q)
	return normalizeSearches(f), s.save(f)
}

// Remove apaga uma pesquisa (favorita ou do histórico) pelo ID.
func (s *SearchesStore) Remove(id string) (Searches, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	if err != nil {
		return normalizeSearches(f), err
	}
	keep := func(l []SavedSearch) []SavedSearch {
		out := l[:0]
		for _, x := range l {
			if x.ID != id {
				out = append(out, x)
			}
		}
		return out
	}
	f.Recent, f.Favorites = keep(f.Recent), keep(f.Favorites)
	return normalizeSearches(f), s.save(f)
}

// ClearRecent esvazia o histórico (favoritos ficam).
func (s *SearchesStore) ClearRecent() (Searches, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	if err != nil {
		return normalizeSearches(f), err
	}
	f.Recent = nil
	return normalizeSearches(f), s.save(f)
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
