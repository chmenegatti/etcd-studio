// Package workspace separa as configurações do app em workspaces (E16):
// cada um tem as próprias conexões, marcações, sessão (abas e layout),
// preferências, pesquisas, terminal, schemas, templates e documentação de
// chaves. O workspace "padrão" usa a pasta de configuração de sempre (quem
// já usava o app não migra nada); os outros ficam em workspaces/<id>/.
//
// Ficam fora dos workspaces, por máquina: known_hosts do app (confiança em
// hosts SSH), os bancos locais (histórico, audit trail, monitoramento, por ID
// de conexão) e o cofre de segredos (por ID de conexão).
package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/fsutil"
)

// DefaultID é o workspace que usa a pasta de configuração raiz.
const DefaultID = "default"

// Limites.
const (
	MaxWorkspaces  = 50
	MaxName        = 60
	MaxDescription = 500
)

// Workspace é um conjunto independente de configurações.
type Workspace struct {
	ID string `json:"id"`
	// Name: vazio no padrão enquanto o usuário não renomeia (o frontend
	// mostra o nome traduzido).
	Name        string `json:"name"`
	Description string `json:"description"`
	CreatedAt   int64  `json:"createdAt"`
}

type file struct {
	Version    int         `json:"version"`
	Active     string      `json:"active"`
	Workspaces []Workspace `json:"workspaces"`
}

// Manager guarda a lista e o workspace ativo (workspaces.json na raiz).
type Manager struct {
	root string
	mu   sync.RWMutex
	f    file
}

// Open lê workspaces.json (ausente: só o padrão, ativo).
func Open(root string) (*Manager, error) {
	m := &Manager{root: root}
	b, err := os.ReadFile(m.listFile())
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &m.f); err != nil {
			// corrompido: guarda ao lado e volta ao padrão (as pastas continuam lá)
			_ = os.Rename(m.listFile(), m.listFile()+".bak")
			m.f = file{}
		}
	}
	m.normalize()
	return m, nil
}

func (m *Manager) listFile() string { return filepath.Join(m.root, "workspaces.json") }

func (m *Manager) normalize() {
	m.f.Version = 1
	hasDefault := false
	out := m.f.Workspaces[:0]
	seen := map[string]bool{}
	for _, w := range m.f.Workspaces {
		if w.ID == "" || seen[w.ID] || (w.ID != DefaultID && !validID(w.ID)) {
			continue
		}
		seen[w.ID] = true
		hasDefault = hasDefault || w.ID == DefaultID
		out = append(out, w)
	}
	m.f.Workspaces = out
	if !hasDefault {
		m.f.Workspaces = append([]Workspace{{ID: DefaultID}}, m.f.Workspaces...)
	}
	if !seen[m.f.Active] && m.f.Active != DefaultID {
		m.f.Active = DefaultID
	}
	if m.f.Active == "" {
		m.f.Active = DefaultID
	}
}

// validID: IDs gerados pelo app (hex); impede caminho fora de workspaces/.
func validID(id string) bool {
	if len(id) == 0 || len(id) > 32 {
		return false
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func (m *Manager) save() error {
	b, err := json.MarshalIndent(m.f, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(m.listFile(), b, 0o600)
}

// DirOf é a pasta de configuração do workspace.
func (m *Manager) DirOf(id string) string {
	if id == DefaultID {
		return m.root
	}
	return filepath.Join(m.root, "workspaces", id)
}

// Active devolve o workspace ativo.
func (m *Manager) Active() Workspace {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, w := range m.f.Workspaces {
		if w.ID == m.f.Active {
			return w
		}
	}
	return Workspace{ID: DefaultID}
}

// Dir é a pasta do workspace ativo.
func (m *Manager) Dir() string { return m.DirOf(m.Active().ID) }

// File devolve o caminho de um arquivo no workspace ativo, calculado a cada
// chamada (os stores leem o caminho a cada operação).
func (m *Manager) File(name string) func() string {
	return func() string { return filepath.Join(m.Dir(), name) }
}

// List devolve os workspaces (o padrão primeiro).
func (m *Manager) List() []Workspace {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]Workspace(nil), m.f.Workspaces...)
}

// Get devolve um workspace pelo ID.
func (m *Manager) Get(id string) (Workspace, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, w := range m.f.Workspaces {
		if w.ID == id {
			return w, true
		}
	}
	return Workspace{}, false
}

func invalid(reason string, kv ...string) error {
	e := domain.NewError(domain.CodeInvalidArgument, "workspace inválido: "+reason).WithDetail("reason", reason)
	for i := 0; i+1 < len(kv); i += 2 {
		e = e.WithDetail(kv[i], kv[i+1])
	}
	return e
}

// checkFields normaliza nome e descrição e confere o nome único.
func (m *Manager) checkFields(id string, name, desc *string) error {
	*name, *desc = strings.TrimSpace(*name), strings.TrimSpace(*desc)
	switch {
	case *name == "" && id != DefaultID:
		return invalid("workspace_name")
	case len([]rune(*name)) > MaxName:
		return invalid("workspace_name_long", "max", fmt.Sprint(MaxName))
	case len([]rune(*desc)) > MaxDescription:
		return invalid("workspace_description_long", "max", fmt.Sprint(MaxDescription))
	}
	for _, w := range m.f.Workspaces {
		if w.ID != id && *name != "" && strings.EqualFold(w.Name, *name) {
			return invalid("workspace_name_taken", "name", *name)
		}
	}
	return nil
}

// Create cadastra um workspace (pasta vazia: começa sem conexões).
func (m *Manager) Create(name, desc string, now int64) (Workspace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkFields("", &name, &desc); err != nil {
		return Workspace{}, err
	}
	if len(m.f.Workspaces) >= MaxWorkspaces {
		return Workspace{}, invalid("workspace_many", "max", fmt.Sprint(MaxWorkspaces))
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	w := Workspace{ID: hex.EncodeToString(b[:]), Name: name, Description: desc, CreatedAt: now}
	if err := os.MkdirAll(m.DirOf(w.ID), 0o700); err != nil {
		return Workspace{}, domain.Wrap(domain.CodeInternal, "criar pasta do workspace", err)
	}
	m.f.Workspaces = append(m.f.Workspaces, w)
	if err := m.save(); err != nil {
		m.f.Workspaces = m.f.Workspaces[:len(m.f.Workspaces)-1]
		return Workspace{}, domain.Wrap(domain.CodeInternal, "gravar workspaces", err)
	}
	return w, nil
}

// Update troca nome e descrição.
func (m *Manager) Update(id, name, desc string) (Workspace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkFields(id, &name, &desc); err != nil {
		return Workspace{}, err
	}
	for i := range m.f.Workspaces {
		if m.f.Workspaces[i].ID == id {
			old := m.f.Workspaces[i]
			m.f.Workspaces[i].Name, m.f.Workspaces[i].Description = name, desc
			if err := m.save(); err != nil {
				m.f.Workspaces[i] = old
				return Workspace{}, domain.Wrap(domain.CodeInternal, "gravar workspaces", err)
			}
			return m.f.Workspaces[i], nil
		}
	}
	return Workspace{}, domain.NewError(domain.CodeNotFound, "workspace não encontrado")
}

// SetActive troca o workspace ativo (quem chama fecha sessões e janelas antes).
func (m *Manager) SetActive(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	found := false
	for _, w := range m.f.Workspaces {
		found = found || w.ID == id
	}
	if !found {
		return domain.NewError(domain.CodeNotFound, "workspace não encontrado")
	}
	if id != DefaultID {
		if err := os.MkdirAll(m.DirOf(id), 0o700); err != nil {
			return domain.Wrap(domain.CodeInternal, "criar pasta do workspace", err)
		}
	}
	old := m.f.Active
	m.f.Active = id
	if err := m.save(); err != nil {
		m.f.Active = old
		return domain.Wrap(domain.CodeInternal, "gravar workspaces", err)
	}
	return nil
}

// Remove tira o workspace da lista e apaga a pasta dele. O padrão e o ativo
// não podem ser removidos. Quem chama apaga antes os dados das conexões
// dele (segredos, histórico) que não estão em outro workspace.
func (m *Manager) Remove(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case id == DefaultID:
		return invalid("workspace_default")
	case id == m.f.Active:
		return invalid("workspace_active")
	case !validID(id):
		return domain.NewError(domain.CodeNotFound, "workspace não encontrado")
	}
	idx := -1
	for i, w := range m.f.Workspaces {
		if w.ID == id {
			idx = i
		}
	}
	if idx < 0 {
		return domain.NewError(domain.CodeNotFound, "workspace não encontrado")
	}
	old := m.f.Workspaces
	m.f.Workspaces = append(append([]Workspace(nil), old[:idx]...), old[idx+1:]...)
	if err := m.save(); err != nil {
		m.f.Workspaces = old
		return domain.Wrap(domain.CodeInternal, "gravar workspaces", err)
	}
	if err := os.RemoveAll(m.DirOf(id)); err != nil {
		return domain.Wrap(domain.CodeInternal, "apagar pasta do workspace", err)
	}
	return nil
}
