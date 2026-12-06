//go:build !windows

package main

import (
	"os"
	"syscall"
	"time"
)

// waitPID espera o processo sair (até o prazo): a versão nova aberta pela
// atualização só pega a instância única depois que a antiga fechou.
func waitPID(pid int, max time.Duration) {
	p, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	for end := time.Now().Add(max); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if p.Signal(syscall.Signal(0)) != nil {
			return
		}
	}
}
