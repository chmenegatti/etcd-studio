package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/fsutil"
)

// Bookmark aponta para uma chave ou pasta de uma conexão.
type Bookmark struct {
	ID    string `json:"id"`   // explorer.ID (chave exata ou prefixo da pasta)
	Path  string `json:"path"` // exibível
	IsDir bool   `json:"isDir"`
}

// KeyPrefs são as marcações locais de uma conexão. Favoritos: lista de
// acesso rápido. Fixadas: aparecem antes das demais dentro da própria pasta.
type KeyPrefs struct {
	Favorites []Bookmark `json:"favorites"`
	Pinned    []Bookmark `json:"pinned"`
}

// Tipos de marcação.
const (
	BookmarkFavorite = "favorite"
	BookmarkPinned   = "pinned"
)

const maxBookmarks = 500

type keyPrefsFile struct {
	Version     int                 `json:"version"`
	Connections map[string]KeyPrefs `json:"connections"`
}

// KeyPrefsStore lê e grava keyprefs.json (nada do etcd é alterado).
type KeyPrefsStore struct {
	path string
	mu   sync.Mutex
}

func NewKeyPrefs(path string) *KeyPrefsStore { return &KeyPrefsStore{path: path} }

func (s *KeyPrefsStore) load() (keyPrefsFile, error) {
	f := keyPrefsFile{Version: 1, Connections: map[string]KeyPrefs{}}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, fmt.Errorf("marcações corrompidas em %s: %w", s.path, err)
	}
	if f.Connections == nil {
		f.Connections = map[string]KeyPrefs{}
	}
	return f, nil
}

func (s *KeyPrefsStore) save(f keyPrefsFile) error {
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.path, b, 0o600)
}

// Get devolve as marcações da conexão (listas vazias se não houver).
func (s *KeyPrefsStore) Get(connID string) (KeyPrefs, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return KeyPrefs{}, err
	}
	return normalize(f.Connections[connID]), nil
}

// Toggle liga/desliga a marcação e devolve o estado novo.
func (s *KeyPrefsStore) Toggle(connID, kind string, b Bookmark) (KeyPrefs, error) {
	if b.ID == "" {
		return KeyPrefs{}, domain.NewError(domain.CodeInvalidArgument, "marcação sem chave")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return KeyPrefs{}, err
	}
	p := f.Connections[connID]
	var list *[]Bookmark
	switch kind {
	case BookmarkFavorite:
		list = &p.Favorites
	case BookmarkPinned:
		list = &p.Pinned
	default:
		return KeyPrefs{}, domain.NewError(domain.CodeInvalidArgument, "tipo de marcação inválido")
	}
	removed := false
	for i, x := range *list {
		if x.ID == b.ID && x.IsDir == b.IsDir {
			*list = append((*list)[:i], (*list)[i+1:]...)
			removed = true
			break
		}
	}
	if !removed {
		if len(*list) >= maxBookmarks {
			return KeyPrefs{}, domain.NewError(domain.CodeInvalidArgument, "limite de marcações atingido")
		}
		*list = append(*list, b)
	}
	f.Connections[connID] = p
	if err := s.save(f); err != nil {
		return KeyPrefs{}, err
	}
	return normalize(p), nil
}

// DeleteConnection apaga as marcações de uma conexão excluída.
func (s *KeyPrefsStore) DeleteConnection(connID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return err
	}
	if _, ok := f.Connections[connID]; !ok {
		return nil
	}
	delete(f.Connections, connID)
	return s.save(f)
}

func normalize(p KeyPrefs) KeyPrefs {
	if p.Favorites == nil {
		p.Favorites = []Bookmark{}
	}
	if p.Pinned == nil {
		p.Pinned = []Bookmark{}
	}
	return p
}
