package sshtunnel

import (
	"encoding/base64"
	"errors"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"etcdstudio/internal/domain"
)

func b64(k ssh.PublicKey) string { return base64.StdEncoding.EncodeToString(k.Marshal()) }

func knownhostsLine(addr string, k ssh.PublicKey) string {
	return knownhosts.Line([]string{knownhosts.Normalize(addr)}, k)
}

func asDomain(err error, out **domain.Error) bool { return errors.As(err, out) }
