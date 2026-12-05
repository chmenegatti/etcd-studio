package service

import (
	"context"
	"fmt"
	"net/url"
	"sync"

	"etcdstudio/internal/domain"
)

// MainWindow é o nome da janela principal.
const MainWindow = "main"

// Eventos das janelas (vão para todas as janelas; cada uma filtra o que é seu).
const (
	// EventWindowReattach: a aba volta para a janela principal.
	EventWindowReattach = "window:reattach"
	// EventWindowClosed: a janela destacada foi fechada pelo usuário.
	EventWindowClosed = "window:detached-closed"
	// EventWindowOpenTab: a janela destacada pede para abrir uma aba na principal.
	EventWindowOpenTab = "window:open-tab"
	// EventWindowTabChanged: a aba da janela destacada navegou (a principal
	// guarda a aba atual para a sessão).
	EventWindowTabChanged = "window:tab-changed"
	// EventWindowConfirmClose: fechar a janela foi barrado por edições não
	// salvas; a janela pergunta e, se confirmar, chama ConfirmClose.
	EventWindowConfirmClose = "window:confirm-close"
)

// DetachedWindow identifica uma janela destacada e a aba que ela mostra
// (descrição da aba em JSON, definida pelo frontend).
type DetachedWindow struct {
	Name string `json:"name"`
	Tab  string `json:"tab"`
}

// CloseRequest pede confirmação para fechar a janela Name. Here: há edições
// não salvas nela; Others: janelas destacadas com edições não salvas (só
// quando quem fecha é a principal, que fecha as outras junto).
type CloseRequest struct {
	Name   string `json:"name"`
	Here   bool   `json:"here"`
	Others int    `json:"others"`
}

// WindowHost cria e fecha janelas nativas (implementado sobre o Wails).
// shouldClose é consultado antes de fechar (false cancela); onClosed avisa o
// fechamento efetivo.
type WindowHost interface {
	Open(name, title, url string, shouldClose func() bool, onClosed func())
	Close(name string)
}

// maxTabSpec limita a descrição da aba que vai na URL da nova janela.
const maxTabSpec = 8 << 10

// WindowService destaca abas em janelas próprias (vários monitores) e não
// deixa uma janela fechar com edições não salvas sem perguntar.
type WindowService struct {
	host WindowHost
	emit func(name string, data any)

	mu    sync.Mutex
	next  int
	open  map[string]string // janela destacada → aba atual
	dirty map[string]bool   // janela → tem edições não salvas
	allow map[string]bool   // janela liberada para fechar (confirmado ou sem perguntas)
}

func NewWindowService(host WindowHost, emit func(name string, data any)) *WindowService {
	return &WindowService{host: host, emit: emit, open: map[string]string{}, dirty: map[string]bool{}, allow: map[string]bool{}}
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
	s.host.Open(name, title, u, func() bool { return s.shouldClose(name) }, func() { s.closed(name) })
	return name, nil
}

// Reattach devolve a aba da janela à principal e fecha a janela. `tab` é a
// aba como está agora (a pasta pode ter navegado); vazio usa a última conhecida.
func (s *WindowService) Reattach(ctx context.Context, name, tab string) error {
	if len(tab) > maxTabSpec {
		return domain.NewError(domain.CodeInvalidArgument, "aba inválida para voltar")
	}
	s.mu.Lock()
	cur, ok := s.open[name]
	delete(s.open, name)
	if ok {
		s.allow[name] = true
	}
	s.mu.Unlock()
	if !ok {
		return domain.NewError(domain.CodeNotFound, "janela destacada não encontrada")
	}
	if tab == "" {
		tab = cur
	}
	s.emit(EventWindowReattach, DetachedWindow{Name: name, Tab: tab})
	s.host.Close(name)
	return nil
}

// UpdateTab registra a aba atual da janela destacada (navegou para outra
// pasta): é ela que volta para a sessão e para "reabrir aba fechada".
func (s *WindowService) UpdateTab(ctx context.Context, name, tab string) error {
	if tab == "" || len(tab) > maxTabSpec {
		return domain.NewError(domain.CodeInvalidArgument, "aba inválida")
	}
	s.mu.Lock()
	cur, ok := s.open[name]
	if ok {
		s.open[name] = tab
	}
	s.mu.Unlock()
	if ok && cur != tab {
		s.emit(EventWindowTabChanged, DetachedWindow{Name: name, Tab: tab})
	}
	return nil
}

// SetDirty registra se a janela tem edições não salvas.
func (s *WindowService) SetDirty(ctx context.Context, name string, dirty bool) {
	if name == "" || len(name) > 64 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if dirty {
		s.dirty[name] = true
	} else {
		delete(s.dirty, name)
	}
}

// ShouldCloseWindow é consultado pelo hook de fechamento da janela (função,
// e não método: métodos do serviço viram bindings do frontend).
func ShouldCloseWindow(s *WindowService, name string) bool { return s.shouldClose(name) }

// UnsavedWindows conta as janelas (principal inclusive) com edições não
// salvas — trocar de workspace pergunta antes (E16).
func UnsavedWindows(s *WindowService) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.dirty)
}

// CloseDetachedWindows fecha as destacadas quando a principal fecha.
func CloseDetachedWindows(s *WindowService) { s.closeAll() }

// shouldClose decide se a janela pode fechar agora. Com edições não salvas
// (nela ou, para a principal, nas destacadas, que fecham junto) devolve false
// e pede confirmação à janela.
func (s *WindowService) shouldClose(name string) bool {
	s.mu.Lock()
	if s.allow[name] {
		delete(s.allow, name)
		s.mu.Unlock()
		return true
	}
	req := CloseRequest{Name: name, Here: s.dirty[name]}
	if name == MainWindow {
		for n := range s.open {
			if s.dirty[n] {
				req.Others++
			}
		}
	}
	s.mu.Unlock()
	if !req.Here && req.Others == 0 {
		return true
	}
	s.emit(EventWindowConfirmClose, req)
	return false
}

// ConfirmClose fecha a janela mesmo com edições não salvas (o usuário
// confirmou, ou a janela já perguntou ao fechar a aba).
func (s *WindowService) ConfirmClose(ctx context.Context, name string) {
	s.mu.Lock()
	s.allow[name] = true
	s.mu.Unlock()
	s.host.Close(name)
}

// closeAll fecha as janelas destacadas (a principal está fechando; a
// pergunta sobre edições não salvas já foi feita por ela).
func (s *WindowService) closeAll() {
	s.mu.Lock()
	names := make([]string, 0, len(s.open))
	for n := range s.open {
		names = append(names, n)
		s.allow[n] = true
	}
	s.open = map[string]string{}
	s.mu.Unlock()
	for _, n := range names {
		s.host.Close(n)
	}
}

// closed: a janela fechou. Avisa a principal só quando quem fechou foi o
// usuário (não Reattach/CloseAll).
func (s *WindowService) closed(name string) {
	s.mu.Lock()
	tab, ok := s.open[name]
	delete(s.open, name)
	delete(s.dirty, name)
	delete(s.allow, name)
	s.mu.Unlock()
	if ok {
		s.emit(EventWindowClosed, DetachedWindow{Name: name, Tab: tab})
	}
}
