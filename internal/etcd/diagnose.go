package etcd

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/url"
	"strings"
	"syscall"
	"time"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"etcdstudio/internal/domain"
)

// DefaultDial disca pela rede local.
func DefaultDial(timeout time.Duration) DialFunc {
	d := &net.Dialer{Timeout: timeout}
	return func(ctx context.Context, addr string) (net.Conn, error) {
		return d.DialContext(ctx, "tcp", addr)
	}
}

// probeTransport testa TCP e, com TLS, o handshake. O gRPC esconde a causa
// real atrás de "context deadline exceeded"; testar antes dá diagnóstico
// preciso (DNS, recusa, certificado).
func probeTransport(ctx context.Context, endpoint string, tlsCfg *tls.Config, dial DialFunc) error {
	u, err := url.Parse(endpoint)
	if err != nil {
		return domain.Wrap(domain.CodeInvalidArgument, "endpoint inválido", err)
	}
	conn, err := dial(ctx, u.Host)
	if err != nil {
		return classify(err)
	}
	defer func() { _ = conn.Close() }()
	if tlsCfg == nil {
		return nil
	}
	cfg := tlsCfg.Clone()
	if cfg.ServerName == "" {
		cfg.ServerName = u.Hostname()
	}
	cfg.NextProtos = []string{"h2"}
	tc := tls.Client(conn, cfg)
	if dl, ok := ctx.Deadline(); ok {
		_ = tc.SetDeadline(dl)
	}
	if err := tc.HandshakeContext(ctx); err != nil {
		return domain.Wrap(domain.CodeConnTLS, "handshake TLS falhou", err)
	}
	return nil
}

// Classify traduz erros de rede, TLS, gRPC e etcd para códigos de domínio.
func Classify(err error) error { return classify(err) }

func classify(err error) error {
	if err == nil {
		return nil
	}
	var de *domain.Error
	if errors.As(err, &de) {
		return err
	}
	var dnsErr *net.DNSError
	var certInvalid x509.CertificateInvalidError
	var unknownAuth x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var recordErr tls.RecordHeaderError
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, context.Canceled):
		return domain.Wrap(domain.CodeCanceled, "cancelado", err)
	case errors.Is(err, rpctypes.ErrPermissionDenied) || strings.Contains(msg, "permission denied"):
		return domain.Wrap(domain.CodePermissionDenied, "sem permissão para esta operação no etcd", err)
	case errors.Is(err, rpctypes.ErrCompacted) || errors.Is(err, rpctypes.ErrGRPCCompacted) || strings.Contains(msg, "required revision has been compacted"):
		return domain.Wrap(domain.CodeCompacted, "a revisão da leitura foi compactada no meio; refaça a operação", err)
	case errors.Is(err, rpctypes.ErrRequestTooLarge) || strings.Contains(msg, "request is too large") || strings.Contains(msg, "larger than max"):
		return domain.Wrap(domain.CodeValueTooLarge, "valor maior que o limite do servidor (--max-request-bytes)", err)
	case errors.As(err, &dnsErr) || strings.Contains(msg, "no such host"):
		return domain.Wrap(domain.CodeConnDNS, "nome do servidor não encontrado", err)
	case isRefused(err, msg):
		return domain.Wrap(domain.CodeConnRefused, "conexão recusada", err)
	case errors.As(err, &certInvalid) || errors.As(err, &unknownAuth) || errors.As(err, &hostErr) || errors.As(err, &recordErr) ||
		strings.Contains(msg, "x509") || strings.Contains(msg, "tls:") || strings.Contains(msg, "certificate") || strings.Contains(msg, "handshake"):
		return domain.Wrap(domain.CodeConnTLS, "falha de TLS", err)
	case errors.Is(err, rpctypes.ErrAuthFailed) || errors.Is(err, rpctypes.ErrInvalidAuthToken) || errors.Is(err, rpctypes.ErrUserEmpty) ||
		errors.Is(err, rpctypes.ErrAuthNotEnabled) || strings.Contains(msg, "authentication failed"):
		return domain.Wrap(domain.CodeConnAuth, "autenticação recusada", err)
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		return domain.Wrap(domain.CodeConnTimeout, "tempo esgotado", err)
	}
	if s, ok := status.FromError(err); ok {
		switch s.Code() {
		case codes.Unauthenticated:
			return domain.Wrap(domain.CodeConnAuth, "autenticação recusada", err)
		case codes.PermissionDenied:
			return domain.Wrap(domain.CodePermissionDenied, "sem permissão para esta operação no etcd", err)
		case codes.DeadlineExceeded:
			return domain.Wrap(domain.CodeConnTimeout, "tempo esgotado", err)
		case codes.Unavailable:
			return domain.Wrap(domain.CodeConnUnavailable, "servidor indisponível", err)
		case codes.Canceled:
			return domain.Wrap(domain.CodeCanceled, "cancelado", err)
		}
	}
	return domain.Wrap(domain.CodeConnUnavailable, "falha de conexão", err)
}

// wsaeconnrefused é o ECONNREFUSED do Winsock (10061); no Windows a mensagem
// vem traduzida pelo sistema, e o gRPC às vezes só repassa o texto.
const wsaeconnrefused = syscall.Errno(10061)

func isRefused(err error, msg string) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, wsaeconnrefused) ||
		strings.Contains(msg, "connection refused") || strings.Contains(msg, "actively refused") ||
		strings.Contains(msg, "recusou ativamente") || strings.Contains(msg, "connectex: no connection could be made")
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
