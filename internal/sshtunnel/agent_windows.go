//go:build windows

package sshtunnel

import (
	"io"
	"os"
)

// dialAgent abre o pipe nomeado do agent do OpenSSH para Windows (ou o
// caminho informado, ex. o pipe do Pageant/1Password).
func dialAgent(sock string) (io.ReadWriteCloser, error) {
	if sock == "" {
		sock = os.Getenv("SSH_AUTH_SOCK")
	}
	if sock == "" {
		sock = `\\.\pipe\openssh-ssh-agent`
	}
	f, err := os.OpenFile(sock, os.O_RDWR, 0)
	if err != nil {
		return nil, errNoAgent
	}
	return f, nil
}
