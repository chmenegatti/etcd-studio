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
	pin  string        // caminho fixado do Lock ao fim da operação: uma troca de workspace no meio não mistura arquivos
	mu   sync.Mutex
}

// file é o caminho da operação em curso (fixado com mu) ou o do workspace ativo.
func (s *SchemaStore) file() string {
	if s.pin != "" {
		return s.pin
	}
	return s.path()
}

func NewSchemas(path string) *SchemaStore { return NewSchemasAt(func() string { return path }) }

// NewSchemasAt lê o caminho a cada operação (muda com o workspace ativo).
func NewSchemasAt(path func() string) *SchemaStore { return &SchemaStore{path: path} }

// List devolve os schemas na ordem em que foram cadastrados.
func (s *SchemaStore) List() ([]schema.Schema, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	return s.load()
}

func (s *SchemaStore) load() ([]schema.Schema, error) {
	b, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return []schema.Schema{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f schemasFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("schemas corrompido em %s: %w", s.file(), err)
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
	s.pin = s.path()
	defer func() { s.pin = "" }()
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
	return list, fsutil.WriteFileAtomic(s.file(), b, 0o600)
}
