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

// SessionTab é uma aba aberta. Kind/ConnID/Ref como no frontend; Back e
// Forward são o histórico de navegação da aba de pasta (IDs de chave).
type SessionTab struct {
	Kind    string   `json:"kind"`
	ConnID  string   `json:"connId,omitempty"`
	Ref     *string  `json:"ref,omitempty"`
	Back    []string `json:"back,omitempty"`
	Forward []string `json:"forward,omitempty"`
}

// Session é o estado para reabrir o app como foi fechado: abas (inclusive as
// destacadas em janelas, que voltam como abas), aba e conexão ativas,
// conexões abertas e pastas expandidas por conexão. Nada de valores de chaves.
type Session struct {
	Tabs       []SessionTab        `json:"tabs"`
	ActiveTab  int                 `json:"activeTab"` // índice em Tabs; -1 = nenhuma
	ActiveConn string              `json:"activeConn"`
	Connected  []string            `json:"connected"`
	Expanded   map[string][]string `json:"expanded"`
}

// Limites: o arquivo é regravado a cada mudança de aba.
const (
	maxSessionTabs     = 100
	maxSessionHistory  = 50
	maxSessionExpanded = 300
	maxSessionConns    = 50
	maxSessionRef      = 8 << 10
	maxSessionConnID   = 128
)

var sessionKinds = map[string]bool{"welcome": true, "settings": true, "connection": true, "key": true, "dir": true, "search": true, "diff": true, "cluster": true, "schemas": true, "templates": true, "docs": true, "automations": true, "deps": true}

// SessionStore lê e grava session.json.
type SessionStore struct {
	path func() string // caminho do arquivo no workspace ativo (lido a cada operação)
	pin  string        // caminho fixado do Lock ao fim da operação: uma troca de workspace no meio não mistura arquivos
	mu   sync.Mutex
}

// file é o caminho da operação em curso (fixado com mu) ou o do workspace ativo.
func (s *SessionStore) file() string {
	if s.pin != "" {
		return s.pin
	}
	return s.path()
}

func NewSession(path string) *SessionStore { return NewSessionAt(func() string { return path }) }

// NewSessionAt lê o caminho a cada operação (muda com o workspace ativo).
func NewSessionAt(path func() string) *SessionStore { return &SessionStore{path: path} }

// Load devolve a última sessão; ausente ou corrompida vira sessão vazia.
func (s *SessionStore) Load() (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	b, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return NormalizeSession(Session{}), nil
	}
	if err != nil {
		return NormalizeSession(Session{}), fmt.Errorf("ler sessão: %w", err)
	}
	var ss Session
	if err := json.Unmarshal(b, &ss); err != nil {
		return NormalizeSession(Session{}), nil // auxiliar: não impede abrir o app
	}
	return NormalizeSession(ss), nil
}

// Save grava a sessão (normalizada) de forma atômica.
func (s *SessionStore) Save(ss Session) (Session, error) {
	ss = NormalizeSession(ss)
	b, err := json.MarshalIndent(ss, "", "  ")
	if err != nil {
		return ss, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pin = s.path()
	defer func() { s.pin = "" }()
	if err := fsutil.WriteFileAtomic(s.file(), b, 0o600); err != nil {
		return ss, fmt.Errorf("gravar sessão: %w", err)
	}
	return ss, nil
}

// NormalizeSession descarta abas desconhecidas e corta o que passa dos limites.
func NormalizeSession(ss Session) Session {
	tabs := make([]SessionTab, 0, len(ss.Tabs))
	active := -1
	for i, t := range ss.Tabs {
		if len(tabs) >= maxSessionTabs || !sessionKinds[t.Kind] || len(t.ConnID) > maxSessionConnID || (t.Ref != nil && len(*t.Ref) > maxSessionRef) {
			continue
		}
		t.Back = clip(t.Back, maxSessionHistory)
		t.Forward = clip(t.Forward, maxSessionHistory)
		if i == ss.ActiveTab {
			active = len(tabs)
		}
		tabs = append(tabs, t)
	}
	ss.Tabs, ss.ActiveTab = tabs, active
	conns := make([]string, 0, len(ss.Connected))
	for _, id := range ss.Connected {
		if len(conns) < maxSessionConns && id != "" && len(id) <= maxSessionConnID {
			conns = append(conns, id)
		}
	}
	ss.Connected = conns
	exp := map[string][]string{}
	for conn, list := range ss.Expanded {
		if len(exp) >= maxSessionConns {
			break
		}
		if conn == "" || len(conn) > maxSessionConnID {
			continue
		}
		exp[conn] = clip(list, maxSessionExpanded)
	}
	ss.Expanded = exp
	return ss
}

// clip mantém os últimos n itens e descarta referências gigantes.
func clip(list []string, n int) []string {
	out := make([]string, 0, len(list))
	for _, v := range list {
		if len(v) <= maxSessionRef {
			out = append(out, v)
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}
