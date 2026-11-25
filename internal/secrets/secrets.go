// Package secrets guarda senhas e chaves privadas fora dos arquivos de
// configuração: senhas no chaveiro do sistema (Secret Service, Keychain,
// Credential Manager); chaves privadas importadas em arquivo cifrado com
// AES-256-GCM, cuja chave de dados fica no chaveiro (o Credential Manager do
// Windows não aceita itens grandes). Sem chaveiro, senhas ficam só na
// memória da sessão e nada sensível vai para o disco.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/zalando/go-keyring"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/fsutil"
)

// Service é o nome do app no chaveiro.
const Service = "etcd-studio"

// ErrNotFound: item inexistente no chaveiro.
var ErrNotFound = keyring.ErrNotFound

// Keyring é o chaveiro do sistema (ou um falso, em testes).
type Keyring interface {
	Get(service, user string) (string, error)
	Set(service, user, secret string) error
	Delete(service, user string) error
}

// OSKeyring usa o chaveiro do sistema operacional.
type OSKeyring struct{}

func (OSKeyring) Get(s, u string) (string, error) { return keyring.Get(s, u) }
func (OSKeyring) Set(s, u, p string) error        { return keyring.Set(s, u, p) }
func (OSKeyring) Delete(s, u string) error        { return keyring.Delete(s, u) }

// MemoryKeyring guarda em memória. Só testes e verificação
// (ETCD_STUDIO_KEYRING=memory): nada persiste entre execuções.
type MemoryKeyring struct {
	mu sync.Mutex
	m  map[string]string
}

func NewMemoryKeyring() *MemoryKeyring { return &MemoryKeyring{m: map[string]string{}} }

func (k *MemoryKeyring) Get(s, u string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.m[s+"\x00"+u]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (k *MemoryKeyring) Set(s, u, p string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.m[s+"\x00"+u] = p
	return nil
}

func (k *MemoryKeyring) Delete(s, u string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.m[s+"\x00"+u]; !ok {
		return ErrNotFound
	}
	delete(k.m, s+"\x00"+u)
	return nil
}

// Vault é o cofre do app.
type Vault struct {
	kr        Keyring
	keysDir   string
	available bool
	mu        sync.Mutex
	session   map[string]string // senhas quando não há chaveiro
}

// New testa o chaveiro e devolve o cofre. keysDir guarda as chaves privadas cifradas.
func New(kr Keyring, keysDir string) *Vault {
	v := &Vault{kr: kr, keysDir: keysDir, session: map[string]string{}}
	v.available = probe(kr)
	return v
}

// probe lê um item que normalmente não existe: "não encontrado" prova que o
// chaveiro responde, sem gravar nada no chaveiro do usuário a cada abertura.
func probe(kr Keyring) bool {
	_, err := kr.Get(Service, "probe")
	return err == nil || errors.Is(err, ErrNotFound)
}

// Available diz se o chaveiro do sistema está acessível.
func (v *Vault) Available() bool { return v.available }

// Nomes de segredos curtos (senhas) e de chaves privadas importadas.
const (
	SecretPassword      = "password"       // usuário do etcd
	SecretSSHPassword   = "ssh-password"   // usuário SSH
	SecretSSHPassphrase = "ssh-passphrase" // passphrase da chave SSH
	KeyTLS              = "key"            // chave do certificado de cliente (mTLS)
	KeySSH              = "ssh-key"        // chave privada SSH
)

var allSecrets = []string{SecretPassword, SecretSSHPassword, SecretSSHPassphrase}
var allKeys = []string{KeyTLS, KeySSH}

func secretUser(connID, name string) string { return "conn/" + connID + "/" + name }

// SetSecret guarda um segredo curto. Devolve false se ficou só na sessão.
func (v *Vault) SetSecret(connID, name, value string) (persisted bool, err error) {
	if v.available {
		if err := v.kr.Set(Service, secretUser(connID, name), value); err != nil {
			return false, domain.Wrap(domain.CodeSecretsUnavailable, "gravar segredo no chaveiro", err)
		}
		return true, nil
	}
	v.SetSessionSecret(connID, name, value)
	return false, nil
}

// SetSessionSecret guarda só na memória (digitado para esta sessão).
func (v *Vault) SetSessionSecret(connID, name, value string) {
	v.mu.Lock()
	v.session[secretUser(connID, name)] = value
	v.mu.Unlock()
}

// Secret devolve o segredo; ok=false se não houver.
func (v *Vault) Secret(connID, name string) (string, bool, error) {
	v.mu.Lock()
	p, ok := v.session[secretUser(connID, name)]
	v.mu.Unlock()
	if ok {
		return p, true, nil
	}
	if !v.available {
		return "", false, nil
	}
	p, err := v.kr.Get(Service, secretUser(connID, name))
	if errors.Is(err, ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, domain.Wrap(domain.CodeSecretsUnavailable, "ler segredo do chaveiro", err)
	}
	return p, true, nil
}

// DeleteSecret remove o segredo (sessão e chaveiro).
func (v *Vault) DeleteSecret(connID, name string) error {
	v.mu.Lock()
	delete(v.session, secretUser(connID, name))
	v.mu.Unlock()
	if !v.available {
		return nil
	}
	if err := v.kr.Delete(Service, secretUser(connID, name)); err != nil && !errors.Is(err, ErrNotFound) {
		return domain.Wrap(domain.CodeSecretsUnavailable, "apagar segredo do chaveiro", err)
	}
	return nil
}

// Atalhos para a senha do etcd.
func (v *Vault) SetPassword(connID, password string) (bool, error) {
	return v.SetSecret(connID, SecretPassword, password)
}
func (v *Vault) SetSessionPassword(connID, password string) {
	v.SetSessionSecret(connID, SecretPassword, password)
}
func (v *Vault) Password(connID string) (string, bool, error) {
	return v.Secret(connID, SecretPassword)
}
func (v *Vault) DeletePassword(connID string) error { return v.DeleteSecret(connID, SecretPassword) }

func (v *Vault) keyFile(connID, name string) string {
	return filepath.Join(v.keysDir, connID+"."+name+".enc")
}

// StoreKey cifra e guarda a chave do certificado de cliente.
func (v *Vault) StoreKey(connID string, pem []byte) error { return v.StoreKeyAs(connID, KeyTLS, pem) }

// LoadKey decifra a chave do certificado de cliente.
func (v *Vault) LoadKey(connID string) ([]byte, error) { return v.LoadKeyAs(connID, KeyTLS) }

// DeleteKey apaga a chave do certificado de cliente.
func (v *Vault) DeleteKey(connID string) error { return v.DeleteKeyAs(connID, KeyTLS) }

// StoreKeyAs cifra e guarda uma chave privada importada.
func (v *Vault) StoreKeyAs(connID, name string, pem []byte) error {
	if !v.available {
		return domain.NewError(domain.CodeSecretsUnavailable, "sem chaveiro do sistema, a chave privada não pode ser importada; use o caminho do arquivo")
	}
	ct, err := v.encrypt(pem)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(v.keyFile(connID, name), ct, 0o600)
}

// LoadKeyAs decifra uma chave privada importada.
func (v *Vault) LoadKeyAs(connID, name string) ([]byte, error) {
	ct, err := os.ReadFile(v.keyFile(connID, name))
	if err != nil {
		return nil, domain.Wrap(domain.CodeNotFound, "chave privada importada não encontrada", err)
	}
	return v.decrypt(ct)
}

// DeleteKeyAs apaga uma chave privada importada (se houver).
func (v *Vault) DeleteKeyAs(connID, name string) error {
	if err := os.Remove(v.keyFile(connID, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// DeleteAll apaga todos os segredos e chaves de uma conexão.
func (v *Vault) DeleteAll(connID string) error {
	var errs []error
	for _, n := range allSecrets {
		errs = append(errs, v.DeleteSecret(connID, n))
	}
	for _, n := range allKeys {
		errs = append(errs, v.DeleteKeyAs(connID, n))
	}
	return errors.Join(errs...)
}

const dataKeyUser = "data-key"

func (v *Vault) dataKey() ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	s, err := v.kr.Get(Service, dataKeyUser)
	if errors.Is(err, ErrNotFound) {
		k := make([]byte, 32)
		if _, err := rand.Read(k); err != nil {
			return nil, err
		}
		if err := v.kr.Set(Service, dataKeyUser, base64.StdEncoding.EncodeToString(k)); err != nil {
			return nil, domain.Wrap(domain.CodeSecretsUnavailable, "gravar chave de dados", err)
		}
		return k, nil
	}
	if err != nil {
		return nil, domain.Wrap(domain.CodeSecretsUnavailable, "ler chave de dados", err)
	}
	k, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(k) != 32 {
		return nil, domain.NewError(domain.CodeSecretsUnavailable, "chave de dados inválida no chaveiro")
	}
	return k, nil
}

// encrypt: nonce || AES-256-GCM(plain). Exportado para o histórico local (E4).
func (v *Vault) encrypt(plain []byte) ([]byte, error) {
	gcm, err := v.gcm()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plain, []byte(Service)), nil
}

func (v *Vault) decrypt(ct []byte) ([]byte, error) {
	gcm, err := v.gcm()
	if err != nil {
		return nil, err
	}
	if len(ct) < gcm.NonceSize() {
		return nil, fmt.Errorf("arquivo cifrado curto demais")
	}
	plain, err := gcm.Open(nil, ct[:gcm.NonceSize()], ct[gcm.NonceSize():], []byte(Service))
	if err != nil {
		return nil, domain.Wrap(domain.CodeSecretsUnavailable, "não foi possível decifrar (chave de dados diferente?)", err)
	}
	return plain, nil
}

func (v *Vault) gcm() (cipher.AEAD, error) {
	if !v.available {
		return nil, domain.NewError(domain.CodeSecretsUnavailable, "chaveiro do sistema indisponível")
	}
	k, err := v.dataKey()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Seal cifra dados locais (histórico de edições) com a chave de dados.
// Sem chaveiro, recusa: nada sensível é gravado sem cifra (PLAN D8).
func (v *Vault) Seal(plain []byte) ([]byte, error) {
	if !v.available {
		return nil, domain.NewError(domain.CodeSecretsUnavailable, "sem chaveiro do sistema")
	}
	return v.encrypt(plain)
}

// Open decifra o que Seal cifrou.
func (v *Vault) Open(ct []byte) ([]byte, error) { return v.decrypt(ct) }
