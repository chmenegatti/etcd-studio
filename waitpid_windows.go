//go:build windows

package main

import (
	"os"
	"time"
)

// waitPID espera o processo sair (até o prazo): a versão nova aberta pela
// atualização só pega a instância única depois que a antiga fechou.
func waitPID(pid int, max time.Duration) {
	p, err := os.FindProcess(pid) // no Windows abre o processo; falha se já saiu
	if err != nil {
		return
	}
	done := make(chan struct{})
	go func() { _, _ = p.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(max):
	}
}
