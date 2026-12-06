package main

import (
	_ "embed"
	"strconv"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed build/appicon.png
var trayIcon []byte

// trayControl liga e desliga o ícone na bandeja (preferência que vale na
// hora). Com ele ligado, fechar a janela principal só a esconde.
type trayControl struct {
	app       func() *application.App
	win       func() application.Window
	scheduled func() int
	quit      func()

	mu      sync.Mutex
	tray    *application.SystemTray
	label   *application.MenuItem
	enabled bool
}

// Enabled diz se fechar deve esconder em vez de sair.
func (t *trayControl) Enabled() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.enabled
}

// Set liga ou desliga o ícone.
func (t *trayControl) Set(on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if on == t.enabled {
		return
	}
	t.enabled = on
	if !on {
		if t.tray != nil {
			t.tray.Destroy()
			t.tray = nil
		}
		if w := t.win(); w != nil {
			w.Show() // sem bandeja não há como reabrir uma janela escondida
		}
		return
	}
	app := t.app()
	menu := app.NewMenu()
	menu.Add("Abrir ETCD Studio").OnClick(func(*application.Context) { t.show() })
	t.label = menu.Add("").SetEnabled(false)
	menu.AddSeparator()
	menu.Add("Sair").OnClick(func(*application.Context) { t.quit() })
	tray := app.SystemTray.New()
	tray.SetIcon(trayIcon).SetMenu(menu)
	tray.SetTooltip("ETCD Studio")
	tray.OnClick(func() { t.show() })
	tray.OnRightClick(func() { t.refresh(); tray.OpenMenu() })
	t.tray = tray
	t.refreshLocked()
}

func (t *trayControl) show() {
	if w := t.win(); w != nil {
		w.Show().Focus()
	}
}

func (t *trayControl) refresh() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.refreshLocked()
}

// refreshLocked atualiza a linha com as rotinas agendadas.
func (t *trayControl) refreshLocked() {
	if t.label == nil {
		return
	}
	n := t.scheduled()
	switch n {
	case 0:
		t.label.SetLabel("Nenhuma rotina agendada")
	case 1:
		t.label.SetLabel("1 rotina agendada")
	default:
		t.label.SetLabel(strconv.Itoa(n) + " rotinas agendadas")
	}
}
