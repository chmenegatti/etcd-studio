package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"etcdstudio/internal/automation"
	"etcdstudio/internal/fsutil"
)

// ListFile guarda uma lista em JSON ({"version":1,"<campo>":[…]}) no
// workspace ativo. A validação fica no serviço.
type ListFile[T any] struct {
	path  func() string
	field string
	what  string // para a mensagem de arquivo corrompido
	pin   string // caminho fixado do Lock ao fim da operação
	mu    sync.Mutex
}

func (s *ListFile[T]) file() string {
	if s.pin != "" {
		return s.pin
	}
	return s.path()
}

// List devolve a lista gravada.
func (s *ListFile[T]) List() ([]T, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	return s.load()
}

func (s *ListFile[T]) load() ([]T, error) {
	b, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return []T{}, nil
	}
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("%s corrompido em %s: %w", s.what, s.file(), err)
	}
	list := []T{}
	if r, ok := raw[s.field]; ok && string(r) != "null" {
		if err := json.Unmarshal(r, &list); err != nil {
			return nil, fmt.Errorf("%s corrompido em %s: %w", s.what, s.file(), err)
		}
	}
	return list, nil
}

// Update lê, aplica fn e grava (atômico), devolvendo a lista nova.
func (s *ListFile[T]) Update(fn func([]T) ([]T, error)) ([]T, error) {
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
	if list == nil {
		list = []T{}
	}
	b, err := json.MarshalIndent(map[string]any{"version": 1, s.field: list}, "", "  ")
	if err != nil {
		return nil, err
	}
	return list, fsutil.WriteFileAtomic(s.file(), b, 0o600)
}

// NewRoutinesAt: rotinas de automação (automations.json do workspace).
func NewRoutinesAt(path func() string) *ListFile[automation.Routine] {
	return &ListFile[automation.Routine]{path: path, field: "routines", what: "automações"}
}

// NewRunsAt: execuções das rotinas (automation-runs.json do workspace).
func NewRunsAt(path func() string) *ListFile[automation.Run] {
	return &ListFile[automation.Run]{path: path, field: "runs", what: "execuções de rotinas"}
}
