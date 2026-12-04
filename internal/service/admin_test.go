package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"etcdstudio/internal/admin"
	"etcdstudio/internal/audit"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/testutil/etcdtest"
)

func TestAdminService(t *testing.T) {
	srv := etcdtest.Start(t)
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	ctx := context.Background()
	for _, c := range []domain.Connection{
		{ID: "dev", Name: "Dev", Endpoints: []string{srv.Endpoint}},
		{ID: "ro", Name: "ro", Endpoints: []string{srv.Endpoint}, ReadOnly: true},
	} {
		if _, err := m.Connect(ctx, c.Normalize(), etcd.Credentials{}); err != nil {
			t.Fatal(err)
		}
	}
	a, err := audit.Open(ctx, filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	var progress []DefragProgress
	svc := NewAdminService(m, NewMVCCService(m, nil, quietLog()), a, func(p DefragProgress) { progress = append(progress, p) }, quietLog())
	cli := srv.Client(t)
	for i := 0; i < 5; i++ {
		if _, err := cli.Put(ctx, "/k", strings.Repeat("x", i)); err != nil {
			t.Fatal(err)
		}
	}

	// painel: bate com endpoint status / endpoint health
	ov, err := svc.Overview(ctx, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Endpoints) != 1 || !ov.Endpoints[0].OK || !ov.Endpoints[0].IsLeader || ov.Endpoints[0].Version == "" || ov.Endpoints[0].DBSize == 0 || ov.Endpoints[0].RaftIndex == 0 {
		t.Fatalf("endpoint status %+v", ov.Endpoints)
	}
	if len(ov.Health) != 1 || !ov.Health[0].Healthy || ov.Health[0].Source != "http" {
		t.Fatalf("health %+v", ov.Health)
	}
	if len(ov.Members) != 1 || ov.Members[0].Reach != ReachOK || !ov.CompactKnown || !ov.Members[0].Healthy || !ov.Members[0].IsLeader || ov.LeaderID != ov.Members[0].ID || len(ov.Members[0].PeerURLs) != 1 {
		t.Fatalf("membros %+v", ov.Members)
	}
	if q := ov.Quorum; q.Voters != 1 || q.Quorum != 1 || q.CanLose != 0 || !q.HasQuorum || ov.State != ClusterHealthy || ov.Revision < 6 || ov.CompactRevision != 0 {
		t.Fatalf("quorum/estado %+v %s rev %d compact %d", q, ov.State, ov.Revision, ov.CompactRevision)
	}
	if len(ov.Fragmentation) != 1 || ov.Fragmentation[0].DBSize == 0 {
		t.Fatalf("fragmentação %+v", ov.Fragmentation)
	}

	// métricas: só endpoints do cluster
	mr, err := svc.Metrics(ctx, "dev", srv.Endpoint)
	if err != nil || len(mr.Families) < 20 {
		t.Fatalf("métricas %d %v", len(mr.Families), err)
	}
	hl := map[string]float64{}
	for _, h := range mr.Highlights {
		hl[h.Key] = h.Value
	}
	if hl["hasLeader"] != 1 || hl["dbTotal"] == 0 {
		t.Fatalf("destaques %+v", hl)
	}
	if _, err := svc.Metrics(ctx, "dev", "http://127.0.0.1:1"); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("endpoint de fora: %v", err)
	}

	// membros: votante num nó único perderia quorum; learner entra
	peer := "http://127.0.0.1:23999"
	if _, err := svc.AddMember(ctx, "dev", "n2", []string{peer}, false, "Dev"); domain.CodeOf(err) != domain.CodeQuorumRisk {
		t.Fatalf("votante em nó único: %v", err)
	}
	if _, err := svc.AddMember(ctx, "dev", "n2", []string{peer}, true, "dev"); domain.CodeOf(err) != domain.CodeConfirmation {
		t.Fatalf("confirmação: %v", err)
	}
	if _, err := svc.AddMember(ctx, "ro", "n2", []string{peer}, true, "ro"); domain.CodeOf(err) != domain.CodeReadOnly {
		t.Fatalf("somente leitura: %v", err)
	}
	if _, err := svc.AddMember(ctx, "dev", "n2", []string{"10.0.0.1:2380"}, true, "Dev"); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("URL sem esquema: %v", err)
	}
	res, err := svc.AddMember(ctx, "dev", "n2", []string{peer}, true, "Dev")
	if err != nil || !res.Member.IsLearner || res.Impact.LosesQuorum || !strings.Contains(res.Env, `ETCD_INITIAL_CLUSTER_STATE="existing"`) || !strings.Contains(res.Env, "n2="+peer) {
		t.Fatalf("add learner %+v %v", res, err)
	}
	if _, err := svc.AddMember(ctx, "dev", "n3", []string{peer}, true, "Dev"); domain.CodeOf(err) != domain.CodeAlreadyExists && domain.CodeOf(err) != domain.CodeTooManyLearners {
		t.Fatalf("URL repetida: %v", err)
	}
	ov, _ = svc.Overview(ctx, "dev")
	notStarted := 0
	for _, mv := range ov.Members {
		if mv.Reach == ReachNotStarted {
			notStarted++
		}
	}
	if len(ov.Members) != 2 || notStarted != 1 || ov.Quorum.Voters != 1 || ov.Quorum.Learners != 1 || !ov.Quorum.Exact || ov.State != ClusterDegraded {
		t.Fatalf("learner parado %+v %s", ov.Members, ov.State)
	}
	learner := res.Member.ID
	peer2 := "http://127.0.0.1:24999"
	if err := svc.UpdateMember(ctx, "dev", learner, []string{peer2}, "Dev"); err != nil {
		t.Fatal(err)
	}
	if err := svc.PromoteMember(ctx, "dev", learner, "Dev"); domain.CodeOf(err) != domain.CodeLearnerNotReady {
		t.Fatalf("promover learner parado: %v", err)
	}
	if err := svc.PromoteMember(ctx, "dev", ov.LeaderID, "Dev"); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("promover votante: %v", err)
	}
	im, err := svc.MemberImpact(ctx, "dev", learner, false)
	if err != nil || !im.IsLearner || im.ReducesTolerance {
		t.Fatalf("impacto learner %+v %v", im, err)
	}
	leaderName := ""
	for _, mv := range ov.Members {
		if mv.ID == ov.LeaderID {
			leaderName = mv.Name
		}
	}
	// remover: digita o nome (ou o ID, se não subiu); nunca o último votante
	if _, err := svc.RemoveMember(ctx, "dev", ov.LeaderID, leaderName); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("último votante: %v", err)
	}
	if _, err := svc.RemoveMember(ctx, "dev", learner, "Dev"); domain.CodeOf(err) != domain.CodeConfirmation {
		t.Fatalf("confirmação pelo membro: %v", err)
	}
	if _, err := svc.RemoveMember(ctx, "dev", learner, learner); err != nil {
		t.Fatal(err)
	}
	if ov, _ = svc.Overview(ctx, "dev"); len(ov.Members) != 1 || ov.State != ClusterHealthy {
		t.Fatalf("depois de remover %+v", ov.Members)
	}

	// compactação
	if _, err := svc.Compact(ctx, "dev", ov.Revision+10, false, "Dev"); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("revisão futura: %v", err)
	}
	cr, err := svc.Compact(ctx, "dev", ov.Revision-2, true, "Dev")
	if err != nil || cr.Previous != 0 || cr.Revision != ov.Revision-2 {
		t.Fatalf("compactar %+v %v", cr, err)
	}
	if _, err := svc.Compact(ctx, "dev", ov.Revision-3, false, "Dev"); domain.CodeOf(err) != domain.CodeCompacted {
		t.Fatalf("já compactada: %v", err)
	}
	if ov, _ = svc.Overview(ctx, "dev"); ov.CompactRevision != cr.Revision {
		t.Fatalf("compactada no painel %d", ov.CompactRevision)
	}

	// desfragmentação e alarmes
	// o mesmo membro por duas entradas: desfragmenta uma vez; progresso por membro
	dr, err := svc.Defragment(ctx, "dev", []string{srv.Endpoint, srv.Endpoint}, "Dev")
	if err != nil || len(dr) != 1 || !dr[0].OK || dr[0].Before == 0 || dr[0].After == 0 {
		t.Fatalf("desfragmentar %+v %v", dr, err)
	}
	if len(progress) != 2 || !progress[0].Running || progress[1].Result == nil || !progress[1].Result.OK || progress[1].ConnID != "dev" {
		t.Fatalf("progresso %+v", progress)
	}
	if _, err := svc.Defragment(ctx, "ro", []string{srv.Endpoint}, "ro"); domain.CodeOf(err) != domain.CodeReadOnly {
		t.Fatalf("desfragmentar somente leitura: %v", err)
	}
	if err := svc.DisarmAlarm(ctx, "dev", ov.LeaderID, "BOGUS", "Dev"); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Fatalf("alarme inválido: %v", err)
	}
	if err := svc.DisarmAlarm(ctx, "dev", ov.LeaderID, "NOSPACE", "Dev"); err != nil {
		t.Fatal(err)
	}

	ops, err := a.List(ctx, audit.Filter{ConnID: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, o := range ops {
		kinds[o.Kind] = o.Status
	}
	for _, k := range []string{audit.KindMemberAdd, audit.KindMemberUpdate, audit.KindMemberPromote, audit.KindMemberRemove, audit.KindCompact, audit.KindDefrag, audit.KindAlarmDisarm} {
		if kinds[k] == "" {
			t.Errorf("audit sem %s: %v", k, kinds)
		}
	}
}

// A1/B5: membro com URL fora dos hosts da conexão não é discado e fica
// "não visível" (saúde desconhecida, não caído); membro num host da
// conexão que não responde é "sem resposta", dentro do tempo de discagem.
// A2: endpoint da conexão sem resposta não segura o painel.
func TestAdminVisibilityAndDeadEndpoint(t *testing.T) {
	srv := etcdtest.Start(t)
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	ctx := context.Background()
	conn := domain.Connection{ID: "c", Name: "c", Endpoints: []string{srv.Endpoint, "http://192.0.2.1:2379"}, RequestTimeoutSec: 2, DialTimeoutSec: 1}
	if _, err := m.Connect(ctx, conn.Normalize(), etcd.Credentials{}); err != nil {
		t.Fatal(err)
	}
	svc := NewAdminService(m, NewMVCCService(m, nil, quietLog()), nil, nil, quietLog())
	sess, _ := m.Session("c")

	start := time.Now()
	ov, err := svc.Overview(ctx, "c")
	if err != nil {
		t.Fatal(err)
	}
	if el := time.Since(start); el > 3500*time.Millisecond {
		t.Fatalf("painel levou %v com um endpoint morto", el)
	}
	if !ov.Quorum.HasQuorum || ov.State != ClusterDegraded || len(ov.Health) != 2 || ov.Health[1].Healthy || ov.Health[1].Source != "status" {
		t.Fatalf("endpoint morto %+v %s %+v", ov.Quorum, ov.State, ov.Health)
	}

	fake := []etcd.MemberInfo{
		{ID: "aa", Name: "interno", ClientURLs: []string{"http://etcd-2.interno.example:2379"}},
		{ID: "bb", Name: "porta-morta", ClientURLs: []string{"http://127.0.0.1:1"}},
		{ID: "cc", Name: "", ClientURLs: nil},
	}
	start = time.Now()
	views := svc.memberViews(ctx, sess, fake, ov.Endpoints)
	if el := time.Since(start); el > 1500*time.Millisecond {
		t.Fatalf("membros levaram %v", el)
	}
	if ov.LeaderID == "" || ov.Endpoints[0].LeaderID != ov.LeaderID {
		t.Fatalf("líder pelo Status %q %+v", ov.LeaderID, ov.Endpoints[0])
	}
	if views[0].Reach != ReachNotVisible || views[1].Reach != ReachDown || views[2].Reach != ReachNotStarted {
		t.Fatalf("alcance %s %s %s", views[0].Reach, views[1].Reach, views[2].Reach)
	}
	if q := admin.QuorumOf(quorumMembers(views)); q.Exact || q.UnknownVoters != 1 {
		t.Fatalf("quorum com não visível %+v", q)
	}
}

func TestCompactOutcomeAndFragmentationQuota(t *testing.T) {
	timeout := domain.NewError(domain.CodeConnTimeout, "tempo esgotado")
	if !compactOutcome(timeout, 50, 50) || compactOutcome(timeout, 40, 50) || compactOutcome(domain.NewError(domain.CodeConnUnavailable, "x"), 50, 50) {
		t.Fatal("compactOutcome")
	}
	if compactTimeout(2<<30) <= compactTimeout(0) || compactTimeout(0) != 2*time.Minute {
		t.Fatal("compactTimeout")
	}
	st := etcd.EndpointStatus{Endpoint: "e", OK: true, MemberID: "a", DBSize: 1700 << 20, DBSizeInUse: 1400 << 20}
	f := fragmentation(nil, []etcd.EndpointStatus{st}, 2<<30)
	if len(f) != 1 || f[0].QuotaBytes != 2<<30 || !f[0].NearQuota {
		t.Fatalf("quota pelas métricas %+v", f)
	}
}

// M1: /health e /metrics por HTTPS com certificado de cliente obrigatório.
func TestAdminHTTPOverMTLS(t *testing.T) {
	srv := etcdtest.StartWith(t, etcdtest.Options{TLS: true, ClientCertAuth: true})
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	ctx := context.Background()
	conn := domain.Connection{ID: "tls", Name: "tls", Endpoints: []string{srv.Endpoint},
		TLS: domain.TLS{Enabled: true, CAPath: srv.Certs.CA, CertPath: srv.Certs.ClientCert, KeyPath: srv.Certs.ClientKey}}
	if _, err := m.Connect(ctx, conn.Normalize(), etcd.Credentials{}); err != nil {
		t.Fatal(err)
	}
	svc := NewAdminService(m, NewMVCCService(m, nil, quietLog()), nil, nil, quietLog())
	ov, err := svc.Overview(ctx, "tls")
	if err != nil || len(ov.Health) != 1 || ov.Health[0].Source != "http" || !ov.Health[0].Healthy {
		t.Fatalf("health por mTLS %+v %v", ov.Health, err)
	}
	if mr, err := svc.Metrics(ctx, "tls", srv.Endpoint); err != nil || len(mr.Families) < 20 {
		t.Fatalf("métricas por mTLS %v", err)
	}
}
