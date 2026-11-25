package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"etcdstudio/internal/discovery"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/fsutil"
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

// Vault é o que o serviço precisa do cofre de segredos.
type Vault interface {
	Available() bool
	SetPassword(connID, password string) (bool, error)
	SetSessionPassword(connID, password string)
	Password(connID string) (string, bool, error)
	DeletePassword(connID string) error
	StoreKey(connID string, pem []byte) error
	LoadKey(connID string) ([]byte, error)
	DeleteKey(connID string) error
	DeleteAll(connID string) error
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
	log      *slog.Logger
	now      func() time.Time
}

func NewConnectionService(st ConnectionStore, v Vault, s Sessions, sockets []string, log *slog.Logger) *ConnectionService {
	return &ConnectionService{store: st, vault: v, sessions: s, sockets: sockets, log: log, now: time.Now}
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
	}
	if sec.ImportKeyPath != "" {
		c.TLS.KeyPath, c.TLS.KeyStored = "", true
	}
	if err := c.Validate(); err != nil {
		return SaveResult{}, err
	}
	if sec.ImportKeyPath != "" {
		pem, err := os.ReadFile(sec.ImportKeyPath)
		if err != nil {
			return SaveResult{}, domain.Wrap(domain.CodeConnCertFile, "ler chave privada para importar", err).WithDetail("file", sec.ImportKeyPath)
		}
		if err := s.vault.StoreKey(c.ID, pem); err != nil {
			return SaveResult{}, err
		}
	} else if !c.TLS.KeyStored && prev.TLS.KeyStored {
		if err := s.vault.DeleteKey(c.ID); err != nil {
			return SaveResult{}, domain.Wrap(domain.CodeInternal, "apagar chave importada", err)
		}
	}
	res := SaveResult{}
	switch {
	case sec.ClearPassword:
		if err := s.vault.DeletePassword(c.ID); err != nil {
			return SaveResult{}, err
		}
		c.HasPassword = false
	case sec.Password != nil && *sec.Password != "":
		persisted, err := s.vault.SetPassword(c.ID, *sec.Password)
		if err != nil {
			return SaveResult{}, err
		}
		c.HasPassword, res.PasswordSessionOnly = true, !persisted
	}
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
	if err := s.vault.DeleteAll(id); err != nil {
		return domain.Wrap(domain.CodeSecretsUnavailable, "apagar segredos da conexão", err)
	}
	if err := s.store.Delete(id); err != nil {
		return err
	}
	s.log.Info("conexão excluída", "conn", id)
	return nil
}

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
	if src.HasPassword {
		if p, ok, err := s.vault.Password(src.ID); err == nil && ok {
			if _, err := s.vault.SetPassword(dup.ID, p); err != nil {
				return domain.Connection{}, err
			}
		} else {
			dup.HasPassword = false
		}
	}
	if src.TLS.KeyStored {
		pem, err := s.vault.LoadKey(src.ID)
		if err != nil {
			return domain.Connection{}, err
		}
		if err := s.vault.StoreKey(dup.ID, pem); err != nil {
			return domain.Connection{}, err
		}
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
		pem, err := s.vault.LoadKey(c.ID)
		if err != nil {
			return cred, err
		}
		cred.KeyPEM = pem
	}
	if c.Username == "" {
		return cred, nil
	}
	if sec.Password != nil && *sec.Password != "" {
		cred.Password = *sec.Password
		return cred, nil
	}
	if c.ID != "" && !sec.ClearPassword {
		p, ok, err := s.vault.Password(c.ID)
		if err != nil {
			return cred, err
		}
		if ok {
			cred.Password = p
			return cred, nil
		}
	}
	if connecting {
		return cred, domain.NewError(domain.CodePasswordRequired, "senha necessária").WithDetail("id", c.ID)
	}
	return cred, nil // teste sem senha: o servidor dirá se exige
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

// ConnectRequest: senha digitada agora (opcional) e se deve guardá-la.
type ConnectRequest struct {
	Password *string `json:"password"`
	Remember bool    `json:"remember"`
}

// Connect abre a sessão. Sem senha disponível devolve password_required.
func (s *ConnectionService) Connect(ctx context.Context, id string, req ConnectRequest) (etcd.ClusterInfo, error) {
	c, err := s.store.Get(id)
	if err != nil {
		return etcd.ClusterInfo{}, err
	}
	cred, err := s.credentials(c, SecretsInput{Password: req.Password}, true)
	if err != nil {
		return etcd.ClusterInfo{}, err
	}
	info, err := s.sessions.Connect(ctx, c, cred)
	if err != nil {
		return info, err
	}
	if req.Password != nil && *req.Password != "" {
		if req.Remember {
			if _, err := s.vault.SetPassword(id, *req.Password); err != nil {
				s.log.Warn("guardar senha", "conn", id, "err", err)
			}
			_, _ = s.store.Modify(id, func(c *domain.Connection) { c.HasPassword = true })
		} else {
			s.vault.SetSessionPassword(id, *req.Password)
		}
	}
	_, _ = s.store.Modify(id, func(c *domain.Connection) { c.LastUsedAt = s.now().UnixMilli() })
	return info, nil
}

func (s *ConnectionService) Disconnect(ctx context.Context, id string) { s.sessions.Disconnect(id) }

func (s *ConnectionService) Statuses(ctx context.Context) []etcd.StatusEvent {
	return s.sessions.Statuses()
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
