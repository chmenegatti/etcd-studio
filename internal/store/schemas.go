package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"etcdstudio/internal/fsutil"
	"etcdstudio/internal/schema"
)

type schemasFile struct {
	Version int             `json:"version"`
	Schemas []schema.Schema `json:"schemas"`
}

// SchemaStore guarda os JSON Schemas (schemas.json). A validação dos campos
// fica no serviço; aqui só ler e gravar a lista inteira.
type SchemaStore struct {
	path func() string // caminho do arquivo no workspace ativo (lido a cada operação)
	mu   sync.Mutex
}

func NewSchemas(path string) *SchemaStore { return NewSchemasAt(func() string { return path }) }

// NewSchemasAt lê o caminho a cada operação (muda com o workspace ativo).
func NewSchemasAt(path func() string) *SchemaStore { return &SchemaStore{path: path} }

// List devolve os schemas na ordem em que foram cadastrados.
func (s *SchemaStore) List() ([]schema.Schema, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *SchemaStore) load() ([]schema.Schema, error) {
	b, err := os.ReadFile(s.path())
	if errors.Is(err, fs.ErrNotExist) {
		return []schema.Schema{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f schemasFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("schemas corrompido em %s: %w", s.path(), err)
	}
	if f.Schemas == nil {
		f.Schemas = []schema.Schema{}
	}
	return f.Schemas, nil
}

// Update lê, aplica fn e grava (atômico), devolvendo a lista nova.
func (s *SchemaStore) Update(fn func([]schema.Schema) ([]schema.Schema, error)) ([]schema.Schema, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.load()
	if err != nil {
		return nil, err
	}
	if list, err = fn(list); err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(schemasFile{Version: 1, Schemas: list}, "", "  ")
	if err != nil {
		return nil, err
	}
	return list, fsutil.WriteFileAtomic(s.path(), b, 0o600)
}
