package monitor

import (
	"context"
	"path/filepath"
	"testing"
)

const metricsA = `# HELP grpc_server_handled_total x
# TYPE grpc_server_handled_total counter
grpc_server_handled_total{grpc_code="OK",grpc_method="Range",grpc_service="etcdserverpb.KV",grpc_type="unary"} 100
grpc_server_handled_total{grpc_code="NotFound",grpc_method="Range",grpc_service="etcdserverpb.KV",grpc_type="unary"} 10
grpc_server_handled_total{grpc_code="OK",grpc_method="Put",grpc_service="etcdserverpb.KV",grpc_type="unary"} 40
grpc_server_handled_total{grpc_code="OK",grpc_method="Txn",grpc_service="etcdserverpb.KV",grpc_type="unary"} 10
grpc_server_handled_total{grpc_code="OK",grpc_method="Range",grpc_service="etcdserverpb.Lease",grpc_type="unary"} 999
grpc_server_handled_total{grpc_code="OK",grpc_method="MemberList",grpc_service="etcdserverpb.Cluster",grpc_type="unary"} 5
etcd_mvcc_range_total 7777
process_cpu_seconds_total 10
process_resident_memory_bytes 5e+07
etcd_server_proposals_pending 0
etcd_server_quota_backend_bytes 2.147483648e+09
etcd_disk_wal_fsync_duration_seconds_sum 1
etcd_disk_wal_fsync_duration_seconds_count 100
etcd_disk_backend_commit_duration_seconds_sum 2
etcd_disk_backend_commit_duration_seconds_count 100
`

const metricsB = `grpc_server_handled_total{grpc_code="OK",grpc_method="Range",grpc_service="etcdserverpb.KV",grpc_type="unary"} 130
grpc_server_handled_total{grpc_code="NotFound",grpc_method="Range",grpc_service="etcdserverpb.KV",grpc_type="unary"} 10
grpc_server_handled_total{grpc_code="OK",grpc_method="Put",grpc_service="etcdserverpb.KV",grpc_type="unary"} 50
grpc_server_handled_total{grpc_code="OK",grpc_method="Txn",grpc_service="etcdserverpb.KV",grpc_type="unary"} 10
process_cpu_seconds_total 11
process_resident_memory_bytes 6e+07
etcd_server_proposals_pending 2
etcd_disk_wal_fsync_duration_seconds_sum 1.5
etcd_disk_wal_fsync_duration_seconds_count 200
etcd_disk_backend_commit_duration_seconds_sum 2
etcd_disk_backend_commit_duration_seconds_count 100
`

func TestCountersAndRates(t *testing.T) {
	a, ok := CountersOf([]byte(metricsA), 1000)
	if !ok || !a.HasOps || a.Reads != 110 || a.Writes != 50 || a.Quota != 2147483648 {
		t.Fatalf("contadores A: %+v", a)
	}
	b, _ := CountersOf([]byte(metricsB), 11000) // 10 s depois
	var s Sample
	ApplyRates(&s, a, b)
	check := func(name string, p *float64, want float64) {
		t.Helper()
		if p == nil || *p != want {
			t.Fatalf("%s = %v, quer %v", name, p, want)
		}
	}
	check("reads", s.Reads, 3)
	check("writes", s.Writes, 1)
	check("cpu", s.CPU, 10)
	check("fsync", s.FsyncMs, 5)
	check("mem", s.MemBytes, 6e7)
	check("pending", s.Pending, 2)
	if s.CommitMs != nil {
		t.Fatalf("commit sem operação no intervalo devia ser nil: %v", *s.CommitMs)
	}

	// primeira coleta: sem taxa; reinício do processo: contador diminuiu
	var first Sample
	ApplyRates(&first, Counters{}, a)
	if first.Reads != nil || first.MemBytes == nil {
		t.Fatalf("primeira coleta: %+v", first)
	}
	var reset Sample
	ApplyRates(&reset, b, Counters{At: 21000, Reads: 1, Writes: 1, HasOps: true})
	if reset.Reads != nil {
		t.Fatal("contador que diminuiu virou taxa")
	}

	// sem gRPC: contadores do MVCC
	m, _ := CountersOf([]byte("etcd_mvcc_range_total 5\netcd_mvcc_put_total 3\netcd_mvcc_txn_total 1\n"), 1)
	if !m.HasOps || m.Reads != 5 || m.Writes != 4 {
		t.Fatalf("mvcc: %+v", m)
	}
	if _, ok := CountersOf([]byte("<html>não é métrica</html>"), 1); ok {
		t.Fatal("html aceito como métrica")
	}
	if got := label(`a="1",grpc_method="Put"`, "grpc_method"); got != "Put" {
		t.Fatal(got)
	}
	if got := label(`xgrpc_method="Put"`, "grpc_method"); got != "" {
		t.Fatal("rótulo com prefixo casou:", got)
	}
}

func TestSlowEndpoints(t *testing.T) {
	got := SlowEndpoints(map[string][]float64{
		"a": {2, 3, 2}, "b": {3, 2, 4}, "c": {200, 180, 220}, "d": {},
	})
	if len(got) != 1 || got["c"] != 200 {
		t.Fatalf("lentos: %v", got)
	}
	// 3x mas abaixo do mínimo absoluto: não é lento
	if got := SlowEndpoints(map[string][]float64{"a": {1}, "b": {10}}); len(got) != 0 {
		t.Fatalf("lento em 10 ms: %v", got)
	}
	// sozinho, só pelo teto absoluto
	if got := SlowEndpoints(map[string][]float64{"a": {1500, 1200, 1300}}); got["a"] != 1300 {
		t.Fatalf("teto absoluto: %v", got)
	}
	if Median([]float64{4, 1, 3, 2}) != 2.5 {
		t.Fatal("mediana par")
	}
}

func TestEvaluate(t *testing.T) {
	now := int64(100 * 60 * 1000)
	up := func(ep string, size, quota int64) Sample {
		return Sample{Endpoint: ep, Up: true, LeaderID: "abc", DBSize: size, Quota: quota}
	}
	in := Input{
		Now:              now,
		Endpoints:        []Sample{up("a", 85, 100), {Endpoint: "b", ErrorCode: "conn_unavailable"}, up("c", 10, 100)},
		QuorumKnown:      true,
		Quorum:           true,
		Alarms:           []Alarm{{MemberID: "m1", Type: "NOSPACE"}},
		LastLeaderChange: now - 60_000,
		Slow:             map[string]float64{"c": 300},
		DownSince:        map[string]int64{"b": now - 5000},
	}
	got := Evaluate(in)
	codes := []string{}
	for _, a := range got {
		codes = append(codes, a.Code+":"+a.Severity)
	}
	want := []string{"endpoint_down:danger", "alarm:danger", "quota_high:warning", "leader_changed:warning", "slow_endpoint:warning"}
	if len(codes) != len(want) {
		t.Fatalf("alertas %v", codes)
	}
	for i := range want {
		if codes[i] != want[i] {
			t.Fatalf("alertas %v, quer %v", codes, want)
		}
	}
	if got[0].Since != now-5000 || got[2].Value != 85 || got[2].Endpoint != "a" {
		t.Fatalf("detalhes: %+v", got)
	}

	// troca antiga não alerta; quota 96% é grave; sem quorum; sem líder
	in = Input{Now: now, Endpoints: []Sample{{Endpoint: "a", Up: true, DBSize: 96, Quota: 100}}, QuorumKnown: true, LastLeaderChange: now - LeaderChangeWindowMs - 1}
	got = Evaluate(in)
	if len(got) != 3 || got[0].Code != AlertNoQuorum || got[1].Code != AlertNoLeader || got[2].Severity != SevDanger {
		t.Fatalf("grave: %+v", got)
	}
	// ninguém responde: um alerta só
	got = Evaluate(Input{Endpoints: []Sample{{Endpoint: "a"}, {Endpoint: "b"}}, DownSince: map[string]int64{"a": 5, "b": 3}})
	if len(got) != 1 || got[0].Code != AlertUnreachable || got[0].Since != 3 {
		t.Fatalf("inalcançável: %+v", got)
	}
	if len(Evaluate(Input{})) != 0 {
		t.Fatal("sem endpoints não alerta")
	}
}

func TestPairOutages(t *testing.T) {
	evs := []Event{
		{At: 10, Kind: EventDown, Endpoint: "a", Detail: "timeout"},
		{At: 20, Kind: EventUp, Endpoint: "a"},
		{At: 30, Kind: EventDown, Endpoint: "a"},
		{At: 35, Kind: EventDown, Endpoint: "b"},
		{At: 40, Kind: EventStop},
		{At: 50, Kind: EventDown, Endpoint: "b"},
		{At: 60, Kind: EventDown, Endpoint: "b"}, // reabriu sem volta (app fechado à força)
	}
	got := PairOutages(evs, 0)
	if len(got) != 5 {
		t.Fatalf("quedas: %+v", got)
	}
	if got[0].Start != 60 || got[0].End != 0 || got[1].Start != 50 || got[1].End != 60 || !got[1].Cut {
		t.Fatalf("ordem/abertas: %+v", got)
	}
	last := got[4]
	if last.Start != 10 || last.End != 20 || last.Cut || last.Detail != "timeout" {
		t.Fatalf("primeira queda: %+v", last)
	}
	if got := PairOutages(evs, 45); len(got) != 2 {
		t.Fatalf("filtro por início: %+v", got)
	}
}

func TestStore(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "monitor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	f := func(v float64) *float64 { return &v }
	err = st.Record(ctx, "c1", []Sample{
		{Endpoint: "a", At: 1000, Up: true, LatencyMs: 2, DBSize: 100, Quota: 1000, Reads: f(4), HasMetrics: true},
		{Endpoint: "b", At: 1000, ErrorCode: "timeout"},
	}, []Event{{At: 1000, Kind: EventDown, Endpoint: "b", Detail: "timeout"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Record(ctx, "c1", []Sample{
		{Endpoint: "a", At: 3000, Up: true, LatencyMs: 4, DBSize: 120, Reads: f(6)},
		{Endpoint: "b", At: 3000, Up: true, LatencyMs: 10},
	}, []Event{{At: 3000, Kind: EventUp, Endpoint: "b"}})
	_ = st.Record(ctx, "c2", []Sample{{Endpoint: "a", At: 3000, Up: true}}, nil)

	series, err := st.Series(ctx, "c1", 0, 10_000)
	if err != nil || len(series) != 2 {
		t.Fatalf("séries %v %+v", err, series)
	}
	pa := series[0].Points[0]
	if series[0].Endpoint != "a" || pa.N != 2 || *pa.LatencyMs != 3 || *pa.DBSize != 120 || *pa.Reads != 5 || *pa.Quota != 1000 {
		t.Fatalf("ponto a: %+v", pa)
	}
	pb := series[1].Points[0]
	if pb.Up != 0.5 || *pb.LatencyMs != 10 || pb.DBSize == nil || *pb.DBSize != 0 {
		t.Fatalf("ponto b (latência só de quando respondeu): %+v", pb)
	}
	up, _ := st.Uptimes(ctx, "c1", 0)
	if up["b"].Pct != 50 || up["a"].Samples != 2 {
		t.Fatalf("uptime %+v", up)
	}
	latest, _ := st.Latest(ctx, "c1")
	if len(latest) != 2 || latest[0].At != 3000 || latest[0].DBSize != 120 || latest[0].Quota != 0 || *latest[0].Reads != 6 {
		t.Fatalf("última: %+v", latest)
	}
	out, _ := st.Outages(ctx, "c1", 0)
	if len(out) != 1 || out[0].Start != 1000 || out[0].End != 3000 {
		t.Fatalf("quedas %+v", out)
	}
	evs, _ := st.Events(ctx, "c1", 0)
	if len(evs) != 2 || evs[0].Kind != EventUp {
		t.Fatalf("eventos %+v", evs)
	}
	if err := st.Prune(ctx, 2000); err != nil {
		t.Fatal(err)
	}
	if up, _ := st.Uptimes(ctx, "c1", 0); up["a"].Samples != 1 {
		t.Fatalf("retenção: %+v", up)
	}
	_ = st.DeleteConnection(ctx, "c1")
	if s, _ := st.Series(ctx, "c1", 0, 1000); len(s) != 0 {
		t.Fatal("conexão apagada ainda tem série")
	}
	if s, _ := st.Series(ctx, "c2", 0, 1000); len(s) != 1 {
		t.Fatal("apagou outra conexão")
	}
}
