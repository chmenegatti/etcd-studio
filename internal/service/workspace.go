package service

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/fsutil"
	"etcdstudio/internal/store"
	"etcdstudio/internal/workspace"
)

// EventWorkspaceChanged avisa as janelas que o workspace ativo mudou (o
// frontend recarrega: abas, conexões e preferências são outros).
const EventWorkspaceChanged = "workspace:changed"

// Arquivos de cada workspace (na pasta dele).
const (
	FileSettings    = "settings.json"
	FileConnections = "connections.json"
	FileKeyPrefs    = "keyprefs.json"
	FileSession     = "session.json"
	FileDiffIgnores = "diff-ignores.json"
	FileSearches    = "searches.json"
	FileTerminal    = "terminal.json"
	FileSchemas     = "schemas.json"
	FileTemplates   = "templates.json"
	FileKeyDocs     = "keydocs.json"
)

// WorkspaceHooks é o que a troca e a exclusão precisam do resto do app.
type WorkspaceHooks struct {
	// Leave fecha o que é do workspace atual: janelas destacadas, watches do
	// terminal, sessões com o etcd.
	Leave func()
	// Entered roda depois da troca (preferências novas valem no monitor etc.).
	Entered func()
	// Unsaved conta as janelas com edições não salvas.
	Unsaved func() int
	// Purge apaga os dados por máquina de uma conexão (segredos, histórico,
	// monitoramento) — só chamado se nenhum outro workspace a usa.
	Purge func(connID string)
	// Disconnect fecha a sessão de uma conexão que vai mudar de workspace.
	Disconnect func(connID string)
}

// WorkspaceService cadastra e troca workspaces (E16).
type WorkspaceService struct {
	ws    *workspace.Manager
	hooks WorkspaceHooks
	emit  func(name string, data any)
	log   *slog.Logger
	now   func() time.Time
}

func NewWorkspaceService(ws *workspace.Manager, hooks WorkspaceHooks, emit func(string, any), log *slog.Logger) *WorkspaceService {
	return &WorkspaceService{ws: ws, hooks: hooks, emit: emit, log: log, now: time.Now}
}

// WorkspaceView é um workspace com o número de conexões.
type WorkspaceView struct {
	workspace.Workspace
	Connections int `json:"connections"`
}

// WorkspaceList é a lista com o ativo.
type WorkspaceList struct {
	Active     string          `json:"active"`
	Workspaces []WorkspaceView `json:"workspaces"`
}

func (s *WorkspaceService) connsOf(id string) []string {
	list, _, err := store.NewConnections(filepath.Join(s.ws.DirOf(id), FileConnections)).List()
	if err != nil {
		return nil
	}
	ids := make([]string, len(list))
	for i, c := range list {
		ids[i] = c.ID
	}
	return ids
}

// List devolve os workspaces e o ativo.
func (s *WorkspaceService) List(ctx context.Context) (WorkspaceList, error) {
	out := WorkspaceList{Active: s.ws.Active().ID, Workspaces: []WorkspaceView{}}
	for _, w := range s.ws.List() {
		out.Workspaces = append(out.Workspaces, WorkspaceView{Workspace: w, Connections: len(s.connsOf(w.ID))})
	}
	return out, nil
}

// Create cadastra um workspace vazio. copySettings leva as preferências do
// atual (tema, idioma, editor…) para o novo começar com a mesma cara.
func (s *WorkspaceService) Create(ctx context.Context, name, description string, copySettings bool) (workspace.Workspace, error) {
	w, err := s.ws.Create(name, description, s.now().UnixMilli())
	if err != nil {
		return w, err
	}
	if copySettings {
		if b, err := os.ReadFile(filepath.Join(s.ws.Dir(), FileSettings)); err == nil {
			if err := fsutil.WriteFileAtomic(filepath.Join(s.ws.DirOf(w.ID), FileSettings), b, 0o600); err != nil {
				s.log.Warn("workspace: copiar preferências", "err", err)
			}
		}
	}
	s.log.Info("workspace criado", "id", w.ID)
	return w, nil
}

// Update troca nome e descrição.
func (s *WorkspaceService) Update(ctx context.Context, id, name, description string) (workspace.Workspace, error) {
	return s.ws.Update(id, name, description)
}

// Switch troca o workspace ativo. Com edições não salvas em alguma janela,
// devolve confirmation_required (reason unsaved) até force.
func (s *WorkspaceService) Switch(ctx context.Context, id string, force bool) error {
	if _, ok := s.ws.Get(id); !ok {
		return domain.NewError(domain.CodeNotFound, "workspace não encontrado")
	}
	if id == s.ws.Active().ID {
		return nil
	}
	if !force && s.hooks.Unsaved != nil {
		if n := s.hooks.Unsaved(); n > 0 {
			return domain.NewError(domain.CodeConfirmation, "há edições não salvas").WithDetail("reason", "unsaved").WithDetail("windows", strconv.Itoa(n))
		}
	}
	if s.hooks.Leave != nil {
		s.hooks.Leave()
	}
	if err := s.ws.SetActive(id); err != nil {
		return err
	}
	if s.hooks.Entered != nil {
		s.hooks.Entered()
	}
	s.log.Info("workspace ativo", "id", id)
	s.emit(EventWorkspaceChanged, id)
	return nil
}

// usedElsewhere diz se a conexão está em outro workspace além de except.
func (s *WorkspaceService) usedElsewhere(connID, except string) bool {
	for _, w := range s.ws.List() {
		if w.ID == except {
			continue
		}
		for _, id := range s.connsOf(w.ID) {
			if id == connID {
				return true
			}
		}
	}
	return false
}

// ConnectionElsewhere: a conexão aparece em outro workspace que não o
// ativo (restaurar o mesmo backup em dois workspaces repete os IDs; os
// segredos e o histórico, por ID, são compartilhados). Função, não método.
func ConnectionElsewhere(s *WorkspaceService, connID string) bool {
	return s.usedElsewhere(connID, s.ws.Active().ID)
}

// Delete apaga um workspace (não o padrão nem o ativo) depois de digitar o
// nome. As conexões dele somem junto: segredos, histórico e monitoramento
// também, salvo as que outro workspace usa.
func (s *WorkspaceService) Delete(ctx context.Context, id, confirm string) error {
	w, ok := s.ws.Get(id)
	if !ok {
		return domain.NewError(domain.CodeNotFound, "workspace não encontrado")
	}
	if id == workspace.DefaultID || id == s.ws.Active().ID {
		return s.ws.Remove(id) // recusa com o motivo
	}
	if confirm != w.Name {
		return domain.NewError(domain.CodeConfirmation, "digite o nome do workspace para excluir").WithDetail("expected", w.Name)
	}
	conns := s.connsOf(id)
	if err := s.ws.Remove(id); err != nil {
		return err
	}
	for _, c := range conns {
		if s.hooks.Purge != nil && !s.usedElsewhere(c, id) {
			s.hooks.Purge(c)
		}
	}
	s.log.Info("workspace excluído", "id", id, "connections", len(conns))
	return nil
}

// MoveConnection leva uma conexão do workspace ativo para outro, com as
// marcações e a documentação das chaves. O ID não muda: segredos,
// histórico e monitoramento continuam valendo.
func (s *WorkspaceService) MoveConnection(ctx context.Context, connID, target string) error {
	if _, ok := s.ws.Get(target); !ok {
		return domain.NewError(domain.CodeNotFound, "workspace não encontrado")
	}
	if target == s.ws.Active().ID {
		return nil
	}
	src := store.NewConnections(filepath.Join(s.ws.Dir(), FileConnections))
	c, err := src.Get(connID)
	if err != nil {
		return err
	}
	dstDir := s.ws.DirOf(target)
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return domain.Wrap(domain.CodeInternal, "criar pasta do workspace", err)
	}
	dst := store.NewConnections(filepath.Join(dstDir, FileConnections))
	if _, err := dst.Get(connID); err == nil {
		return domain.NewError(domain.CodeAlreadyExists, "a conexão já está no outro workspace")
	} else if domain.CodeOf(err) != domain.CodeNotFound {
		return err
	}
	if s.hooks.Disconnect != nil {
		s.hooks.Disconnect(connID)
	}
	// destino antes da origem: uma falha no meio deixa a conexão nos dois
	// (a exclusão de um deles não apaga os segredos), nunca em nenhum
	c.Order = 0
	if err := dst.Upsert(c); err != nil {
		return domain.Wrap(domain.CodeInternal, "gravar conexão no outro workspace", err)
	}
	prefs := store.NewKeyPrefs(filepath.Join(s.ws.Dir(), FileKeyPrefs))
	if err := prefs.MoveConnection(connID, store.NewKeyPrefs(filepath.Join(dstDir, FileKeyPrefs))); err != nil {
		s.log.Warn("mover marcações", "conn", connID, "err", err)
	}
	docs := store.NewKeyDocsAt(func() string { return filepath.Join(s.ws.Dir(), FileKeyDocs) })
	if err := docs.MoveConnection(connID, store.NewKeyDocsAt(func() string { return filepath.Join(dstDir, FileKeyDocs) })); err != nil {
		s.log.Warn("mover documentação", "conn", connID, "err", err)
	}
	if err := src.Delete(connID); err != nil {
		return domain.Wrap(domain.CodeInternal, "tirar a conexão deste workspace", err)
	}
	s.log.Info("conexão movida de workspace", "conn", connID, "to", target)
	return nil
}
