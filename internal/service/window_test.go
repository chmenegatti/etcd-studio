package service

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"etcdstudio/internal/domain"
)

// fakeHost imita o Wails: fechar consulta shouldClose (o hook) e só então
// avisa o fechamento.
type fakeHost struct {
	opened  map[string]string // nome → url
	should  map[string]func() bool
	onClose map[string]func()
	closed  []string
}

func newFakeHost() *fakeHost {
	return &fakeHost{opened: map[string]string{}, should: map[string]func() bool{}, onClose: map[string]func(){}}
}

func (h *fakeHost) Open(name, title, u string, shouldClose func() bool, onClosed func()) {
	h.opened[name] = u
	h.should[name] = shouldClose
	h.onClose[name] = onClosed
}

// userClose: botão fechar da janela (ou Close do app).
func (h *fakeHost) userClose(name string) bool {
	if f := h.should[name]; f != nil && !f() {
		return false
	}
	h.closed = append(h.closed, name)
	if f := h.onClose[name]; f != nil {
		f()
	}
	return true
}

func (h *fakeHost) Close(name string) { h.userClose(name) }

func (s *WindowService) openCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.open)
}

func TestWindowDetachReattachAndUserClose(t *testing.T) {
	h := newFakeHost()
	var events []string
	s := NewWindowService(h, func(name string, d any) {
		w := d.(DetachedWindow)
		events = append(events, name+" "+w.Name+" "+w.Tab)
	})
	ctx := context.Background()

	tab := `{"kind":"key","connId":"c1","ref":"/a&b=c"}`
	n1, err := s.Detach(ctx, tab, "a")
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.ParseQuery(strings.TrimPrefix(h.opened[n1], "/?"))
	if q.Get("detached") != tab || q.Get("win") != n1 {
		t.Fatalf("url %q", h.opened[n1])
	}
	n2, _ := s.Detach(ctx, `{"kind":"search"}`, "busca")
	if s.openCount() != 2 {
		t.Fatal("lista")
	}

	// voltar para a principal: um evento de reattach, nenhum de fechamento
	moved := `{"kind":"dir","connId":"c1","ref":"/b/"}`
	if err := s.Reattach(ctx, n1, moved); err != nil {
		t.Fatal(err)
	}
	// a outra navega e o usuário fecha: vai a aba atual
	nav := `{"kind":"search","ref":"/x"}`
	if err := s.UpdateTab(ctx, n2, nav); err != nil {
		t.Fatal(err)
	}
	h.userClose(n2)
	want := []string{
		EventWindowReattach + " " + n1 + " " + moved,
		EventWindowTabChanged + " " + n2 + " " + nav,
		EventWindowClosed + " " + n2 + " " + nav,
	}
	if strings.Join(events, "\n") != strings.Join(want, "\n") {
		t.Fatalf("eventos:\n%s", strings.Join(events, "\n"))
	}
	if err := s.Reattach(ctx, n1, ""); domain.CodeOf(err) != domain.CodeNotFound {
		t.Fatalf("reattach repetido: %v", err)
	}
	if _, err := s.Detach(ctx, "", "x"); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("aba vazia: %v", err)
	}

	// principal fechando: fecha as restantes sem avisar fechamento
	n3, _ := s.Detach(ctx, `{"kind":"settings"}`, "p")
	events = nil
	s.closeAll()
	if len(events) != 0 || h.closed[len(h.closed)-1] != n3 || s.openCount() != 0 {
		t.Fatalf("closeAll: %v %v", events, h.closed)
	}
}

func TestWindowCloseAsksWithUnsavedEdits(t *testing.T) {
	h := newFakeHost()
	var asks []CloseRequest
	s := NewWindowService(h, func(name string, d any) {
		if r, ok := d.(CloseRequest); ok && name == EventWindowConfirmClose {
			asks = append(asks, r)
		}
	})
	ctx := context.Background()
	n1, _ := s.Detach(ctx, `{"kind":"key","connId":"c1","ref":"/a"}`, "a")
	n2, _ := s.Detach(ctx, `{"kind":"key","connId":"c1","ref":"/b"}`, "b")

	// destacada com edição não salva: fechar pergunta a ela
	s.SetDirty(ctx, n1, true)
	if h.userClose(n1) || len(asks) != 1 || asks[0] != (CloseRequest{Name: n1, Here: true}) {
		t.Fatalf("destacada: %+v", asks)
	}
	// principal sem edições, mas com destacada suja: pergunta à principal
	if s.shouldClose(MainWindow) || asks[1] != (CloseRequest{Name: MainWindow, Others: 1}) {
		t.Fatalf("principal: %+v", asks)
	}
	s.SetDirty(ctx, MainWindow, true)
	if s.shouldClose(MainWindow) || asks[2] != (CloseRequest{Name: MainWindow, Here: true, Others: 1}) {
		t.Fatalf("principal suja: %+v", asks)
	}
	// janela limpa fecha direto
	if !h.userClose(n2) {
		t.Fatal("limpa não fechou")
	}
	// confirmou: fecha uma vez; na próxima volta a perguntar
	s.ConfirmClose(ctx, n1)
	if h.closed[len(h.closed)-1] != n1 || s.openCount() != 0 {
		t.Fatalf("confirmar: %v", h.closed)
	}
	s.SetDirty(ctx, MainWindow, false)
	if !s.shouldClose(MainWindow) {
		t.Fatal("principal limpa, sem destacadas sujas, deveria fechar")
	}

	// principal confirmada: CloseAll fecha as destacadas sujas sem perguntar de novo
	n3, _ := s.Detach(ctx, `{"kind":"settings"}`, "p")
	s.SetDirty(ctx, n3, true)
	before := len(asks)
	s.closeAll()
	if len(asks) != before || h.closed[len(h.closed)-1] != n3 {
		t.Fatalf("closeAll perguntou: %+v", asks[before:])
	}
}
