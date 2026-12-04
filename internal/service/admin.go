package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/admin"
	"etcdstudio/internal/audit"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/mvcc"
)

// AdminService é a administração do cluster (E12): saúde, membros, quorum,
// alarmes, métricas, compactação e desfragmentação. Toda escrita exige a
// confirmação digitada (em qualquer ambiente), é recusada em somente
// leitura e fica no audit trail — com sucesso ou falha.
type AdminService struct {
	sessions *etcd.Manager
	mvcc     *MVCCService // revisão compactada (com o palpite por sessão)
	audit    *audit.Store
	log      *slog.Logger
}

func NewAdminService(s *etcd.Manager, m *MVCCService, a *audit.Store, log *slog.Logger) *AdminService {
	return &AdminService{sessions: s, mvcc: m, audit: a, log: log}
}

// Situação geral do cluster.
const (
	ClusterHealthy     = "healthy"     // todos os membros respondem, sem alarmes
	ClusterDegraded    = "degraded"    // tem quorum, mas algo está errado
	ClusterUnavailable = "unavailable" // sem quorum
)

// MemberView é um membro com a saúde lida agora.
type MemberView struct {
	etcd.MemberInfo
	Started  bool                 `json:"started"` // tem nome (o processo já subiu e entrou)
	IsLeader bool                 `json:"isLeader"`
	Healthy  bool                 `json:"healthy"`
	Status   *etcd.EndpointStatus `json:"status,omitempty"`
}

// AdminOverview é o painel de administração de uma conexão.
type AdminOverview struct {
	ConnName    string `json:"connName"`
	Environment string `json:"environment"`
	ReadOnly    bool   `json:"readOnly"`
	State       string `json:"state"`
	ClusterID   string `json:"clusterId"`
	LeaderID    string `json:"leaderId"`
	// Endpoints da conexão: o `etcdctl endpoint status`.
	Endpoints []etcd.EndpointStatus `json:"endpoints"`
	// Health dos endpoints da conexão: o `etcdctl endpoint health`.
	Health        []admin.Health        `json:"health"`
	Members       []MemberView          `json:"members"`
	MembersError  string                `json:"membersError,omitempty"` // código
	Quorum        admin.Quorum          `json:"quorum"`
	Alarms        []etcd.Alarm          `json:"alarms"`
	AlarmsError   string                `json:"alarmsError,omitempty"` // código (ex.: sem permissão)
	Fragmentation []admin.Fragmentation `json:"fragmentation"`
	Revision      int64                 `json:"revision"`
	// CompactRevision: revisão compactada (0: nada compactado ou não deu para descobrir).
	CompactRevision int64 `json:"compactRevision"`
	At              int64 `json:"at"`
}

func (s *AdminService) session(connID string) (*etcd.Session, error) {
	return s.sessions.Session(connID)
}

// Overview lê tudo o que o painel mostra. Falhas parciais (alarmes sem
// permissão, um membro fora) viram campos, não erro: só falha se nenhum
// endpoint responder.
func (s *AdminService) Overview(ctx context.Context, connID string) (AdminOverview, error) {
	sess, err := s.session(connID)
	if err != nil {
		return AdminOverview{}, err
	}
	ov := AdminOverview{ConnName: sess.Conn.Name, Environment: string(sess.Conn.Environment), ReadOnly: sess.Conn.ReadOnly, At: time.Now().UnixMilli()}

	var wg sync.WaitGroup
	var members []etcd.MemberInfo
	var membersErr, alarmsErr error
	wg.Add(4)
	go func() { defer wg.Done(); ov.Endpoints = sess.EndpointStatuses(ctx) }()
	go func() { defer wg.Done(); ov.Health = s.health(ctx, sess) }()
	go func() { defer wg.Done(); members, membersErr = sess.Members(ctx) }()
	go func() { defer wg.Done(); ov.Alarms, alarmsErr = sess.Alarms(ctx) }()
	wg.Wait()

	var first *etcd.EndpointStatus
	for i := range ov.Endpoints {
		if ov.Endpoints[i].OK {
			first = &ov.Endpoints[i]
			break
		}
	}
	if first == nil {
		if len(ov.Endpoints) > 0 && ov.Endpoints[0].ErrorCode != "" {
			return ov, domain.NewError(domain.Code(ov.Endpoints[0].ErrorCode), "nenhum endpoint respondeu").WithDetail("endpoint", ov.Endpoints[0].Endpoint)
		}
		return ov, domain.NewError(domain.CodeConnUnavailable, "nenhum endpoint respondeu")
	}
	ov.Revision = first.Revision
	if info := sess.Status().Info; info != nil {
		ov.ClusterID = info.ClusterID
	}
	if alarmsErr != nil {
		ov.AlarmsError = string(domain.CodeOf(alarmsErr))
	}
	if ov.Alarms == nil {
		ov.Alarms = []etcd.Alarm{}
	}
	if membersErr != nil {
		ov.MembersError = string(domain.CodeOf(membersErr))
	}
	ov.Members = s.memberViews(ctx, sess, members, ov.Endpoints)
	for _, m := range ov.Members {
		if m.IsLeader {
			ov.LeaderID = m.ID
		}
	}
	if ov.LeaderID == "" {
		for _, e := range ov.Endpoints {
			if e.IsLeader {
				ov.LeaderID = e.MemberID
			}
		}
	}
	ov.Quorum = admin.QuorumOf(quorumMembers(ov.Members))
	ov.Fragmentation = []admin.Fragmentation{}
	seen := map[string]bool{}
	for _, m := range ov.Members {
		if m.Status != nil && !seen[m.ID] {
			seen[m.ID] = true
			ov.Fragmentation = append(ov.Fragmentation, admin.FragmentationOf(m.Status.Endpoint, m.Status.DBSize, m.Status.DBSizeInUse, m.Status.DBSizeQuota))
		}
	}
	if len(ov.Members) == 0 { // sem MemberList (permissão): ao menos os endpoints da conexão
		for _, e := range ov.Endpoints {
			if e.OK {
				ov.Fragmentation = append(ov.Fragmentation, admin.FragmentationOf(e.Endpoint, e.DBSize, e.DBSizeInUse, e.DBSizeQuota))
			}
		}
	}
	if rev, err := mvcc.CompactRevision(ctx, s.mvcc.store(sess), "", ov.Revision); err == nil {
		ov.CompactRevision = rev
	}
	ov.State = clusterState(ov)
	return ov, nil
}

func clusterState(ov AdminOverview) string {
	if len(ov.Members) > 0 && !ov.Quorum.HasQuorum {
		return ClusterUnavailable
	}
	if len(ov.Alarms) > 0 {
		return ClusterDegraded
	}
	for _, m := range ov.Members {
		if !m.Healthy {
			return ClusterDegraded
		}
	}
	for _, e := range ov.Endpoints {
		if !e.OK || len(e.Errors) > 0 {
			return ClusterDegraded
		}
	}
	for _, h := range ov.Health {
		if !h.Healthy {
			return ClusterDegraded
		}
	}
	return ClusterHealthy
}

func quorumMembers(ms []MemberView) []admin.Member {
	out := make([]admin.Member, len(ms))
	for i, m := range ms {
		out[i] = admin.Member{ID: m.ID, Learner: m.IsLearner, Healthy: m.Healthy}
	}
	return out
}

// memberViews junta a lista de membros ao Status de cada um. Membros que
// não estão entre os endpoints da conexão são consultados pela primeira
// URL de cliente (pelo mesmo transporte, inclusive túnel SSH).
func (s *AdminService) memberViews(ctx context.Context, sess *etcd.Session, members []etcd.MemberInfo, eps []etcd.EndpointStatus) []MemberView {
	byID := map[string]*etcd.EndpointStatus{}
	for i := range eps {
		if eps[i].OK {
			if _, ok := byID[eps[i].MemberID]; !ok {
				byID[eps[i].MemberID] = &eps[i]
			}
		}
	}
	out := make([]MemberView, len(members))
	var wg sync.WaitGroup
	for i, m := range members {
		out[i] = MemberView{MemberInfo: m, Started: m.Name != ""}
		if st := byID[m.ID]; st != nil {
			out[i].Status = st
			continue
		}
		if len(m.ClientURLs) == 0 {
			continue // ainda não subiu
		}
		wg.Add(1)
		go func(i int, ep string) {
			defer wg.Done()
			st := sess.MemberStatus(ctx, ep)
			if st.OK && st.MemberID == out[i].ID {
				out[i].Status = &st
			}
		}(i, m.ClientURLs[0])
	}
	wg.Wait()
	for i := range out {
		if st := out[i].Status; st != nil {
			out[i].Healthy = true
			out[i].IsLeader = st.IsLeader
		}
	}
	return out
}

// health faz o `endpoint health` de cada endpoint da conexão: o /health do
// próprio etcd (que inclui alarmes e líder) e, se a porta não servir HTTP,
// o Status (respondeu, tem líder, sem erros).
func (s *AdminService) health(ctx context.Context, sess *etcd.Session) []admin.Health {
	eps := sess.Endpoints()
	out := make([]admin.Health, len(eps))
	var wg sync.WaitGroup
	for i, ep := range eps {
		wg.Add(1)
		go func(i int, ep string) {
			defer wg.Done()
			start := time.Now()
			body, _, err := sess.HTTPGet(ctx, ep, "/health", 64<<10)
			h := admin.Health{Endpoint: ep, Source: "http", LatencyMs: time.Since(start).Milliseconds()}
			if ok, reason, parsed := admin.ParseHealth(body); parsed && (err == nil || errors.Is(err, etcd.ErrHTTPStatus)) {
				h.Healthy, h.Reason = ok, reason
				out[i] = h
				return
			}
			start = time.Now()
			st := sess.MemberStatus(ctx, ep)
			h = admin.Health{Endpoint: ep, Source: "status", LatencyMs: time.Since(start).Milliseconds()}
			switch {
			case !st.OK:
				h.Reason = st.ErrorCode
			case len(st.Errors) > 0:
				h.Reason = strings.Join(st.Errors, "; ")
			default:
				h.Healthy = true
			}
			out[i] = h
		}(i, ep)
	}
	wg.Wait()
	return out
}

// Metrics lê /metrics de um endpoint (da conexão ou URL de cliente de um membro).
type MetricsResult struct {
	Endpoint   string               `json:"endpoint"`
	Families   []admin.MetricFamily `json:"families"`
	Highlights []admin.Highlight    `json:"highlights"`
	Truncated  bool                 `json:"truncated"`
	At         int64                `json:"at"`
}

// MaxMetricsBytes: teto da leitura de /metrics (um etcd típico serve ~200 KB).
const MaxMetricsBytes = 16 << 20

// Metrics lê as métricas Prometheus de um endpoint.
func (s *AdminService) Metrics(ctx context.Context, connID, endpoint string) (MetricsResult, error) {
	sess, err := s.session(connID)
	if err != nil {
		return MetricsResult{}, err
	}
	if err := s.knownEndpoint(ctx, sess, endpoint); err != nil {
		return MetricsResult{}, err
	}
	body, truncated, err := sess.HTTPGet(ctx, endpoint, "/metrics", MaxMetricsBytes)
	if err != nil {
		if errors.Is(err, etcd.ErrHTTPStatus) {
			return MetricsResult{}, domain.Wrap(domain.CodeUnsupported, "o endpoint não serve /metrics", err).WithDetail("endpoint", endpoint)
		}
		return MetricsResult{}, err
	}
	fams, totals := admin.ParseMetrics(body)
	if len(fams) == 0 {
		return MetricsResult{}, domain.NewError(domain.CodeUnsupported, "o endpoint não serve métricas Prometheus").WithDetail("endpoint", endpoint)
	}
	return MetricsResult{Endpoint: endpoint, Families: fams, Highlights: admin.Highlights(totals), Truncated: truncated, At: time.Now().UnixMilli()}, nil
}

// knownEndpoint: só endpoints da conexão ou URLs de cliente dos membros —
// o app não vira cliente HTTP genérico pelo túnel.
func (s *AdminService) knownEndpoint(ctx context.Context, sess *etcd.Session, ep string) error {
	if slices.Contains(sess.Endpoints(), ep) {
		return nil
	}
	if ms, err := sess.Members(ctx); err == nil {
		for _, m := range ms {
			if slices.Contains(m.ClientURLs, ep) {
				return nil
			}
		}
	}
	return domain.NewError(domain.CodeInvalidArgument, "endpoint não pertence ao cluster").WithDetail("endpoint", ep)
}

// confirm: escrita administrativa exige conexão com escrita e o texto
// digitado igual a want (nome da conexão, ou do membro ao remover).
func (s *AdminService) confirm(sess *etcd.Session, typed, want string) error {
	if sess.Conn.ReadOnly {
		return etcd.ErrReadOnly()
	}
	if typed != want {
		return domain.NewError(domain.CodeConfirmation, "digite o nome para confirmar").WithDetail("expected", want)
	}
	return nil
}

func (s *AdminService) record(ctx context.Context, sess *etcd.Session, kind, summary string, start time.Time, items []audit.Item) {
	if s.audit == nil {
		return
	}
	op := audit.Operation{ConnID: sess.Conn.ID, ConnName: sess.Conn.Name, Environment: string(sess.Conn.Environment), Kind: kind, Summary: summary,
		Total: len(items), DurationMs: time.Since(start).Milliseconds()}
	for _, it := range items {
		switch it.Status {
		case audit.ItemDone:
			op.Done++
		case audit.ItemFailed:
			op.Failed++
		default:
			op.Skipped++
		}
	}
	op.Status = audit.StatusOf(op.Total, op.Done, op.Failed, op.Skipped, false)
	if _, err := s.audit.Record(context.WithoutCancel(ctx), op, items); err != nil {
		s.log.Warn("audit trail", "conn", sess.Conn.ID, "kind", kind, "err", err)
	}
}

func item(key, action string, err error) audit.Item {
	it := audit.Item{Key: key, Action: action, Status: audit.ItemDone}
	if err != nil {
		it.Status, it.ErrorCode, it.Error = audit.ItemFailed, string(domain.CodeOf(err)), err.Error()
	}
	return it
}

func validPeerURLs(urls []string) ([]string, error) {
	var out []string
	for _, raw := range urls {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Port() == "" || (u.Path != "" && u.Path != "/") {
			return nil, domain.NewError(domain.CodeInvalidArgument, "URL de peer inválida (ex.: https://10.0.0.4:2380)").WithDetail("url", raw)
		}
		out = append(out, raw)
	}
	if len(out) == 0 {
		return nil, domain.NewError(domain.CodeInvalidArgument, "informe ao menos uma URL de peer")
	}
	return out, nil
}

// MemberImpact devolve o efeito de remover um membro (ou de adicionar um,
// com memberID vazio) sobre o quorum, lido agora — a interface mostra antes
// da confirmação.
func (s *AdminService) MemberImpact(ctx context.Context, connID, memberID string, learner bool) (admin.Impact, error) {
	ov, err := s.Overview(ctx, connID)
	if err != nil {
		return admin.Impact{}, err
	}
	if memberID == "" {
		return admin.AdditionImpact(quorumMembers(ov.Members), learner), nil
	}
	im, ok := admin.RemovalImpact(quorumMembers(ov.Members), memberID, ov.LeaderID)
	if !ok {
		return im, domain.NewError(domain.CodeNotFound, "membro não encontrado").WithDetail("id", memberID)
	}
	return im, nil
}

// AddResult traz o membro adicionado e a configuração para subir o processo.
type AddResult struct {
	Member etcd.MemberInfo `json:"member"`
	Impact admin.Impact    `json:"impact"`
	// Env: variáveis para iniciar o novo membro (como o `etcdctl member add`).
	Env string `json:"env"`
}

// AddMember adiciona um membro votante ou learner. Votante que deixaria o
// cluster sem quorum até subir é recusado (o etcd também recusa): use learner.
func (s *AdminService) AddMember(ctx context.Context, connID, name string, peerURLs []string, learner bool, confirm string) (AddResult, error) {
	sess, err := s.session(connID)
	if err != nil {
		return AddResult{}, err
	}
	if err := s.confirm(sess, confirm, sess.Conn.Name); err != nil {
		return AddResult{}, err
	}
	urls, err := validPeerURLs(peerURLs)
	if err != nil {
		return AddResult{}, err
	}
	im, err := s.MemberImpact(ctx, connID, "", learner)
	if err != nil {
		return AddResult{}, err
	}
	if im.LosesQuorum {
		return AddResult{Impact: im}, domain.NewError(domain.CodeQuorumRisk, "adicionar um votante agora deixaria o cluster sem quorum até ele subir; adicione como learner")
	}
	start := time.Now()
	m, all, err := sess.MemberAdd(ctx, urls, learner)
	action := map[bool]string{true: "add-learner", false: "add"}[learner]
	s.record(ctx, sess, audit.KindMemberAdd, strings.Join(urls, ", "), start, []audit.Item{item(firstNonEmpty(name, strings.Join(urls, ", ")), action, err)})
	if err != nil {
		return AddResult{Impact: im}, err
	}
	return AddResult{Member: m, Impact: im, Env: memberEnv(name, m, all)}, nil
}

func memberEnv(name string, m etcd.MemberInfo, all []etcd.MemberInfo) string {
	if name == "" {
		name = "novo-membro"
	}
	var conf []string
	for _, x := range all {
		n := x.Name
		if x.ID == m.ID {
			n = name
		}
		for _, u := range x.PeerURLs {
			conf = append(conf, n+"="+u)
		}
	}
	return fmt.Sprintf("ETCD_NAME=%q\nETCD_INITIAL_CLUSTER=%q\nETCD_INITIAL_ADVERTISE_PEER_URLS=%q\nETCD_INITIAL_CLUSTER_STATE=\"existing\"\n",
		name, strings.Join(conf, ","), strings.Join(m.PeerURLs, ","))
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (s *AdminService) member(ctx context.Context, sess *etcd.Session, memberID string) (etcd.MemberInfo, uint64, error) {
	id, err := etcd.ParseID(memberID)
	if err != nil {
		return etcd.MemberInfo{}, 0, err
	}
	ms, err := sess.Members(ctx)
	if err != nil {
		return etcd.MemberInfo{}, 0, err
	}
	for _, m := range ms {
		if m.ID == memberID {
			return m, id, nil
		}
	}
	return etcd.MemberInfo{}, 0, domain.NewError(domain.CodeNotFound, "membro não encontrado").WithDetail("id", memberID)
}

// MemberLabel é o que se digita para remover um membro: o nome, ou o ID se
// ainda não subiu.
func MemberLabel(m etcd.MemberInfo) string { return firstNonEmpty(m.Name, m.ID) }

// RemoveMember remove um membro. Confirma digitando o nome do membro; nunca
// remove o último votante nem uma remoção que tiraria o quorum.
func (s *AdminService) RemoveMember(ctx context.Context, connID, memberID, confirm string) (admin.Impact, error) {
	sess, err := s.session(connID)
	if err != nil {
		return admin.Impact{}, err
	}
	if sess.Conn.ReadOnly {
		return admin.Impact{}, etcd.ErrReadOnly()
	}
	m, id, err := s.member(ctx, sess, memberID)
	if err != nil {
		return admin.Impact{}, err
	}
	if err := s.confirm(sess, confirm, MemberLabel(m)); err != nil {
		return admin.Impact{}, err
	}
	im, err := s.MemberImpact(ctx, connID, memberID, false)
	if err != nil {
		return im, err
	}
	switch {
	case im.LastVoter:
		return im, domain.NewError(domain.CodeInvalidArgument, "não é possível remover o último membro votante")
	case im.LosesQuorum:
		return im, domain.NewError(domain.CodeQuorumRisk, "remover este membro deixaria o cluster sem quorum")
	}
	start := time.Now()
	err = sess.MemberRemove(ctx, id)
	s.record(ctx, sess, audit.KindMemberRemove, MemberLabel(m), start, []audit.Item{item(MemberLabel(m), "remove", err)})
	return im, err
}

// UpdateMember troca as URLs de peer de um membro.
func (s *AdminService) UpdateMember(ctx context.Context, connID, memberID string, peerURLs []string, confirm string) error {
	sess, err := s.session(connID)
	if err != nil {
		return err
	}
	if err := s.confirm(sess, confirm, sess.Conn.Name); err != nil {
		return err
	}
	urls, err := validPeerURLs(peerURLs)
	if err != nil {
		return err
	}
	m, id, err := s.member(ctx, sess, memberID)
	if err != nil {
		return err
	}
	start := time.Now()
	err = sess.MemberUpdate(ctx, id, urls)
	s.record(ctx, sess, audit.KindMemberUpdate, MemberLabel(m)+": "+strings.Join(urls, ", "), start, []audit.Item{item(MemberLabel(m), "update", err)})
	return err
}

// PromoteMember promove um learner a votante.
func (s *AdminService) PromoteMember(ctx context.Context, connID, memberID, confirm string) error {
	sess, err := s.session(connID)
	if err != nil {
		return err
	}
	if err := s.confirm(sess, confirm, sess.Conn.Name); err != nil {
		return err
	}
	m, id, err := s.member(ctx, sess, memberID)
	if err != nil {
		return err
	}
	if !m.IsLearner {
		return domain.NewError(domain.CodeInvalidArgument, "o membro não é learner").WithDetail("id", memberID)
	}
	start := time.Now()
	err = sess.MemberPromote(ctx, id)
	s.record(ctx, sess, audit.KindMemberPromote, MemberLabel(m), start, []audit.Item{item(MemberLabel(m), "promote", err)})
	return err
}

// CompactResult é o resultado da compactação.
type CompactResult struct {
	Revision int64 `json:"revision"`
	Previous int64 `json:"previous"` // compactada antes (0: nada)
}

// Compact descarta o histórico anterior a rev (rev continua legível).
// physical espera o etcd remover fisicamente as revisões antigas.
func (s *AdminService) Compact(ctx context.Context, connID string, rev int64, physical bool, confirm string) (CompactResult, error) {
	sess, err := s.session(connID)
	if err != nil {
		return CompactResult{}, err
	}
	if err := s.confirm(sess, confirm, sess.Conn.Name); err != nil {
		return CompactResult{}, err
	}
	cur, err := sess.KV.Get(ctx, "\x00", clientv3.WithCountOnly())
	if err != nil {
		return CompactResult{}, etcd.Classify(err)
	}
	current := cur.Header.Revision
	prev, _ := mvcc.CompactRevision(ctx, s.mvcc.store(sess), "", current)
	switch {
	case rev <= 0 || rev > current:
		return CompactResult{}, domain.NewError(domain.CodeInvalidArgument, "revisão fora do intervalo").WithDetail("current", strconv.FormatInt(current, 10))
	case rev <= prev:
		return CompactResult{}, domain.NewError(domain.CodeCompacted, "essa revisão já foi compactada").WithDetail("revision", strconv.FormatInt(prev, 10))
	}
	start := time.Now()
	err = sess.Compact(ctx, rev, physical)
	s.record(ctx, sess, audit.KindCompact, "rev "+strconv.FormatInt(rev, 10), start, []audit.Item{item("rev "+strconv.FormatInt(rev, 10), "compact", err)})
	if err != nil {
		return CompactResult{}, err
	}
	s.mvcc.hints.set(sess, rev)
	return CompactResult{Revision: rev, Previous: prev}, nil
}

// DefragResult é o resultado da desfragmentação de um endpoint.
type DefragResult struct {
	Endpoint   string `json:"endpoint"`
	OK         bool   `json:"ok"`
	Before     int64  `json:"before"`
	After      int64  `json:"after"`
	DurationMs int64  `json:"durationMs"`
	ErrorCode  string `json:"errorCode,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Defragment desfragmenta os endpoints, um por vez (o membro fica
// bloqueado enquanto reescreve o banco), com o líder por último. Para no
// primeiro erro: os seguintes ficam sem rodar.
func (s *AdminService) Defragment(ctx context.Context, connID string, endpoints []string, confirm string) ([]DefragResult, error) {
	sess, err := s.session(connID)
	if err != nil {
		return nil, err
	}
	if err := s.confirm(sess, confirm, sess.Conn.Name); err != nil {
		return nil, err
	}
	if len(endpoints) == 0 {
		return nil, domain.NewError(domain.CodeInvalidArgument, "escolha ao menos um endpoint")
	}
	type ep struct {
		url    string
		leader bool
		size   int64
	}
	var list []ep
	for _, e := range endpoints {
		if err := s.knownEndpoint(ctx, sess, e); err != nil {
			return nil, err
		}
		st := sess.MemberStatus(ctx, e)
		list = append(list, ep{e, st.IsLeader, st.DBSize})
	}
	slices.SortStableFunc(list, func(a, b ep) int {
		switch {
		case a.leader == b.leader:
			return 0
		case a.leader:
			return 1
		}
		return -1
	})
	start := time.Now()
	var out []DefragResult
	var items []audit.Item
	stop := false
	for _, e := range list {
		r := DefragResult{Endpoint: e.url, Before: e.size}
		if stop {
			r.ErrorCode = "skipped"
			out = append(out, r)
			items = append(items, audit.Item{Key: e.url, Action: "defrag", Status: audit.ItemSkipped})
			continue
		}
		t0 := time.Now()
		err := sess.Defragment(ctx, e.url)
		r.DurationMs = time.Since(t0).Milliseconds()
		if err != nil {
			r.ErrorCode, r.Error = string(domain.CodeOf(err)), err.Error()
			stop = true
		} else {
			r.OK = true
			if st := sess.MemberStatus(ctx, e.url); st.OK {
				r.After = st.DBSize
			}
		}
		out = append(out, r)
		items = append(items, item(e.url, "defrag", err))
	}
	summary := fmt.Sprintf("%d endpoint(s)", len(list))
	if len(list) == 1 {
		summary = list[0].url
	}
	s.record(ctx, sess, audit.KindDefrag, summary, start, items)
	return out, nil
}

// DisarmAlarm desarma um alarme de um membro (ex.: NOSPACE depois de
// compactar e desfragmentar).
func (s *AdminService) DisarmAlarm(ctx context.Context, connID, memberID, alarm, confirm string) error {
	sess, err := s.session(connID)
	if err != nil {
		return err
	}
	if err := s.confirm(sess, confirm, sess.Conn.Name); err != nil {
		return err
	}
	id, err := etcd.ParseID(memberID)
	if err != nil {
		return err
	}
	start := time.Now()
	err = sess.DisarmAlarm(ctx, id, alarm)
	s.record(ctx, sess, audit.KindAlarmDisarm, alarm+" @ "+memberID, start, []audit.Item{item(memberID, "disarm "+alarm, err)})
	return err
}
