// Package etcd é a infraestrutura de acesso aos clusters: montagem do
// cliente (TLS, auth, keepalive), diagnóstico de conexão, informações do
// cluster, guarda de somente leitura e gerenciamento de sessões.
package etcd

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"os"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"go.uber.org/zap"
	"google.golang.org/grpc"

	"etcdstudio/internal/domain"
)

// DialFunc abre a conexão TCP com um endereço "host:porta". O padrão é a
// rede local; o túnel SSH (E2) fornece outro.
type DialFunc func(ctx context.Context, addr string) (net.Conn, error)

// Credentials são os segredos resolvidos para uma conexão (nunca persistidos aqui).
type Credentials struct {
	Password string
	KeyPEM   []byte // chave privada importada (quando TLS.KeyStored)

	SSHPassword   string
	SSHPassphrase string
	SSHKeyPEM     []byte // chave SSH (do arquivo ou do cofre)
}

// Endpoints devolve os endpoints normalizados (com esquema).
func Endpoints(c domain.Connection) ([]string, error) {
	out := make([]string, 0, len(c.Endpoints))
	for _, e := range c.Endpoints {
		n, err := domain.NormalizeEndpoint(e, c.TLS.Enabled)
		if err != nil {
			return nil, domain.Wrap(domain.CodeInvalidArgument, "endpoint inválido", err).WithDetail("endpoint", e)
		}
		out = append(out, n)
	}
	return out, nil
}

// TLSConfig monta a configuração TLS. Validação de certificado sempre ligada.
func TLSConfig(c domain.Connection, cred Credentials) (*tls.Config, error) {
	if !c.TLS.Enabled {
		return nil, nil
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: c.TLS.ServerName}
	if c.TLS.CAPath != "" {
		pem, err := os.ReadFile(c.TLS.CAPath)
		if err != nil {
			return nil, domain.Wrap(domain.CodeConnCertFile, "ler CA", err).WithDetail("file", c.TLS.CAPath)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, domain.NewError(domain.CodeConnCertFile, "CA sem certificado PEM válido").WithDetail("file", c.TLS.CAPath)
		}
		cfg.RootCAs = pool
	}
	if c.TLS.CertPath != "" {
		certPEM, err := os.ReadFile(c.TLS.CertPath)
		if err != nil {
			return nil, domain.Wrap(domain.CodeConnCertFile, "ler certificado do cliente", err).WithDetail("file", c.TLS.CertPath)
		}
		keyPEM := cred.KeyPEM
		if !c.TLS.KeyStored {
			keyPEM, err = os.ReadFile(c.TLS.KeyPath)
			if err != nil {
				return nil, domain.Wrap(domain.CodeConnCertFile, "ler chave privada", err).WithDetail("file", c.TLS.KeyPath)
			}
		}
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return nil, domain.Wrap(domain.CodeConnCertFile, "certificado e chave do cliente não combinam", err)
		}
		cfg.Certificates = []tls.Certificate{pair}
	}
	return cfg, nil
}

// ClientConfig monta a configuração do clientv3.
func ClientConfig(c domain.Connection, cred Credentials, dial DialFunc) (clientv3.Config, error) {
	eps, err := Endpoints(c)
	if err != nil {
		return clientv3.Config{}, err
	}
	tlsCfg, err := TLSConfig(c, cred)
	if err != nil {
		return clientv3.Config{}, err
	}
	cfg := clientv3.Config{
		Endpoints:            eps,
		TLS:                  tlsCfg,
		DialTimeout:          time.Duration(c.DialTimeoutSec) * time.Second,
		DialKeepAliveTime:    time.Duration(c.KeepAliveTimeSec) * time.Second,
		DialKeepAliveTimeout: time.Duration(c.KeepAliveTimeoutSec) * time.Second,
		Username:             c.Username,
		Password:             cred.Password,
		Logger:               zap.NewNop(),
		RejectOldCluster:     false,
		// O padrão do cliente (2 MiB) impediria salvar um valor do tamanho
		// que o editor carrega; o limite que vale é o do servidor
		// (--max-request-bytes), que devolve um erro claro.
		MaxCallSendMsgSize: 8 << 20,
	}
	if dial != nil {
		cfg.DialOptions = append(cfg.DialOptions, grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			return dial(ctx, addr)
		}))
	}
	return cfg, nil
}
