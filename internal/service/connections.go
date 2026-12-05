package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"etcdstudio/internal/discovery"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/fsutil"
	"etcdstudio/internal/secrets"
	"etcdstudio/internal/sshtunnel"
	"etcdstudio/internal/store"
)

// EventConnectionStatus leva etcd.StatusEvent ao frontend.
const EventConnectionStatus = "connection:status"

// ConnectionStore é o que o serviço precisa do armazenamento de conexões.
type ConnectionStore interface {
	List() ([]domain.Connection, []string, error)
	Get(id string) (domain.Connection, error)
	Upsert(domain.Connection) error
	Delete(id string) error
	Modify(id string, fn func(*domain.Connection)) (domain.Connection, error)
	Reorder(ids []string) error
	SetGroups([]string) error
	RenameGroup(from, to string) error
}

// Vault é o que o serviço precisa do cofre de segredos. name: um dos
// secrets.Secret* (senhas) ou secrets.Key* (chaves privadas importadas).
type Vault interface {
	Available() bool
	SetSecret(connID, name, value string) (bool, error)
	SetSessionSecret(connID, name, value string)
	Secret(connID, name string) (string, bool, error)
	DeleteSecret(connID, name string) error
	StoreKeyAs(connID, name string, pem []byte) error
	LoadKeyAs(connID, name string) ([]byte, error)
	DeleteKeyAs(connID, name string) error
	DeleteAll(connID string) error
}

// HostKeyTrust grava chaves de host SSH confirmadas pelo usuário.
type HostKeyTrust interface {
	Trust(hostname, keyB64 string) error
}

// Sessions é o que o serviço precisa do gerenciador de conexões abertas.
type Sessions interface {
	Test(ctx context.Context, c domain.Connection, cred etcd.Credentials) (etcd.ClusterInfo, error)
	Connect(ctx context.Context, c domain.Connection, cred etcd.Credentials) (etcd.ClusterInfo, error)
	Disconnect(id string)
	Statuses() []etcd.StatusEvent
}

// ConnectionService gerencia perfis de conexão, segredos e sessões.
type ConnectionService struct {
	store    ConnectionStore
	vault    Vault
	sessions Sessions
	sockets  []string
	hostKeys HostKeyTrust
	sshCfg   string // caminho do ~/.ssh/config
	onDelete []func(connID string)
	// shared: a conexão (mesmo ID) também está em outro workspace — excluir
	// aqui não apaga os segredos, que são por ID (E16)
	shared func(connID string) bool
	log    *slog.Logger
	now    func() time.Time
}

func NewConnectionService(st ConnectionStore, v Vault, s Sessions, sockets []string, log *slog.Logger) *ConnectionService {
	return &ConnectionService{store: st, vault: v, sessions: s, sockets: sockets, log: log, now: time.Now}
}

// ConfigureOnDelete registra limpezas a fazer quando uma conexão é excluída
// (marcações locais, watchers). Função de pacote: não vira binding.
func ConfigureOnDelete(s *ConnectionService, fns ...func(connID string)) {
	s.onDelete = append(s.onDelete, fns...)
}

// ConfigureSSH liga confiança de chaves de host e o ~/.ssh/config. É função
// de pacote, não método: todo método exportado do serviço vira binding do
// frontend, e isto só pode ser chamado no wiring do app.
func ConfigureSSH(s *ConnectionService, h HostKeyTrust, sshConfigPath string) {
	s.hostKeys, s.sshCfg = h, sshConfigPath
}

// ConnectionList é o estado completo para a barra lateral.
type ConnectionList struct {
	Connections      []domain.Connection `json:"connections"`
	Groups           []string            `json:"groups"`
	Statuses         []etcd.StatusEvent  `json:"statuses"`
	SecretsAvailable bool                `json:"secretsAvailable"`
}

func (s *ConnectionService) List(ctx context.Context) (ConnectionList, error) {
	conns, groups, err := s.store.List()
	if err != nil {
		return ConnectionList{}, domain.Wrap(domain.CodeInternal, "listar conexões", err)
	}
	return ConnectionList{Connections: conns, Groups: groups, Statuses: s.sessions.Statuses(), SecretsAvailable: s.vault.Available()}, nil
}

// SecretsInput acompanha Save e Test. Password nil = manter a senha guardada.
type SecretsInput struct {
	Password      *string `json:"password"`
	ClearPassword bool    `json:"clearPassword"`
	// ImportKeyPath, se preenchido, lê a chave privada desse arquivo e a guarda
	// cifrada no cofre (o arquivo original pode ser apagado depois).
	ImportKeyPath string `json:"importKeyPath"`

	// Túnel SSH: mesmas regras (nil = manter o que está guardado).
	SSHPassword        *string `json:"sshPassword"`
	ClearSSHPassword   bool    `json:"clearSshPassword"`
	SSHPassphrase      *string `json:"sshPassphrase"`
	ClearSSHPassphrase bool    `json:"clearSshPassphrase"`
	ImportSSHKeyPath   string  `json:"importSshKeyPath"`
}

// SaveResult informa se a senha ficou só na sessão (sem chaveiro).
type SaveResult struct {
	Connection          domain.Connection `json:"connection"`
	PasswordSessionOnly bool              `json:"passwordSessionOnly"`
}

// Save cria (ID vazio) ou atualiza uma conexão.
func (s *ConnectionService) Save(ctx context.Context, c domain.Connection, sec SecretsInput) (SaveResult, error) {
	c = c.Normalize()
	isNew := c.ID == ""
	var prev domain.Connection
	// Flags de segredo guardado refletem o cofre, nunca o que veio do frontend.
	c.HasPassword, c.SSH.HasPassword, c.SSH.HasPassphrase = false, false, false
	c.TLS.KeyStored, c.SSH.KeyStored = false, false
	if isNew {
		c.ID = newID()
		c.CreatedAt = s.now().UnixMilli()
	} else {
		p, err := s.store.Get(c.ID)
		if err != nil {
			return SaveResult{}, err
		}
		prev = p
		c.CreatedAt, c.LastUsedAt, c.Order, c.HasPassword = p.CreatedAt, p.LastUsedAt, p.Order, p.HasPassword
		if c.TLS.Enabled && p.TLS.KeyStored && sec.ImportKeyPath == "" && c.TLS.KeyPath == "" {
			c.TLS.KeyStored = true // mantém a chave já importada
		}
		// Segredos SSH guardados continuam valendo se o método não mudou.
		c.SSH.HasPassword = p.SSH.HasPassword && c.SSH.Enabled && c.SSH.Auth == domain.SSHAuthPassword
		c.SSH.HasPassphrase = p.SSH.HasPassphrase && c.SSH.Enabled && c.SSH.Auth == domain.SSHAuthKey
		if c.SSH.Enabled && c.SSH.Auth == domain.SSHAuthKey && p.SSH.KeyStored && sec.ImportSSHKeyPath == "" && c.SSH.KeyPath == "" {
			c.SSH.KeyStored = true
		}
	}
	if sec.ImportKeyPath != "" {
		c.TLS.KeyPath, c.TLS.KeyStored = "", true
	}
	if sec.ImportSSHKeyPath != "" && c.SSH.Enabled && c.SSH.Auth == domain.SSHAuthKey {
		c.SSH.KeyPath, c.SSH.KeyStored = "", true
	}
	if err := c.Validate(); err != nil {
		return SaveResult{}, err
	}
	if sec.ImportKeyPath != "" {
		pem, err := os.ReadFile(sec.ImportKeyPath)
		if err != nil {
			return SaveResult{}, domain.Wrap(domain.CodeConnCertFile, "ler chave privada para importar", err).WithDetail("file", sec.ImportKeyPath)
		}
		if err := s.vault.StoreKeyAs(c.ID, secrets.KeyTLS, pem); err != nil {
			return SaveResult{}, err
		}
	} else if !c.TLS.KeyStored && prev.TLS.KeyStored {
		if err := s.vault.DeleteKeyAs(c.ID, secrets.KeyTLS); err != nil {
			return SaveResult{}, domain.Wrap(domain.CodeInternal, "apagar chave importada", err)
		}
	}
	if c.SSH.KeyStored && sec.ImportSSHKeyPath != "" {
		pem, err := os.ReadFile(sec.ImportSSHKeyPath)
		if err != nil {
			return SaveResult{}, domain.Wrap(domain.CodeSSHKey, "ler chave SSH para importar", err).WithDetail("file", sec.ImportSSHKeyPath)
		}
		if err := s.vault.StoreKeyAs(c.ID, secrets.KeySSH, pem); err != nil {
			return SaveResult{}, err
		}
	} else if !c.SSH.KeyStored && prev.SSH.KeyStored {
		if err := s.vault.DeleteKeyAs(c.ID, secrets.KeySSH); err != nil {
			return SaveResult{}, domain.Wrap(domain.CodeInternal, "apagar chave SSH importada", err)
		}
	}
	res := SaveResult{}
	sessionOnly := false
	apply := func(name string, value *string, clear bool, had, allowed bool) (bool, error) {
		switch {
		case clear || !allowed:
			if had || clear {
				if err := s.vault.DeleteSecret(c.ID, name); err != nil {
					return had, err
				}
			}
			return false, nil
		case value != nil && *value != "":
			persisted, err := s.vault.SetSecret(c.ID, name, *value)
			if err != nil {
				return had, err
			}
			sessionOnly = sessionOnly || !persisted
			return true, nil
		}
		return had, nil
	}
	var err error
	if c.HasPassword, err = apply(secrets.SecretPassword, sec.Password, sec.ClearPassword, c.HasPassword, true); err != nil {
		return SaveResult{}, err
	}
	if c.SSH.HasPassword, err = apply(secrets.SecretSSHPassword, sec.SSHPassword, sec.ClearSSHPassword, prev.SSH.HasPassword,
		c.SSH.Enabled && c.SSH.Auth == domain.SSHAuthPassword); err != nil {
		return SaveResult{}, err
	}
	if c.SSH.HasPassphrase, err = apply(secrets.SecretSSHPassphrase, sec.SSHPassphrase, sec.ClearSSHPassphrase, prev.SSH.HasPassphrase,
		c.SSH.Enabled && c.SSH.Auth == domain.SSHAuthKey); err != nil {
		return SaveResult{}, err
	}
	res.PasswordSessionOnly = sessionOnly
	if err := s.store.Upsert(c); err != nil {
		return SaveResult{}, domain.Wrap(domain.CodeInternal, "gravar conexão", err)
	}
	if !isNew {
		s.sessions.Disconnect(c.ID) // configuração mudou: a sessão antiga não vale mais
	}
	saved, err := s.store.Get(c.ID)
	if err != nil {
		return SaveResult{}, err
	}
	res.Connection = saved
	s.log.Info("conexão salva", "conn", c.ID, "new", isNew, "env", c.Environment, "readOnly", c.ReadOnly)
	return res, nil
}

// Delete fecha a sessão, apaga segredos e remove a conexão.
func (s *ConnectionService) Delete(ctx context.Context, id string) error {
	s.sessions.Disconnect(id)
	if s.shared == nil || !s.shared(id) {
		if err := s.vault.DeleteAll(id); err != nil {
			return domain.Wrap(domain.CodeSecretsUnavailable, "apagar segredos da conexão", err)
		}
	}
	if err := s.store.Delete(id); err != nil {
		return err
	}
	for _, fn := range s.onDelete {
		fn(id)
	}
	s.log.Info("conexão excluída", "conn", id)
	return nil
}

// ConfigureSharedConnections diz como saber se uma conexão também está em
// outro workspace (função, e não método: métodos do serviço viram bindings).
func ConfigureSharedConnections(s *ConnectionService, fn func(connID string) bool) { s.shared = fn }

// Duplicate copia a conexão (inclusive segredos) com outro nome.
func (s *ConnectionService) Duplicate(ctx context.Context, id, name string) (domain.Connection, error) {
	src, err := s.store.Get(id)
	if err != nil {
		return domain.Connection{}, err
	}
	dup := src
	dup.ID, dup.Name, dup.CreatedAt, dup.LastUsedAt, dup.Favorite = newID(), strings.TrimSpace(name), s.now().UnixMilli(), 0, false
	if err := dup.Validate(); err != nil {
		return domain.Connection{}, err
	}
	copySecret := func(name string, has *bool) error {
		if !*has {
			return nil
		}
		p, ok, err := s.vault.Secret(src.ID, name)
		if err != nil || !ok {
			*has = false
			return nil
		}
		_, err = s.vault.SetSecret(dup.ID, name, p)
		return err
	}
	copyKey := func(name string, stored bool) error {
		if !stored {
			return nil
		}
		pem, err := s.vault.LoadKeyAs(src.ID, name)
		if err != nil {
			return err
		}
		return s.vault.StoreKeyAs(dup.ID, name, pem)
	}
	if err := errors.Join(
		copySecret(secrets.SecretPassword, &dup.HasPassword),
		copySecret(secrets.SecretSSHPassword, &dup.SSH.HasPassword),
		copySecret(secrets.SecretSSHPassphrase, &dup.SSH.HasPassphrase),
		copyKey(secrets.KeyTLS, src.TLS.KeyStored),
		copyKey(secrets.KeySSH, src.SSH.KeyStored),
	); err != nil {
		_ = s.vault.DeleteAll(dup.ID)
		return domain.Connection{}, err
	}
	if err := s.store.Upsert(dup); err != nil {
		return domain.Connection{}, domain.Wrap(domain.CodeInternal, "gravar conexão", err)
	}
	return s.store.Get(dup.ID)
}

func (s *ConnectionService) SetFavorite(ctx context.Context, id string, fav bool) (domain.Connection, error) {
	return s.store.Modify(id, func(c *domain.Connection) { c.Favorite = fav })
}

func (s *ConnectionService) MoveToGroup(ctx context.Context, id, group string) (domain.Connection, error) {
	return s.store.Modify(id, func(c *domain.Connection) { c.Group = strings.TrimSpace(group) })
}

func (s *ConnectionService) Reorder(ctx context.Context, ids []string) error {
	return s.store.Reorder(ids)
}

func (s *ConnectionService) SetGroups(ctx context.Context, groups []string) error {
	clean := make([]string, 0, len(groups))
	for _, g := range groups {
		clean = append(clean, strings.TrimSpace(g))
	}
	return s.store.SetGroups(clean)
}

func (s *ConnectionService) RenameGroup(ctx context.Context, from, to string) error {
	to = strings.TrimSpace(to)
	if to == "" {
		return domain.NewError(domain.CodeInvalidArgument, "nome do grupo obrigatório").WithDetail("field", "group")
	}
	return s.store.RenameGroup(from, to)
}

// credentials resolve senha e chave importada para a conexão.
func (s *ConnectionService) credentials(c domain.Connection, sec SecretsInput, connecting bool) (etcd.Credentials, error) {
	var cred etcd.Credentials
	if sec.ImportKeyPath != "" {
		pem, err := os.ReadFile(sec.ImportKeyPath)
		if err != nil {
			return cred, domain.Wrap(domain.CodeConnCertFile, "ler chave privada", err).WithDetail("file", sec.ImportKeyPath)
		}
		cred.KeyPEM = pem
	} else if c.TLS.KeyStored && c.ID != "" {
		pem, err := s.vault.LoadKeyAs(c.ID, secrets.KeyTLS)
		if err != nil {
			return cred, err
		}
		cred.KeyPEM = pem
	}
	if err := s.sshCredentials(c, sec, connecting, &cred); err != nil {
		return cred, err
	}
	if c.Username == "" {
		return cred, nil
	}
	if sec.Password != nil && *sec.Password != "" {
		cred.Password = *sec.Password
		return cred, nil
	}
	if c.ID != "" && !sec.ClearPassword {
		p, ok, err := s.vault.Secret(c.ID, secrets.SecretPassword)
		if err != nil {
			return cred, err
		}
		if ok {
			cred.Password = p
			return cred, nil
		}
	}
	if connecting {
		return cred, domain.NewError(domain.CodePasswordRequired, "senha necessária").WithDetail("id", c.ID).WithDetail("kind", "etcd")
	}
	return cred, nil // teste sem senha: o servidor dirá se exige
}

// sshCredentials resolve senha, chave e passphrase do túnel.
func (s *ConnectionService) sshCredentials(c domain.Connection, sec SecretsInput, connecting bool, cred *etcd.Credentials) error {
	if !c.SSH.Enabled {
		return nil
	}
	stored := func(name string, clear bool) (string, error) {
		if c.ID == "" || clear {
			return "", nil
		}
		v, _, err := s.vault.Secret(c.ID, name)
		return v, err
	}
	switch c.SSH.Auth {
	case domain.SSHAuthPassword:
		if sec.SSHPassword != nil && *sec.SSHPassword != "" {
			cred.SSHPassword = *sec.SSHPassword
			return nil
		}
		p, err := stored(secrets.SecretSSHPassword, sec.ClearSSHPassword)
		if err != nil {
			return err
		}
		if p == "" && connecting {
			return domain.NewError(domain.CodePasswordRequired, "senha SSH necessária").WithDetail("id", c.ID).WithDetail("kind", "ssh")
		}
		cred.SSHPassword = p
	case domain.SSHAuthKey:
		switch {
		case sec.ImportSSHKeyPath != "":
			pem, err := os.ReadFile(sec.ImportSSHKeyPath)
			if err != nil {
				return domain.Wrap(domain.CodeSSHKey, "ler chave SSH", err).WithDetail("file", sec.ImportSSHKeyPath)
			}
			cred.SSHKeyPEM = pem
		case c.SSH.KeyStored && c.ID != "":
			pem, err := s.vault.LoadKeyAs(c.ID, secrets.KeySSH)
			if err != nil {
				return err
			}
			cred.SSHKeyPEM = pem
		default:
			pem, err := os.ReadFile(expandHome(c.SSH.KeyPath))
			if err != nil {
				return domain.Wrap(domain.CodeSSHKey, "ler chave SSH", err).WithDetail("file", c.SSH.KeyPath)
			}
			cred.SSHKeyPEM = pem
		}
		if sec.SSHPassphrase != nil && *sec.SSHPassphrase != "" {
			cred.SSHPassphrase = *sec.SSHPassphrase
		} else {
			p, err := stored(secrets.SecretSSHPassphrase, sec.ClearSSHPassphrase)
			if err != nil {
				return err
			}
			cred.SSHPassphrase = p // vazio + chave cifrada → ssh_passphrase_required no túnel
		}
	}
	return nil
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// Test experimenta a configuração (salva ou não) sem abrir sessão.
func (s *ConnectionService) Test(ctx context.Context, c domain.Connection, sec SecretsInput) (etcd.ClusterInfo, error) {
	c = c.Normalize()
	if sec.ImportKeyPath != "" {
		c.TLS.KeyPath, c.TLS.KeyStored = "", true
	} else if c.ID != "" && c.TLS.Enabled && c.TLS.KeyPath == "" {
		if prev, err := s.store.Get(c.ID); err == nil && prev.TLS.KeyStored {
			c.TLS.KeyStored = true
		}
	}
	if sec.ImportSSHKeyPath != "" {
		c.SSH.KeyPath, c.SSH.KeyStored = "", true
	} else if c.ID != "" && c.SSH.Enabled && c.SSH.Auth == domain.SSHAuthKey && c.SSH.KeyPath == "" {
		if prev, err := s.store.Get(c.ID); err == nil && prev.SSH.KeyStored {
			c.SSH.KeyStored = true
		}
	}
	if c.Name == "" {
		c.Name = "teste"
	}
	if err := c.Validate(); err != nil {
		return etcd.ClusterInfo{}, err
	}
	cred, err := s.credentials(c, sec, false)
	if err != nil {
		return etcd.ClusterInfo{}, err
	}
	return s.sessions.Test(ctx, c, cred)
}

// ConnectRequest: segredos digitados agora (opcionais) e se devem ser guardados.
type ConnectRequest struct {
	Password      *string `json:"password"`
	SSHPassword   *string `json:"sshPassword"`
	SSHPassphrase *string `json:"sshPassphrase"`
	Remember      bool    `json:"remember"`
}

// Connect abre a sessão. Sem senha disponível devolve password_required.
func (s *ConnectionService) Connect(ctx context.Context, id string, req ConnectRequest) (etcd.ClusterInfo, error) {
	c, err := s.store.Get(id)
	if err != nil {
		return etcd.ClusterInfo{}, err
	}
	cred, err := s.credentials(c, SecretsInput{Password: req.Password, SSHPassword: req.SSHPassword, SSHPassphrase: req.SSHPassphrase}, true)
	if err != nil {
		return etcd.ClusterInfo{}, err
	}
	info, err := s.sessions.Connect(ctx, c, cred)
	if err != nil {
		return info, err
	}
	// Só depois de conectar: segredo errado nunca é guardado.
	keep := func(name string, v *string, mark func(*domain.Connection)) {
		if v == nil || *v == "" {
			return
		}
		if !req.Remember {
			s.vault.SetSessionSecret(id, name, *v)
			return
		}
		if persisted, err := s.vault.SetSecret(id, name, *v); err != nil {
			s.log.Warn("guardar segredo", "conn", id, "name", name, "err", err)
		} else if persisted {
			_, _ = s.store.Modify(id, mark)
		}
	}
	keep(secrets.SecretPassword, req.Password, func(c *domain.Connection) { c.HasPassword = true })
	keep(secrets.SecretSSHPassword, req.SSHPassword, func(c *domain.Connection) { c.SSH.HasPassword = true })
	keep(secrets.SecretSSHPassphrase, req.SSHPassphrase, func(c *domain.Connection) { c.SSH.HasPassphrase = true })
	_, _ = s.store.Modify(id, func(c *domain.Connection) { c.LastUsedAt = s.now().UnixMilli() })
	return info, nil
}

func (s *ConnectionService) Disconnect(ctx context.Context, id string) { s.sessions.Disconnect(id) }

func (s *ConnectionService) Statuses(ctx context.Context) []etcd.StatusEvent {
	return s.sessions.Statuses()
}

// TrustHostKey grava a chave de um servidor SSH depois que o usuário confere
// a impressão digital (dados do erro ssh_host_unknown).
func (s *ConnectionService) TrustHostKey(ctx context.Context, host, key string) error {
	if s.hostKeys == nil {
		return domain.NewError(domain.CodeInternal, "verificação de host SSH não configurada")
	}
	if err := s.hostKeys.Trust(host, key); err != nil {
		return err
	}
	s.log.Info("chave de host SSH confiada", "host", host)
	return nil
}

// SSHConfigHosts lista hosts do ~/.ssh/config para preencher o formulário.
func (s *ConnectionService) SSHConfigHosts(ctx context.Context) ([]sshtunnel.HostEntry, error) {
	if s.sshCfg == "" {
		return nil, nil
	}
	list, err := sshtunnel.ReadConfig(s.sshCfg)
	if err != nil {
		return nil, domain.Wrap(domain.CodeInternal, "ler ~/.ssh/config", err)
	}
	return list, nil
}

// DiscoverContainers lista contêineres etcd locais (Docker/Podman).
func (s *ConnectionService) DiscoverContainers(ctx context.Context) ([]discovery.Container, error) {
	return discovery.Find(ctx, s.sockets)
}

// ExportProfiles grava as conexões escolhidas (sem segredos) em path.
func (s *ConnectionService) ExportProfiles(ctx context.Context, ids []string, path string) (int, error) {
	conns, _, err := s.store.List()
	if err != nil {
		return 0, err
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var sel []domain.Connection
	for _, c := range conns {
		if len(ids) == 0 || want[c.ID] {
			sel = append(sel, c)
		}
	}
	b, err := store.ExportProfiles(sel)
	if err != nil {
		return 0, err
	}
	if err := fsutil.WriteFileAtomic(path, b, 0o600); err != nil {
		return 0, domain.Wrap(domain.CodeInternal, "gravar arquivo de perfis", err).WithDetail("file", path)
	}
	return len(sel), nil
}

// ImportProfiles lê um arquivo de perfis e cria conexões novas (nomes
// repetidos ganham sufixo). Senhas não vêm no arquivo.
func (s *ConnectionService) ImportProfiles(ctx context.Context, path string) ([]domain.Connection, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, domain.Wrap(domain.CodeNotFound, "ler arquivo de perfis", err).WithDetail("file", path)
	}
	in, err := store.ParseProfiles(b)
	if err != nil {
		return nil, err
	}
	existing, _, err := s.store.List()
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, c := range existing {
		names[c.Name] = true
	}
	var out []domain.Connection
	for _, c := range in {
		c.ID, c.CreatedAt, c.LastUsedAt = newID(), s.now().UnixMilli(), 0
		base := c.Name
		for n := 2; names[c.Name]; n++ {
			c.Name = fmt.Sprintf("%s (%d)", base, n)
		}
		names[c.Name] = true
		if err := s.store.Upsert(c); err != nil {
			return out, domain.Wrap(domain.CodeInternal, "gravar conexão importada", err)
		}
		out = append(out, c)
	}
	s.log.Info("perfis importados", "count", len(out))
	return out, nil
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
