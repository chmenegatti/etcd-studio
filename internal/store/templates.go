package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"etcdstudio/internal/fsutil"
	"etcdstudio/internal/tmpl"
)

type templatesFile struct {
	Version   int             `json:"version"`
	Templates []tmpl.Template `json:"templates"`
}

// TemplateStore guarda os templates de configuração (templates.json do
// workspace). A validação fica no serviço.
type TemplateStore struct {
	path func() string
	pin  string // caminho fixado do Lock ao fim da operação: uma troca de workspace no meio não mistura arquivos
	mu   sync.Mutex
}

// file é o caminho da operação em curso (fixado com mu) ou o do workspace ativo.
func (s *TemplateStore) file() string {
	if s.pin != "" {
		return s.pin
	}
	return s.path()
}

func NewTemplatesAt(path func() string) *TemplateStore { return &TemplateStore{path: path} }

// List devolve os templates na ordem de cadastro.
func (s *TemplateStore) List() ([]tmpl.Template, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	return s.load()
}

func (s *TemplateStore) load() ([]tmpl.Template, error) {
	b, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return []tmpl.Template{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f templatesFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("templates corrompido em %s: %w", s.file(), err)
	}
	if f.Templates == nil {
		f.Templates = []tmpl.Template{}
	}
	return f.Templates, nil
}

// Update lê, aplica fn e grava (atômico), devolvendo a lista nova.
func (s *TemplateStore) Update(fn func([]tmpl.Template) ([]tmpl.Template, error)) ([]tmpl.Template, error) {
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
	b, err := json.MarshalIndent(templatesFile{Version: 1, Templates: list}, "", "  ")
	if err != nil {
		return nil, err
	}
	return list, fsutil.WriteFileAtomic(s.file(), b, 0o600)
}
