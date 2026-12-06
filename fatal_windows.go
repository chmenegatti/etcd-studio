//go:build windows

package main

import "golang.org/x/sys/windows"

// showFatal mostra o erro de inicialização numa caixa de diálogo: o
// executável é GUI (-H windowsgui), sem console para o stderr.
func showFatal(msg string) {
	title, _ := windows.UTF16PtrFromString("ETCD Studio")
	text, _ := windows.UTF16PtrFromString(msg)
	_, _ = windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
}
