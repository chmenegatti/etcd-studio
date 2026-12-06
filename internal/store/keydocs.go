package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"etcdstudio/internal/fsutil"
)

// KeyDoc é a documentação local de uma chave ou pasta (nunca vai ao etcd).
type KeyDoc struct {
	Description string       `json:"description"`
	Owner       string       `json:"owner"`
	Tags        []string     `json:"tags"`
	Comments    []KeyComment `json:"comments"`
	// Links: chaves ou pastas de que esta depende (caminhos), declaradas à
	// mão; entram no Dependency Viewer (E17).
	Links     []string `json:"links,omitempty"`
	UpdatedAt int64    `json:"updatedAt"`
}

// KeyComment é um comentário com data.
type KeyComment struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	At   int64  `json:"at"`
}

// Empty diz se não sobrou nada documentado (a entrada sai do arquivo).
func (d KeyDoc) Empty() bool {
	return d.Description == "" && d.Owner == "" && len(d.Tags) == 0 && len(d.Comments) == 0 && len(d.Links) == 0
}

type keyDocsFile struct {
	Version int `json:"version"`
	// Docs: conexão → ID da chave (explorer.ID) → documentação.
	Docs map[string]map[string]KeyDoc `json:"docs"`
}

// KeyDocsStore guarda a documentação de chaves (keydocs.json do workspace).
type KeyDocsStore struct {
	path func() string
	pin  string // caminho fixado do Lock ao fim da operação: uma troca de workspace no meio não mistura arquivos
	mu   sync.Mutex
}

// file é o caminho da operação em curso (fixado com mu) ou o do workspace ativo.
func (s *KeyDocsStore) file() string {
	if s.pin != "" {
		return s.pin
	}
	return s.path()
}

func NewKeyDocsAt(path func() string) *KeyDocsStore { return &KeyDocsStore{path: path} }

func (s *KeyDocsStore) load() (keyDocsFile, error) {
	f := keyDocsFile{Version: 1, Docs: map[string]map[string]KeyDoc{}}
	b, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, fmt.Errorf("documentação de chaves corrompida em %s: %w", s.file(), err)
	}
	if f.Docs == nil {
		f.Docs = map[string]map[string]KeyDoc{}
	}
	return f, nil
}

func (s *KeyDocsStore) save(f keyDocsFile) error {
	f.Version = 1
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.file(), b, 0o600)
}

// Connection devolve a documentação de todas as chaves da conexão.
func (s *KeyDocsStore) Connection(connID string) (map[string]KeyDoc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	if err != nil {
		return nil, err
	}
	out := f.Docs[connID]
	if out == nil {
		out = map[string]KeyDoc{}
	}
	return out, nil
}

// Update aplica fn à documentação de uma chave e grava (vazia: sai).
func (s *KeyDocsStore) Update(connID, keyID string, fn func(*KeyDoc) error) (KeyDoc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	if err != nil {
		return KeyDoc{}, err
	}
	d := f.Docs[connID][keyID]
	if err := fn(&d); err != nil {
		return KeyDoc{}, err
	}
	if f.Docs[connID] == nil {
		f.Docs[connID] = map[string]KeyDoc{}
	}
	if d.Empty() {
		delete(f.Docs[connID], keyID)
		if len(f.Docs[connID]) == 0 {
			delete(f.Docs, connID)
		}
	} else {
		f.Docs[connID][keyID] = d
	}
	return d, s.save(f)
}

// Remap leva a documentação de IDs antigos para novos (chave ou pasta
// movida/renomeada pelo app). Se o destino já tem documentação, ela fica e a
// da origem também (nada se perde).
func (s *KeyDocsStore) Remap(connID string, moves map[string]string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	if err != nil {
		return 0, err
	}
	docs := f.Docs[connID]
	n := 0
	for from, to := range moves {
		d, ok := docs[from]
		if !ok || from == to {
			continue
		}
		if _, taken := docs[to]; taken {
			continue
		}
		docs[to] = d
		delete(docs, from)
		n++
	}
	if n == 0 {
		return 0, nil
	}
	return n, s.save(f)
}

// DeleteConnection apaga a documentação de uma conexão excluída.
func (s *KeyDocsStore) DeleteConnection(connID string) error {
	return s.MoveConnection(connID, nil)
}

// MoveConnection tira a documentação da conexão deste arquivo e, se dst não
// é nil, grava no outro (mover a conexão para outro workspace).
func (s *KeyDocsStore) MoveConnection(connID string, dst *KeyDocsStore) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	if err != nil {
		return err
	}
	docs, ok := f.Docs[connID]
	if !ok {
		return nil
	}
	if dst != nil {
		if err := dst.put(connID, docs); err != nil {
			return err
		}
	}
	delete(f.Docs, connID)
	return s.save(f)
}

func (s *KeyDocsStore) put(connID string, docs map[string]KeyDoc) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	if err != nil {
		return err
	}
	f.Docs[connID] = docs
	return s.save(f)
}
