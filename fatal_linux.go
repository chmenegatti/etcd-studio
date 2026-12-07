//go:build linux

package main

import "os/exec"

// showFatal mostra o erro de inicialização numa caixa de diálogo quando há
// uma ferramenta para isso: aberto pelo menu (Terminal=false), o stderr não
// aparece em lugar nenhum. Sem zenity/kdialog, cai no notify-send.
func showFatal(msg string) {
	const title = "ETCD Studio"
	if p, err := exec.LookPath("zenity"); err == nil {
		_ = exec.Command(p, "--error", "--title="+title, "--no-markup", "--width=640", "--text="+msg).Run()
		return
	}
	if p, err := exec.LookPath("kdialog"); err == nil {
		_ = exec.Command(p, "--title", title, "--error", msg).Run()
		return
	}
	if p, err := exec.LookPath("notify-send"); err == nil {
		_ = exec.Command(p, "-u", "critical", "-a", title, title+" não conseguiu abrir", msg).Run()
	}
}
