// Package store persiste os dados locais do app que não são preferências.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"sync"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/fsutil"
)

// connectionsFile é o formato de connections.json. Nunca contém segredos.
type connectionsFile struct {
	Version     int                 `json:"version"`
	Connections []domain.Connection `json:"connections"`
	Groups      []string            `json:"groups"` // grupos (inclusive vazios), na ordem de exibição
}

// Connections lê e grava connections.json.
type Connections struct {
	path func() string // caminho do arquivo no workspace ativo (lido a cada operação)
	pin  string        // caminho fixado do Lock ao fim da operação: uma troca de workspace no meio não mistura arquivos
	mu   sync.Mutex
}

// file é o caminho da operação em curso (fixado com mu) ou o do workspace ativo.
func (s *Connections) file() string {
	if s.pin != "" {
		return s.pin
	}
	return s.path()
}

func NewConnections(path string) *Connections { return NewConnectionsAt(func() string { return path }) }

// NewConnectionsAt lê o caminho a cada operação (muda com o workspace ativo).
func NewConnectionsAt(path func() string) *Connections { return &Connections{path: path} }

func (s *Connections) load() (connectionsFile, error) {
	var f connectionsFile
	b, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return connectionsFile{Version: 1}, nil
	}
	if err != nil {
		return f, fmt.Errorf("ler conexões: %w", err)
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, fmt.Errorf("conexões corrompidas em %s: %w", s.file(), err)
	}
	return f, nil
}

func (s *Connections) save(f connectionsFile) error {
	f.Version = 1
	sort.SliceStable(f.Connections, func(i, j int) bool { return f.Connections[i].Order < f.Connections[j].Order })
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.file(), b, 0o600)
}

// List devolve conexões (ordenadas) e grupos.
func (s *Connections) List() ([]domain.Connection, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	if err != nil {
		return nil, nil, err
	}
	sort.SliceStable(f.Connections, func(i, j int) bool { return f.Connections[i].Order < f.Connections[j].Order })
	return f.Connections, mergeGroups(f), nil
}

// Get devolve uma conexão pelo ID.
func (s *Connections) Get(id string) (domain.Connection, error) {
	list, _, err := s.List()
	if err != nil {
		return domain.Connection{}, err
	}
	for _, c := range list {
		if c.ID == id {
			return c, nil
		}
	}
	return domain.Connection{}, domain.NewError(domain.CodeNotFound, "conexão não encontrada").WithDetail("id", id)
}

// Upsert cria ou substitui a conexão com o mesmo ID. Conexão nova vai para o fim.
func (s *Connections) Upsert(c domain.Connection) error {
	return s.update(func(f *connectionsFile) error {
		for i := range f.Connections {
			if f.Connections[i].ID == c.ID {
				f.Connections[i] = c
				return nil
			}
		}
		c.Order = len(f.Connections)
		if n := len(f.Connections); n > 0 {
			c.Order = f.Connections[n-1].Order + 1
		}
		f.Connections = append(f.Connections, c)
		return nil
	})
}

// Delete remove a conexão.
func (s *Connections) Delete(id string) error {
	return s.update(func(f *connectionsFile) error {
		for i := range f.Connections {
			if f.Connections[i].ID == id {
				f.Connections = append(f.Connections[:i], f.Connections[i+1:]...)
				return nil
			}
		}
		return domain.NewError(domain.CodeNotFound, "conexão não encontrada").WithDetail("id", id)
	})
}

// Modify aplica fn à conexão (ex.: marcar favorita, último uso).
func (s *Connections) Modify(id string, fn func(*domain.Connection)) (domain.Connection, error) {
	var out domain.Connection
	err := s.update(func(f *connectionsFile) error {
		for i := range f.Connections {
			if f.Connections[i].ID == id {
				fn(&f.Connections[i])
				out = f.Connections[i]
				return nil
			}
		}
		return domain.NewError(domain.CodeNotFound, "conexão não encontrada").WithDetail("id", id)
	})
	return out, err
}

// Reorder define a ordem pela lista de IDs (IDs ausentes mantêm a posição relativa no fim).
func (s *Connections) Reorder(ids []string) error {
	return s.update(func(f *connectionsFile) error {
		pos := map[string]int{}
		for i, id := range ids {
			pos[id] = i
		}
		for i := range f.Connections {
			if p, ok := pos[f.Connections[i].ID]; ok {
				f.Connections[i].Order = p
			} else {
				f.Connections[i].Order = len(ids) + f.Connections[i].Order
			}
		}
		return nil
	})
}

// SetGroups grava a lista de grupos (permite grupos vazios e ordem própria).
func (s *Connections) SetGroups(groups []string) error {
	return s.update(func(f *connectionsFile) error {
		f.Groups = dedupe(groups)
		return nil
	})
}

// RenameGroup renomeia o grupo nas conexões e na lista.
func (s *Connections) RenameGroup(from, to string) error {
	return s.update(func(f *connectionsFile) error {
		for i := range f.Connections {
			if f.Connections[i].Group == from {
				f.Connections[i].Group = to
			}
		}
		for i, g := range f.Groups {
			if g == from {
				f.Groups[i] = to
			}
		}
		f.Groups = dedupe(f.Groups)
		return nil
	})
}

func (s *Connections) update(fn func(*connectionsFile) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	f, err := s.load()
	if err != nil {
		return err
	}
	if err := fn(&f); err != nil {
		return err
	}
	return s.save(f)
}

// mergeGroups devolve os grupos declarados + os usados por conexões, sem repetir.
func mergeGroups(f connectionsFile) []string {
	all := append([]string{}, f.Groups...)
	for _, c := range f.Connections {
		if c.Group != "" {
			all = append(all, c.Group)
		}
	}
	return dedupe(all)
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, g := range in {
		if g == "" || seen[g] {
			continue
		}
		seen[g] = true
		out = append(out, g)
	}
	return out
}
