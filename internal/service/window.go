package service

import (
	"context"
	"fmt"
	"net/url"
	"sync"

	"etcdstudio/internal/domain"
)

// Eventos das janelas destacadas (vão para todas as janelas; a principal escuta).
const (
	// EventWindowReattach: a aba volta para a janela principal.
	EventWindowReattach = "window:reattach"
	// EventWindowClosed: a janela destacada foi fechada pelo usuário.
	EventWindowClosed = "window:detached-closed"
	// EventWindowOpenTab: a janela destacada pede para abrir uma aba na principal.
	EventWindowOpenTab = "window:open-tab"
)

// DetachedWindow identifica uma janela destacada e a aba que ela mostra
// (descrição da aba em JSON, definida pelo frontend).
type DetachedWindow struct {
	Name string `json:"name"`
	Tab  string `json:"tab"`
}

// WindowHost cria e fecha janelas nativas (implementado sobre o Wails).
type WindowHost interface {
	Open(name, title, url string, onClosed func())
	Close(name string)
}

// maxTabSpec limita a descrição da aba que vai na URL da nova janela.
const maxTabSpec = 8 << 10

// WindowService destaca abas em janelas próprias (vários monitores).
type WindowService struct {
	host WindowHost
	emit func(name string, data DetachedWindow)

	mu   sync.Mutex
	next int
	open map[string]string // janela → aba
}

func NewWindowService(host WindowHost, emit func(name string, data DetachedWindow)) *WindowService {
	return &WindowService{host: host, emit: emit, open: map[string]string{}}
}

// Detach abre a aba numa nova janela e devolve o nome da janela.
func (s *WindowService) Detach(ctx context.Context, tab, title string) (string, error) {
	if tab == "" || len(tab) > maxTabSpec {
		return "", domain.NewError(domain.CodeInvalidArgument, "aba inválida para destacar")
	}
	s.mu.Lock()
	s.next++
	name := fmt.Sprintf("detached-%d", s.next)
	s.open[name] = tab
	s.mu.Unlock()
	u := "/?" + url.Values{"detached": {tab}, "win": {name}}.Encode()
	s.host.Open(name, title, u, func() { s.closed(name) })
	return name, nil
}

// Reattach devolve a aba da janela à principal e fecha a janela. `tab` é a
// aba como está agora (a pasta pode ter navegado); vazio usa a de origem.
func (s *WindowService) Reattach(ctx context.Context, name, tab string) error {
	if len(tab) > maxTabSpec {
		return domain.NewError(domain.CodeInvalidArgument, "aba inválida para voltar")
	}
	s.mu.Lock()
	orig, ok := s.open[name]
	delete(s.open, name)
	s.mu.Unlock()
	if !ok {
		return domain.NewError(domain.CodeNotFound, "janela destacada não encontrada")
	}
	if tab == "" {
		tab = orig
	}
	s.emit(EventWindowReattach, DetachedWindow{Name: name, Tab: tab})
	s.host.Close(name)
	return nil
}

// Detached lista as janelas destacadas abertas (para a sessão).
func (s *WindowService) Detached(ctx context.Context) []DetachedWindow {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]DetachedWindow, 0, len(s.open))
	for n, t := range s.open {
		out = append(out, DetachedWindow{Name: n, Tab: t})
	}
	return out
}

// CloseAll fecha as janelas destacadas (a principal está fechando).
func (s *WindowService) CloseAll() {
	s.mu.Lock()
	names := make([]string, 0, len(s.open))
	for n := range s.open {
		names = append(names, n)
	}
	s.open = map[string]string{}
	s.mu.Unlock()
	for _, n := range names {
		s.host.Close(n)
	}
}

// closed: janela fechada pelo usuário (não por Reattach/CloseAll).
func (s *WindowService) closed(name string) {
	s.mu.Lock()
	tab, ok := s.open[name]
	delete(s.open, name)
	s.mu.Unlock()
	if ok {
		s.emit(EventWindowClosed, DetachedWindow{Name: name, Tab: tab})
	}
}
