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
	path func() string // caminho do arquivo no workspace ativo (lido a cada operação)
	pin  string        // caminho fixado do Lock ao fim da operação: uma troca de workspace no meio não mistura arquivos
	mu   sync.Mutex
}

// file é o caminho da operação em curso (fixado com mu) ou o do workspace ativo.
func (s *KeyPrefsStore) file() string {
	if s.pin != "" {
		return s.pin
	}
	return s.path()
}

func NewKeyPrefs(path string) *KeyPrefsStore { return NewKeyPrefsAt(func() string { return path }) }

// NewKeyPrefsAt lê o caminho a cada operação (muda com o workspace ativo).
func NewKeyPrefsAt(path func() string) *KeyPrefsStore { return &KeyPrefsStore{path: path} }

func (s *KeyPrefsStore) load() (keyPrefsFile, error) {
	f := keyPrefsFile{Version: 1, Connections: map[string]KeyPrefs{}}
	b, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, fmt.Errorf("marcações corrompidas em %s: %w", s.file(), err)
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
	return fsutil.WriteFileAtomic(s.file(), b, 0o600)
}

// Get devolve as marcações da conexão (listas vazias se não houver).
func (s *KeyPrefsStore) Get(connID string) (KeyPrefs, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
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
	s.pin = s.path()
	defer func() { s.pin = "" }()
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
	s.pin = s.path()
	defer func() { s.pin = "" }()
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

// MoveConnection leva as marcações da conexão para outro arquivo (mover a
// conexão para outro workspace): grava no destino antes de tirar daqui.
func (s *KeyPrefsStore) MoveConnection(connID string, dst *KeyPrefsStore) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	if err != nil {
		return err
	}
	p, ok := f.Connections[connID]
	if !ok {
		return nil
	}
	dst.mu.Lock()
	df, err := dst.load()
	if err == nil {
		if df.Connections == nil {
			df.Connections = map[string]KeyPrefs{}
		}
		df.Connections[connID] = p
		err = dst.save(df)
	}
	dst.mu.Unlock()
	if err != nil {
		return err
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
