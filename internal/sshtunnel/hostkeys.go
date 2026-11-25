package sshtunnel

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"etcdstudio/internal/domain"
)

// HostKeys verifica chaves de host contra o known_hosts do usuário
// (somente leitura) e um known_hosts próprio do app (onde ficam as chaves
// confirmadas no ETCD Studio). Nunca aceita host sem verificação.
type HostKeys struct {
	userFiles []string // ~/.ssh/known_hosts (lido, nunca alterado)
	appFile   string
	mu        sync.Mutex
}

// NewHostKeys cria o verificador. userFiles inexistentes são ignorados.
func NewHostKeys(appFile string, userFiles ...string) *HostKeys {
	return &HostKeys{userFiles: userFiles, appFile: appFile}
}

// DefaultUserKnownHosts devolve ~/.ssh/known_hosts.
func DefaultUserKnownHosts() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{filepath.Join(home, ".ssh", "known_hosts")}
}

// Fingerprint no formato do OpenSSH (SHA256:base64 sem padding).
func Fingerprint(k ssh.PublicKey) string {
	sum := sha256.Sum256(k.Marshal())
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// Callback devolve o HostKeyCallback do ssh.ClientConfig.
func (h *HostKeys) Callback() ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		h.mu.Lock()
		files := h.existing()
		h.mu.Unlock()
		if len(files) > 0 {
			cb, err := knownhosts.New(files...)
			if err != nil {
				return domain.Wrap(domain.CodeSSHHostChanged, "known_hosts ilegível", err)
			}
			err = cb(hostname, remote, key)
			if err == nil {
				return nil
			}
			var ke *knownhosts.KeyError
			if errors.As(err, &ke) && len(ke.Want) > 0 {
				// Host conhecido com outra chave: possível ataque (MITM). Bloqueia.
				return domain.NewError(domain.CodeSSHHostChanged, "a chave do servidor SSH mudou").
					WithDetail("host", hostname).
					WithDetail("fingerprint", Fingerprint(key)).
					WithDetail("knownFingerprint", Fingerprint(ke.Want[0].Key)).
					WithDetail("file", ke.Want[0].Filename)
			}
			if !errors.As(err, &ke) {
				return domain.Wrap(domain.CodeSSHHostChanged, "verificar chave do host", err)
			}
		}
		// Desconhecido: o usuário confirma a impressão digital (TOFU).
		return domain.NewError(domain.CodeSSHHostUnknown, "servidor SSH desconhecido").
			WithDetail("host", hostname).
			WithDetail("keyType", key.Type()).
			WithDetail("fingerprint", Fingerprint(key)).
			WithDetail("key", base64.StdEncoding.EncodeToString(key.Marshal()))
	}
}

func (h *HostKeys) existing() []string {
	var out []string
	for _, f := range append(append([]string{}, h.userFiles...), h.appFile) {
		if f == "" {
			continue
		}
		if st, err := os.Stat(f); err == nil && !st.IsDir() {
			out = append(out, f)
		}
	}
	return out
}

// Trust grava a chave confirmada no known_hosts do app. hostname vem do
// detalhe "host" do erro ssh_host_unknown (já no formato do known_hosts).
// Recusa se o host já tem outra chave conhecida (troca exige ação manual).
func (h *HostKeys) Trust(hostname, keyB64 string) error {
	raw, err := base64.StdEncoding.DecodeString(keyB64)
	if err != nil {
		return domain.Wrap(domain.CodeInvalidArgument, "chave inválida", err)
	}
	key, err := ssh.ParsePublicKey(raw)
	if err != nil {
		return domain.Wrap(domain.CodeInvalidArgument, "chave inválida", err)
	}
	if strings.ContainsAny(hostname, " \t\r\n,") || hostname == "" {
		return domain.NewError(domain.CodeInvalidArgument, "host inválido")
	}
	// Confere de novo: só grava chave de host realmente desconhecido.
	addr, _ := net.ResolveTCPAddr("tcp", "0.0.0.0:0")
	if err := h.Callback()(hostname, addr, key); domain.CodeOf(err) != domain.CodeSSHHostUnknown {
		if err == nil {
			return nil // já confiável
		}
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(h.appFile), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(h.appFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	line := knownhosts.Line([]string{knownhostsHost(hostname)}, key)
	_, err = fmt.Fprintln(f, line)
	return err
}

// knownhostsHost converte "host:22" em "host" e "host:2222" em "[host]:2222",
// como o OpenSSH grava.
func knownhostsHost(hostport string) string {
	return knownhosts.Normalize(hostport)
}
