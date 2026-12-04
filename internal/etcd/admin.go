package etcd

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
)

// Administração do cluster (E12). Leituras são livres; toda escrita
// (membros, compactação, desfragmentação, alarmes) passa por writable(), que
// recusa em conexão somente leitura — a interface também esconde, mas a
// garantia é aqui.

// EndpointStatus é o `etcdctl endpoint status` de um endpoint.
type EndpointStatus struct {
	Endpoint         string   `json:"endpoint"`
	OK               bool     `json:"ok"`
	MemberID         string   `json:"memberId"`
	Version          string   `json:"version"`
	StorageVersion   string   `json:"storageVersion"`
	DBSize           int64    `json:"dbSize"`
	DBSizeInUse      int64    `json:"dbSizeInUse"`
	DBSizeQuota      int64    `json:"dbSizeQuota"` // 0: servidor não informa (< 3.6)
	IsLeader         bool     `json:"isLeader"`
	LeaderID         string   `json:"leaderId"` // líder visto por este membro ("" = sem líder)
	IsLearner        bool     `json:"isLearner"`
	RaftTerm         uint64   `json:"raftTerm"`
	RaftIndex        uint64   `json:"raftIndex"`
	RaftAppliedIndex uint64   `json:"raftAppliedIndex"`
	Revision         int64    `json:"revision"`
	Errors           []string `json:"errors"`
	LatencyMs        int64    `json:"latencyMs"`
	ErrorCode        string   `json:"errorCode,omitempty"`
	Error            string   `json:"error,omitempty"`
}

// MemberInfo é um membro com as URLs de peer (a lista da visão geral não as traz).
type MemberInfo struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"` // vazio: adicionado e ainda não iniciado
	PeerURLs   []string `json:"peerUrls"`
	ClientURLs []string `json:"clientUrls"`
	IsLearner  bool     `json:"isLearner"`
}

// Alarm é um alarme ativo num membro.
type Alarm struct {
	MemberID string `json:"memberId"`
	Type     string `json:"type"` // NOSPACE, CORRUPT
}

// ParseID lê um ID de membro em hexadecimal (como o app mostra).
func ParseID(s string) (uint64, error) {
	id, err := strconv.ParseUint(strings.TrimSpace(s), 16, 64)
	if err != nil || id == 0 {
		return 0, domain.NewError(domain.CodeInvalidArgument, "ID de membro inválido").WithDetail("id", s)
	}
	return id, nil
}

func (s *Session) writable() error {
	if s.Conn.ReadOnly {
		return ErrReadOnly()
	}
	return nil
}

func (s *Session) timeout() time.Duration {
	if s.Conn.RequestTimeoutSec <= 0 {
		return 10 * time.Second
	}
	return time.Duration(s.Conn.RequestTimeoutSec) * time.Second
}

// Endpoints são os endpoints configurados na conexão.
func (s *Session) Endpoints() []string { return s.client.Endpoints() }

// EndpointStatuses consulta Status de cada endpoint em paralelo.
func (s *Session) EndpointStatuses(ctx context.Context) []EndpointStatus {
	eps := s.client.Endpoints()
	out := make([]EndpointStatus, len(eps))
	var wg sync.WaitGroup
	for i, ep := range eps {
		wg.Add(1)
		go func(i int, ep string) {
			defer wg.Done()
			out[i] = s.MemberStatus(ctx, ep)
		}(i, ep)
	}
	wg.Wait()
	return out
}

// MemberStatus consulta Status de um endpoint — da conexão ou a URL de
// cliente de um membro (o cliente disca pelo mesmo transporte).
func (s *Session) MemberStatus(ctx context.Context, ep string) EndpointStatus {
	es := EndpointStatus{Endpoint: ep, Errors: []string{}}
	start := time.Now()
	cctx, cancel := context.WithTimeout(ctx, s.timeout())
	st, err := s.client.Status(cctx, ep)
	cancel()
	es.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		ce := classify(err)
		es.ErrorCode, es.Error = string(domain.CodeOf(ce)), err.Error()
		return es
	}
	es.OK = true
	es.MemberID = hexID(st.Header.MemberId)
	es.Version, es.StorageVersion = st.Version, st.StorageVersion
	es.DBSize, es.DBSizeInUse, es.DBSizeQuota = st.DbSize, st.DbSizeInUse, st.DbSizeQuota
	es.IsLeader = st.Leader != 0 && st.Leader == st.Header.MemberId
	if st.Leader != 0 {
		es.LeaderID = hexID(st.Leader)
	}
	es.IsLearner = st.IsLearner
	es.RaftTerm, es.RaftIndex, es.RaftAppliedIndex = st.RaftTerm, st.RaftIndex, st.RaftAppliedIndex
	es.Revision = st.Header.Revision
	if st.Errors != nil {
		es.Errors = st.Errors
	}
	return es
}

// Members lista os membros com as URLs de peer.
func (s *Session) Members(ctx context.Context) ([]MemberInfo, error) {
	cctx, cancel := context.WithTimeout(ctx, s.timeout())
	defer cancel()
	r, err := s.client.MemberList(cctx)
	if err != nil {
		return nil, AdminErr(err)
	}
	out := make([]MemberInfo, 0, len(r.Members))
	for _, m := range r.Members {
		out = append(out, memberInfo(m))
	}
	return out, nil
}

func memberInfo(m *pb.Member) MemberInfo {
	mi := MemberInfo{ID: hexID(m.ID), Name: m.Name, PeerURLs: m.PeerURLs, ClientURLs: m.ClientURLs, IsLearner: m.IsLearner}
	if mi.PeerURLs == nil {
		mi.PeerURLs = []string{}
	}
	if mi.ClientURLs == nil {
		mi.ClientURLs = []string{}
	}
	return mi
}

// Alarms lista os alarmes ativos.
func (s *Session) Alarms(ctx context.Context) ([]Alarm, error) {
	cctx, cancel := context.WithTimeout(ctx, s.timeout())
	defer cancel()
	r, err := s.client.AlarmList(cctx)
	if err != nil {
		return nil, AdminErr(err)
	}
	out := []Alarm{}
	for _, a := range r.Alarms {
		out = append(out, Alarm{MemberID: hexID(a.MemberID), Type: a.Alarm.String()})
	}
	return out, nil
}

// DisarmAlarm desarma um alarme (escrita).
func (s *Session) DisarmAlarm(ctx context.Context, memberID uint64, typ string) error {
	if err := s.writable(); err != nil {
		return err
	}
	v, ok := pb.AlarmType_value[typ]
	if !ok || v == int32(pb.AlarmType_NONE) {
		return domain.NewError(domain.CodeInvalidArgument, "tipo de alarme inválido").WithDetail("alarm", typ)
	}
	cctx, cancel := context.WithTimeout(ctx, s.timeout())
	defer cancel()
	_, err := s.client.AlarmDisarm(cctx, &clientv3.AlarmMember{MemberID: memberID, Alarm: pb.AlarmType(v)})
	return AdminErr(err)
}

// MemberAdd adiciona um membro (ou learner) com as URLs de peer.
func (s *Session) MemberAdd(ctx context.Context, peerURLs []string, learner bool) (MemberInfo, []MemberInfo, error) {
	if err := s.writable(); err != nil {
		return MemberInfo{}, nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, s.timeout())
	defer cancel()
	var r *clientv3.MemberAddResponse
	var err error
	if learner {
		r, err = s.client.MemberAddAsLearner(cctx, peerURLs)
	} else {
		r, err = s.client.MemberAdd(cctx, peerURLs)
	}
	if err != nil {
		return MemberInfo{}, nil, AdminErr(err)
	}
	all := make([]MemberInfo, 0, len(r.Members))
	for _, m := range r.Members {
		all = append(all, memberInfo(m))
	}
	return memberInfo(r.Member), all, nil
}

// MemberRemove remove um membro.
func (s *Session) MemberRemove(ctx context.Context, id uint64) error {
	if err := s.writable(); err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, s.timeout())
	defer cancel()
	_, err := s.client.MemberRemove(cctx, id)
	return AdminErr(err)
}

// MemberUpdate troca as URLs de peer de um membro.
func (s *Session) MemberUpdate(ctx context.Context, id uint64, peerURLs []string) error {
	if err := s.writable(); err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, s.timeout())
	defer cancel()
	_, err := s.client.MemberUpdate(cctx, id, peerURLs)
	return AdminErr(err)
}

// MemberPromote promove um learner a membro votante.
func (s *Session) MemberPromote(ctx context.Context, id uint64) error {
	if err := s.writable(); err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, s.timeout())
	defer cancel()
	_, err := s.client.MemberPromote(cctx, id)
	return AdminErr(err)
}

// Compact compacta o histórico até rev. physical espera a remoção física,
// com o teto timeout (quem chama dimensiona pelo tamanho do banco).
func (s *Session) Compact(ctx context.Context, rev int64, physical bool, timeout time.Duration) error {
	if err := s.writable(); err != nil {
		return err
	}
	var opts []clientv3.CompactOption
	if physical {
		opts = append(opts, clientv3.WithCompactPhysical())
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, err := s.client.Compact(cctx, rev, opts...)
	return AdminErr(err)
}

// DefragTimeout é o teto da desfragmentação de um membro: o etcd bloqueia
// leituras e escritas nele enquanto reescreve o banco.
const DefragTimeout = 5 * time.Minute

// Defragment desfragmenta o banco de um endpoint.
func (s *Session) Defragment(ctx context.Context, endpoint string) error {
	if err := s.writable(); err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, DefragTimeout)
	defer cancel()
	_, err := s.client.Defragment(cctx, endpoint)
	return AdminErr(err)
}

// ErrHTTPStatus: o endpoint respondeu HTTP, mas não 200.
var ErrHTTPStatus = errors.New("resposta HTTP inesperada")

// HTTPGet lê um caminho HTTP (/health, /metrics) da porta cliente de um
// endpoint, pelo mesmo transporte da sessão (túnel SSH e TLS com
// certificado de cliente). Lê no máximo max bytes; truncated diz se cortou.
func (s *Session) HTTPGet(ctx context.Context, endpoint, path string, max int64) (body []byte, truncated bool, err error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return nil, false, domain.NewError(domain.CodeInvalidArgument, "endpoint inválido").WithDetail("endpoint", endpoint)
	}
	scheme := "http"
	if s.tls != nil || u.Scheme == "https" {
		scheme = "https"
	}
	tr := &http.Transport{
		DialContext:         func(ctx context.Context, _, addr string) (net.Conn, error) { return s.dial(ctx, addr) },
		TLSHandshakeTimeout: s.timeout(),
		DisableKeepAlives:   true,
	}
	if scheme == "https" {
		var cfg *tls.Config
		if s.tls != nil {
			cfg = s.tls.Clone()
		} else {
			cfg = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		if cfg.ServerName == "" {
			cfg.ServerName = u.Hostname()
		}
		cfg.NextProtos = nil // HTTP/1.1: o etcd serve HTTP e gRPC na mesma porta
		tr.TLSClientConfig = cfg
	}
	defer tr.CloseIdleConnections()
	cctx, cancel := context.WithTimeout(ctx, s.timeout())
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, (&url.URL{Scheme: scheme, Host: u.Host, Path: path}).String(), nil)
	if err != nil {
		return nil, false, domain.Wrap(domain.CodeInternal, "requisição HTTP", err)
	}
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		return nil, false, classify(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err = io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, false, classify(err)
	}
	if int64(len(body)) > max {
		body, truncated = body[:max], true
	}
	if resp.StatusCode != http.StatusOK {
		// /health devolve 503 com o motivo no corpo: quem chama decide.
		return body, truncated, fmt.Errorf("%w: %d", ErrHTTPStatus, resp.StatusCode)
	}
	return body, truncated, nil
}

// AdminErr traduz as recusas de administração do etcd para códigos de domínio.
func AdminErr(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case errors.Is(err, rpctypes.ErrGRPCUnhealthy) || errors.Is(err, rpctypes.ErrUnhealthy) || strings.Contains(low, "unhealthy cluster"):
		return domain.Wrap(domain.CodeQuorumRisk, "o etcd recusou: a mudança deixaria o cluster sem quorum", err)
	case errors.Is(err, rpctypes.ErrGRPCMemberNotFound) || errors.Is(err, rpctypes.ErrMemberNotFound) || strings.Contains(low, "member not found"):
		return domain.Wrap(domain.CodeNotFound, "membro não encontrado", err)
	case errors.Is(err, rpctypes.ErrGRPCMemberExist) || strings.Contains(low, "member id already exist"):
		return domain.Wrap(domain.CodeAlreadyExists, "esse membro já existe", err)
	case errors.Is(err, rpctypes.ErrGRPCPeerURLExist) || errors.Is(err, rpctypes.ErrPeerURLExist) || strings.Contains(low, "peerurl exists"):
		return domain.Wrap(domain.CodeAlreadyExists, "já existe um membro com essa URL de peer", err)
	case errors.Is(err, rpctypes.ErrGRPCLearnerNotReady) || strings.Contains(low, "in sync with leader"):
		return domain.Wrap(domain.CodeLearnerNotReady, "o learner ainda não alcançou o líder", err)
	case errors.Is(err, rpctypes.ErrGRPCTooManyLearners) || errors.Is(err, rpctypes.ErrTooManyLearners) || strings.Contains(low, "too many learner"):
		return domain.Wrap(domain.CodeTooManyLearners, "o cluster já tem o máximo de learners", err)
	case errors.Is(err, rpctypes.ErrGRPCMemberNotLearner) || errors.Is(err, rpctypes.ErrMemberNotLearner) || strings.Contains(low, "not a learner"):
		return domain.Wrap(domain.CodeInvalidArgument, "o membro não é learner", err)
	case errors.Is(err, rpctypes.ErrGRPCFutureRev) || errors.Is(err, rpctypes.ErrFutureRev) || strings.Contains(low, "future revision"):
		return domain.Wrap(domain.CodeInvalidArgument, "revisão maior que a atual", err)
	case errors.Is(err, rpctypes.ErrGRPCCompacted) || errors.Is(err, rpctypes.ErrCompacted) || strings.Contains(low, "has been compacted"):
		return domain.Wrap(domain.CodeCompacted, "essa revisão já foi compactada", err)
	case strings.Contains(low, "invalid peer url") || strings.Contains(low, "url scheme must be"):
		return domain.Wrap(domain.CodeInvalidArgument, "URL de peer inválida", err)
	}
	return classify(err)
}
