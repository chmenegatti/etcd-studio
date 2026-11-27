package service

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"etcdstudio/internal/domain"
)

type fakeHost struct {
	opened  map[string]string // nome → url
	onClose map[string]func()
	closed  []string
}

func (h *fakeHost) Open(name, title, u string, onClosed func()) {
	h.opened[name] = u
	h.onClose[name] = onClosed
}

func (h *fakeHost) Close(name string) {
	h.closed = append(h.closed, name)
	if f := h.onClose[name]; f != nil {
		f() // o Wails avisa o fechamento também quando quem fecha é o app
	}
}

func TestWindowDetachReattachAndUserClose(t *testing.T) {
	h := &fakeHost{opened: map[string]string{}, onClose: map[string]func(){}}
	var events []string
	s := NewWindowService(h, func(name string, d DetachedWindow) { events = append(events, name+" "+d.Name+" "+d.Tab) })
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
	if len(s.Detached(ctx)) != 2 {
		t.Fatal("lista")
	}

	// voltar para a principal: um evento de reattach, nenhum de fechamento
	moved := `{"kind":"dir","connId":"c1","ref":"/b/"}`
	if err := s.Reattach(ctx, n1, moved); err != nil {
		t.Fatal(err)
	}
	// usuário fecha a outra
	h.onClose[n2]()
	want := []string{EventWindowReattach + " " + n1 + " " + moved, EventWindowClosed + " " + n2 + ` {"kind":"search"}`}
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
	s.CloseAll()
	if len(events) != 0 || h.closed[len(h.closed)-1] != n3 || len(s.Detached(ctx)) != 0 {
		t.Fatalf("closeAll: %v %v", events, h.closed)
	}
}
