package admin

import (
	"testing"
)

func ms(healthy ...bool) []Member {
	out := make([]Member, len(healthy))
	for i, h := range healthy {
		out[i] = Member{ID: string(rune('a' + i)), Healthy: h}
	}
	return out
}

func TestQuorum(t *testing.T) {
	cases := []struct {
		m                    []Member
		quorum, tol, canLose int
		has                  bool
	}{
		{ms(true), 1, 0, 0, true},
		{ms(true, true, true), 2, 1, 1, true},
		{ms(true, true, false), 2, 1, 0, true},
		{ms(true, false, false), 2, 1, -1, false},
		{ms(true, true, true, true), 3, 1, 1, true},
		{ms(true, true, true, true, true), 3, 2, 2, true},
		{append(ms(true, true, true), Member{ID: "l", Learner: true}), 2, 1, 1, true},
		{nil, 0, 0, 0, false},
	}
	for i, c := range cases {
		q := QuorumOf(c.m)
		if q.Quorum != c.quorum || q.Tolerance != c.tol || q.CanLose != c.canLose || q.HasQuorum != c.has {
			t.Errorf("caso %d: %+v", i, q)
		}
	}
}

func TestRemovalAndAdditionImpact(t *testing.T) {
	// 3 saudáveis: remover um sobra 2 (quorum 2, ninguém pode cair)
	im, ok := RemovalImpact(ms(true, true, true), "a", "a")
	if !ok || im.LosesQuorum || !im.ReducesTolerance || !im.IsLeader || im.After.Voters != 2 || im.After.CanLose != 0 {
		t.Fatalf("3→2 %+v", im)
	}
	// 3 com um caído: remover um saudável perde quorum (1 de 2)
	if im, _ := RemovalImpact(ms(true, true, false), "a", ""); !im.LosesQuorum {
		t.Fatalf("remover saudável com um caído %+v", im)
	}
	// remover o caído é o uso normal: não perde nada
	if im, _ := RemovalImpact(ms(true, true, false), "c", ""); im.LosesQuorum || im.ReducesTolerance || !im.Unhealthy {
		t.Fatalf("remover o caído %+v", im)
	}
	// último votante
	if im, _ := RemovalImpact(ms(true), "a", "a"); !im.LastVoter || im.LosesQuorum {
		t.Fatalf("último %+v", im)
	}
	// learner não mexe no quorum
	l := append(ms(true, true, true), Member{ID: "l", Learner: true, Healthy: true})
	if im, _ := RemovalImpact(l, "l", ""); !im.IsLearner || im.ReducesTolerance || im.LosesQuorum {
		t.Fatalf("learner %+v", im)
	}
	if _, ok := RemovalImpact(l, "zz", ""); ok {
		t.Fatal("membro inexistente")
	}
	// adicionar votante a 3 saudáveis: 4 com um parado, quorum 3, ninguém pode cair
	if im := AdditionImpact(ms(true, true, true), false); im.LosesQuorum || !im.ReducesTolerance || im.After.CanLose != 0 {
		t.Fatalf("add votante %+v", im)
	}
	// adicionar votante a nó único: perde quorum até o novo subir
	if im := AdditionImpact(ms(true), false); !im.LosesQuorum {
		t.Fatalf("add a nó único %+v", im)
	}
	if im := AdditionImpact(ms(true), true); im.LosesQuorum || im.ReducesTolerance {
		t.Fatalf("add learner %+v", im)
	}
}

func TestParseHealthAndFragmentation(t *testing.T) {
	if h, r, ok := ParseHealth([]byte(`{"health":"false","reason":"ALARM NOSPACE"}`)); !ok || h || r != "ALARM NOSPACE" {
		t.Fatal(h, r, ok)
	}
	if _, _, ok := ParseHealth([]byte("<html>")); ok {
		t.Fatal("html não é health")
	}
	f := FragmentationOf("e", 200<<20, 50<<20, 0)
	if f.Free != 150<<20 || f.FreePct != 75 || !f.Recommend || f.NearQuota {
		t.Fatalf("%+v", f)
	}
	if f := FragmentationOf("e", 20<<20, 5<<20, 0); f.Recommend { // pouco a ganhar
		t.Fatalf("%+v", f)
	}
	if f := FragmentationOf("e", 1700<<20, 1400<<20, 2<<30); !f.NearQuota || !f.Recommend || f.QuotaPct != 83 {
		t.Fatalf("perto da quota %+v", f)
	}
}

func TestParseMetrics(t *testing.T) {
	body := []byte(`# HELP etcd_server_has_leader Whether or not a leader exists.
# TYPE etcd_server_has_leader gauge
etcd_server_has_leader 1
# HELP etcd_disk_wal_fsync_duration_seconds fsync latency
# TYPE etcd_disk_wal_fsync_duration_seconds histogram
etcd_disk_wal_fsync_duration_seconds_bucket{le="0.001"} 2
etcd_disk_wal_fsync_duration_seconds_bucket{le="+Inf"} 4
etcd_disk_wal_fsync_duration_seconds_sum 0.02
etcd_disk_wal_fsync_duration_seconds_count 4
# TYPE grpc_server_handled_total counter
grpc_server_handled_total{grpc_method="Range",grpc_code="OK",note="a}b \"x\""} 10 1700000000
grpc_server_handled_total{grpc_method="Put",grpc_code="OK"} 5
lixo sem valor
etcd_mvcc_db_total_size_in_bytes 1.048576e+06
`)
	fams, totals := ParseMetrics(body)
	if len(fams) != 4 {
		t.Fatalf("%d famílias: %+v", len(fams), fams)
	}
	byName := map[string]MetricFamily{}
	for _, f := range fams {
		byName[f.Name] = f
	}
	if f := byName["etcd_disk_wal_fsync_duration_seconds"]; f.Type != "histogram" || f.Total != 4 || f.Help != "fsync latency" {
		t.Fatalf("histograma %+v", f)
	}
	if f := byName["grpc_server_handled_total"]; f.Total != 2 || f.Samples[0].Labels != `grpc_method="Range",grpc_code="OK",note="a}b \"x\""` || f.Samples[0].Value != 10 {
		t.Fatalf("rótulos com chave e aspas %+v", f)
	}
	if totals["grpc_server_handled_total"] != 15 {
		t.Fatal(totals)
	}
	hs := map[string]float64{}
	for _, h := range Highlights(totals) {
		hs[h.Key] = h.Value
	}
	if hs["hasLeader"] != 1 || hs["walFsync"] != 0.005 || hs["dbTotal"] != 1<<20 {
		t.Fatal(hs)
	}
}

func TestQuorumWithUnknownMembers(t *testing.T) {
	// conexão com 1 endpoint; os outros 2 anunciam URLs fora do alcance
	m := []Member{{ID: "a", Healthy: true}, {ID: "b", Unknown: true}, {ID: "c", Unknown: true}}
	q := QuorumOf(m)
	if q.Exact || q.UnknownVoters != 2 || q.HealthyVoters != 1 {
		t.Fatalf("%+v", q)
	}
	// sem saber dos outros, o app não afirma perda de quorum: o etcd decide
	im, _ := RemovalImpact(m, "a", "a")
	if !im.Uncertain || im.LosesQuorum || im.ReducesTolerance || im.Unhealthy {
		t.Fatalf("remover com desconhecidos %+v", im)
	}
	if im, _ := RemovalImpact(m, "b", ""); im.Unhealthy {
		t.Fatalf("desconhecido não é caído %+v", im)
	}
	if im := AdditionImpact(m, false); !im.Uncertain || im.LosesQuorum {
		t.Fatalf("add com desconhecidos %+v", im)
	}
	// learner desconhecido não tira a exatidão
	if q := QuorumOf([]Member{{ID: "a", Healthy: true}, {ID: "l", Learner: true, Unknown: true}}); !q.Exact {
		t.Fatalf("%+v", q)
	}
}
