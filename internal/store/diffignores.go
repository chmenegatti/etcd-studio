package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"etcdstudio/internal/envdiff"
	"etcdstudio/internal/fsutil"
)

// DiffIgnoresStore guarda diff-ignores.json: os campos ignorados do
// Environment Diff, por prefixo da chave relativa (valem para qualquer par
// de ambientes).
type DiffIgnoresStore struct {
	path func() string // caminho do arquivo no workspace ativo (lido a cada operação)
	pin  string        // caminho fixado do Lock ao fim da operação: uma troca de workspace no meio não mistura arquivos
	mu   sync.Mutex
}

// file é o caminho da operação em curso (fixado com mu) ou o do workspace ativo.
func (s *DiffIgnoresStore) file() string {
	if s.pin != "" {
		return s.pin
	}
	return s.path()
}

func NewDiffIgnores(path string) *DiffIgnoresStore {
	return NewDiffIgnoresAt(func() string { return path })
}

// NewDiffIgnoresAt lê o caminho a cada operação (muda com o workspace ativo).
func NewDiffIgnoresAt(path func() string) *DiffIgnoresStore { return &DiffIgnoresStore{path: path} }

type diffIgnoresFile struct {
	Rules []envdiff.Rule `json:"rules"`
}

// Get devolve as regras; arquivo ausente ou corrompido vira lista vazia
// (auxiliar: não impede comparar).
func (s *DiffIgnoresStore) Get() ([]envdiff.Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	b, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return []envdiff.Rule{}, nil
	}
	if err != nil {
		return []envdiff.Rule{}, fmt.Errorf("ler campos ignorados: %w", err)
	}
	var f diffIgnoresFile
	if json.Unmarshal(b, &f) != nil {
		return []envdiff.Rule{}, nil
	}
	rules, err := envdiff.ValidateRules(f.Rules)
	if err != nil {
		return []envdiff.Rule{}, nil
	}
	return rules, nil
}

// Save valida e grava as regras.
func (s *DiffIgnoresStore) Save(rules []envdiff.Rule) ([]envdiff.Rule, error) {
	rules, err := envdiff.ValidateRules(rules)
	if err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(diffIgnoresFile{Rules: rules}, "", "  ")
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	if err := fsutil.WriteFileAtomic(s.file(), b, 0o600); err != nil {
		return nil, fmt.Errorf("gravar campos ignorados: %w", err)
	}
	return rules, nil
}
