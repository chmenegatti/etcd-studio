package sshtunnel

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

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
	// pending: chaves que servidores realmente apresentaram e que o usuário
	// ainda não confirmou. Trust só aceita uma destas — o frontend não
	// consegue fazer o app confiar numa chave que nenhum servidor mostrou.
	pending map[string]pendingKey
	now     func() time.Time
}

type pendingKey struct {
	key string
	at  time.Time
}

// pendingTTL: quanto tempo uma chave apresentada fica disponível para confirmação.
const pendingTTL = 10 * time.Minute

// NewHostKeys cria o verificador. userFiles inexistentes são ignorados.
func NewHostKeys(appFile string, userFiles ...string) *HostKeys {
	return &HostKeys{userFiles: userFiles, appFile: appFile, pending: map[string]pendingKey{}, now: time.Now}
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
				// Arquivo sem nenhuma linha válida: não é "chave mudou". Bloqueia
				// (não dá para verificar) com a mensagem certa.
				return domain.Wrap(domain.CodeInternal, "known_hosts ilegível; corrija ou remova o arquivo", err)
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
		keyB64 := base64.StdEncoding.EncodeToString(key.Marshal())
		h.mu.Lock()
		h.pending[hostname] = pendingKey{key: keyB64, at: h.now()}
		h.mu.Unlock()
		return domain.NewError(domain.CodeSSHHostUnknown, "servidor SSH desconhecido").
			WithDetail("host", hostname).
			WithDetail("keyType", key.Type()).
			WithDetail("fingerprint", Fingerprint(key)).
			WithDetail("key", keyB64)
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

// Trust grava no known_hosts do app a chave que o usuário confirmou.
// Só aceita a chave que o próprio servidor apresentou há pouco (erro
// ssh_host_unknown) e recusa se o host já tem outra chave conhecida.
func (h *HostKeys) Trust(hostname, keyB64 string) error {
	if !validHostPort(hostname) {
		return domain.NewError(domain.CodeInvalidArgument, "host inválido")
	}
	h.mu.Lock()
	p, ok := h.pending[hostname]
	if ok && h.now().Sub(p.at) > pendingTTL {
		delete(h.pending, hostname)
		ok = false
	}
	h.mu.Unlock()
	if !ok || p.key != keyB64 {
		return domain.NewError(domain.CodeInvalidArgument, "esta chave não foi apresentada pelo servidor agora há pouco; conecte de novo para conferir")
	}
	if err := h.add(hostname, keyB64); err != nil {
		return err
	}
	h.mu.Lock()
	delete(h.pending, hostname)
	h.mu.Unlock()
	return nil
}

// Add grava uma chave conhecida sem confirmação interativa (configuração
// explícita e testes). Recusa se o host já tem outra chave conhecida.
func (h *HostKeys) Add(hostname string, key ssh.PublicKey) error {
	return h.add(hostname, base64.StdEncoding.EncodeToString(key.Marshal()))
}

// validHostPort: "host:porta" com host concreto (sem curingas, que no
// known_hosts valeriam para vários servidores).
func validHostPort(hp string) bool {
	host, port, err := net.SplitHostPort(hp)
	if err != nil || port == "" {
		return false
	}
	for _, r := range port {
		if r < '0' || r > '9' {
			return false
		}
	}
	return domain.ValidHost(host)
}

func (h *HostKeys) add(hostname, keyB64 string) error {
	if !validHostPort(hostname) {
		return domain.NewError(domain.CodeInvalidArgument, "host inválido")
	}
	raw, err := base64.StdEncoding.DecodeString(keyB64)
	if err != nil {
		return domain.Wrap(domain.CodeInvalidArgument, "chave inválida", err)
	}
	key, err := ssh.ParsePublicKey(raw)
	if err != nil {
		return domain.Wrap(domain.CodeInvalidArgument, "chave inválida", err)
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
