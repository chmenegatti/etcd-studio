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
	emit     func(DefragProgress)
	sessions *etcd.Manager
	mvcc     *MVCCService // revisão compactada (com o palpite por sessão)
	audit    *audit.Store
	log      *slog.Logger
}

// EventAdminDefrag informa o andamento da desfragmentação, membro a membro.
const EventAdminDefrag = "admin:defrag"

// DefragProgress: um endpoint começou (running) ou terminou (Result).
type DefragProgress struct {
	ConnID   string        `json:"connId"`
	Endpoint string        `json:"endpoint"`
	Running  bool          `json:"running"`
	Result   *DefragResult `json:"result,omitempty"`
}

func NewAdminService(s *etcd.Manager, m *MVCCService, a *audit.Store, emit func(DefragProgress), log *slog.Logger) *AdminService {
	if emit == nil {
		emit = func(DefragProgress) {}
	}
	return &AdminService{sessions: s, mvcc: m, audit: a, emit: emit, log: log}
}

// Situação geral do cluster.
const (
	ClusterHealthy     = "healthy"     // todos os membros respondem, sem alarmes
	ClusterDegraded    = "degraded"    // tem quorum, mas algo está errado
	ClusterUnavailable = "unavailable" // sem quorum
)

// Alcance de um membro a partir do app.
const (
	ReachOK         = "ok"          // respondeu ao Status
	ReachNotStarted = "not_started" // adicionado, processo ainda não entrou
	ReachDown       = "unreachable" // consultado e não respondeu
	// ReachNotVisible: a URL anunciada não está entre os hosts da conexão;
	// o app não disca (pode ser nome interno, e levaria as credenciais a
	// um host que o usuário não configurou). Saúde desconhecida, não caído.
	ReachNotVisible = "not_visible"
)

// MemberView é um membro com a saúde lida agora.
type MemberView struct {
	etcd.MemberInfo
	Reach    string               `json:"reach"`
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
	// CompactRevision: revisão compactada (0: nada compactado).
	CompactRevision int64 `json:"compactRevision"`
	// CompactKnown: falso se não deu para descobrir (ex.: sem permissão de leitura).
	CompactKnown bool  `json:"compactKnown"`
	At           int64 `json:"at"`
}

func (s *AdminService) session(connID string) (*etcd.Session, error) {
	return s.sessions.Session(connID)
}

// memberSnapshot é o estado dos membros lido agora (base do painel e do impacto).
type memberSnapshot struct {
	eps        []etcd.EndpointStatus
	members    []MemberView
	membersErr error
	leaderID   string
	// quorumRead: uma leitura linearizável funcionou, logo o cluster tem
	// quorum — independe de o app ver todos os membros.
	quorumRead bool
}

func (s *AdminService) snapshot(ctx context.Context, sess *etcd.Session) (memberSnapshot, error) {
	var sn memberSnapshot
	var members []etcd.MemberInfo
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); sn.eps = sess.EndpointStatuses(ctx) }()
	go func() { defer wg.Done(); members, sn.membersErr = sess.Members(ctx) }()
	go func() {
		defer wg.Done()
		cctx, cancel := context.WithTimeout(ctx, sessTimeout(sess))
		defer cancel()
		_, err := sess.KV.Get(cctx, "\x00", clientv3.WithCountOnly())
		sn.quorumRead = err == nil || domain.CodeOf(etcd.Classify(err)) == domain.CodePermissionDenied
	}()
	wg.Wait()
	ok := false
	for _, e := range sn.eps {
		ok = ok || e.OK
	}
	if !ok {
		if len(sn.eps) > 0 && sn.eps[0].ErrorCode != "" {
			return sn, domain.NewError(domain.Code(sn.eps[0].ErrorCode), "nenhum endpoint respondeu").WithDetail("endpoint", sn.eps[0].Endpoint)
		}
		return sn, domain.NewError(domain.CodeConnUnavailable, "nenhum endpoint respondeu")
	}
	// O líder vem do Status de qualquer endpoint: vale também para membros
	// que o app não alcança.
	for _, e := range sn.eps {
		if e.OK && e.LeaderID != "" {
			sn.leaderID = e.LeaderID
			break
		}
	}
	sn.members = s.memberViews(ctx, sess, members, sn.eps)
	for i := range sn.members {
		sn.members[i].IsLeader = sn.members[i].ID == sn.leaderID
	}
	return sn, nil
}

func sessTimeout(sess *etcd.Session) time.Duration {
	if sess.Conn.RequestTimeoutSec > 0 {
		return time.Duration(sess.Conn.RequestTimeoutSec) * time.Second
	}
	return 10 * time.Second
}

// Overview lê tudo o que o painel mostra. Falhas parciais (alarmes sem
// permissão, um membro fora) viram campos, não erro: só falha se nenhum
// endpoint responder. Endpoint que não respondeu ao Status não é
// consultado de novo (cada tentativa custaria o tempo limite inteiro).
func (s *AdminService) Overview(ctx context.Context, connID string) (AdminOverview, error) {
	sess, err := s.session(connID)
	if err != nil {
		return AdminOverview{}, err
	}
	ov := AdminOverview{ConnName: sess.Conn.Name, Environment: string(sess.Conn.Environment), ReadOnly: sess.Conn.ReadOnly, At: time.Now().UnixMilli()}
	var alarmsErr error
	alarmsDone := make(chan struct{})
	go func() { defer close(alarmsDone); ov.Alarms, alarmsErr = sess.Alarms(ctx) }()
	sn, err := s.snapshot(ctx, sess)
	if err != nil {
		<-alarmsDone
		return ov, err
	}
	ov.Endpoints, ov.Members, ov.LeaderID = sn.eps, sn.members, sn.leaderID
	for _, e := range sn.eps {
		if e.OK {
			ov.Revision = e.Revision
			break
		}
	}
	if info := sess.Status().Info; info != nil {
		ov.ClusterID = info.ClusterID
	}
	if sn.membersErr != nil {
		ov.MembersError = string(domain.CodeOf(sn.membersErr))
	}
	ov.Quorum = admin.QuorumOf(quorumMembers(ov.Members))
	ov.Quorum.HasQuorum = sn.quorumRead

	var wg sync.WaitGroup
	var quota int64
	wg.Add(3)
	go func() { defer wg.Done(); ov.Health = s.health(ctx, sess, sn.eps) }()
	go func() {
		defer wg.Done()
		if rev, err := mvcc.CompactRevision(ctx, s.mvcc.store(sess), "", ov.Revision); err == nil {
			ov.CompactRevision, ov.CompactKnown = rev, true
		}
	}()
	go func() { defer wg.Done(); quota = s.quotaFromMetrics(ctx, sess, sn.eps) }()
	wg.Wait()
	<-alarmsDone
	if alarmsErr != nil {
		ov.AlarmsError = string(domain.CodeOf(alarmsErr))
	}
	if ov.Alarms == nil {
		ov.Alarms = []etcd.Alarm{}
	}
	ov.Fragmentation = fragmentation(ov.Members, sn.eps, quota)
	ov.State = clusterState(ov)
	return ov, nil
}

// fragmentation por membro (uma linha por ID); sem MemberList, pelos
// endpoints da conexão. quota vale para quem não informa a própria
// (etcd < 3.6 não manda DbSizeQuota no Status).
func fragmentation(members []MemberView, eps []etcd.EndpointStatus, quota int64) []admin.Fragmentation {
	out := []admin.Fragmentation{}
	add := func(st *etcd.EndpointStatus) {
		q := st.DBSizeQuota
		if q == 0 {
			q = quota
		}
		out = append(out, admin.FragmentationOf(st.Endpoint, st.DBSize, st.DBSizeInUse, q))
	}
	seen := map[string]bool{}
	for _, m := range members {
		if m.Status != nil && !seen[m.ID] {
			seen[m.ID] = true
			add(m.Status)
		}
	}
	if len(members) == 0 {
		for i := range eps {
			if eps[i].OK && !seen[eps[i].MemberID] {
				seen[eps[i].MemberID] = true
				add(&eps[i])
			}
		}
	}
	return out
}

// quotaFromMetrics: só quando algum endpoint não informa a quota no
// Status, lê etcd_server_quota_backend_bytes do /metrics de um endpoint.
func (s *AdminService) quotaFromMetrics(ctx context.Context, sess *etcd.Session, eps []etcd.EndpointStatus) int64 {
	for _, e := range eps {
		if !e.OK || e.DBSizeQuota != 0 {
			continue
		}
		body, _, err := sess.HTTPGet(ctx, e.Endpoint, "/metrics", MaxMetricsBytes)
		if err != nil {
			return 0
		}
		_, totals := admin.ParseMetrics(body)
		return int64(totals["etcd_server_quota_backend_bytes"])
	}
	return 0
}

func clusterState(ov AdminOverview) string {
	if !ov.Quorum.HasQuorum {
		return ClusterUnavailable
	}
	if len(ov.Alarms) > 0 {
		return ClusterDegraded
	}
	for _, m := range ov.Members {
		if m.Reach == ReachDown || m.Reach == ReachNotStarted {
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
		out[i] = admin.Member{ID: m.ID, Learner: m.IsLearner, Healthy: m.Reach == ReachOK, Unknown: m.Reach == ReachNotVisible}
	}
	return out
}

// connHosts são os hosts dos endpoints da conexão.
func connHosts(sess *etcd.Session) map[string]bool {
	out := map[string]bool{}
	for _, e := range sess.Endpoints() {
		if u, err := url.Parse(e); err == nil {
			out[strings.ToLower(u.Hostname())] = true
		}
	}
	return out
}

// memberVisible: o app só disca URLs de membros em hosts que o usuário
// configurou na conexão (mesmo host, outra porta, conta).
func memberVisible(hosts map[string]bool, clientURL string) bool {
	u, err := url.Parse(clientURL)
	return err == nil && hosts[strings.ToLower(u.Hostname())]
}

// memberViews junta a lista de membros ao Status de cada um. Membros fora
// dos endpoints da conexão são consultados pela URL de cliente só se ela
// estiver num host da conexão, com o tempo limite de discagem (não o da
// requisição): um membro inalcançável não segura o painel.
func (s *AdminService) memberViews(ctx context.Context, sess *etcd.Session, members []etcd.MemberInfo, eps []etcd.EndpointStatus) []MemberView {
	byID := map[string]*etcd.EndpointStatus{}
	for i := range eps {
		if eps[i].OK {
			if _, ok := byID[eps[i].MemberID]; !ok {
				byID[eps[i].MemberID] = &eps[i]
			}
		}
	}
	hosts := connHosts(sess)
	dial := time.Duration(sess.Conn.DialTimeoutSec) * time.Second
	if dial <= 0 {
		dial = 5 * time.Second
	}
	out := make([]MemberView, len(members))
	var wg sync.WaitGroup
	for i, m := range members {
		out[i] = MemberView{MemberInfo: m, Started: m.Name != ""}
		if st := byID[m.ID]; st != nil {
			out[i].Status = st
			continue
		}
		var visible []string
		for _, u := range m.ClientURLs {
			if memberVisible(hosts, u) {
				visible = append(visible, u)
			}
		}
		switch {
		case len(m.ClientURLs) == 0:
			out[i].Reach = ReachNotStarted
			continue
		case len(visible) == 0:
			out[i].Reach = ReachNotVisible
			continue
		}
		wg.Add(1)
		go func(i int, ep string) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, dial)
			defer cancel()
			st := sess.MemberStatus(cctx, ep)
			if st.OK && st.MemberID == out[i].ID {
				out[i].Status = &st
			}
		}(i, visible[0])
	}
	wg.Wait()
	for i := range out {
		if st := out[i].Status; st != nil {
			out[i].Reach, out[i].Healthy, out[i].IsLeader = ReachOK, true, st.IsLeader
		} else if out[i].Reach == "" {
			out[i].Reach = ReachDown
		}
	}
	return out
}

// health faz o `endpoint health` de cada endpoint da conexão: o /health do
// próprio etcd (que inclui alarmes e líder) e, se a porta não servir HTTP,
// o Status já lido (respondeu, tem líder, sem erros). Endpoint que não
// respondeu ao Status não é tentado de novo.
func (s *AdminService) health(ctx context.Context, sess *etcd.Session, eps []etcd.EndpointStatus) []admin.Health {
	out := make([]admin.Health, len(eps))
	var wg sync.WaitGroup
	for i, st := range eps {
		if !st.OK {
			out[i] = admin.Health{Endpoint: st.Endpoint, Source: "status", Reason: st.ErrorCode, LatencyMs: st.LatencyMs}
			continue
		}
		wg.Add(1)
		go func(i int, st etcd.EndpointStatus) {
			defer wg.Done()
			start := time.Now()
			body, _, err := sess.HTTPGet(ctx, st.Endpoint, "/health", 64<<10)
			if ok, reason, parsed := admin.ParseHealth(body); parsed && (err == nil || errors.Is(err, etcd.ErrHTTPStatus)) {
				out[i] = admin.Health{Endpoint: st.Endpoint, Source: "http", Healthy: ok, Reason: reason, LatencyMs: time.Since(start).Milliseconds()}
				return
			}
			h := admin.Health{Endpoint: st.Endpoint, Source: "status", LatencyMs: st.LatencyMs}
			if len(st.Errors) > 0 {
				h.Reason = strings.Join(st.Errors, "; ")
			} else {
				h.Healthy = true
			}
			out[i] = h
		}(i, st)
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
	sess, err := s.session(connID)
	if err != nil {
		return admin.Impact{}, err
	}
	sn, err := s.snapshot(ctx, sess)
	if err != nil {
		return admin.Impact{}, err
	}
	if memberID == "" {
		return admin.AdditionImpact(quorumMembers(sn.members), learner), nil
	}
	im, ok := admin.RemovalImpact(quorumMembers(sn.members), memberID, sn.leaderID)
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
	Previous int64 `json:"previous"` // compactada antes (0: nada; -1: desconhecida)
	// PhysicalPending: o etcd aceitou a compactação, mas a remoção física
	// passou do tempo de espera e continua no servidor.
	PhysicalPending bool `json:"physicalPending"`
}

// compactTimeout: 2 min mais 100 ms por MiB do maior banco (2 GiB ≈ 5,5 min).
func compactTimeout(dbSize int64) time.Duration {
	return 2*time.Minute + time.Duration(dbSize>>20)*100*time.Millisecond
}

// compactOutcome decide o resultado de uma compactação que deu erro: se a
// revisão compactada já chegou a rev, o etcd aceitou (só a espera da remoção
// física estourou) — não é falha.
func compactOutcome(err error, compactedNow int64, rev int64) (pending bool) {
	code := domain.CodeOf(err)
	return (code == domain.CodeConnTimeout || code == domain.CodeTimeout) && compactedNow >= rev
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
	prev, perr := mvcc.CompactRevision(ctx, s.mvcc.store(sess), "", current)
	if perr != nil {
		prev = -1 // desconhecida (ex.: sem permissão de leitura): o etcd valida
	}
	switch {
	case rev <= 0 || rev > current:
		return CompactResult{}, domain.NewError(domain.CodeInvalidArgument, "revisão fora do intervalo").WithDetail("current", strconv.FormatInt(current, 10))
	case rev <= prev:
		return CompactResult{}, domain.NewError(domain.CodeCompacted, "essa revisão já foi compactada").WithDetail("revision", strconv.FormatInt(prev, 10))
	}
	var db int64
	for _, e := range sess.EndpointStatuses(ctx) {
		db = max(db, e.DBSize)
	}
	start := time.Now()
	err = sess.Compact(ctx, rev, physical, compactTimeout(db))
	res := CompactResult{Revision: rev, Previous: prev}
	if err != nil && physical {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sessTimeout(sess))
		now, cerr := mvcc.CompactRevision(cctx, s.mvcc.store(sess), "", 0)
		cancel()
		if cerr == nil && compactOutcome(err, now, rev) {
			res.PhysicalPending, err = true, nil
		}
	}
	action := "compact"
	if res.PhysicalPending {
		action = "compact (remoção física em andamento)"
	}
	s.record(ctx, sess, audit.KindCompact, "rev "+strconv.FormatInt(rev, 10), start, []audit.Item{item("rev "+strconv.FormatInt(rev, 10), action, err)})
	if err != nil {
		return CompactResult{}, err
	}
	s.mvcc.hints.set(sess, rev)
	return res, nil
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
	// Um membro pode chegar por duas URLs (a da conexão e a anunciada):
	// desfragmenta uma vez só, pelo ID.
	var list []ep
	seen := map[string]bool{}
	for _, e := range endpoints {
		if err := s.knownEndpoint(ctx, sess, e); err != nil {
			return nil, err
		}
		st := sess.MemberStatus(ctx, e)
		if st.OK {
			if seen[st.MemberID] {
				continue
			}
			seen[st.MemberID] = true
		}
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
			s.emit(DefragProgress{ConnID: connID, Endpoint: e.url, Result: &r})
			continue
		}
		s.emit(DefragProgress{ConnID: connID, Endpoint: e.url, Running: true})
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
		s.emit(DefragProgress{ConnID: connID, Endpoint: e.url, Result: &r})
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
