package main

import (
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// attachDevScript permite verificar a interface sem cliques reais (o Wayland
// não aceita eventos sintéticos do xdotool):
//
//	ETCD_STUDIO_SCRIPT=arquivo.js   executa o JS na janela quando o runtime fica pronto
//	ETCD_STUDIO_QUIT_AFTER=10       encerra o app N segundos depois
//	ETCD_STUDIO_SCRIPT_WINDOWS=b.js executa o JS em cada janela destacada
//	ETCD_STUDIO_CLOSE_AT=12,18      pede para fechar a janela principal (como o botão X) nesses segundos
//
// Usado só em desenvolvimento e na verificação de capturas de tela.
func attachDevScript(app *application.App, win *application.WebviewWindow, log *slog.Logger) {
	if path := os.Getenv("ETCD_STUDIO_SCRIPT"); path != "" {
		js, err := os.ReadFile(path)
		if err != nil {
			log.Error("dev script", "err", err)
		} else {
			var once sync.Once
			win.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
				once.Do(func() {
					go func() {
						time.Sleep(1500 * time.Millisecond) // React montar
						win.ExecJS(string(js))
					}()
				})
			})
		}
	}
	if path := os.Getenv("ETCD_STUDIO_SCRIPT_WINDOWS"); path != "" {
		if js, err := os.ReadFile(path); err == nil {
			app.Window.OnCreate(func(w application.Window) {
				if w.Name() == win.Name() {
					return
				}
				var once sync.Once
				w.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
					once.Do(func() {
						go func() {
							time.Sleep(1500 * time.Millisecond)
							w.ExecJS(string(js))
						}()
					})
				})
			})
		}
	}
	if s := os.Getenv("ETCD_STUDIO_CLOSE_AT"); s != "" {
		for _, f := range strings.Split(s, ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil && n > 0 {
				go func() {
					time.Sleep(time.Duration(n) * time.Second)
					log.Info("dev: fechar janela principal", "s", n)
					win.Close()
				}()
			}
		}
	}
	if s := os.Getenv("ETCD_STUDIO_QUIT_AFTER"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			go func() {
				time.Sleep(time.Duration(n) * time.Second)
				app.Quit()
			}()
		}
	}
}
