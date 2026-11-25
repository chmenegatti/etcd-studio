//go:build !windows

package sshtunnel

import (
	"io"
	"net"
	"os"
)

// dialAgent conecta ao ssh-agent pelo socket de SSH_AUTH_SOCK.
func dialAgent(sock string) (io.ReadWriteCloser, error) {
	if sock == "" {
		sock = os.Getenv("SSH_AUTH_SOCK")
	}
	if sock == "" {
		return nil, errNoAgent
	}
	return net.Dial("unix", sock)
}
