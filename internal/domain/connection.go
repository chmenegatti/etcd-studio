package domain

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Kind é só um rótulo de origem; a conexão em si é sempre por endpoint.
type Kind string

const (
	KindLocal     Kind = "local"
	KindRemote    Kind = "remote"
	KindContainer Kind = "container"
)

// Environment classifica a conexão. PROD muda o visual e liga somente leitura por padrão.
type Environment string

const (
	EnvNone Environment = ""
	EnvDev  Environment = "dev"
	EnvHml  Environment = "hml"
	EnvQA   Environment = "qa"
	EnvProd Environment = "prod"
)

// TLS guarda caminhos de arquivos do usuário. A chave privada pode, em vez de
// caminho, ser importada para o cofre (KeyStored); nunca fica em texto puro.
type TLS struct {
	Enabled    bool   `json:"enabled"`
	CAPath     string `json:"caPath"`
	CertPath   string `json:"certPath"`
	KeyPath    string `json:"keyPath"`
	KeyStored  bool   `json:"keyStored"`
	ServerName string `json:"serverName"` // sobrescreve o nome validado no certificado
}

// Connection é um perfil de conexão. Segredos (senha, chave importada) não
// ficam aqui: vivem no cofre (internal/secrets).
type Connection struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Kind        Kind        `json:"kind"`
	Environment Environment `json:"environment"`
	Group       string      `json:"group"`
	Favorite    bool        `json:"favorite"`
	ReadOnly    bool        `json:"readOnly"`
	Endpoints   []string    `json:"endpoints"`
	TLS         TLS         `json:"tls"`
	Username    string      `json:"username"`
	// HasPassword indica que há senha no cofre (ou só na sessão, se o
	// chaveiro do sistema não estiver disponível).
	HasPassword         bool   `json:"hasPassword"`
	DialTimeoutSec      int    `json:"dialTimeoutSec"`
	RequestTimeoutSec   int    `json:"requestTimeoutSec"`
	KeepAliveTimeSec    int    `json:"keepAliveTimeSec"`
	KeepAliveTimeoutSec int    `json:"keepAliveTimeoutSec"`
	Separator           string `json:"separator"`
	Order               int    `json:"order"`
	CreatedAt           int64  `json:"createdAt"`  // unix ms
	LastUsedAt          int64  `json:"lastUsedAt"` // unix ms; 0 = nunca
}

// Padrões de uma conexão nova.
const (
	DefaultDialTimeoutSec      = 5
	DefaultRequestTimeoutSec   = 10
	DefaultKeepAliveTimeSec    = 30
	DefaultKeepAliveTimeoutSec = 10
	DefaultSeparator           = "/"
)

// Normalize aplica padrões e limpa espaços. Não valida.
func (c Connection) Normalize() Connection {
	c.Name = strings.TrimSpace(c.Name)
	c.Group = strings.TrimSpace(c.Group)
	c.Username = strings.TrimSpace(c.Username)
	eps := make([]string, 0, len(c.Endpoints))
	for _, e := range c.Endpoints {
		if e = strings.TrimSpace(e); e != "" {
			eps = append(eps, e)
		}
	}
	c.Endpoints = eps
	if c.Kind == "" {
		c.Kind = KindRemote
	}
	if c.DialTimeoutSec <= 0 {
		c.DialTimeoutSec = DefaultDialTimeoutSec
	}
	if c.RequestTimeoutSec <= 0 {
		c.RequestTimeoutSec = DefaultRequestTimeoutSec
	}
	if c.KeepAliveTimeSec <= 0 {
		c.KeepAliveTimeSec = DefaultKeepAliveTimeSec
	}
	if c.KeepAliveTimeoutSec <= 0 {
		c.KeepAliveTimeoutSec = DefaultKeepAliveTimeoutSec
	}
	if c.Separator == "" {
		c.Separator = DefaultSeparator
	}
	if !c.TLS.Enabled {
		c.TLS = TLS{}
	}
	return c
}

// Validate confere os campos obrigatórios e o formato dos endpoints.
func (c Connection) Validate() error {
	invalid := func(field, msg string) error {
		return NewError(CodeInvalidArgument, msg).WithDetail("field", field)
	}
	if c.Name == "" {
		return invalid("name", "nome obrigatório")
	}
	if len(c.Name) > 120 {
		return invalid("name", "nome longo demais")
	}
	switch c.Environment {
	case EnvNone, EnvDev, EnvHml, EnvQA, EnvProd:
	default:
		return invalid("environment", "ambiente inválido")
	}
	switch c.Kind {
	case KindLocal, KindRemote, KindContainer:
	default:
		return invalid("kind", "tipo inválido")
	}
	if len(c.Endpoints) == 0 {
		return invalid("endpoints", "informe ao menos um endpoint")
	}
	for _, e := range c.Endpoints {
		if _, err := NormalizeEndpoint(e, c.TLS.Enabled); err != nil {
			return invalid("endpoints", err.Error())
		}
	}
	if c.TLS.Enabled && (c.TLS.CertPath == "") != (c.TLS.KeyPath == "" && !c.TLS.KeyStored) {
		return invalid("tls", "certificado e chave do cliente vão juntos")
	}
	if c.DialTimeoutSec > 300 || c.RequestTimeoutSec > 3600 {
		return invalid("timeout", "timeout fora do limite")
	}
	if len(c.Separator) != 1 {
		return invalid("separator", "separador deve ter 1 caractere")
	}
	return nil
}

// NormalizeEndpoint aceita "host:porta", "host" (porta 2379) ou URL com
// esquema, e devolve a URL com o esquema coerente com o TLS. Um esquema
// explícito que contradiz o TLS é erro (evita achar que há TLS sem haver).
func NormalizeEndpoint(raw string, tlsEnabled bool) (string, error) {
	raw = strings.TrimSpace(raw)
	scheme := "http"
	if tlsEnabled {
		scheme = "https"
	}
	hostport := raw
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return "", fmt.Errorf("endpoint inválido: %q", raw)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return "", fmt.Errorf("esquema não suportado em %q (use http ou https)", raw)
		}
		if u.Scheme != scheme {
			return "", fmt.Errorf("%q usa %s, mas o TLS está %s", raw, u.Scheme, map[bool]string{true: "ligado", false: "desligado"}[tlsEnabled])
		}
		if u.User != nil {
			return "", fmt.Errorf("não coloque usuário/senha no endpoint; use os campos de autenticação")
		}
		if u.Path != "" && u.Path != "/" {
			return "", fmt.Errorf("endpoint não deve ter caminho: %q", raw)
		}
		if u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
			return "", fmt.Errorf("endpoint não deve ter parâmetros: %q", raw)
		}
		hostport = u.Host
	}
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = hostport, "2379"
		if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
			return "", fmt.Errorf("endpoint inválido: %q", raw)
		}
		host = strings.Trim(host, "[]")
	}
	if !validHost(host) {
		return "", fmt.Errorf("endpoint inválido: %q", raw)
	}
	if p, err := parsePort(port); err != nil || p == 0 {
		return "", fmt.Errorf("porta inválida em %q", raw)
	}
	return scheme + "://" + net.JoinHostPort(host, port), nil
}

// validHost aceita IP (v4/v6) ou nome DNS (letras, dígitos, '-', '_', '.').
func validHost(h string) bool {
	if net.ParseIP(h) != nil {
		return true
	}
	if h == "" || len(h) > 253 || h[0] == '.' || h[0] == '-' || h[len(h)-1] == '-' {
		return false
	}
	for _, r := range h {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_'
		if !ok {
			return false
		}
	}
	return !strings.Contains(h, "..")
}

func parsePort(s string) (int, error) {
	n := 0
	if s == "" || len(s) > 5 {
		return 0, fmt.Errorf("porta")
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("porta")
		}
		n = n*10 + int(r-'0')
	}
	if n > 65535 {
		return 0, fmt.Errorf("porta")
	}
	return n, nil
}
