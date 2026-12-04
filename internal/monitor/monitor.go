// Package monitor é o monitoramento (E13): contadores Prometheus viram
// taxas, regras de endpoint lento e de alertas, e as séries ficam num banco
// SQLite local — só o que o app coletou enquanto estava aberto.
package monitor

import (
	"math"
	"sort"
	"strings"

	"etcdstudio/internal/admin"
)

// Sample é uma coleta de um endpoint. Campos de métricas são nil quando o
// endpoint não serve /metrics ou ainda não há coleta anterior para a taxa.
type Sample struct {
	Endpoint  string  `json:"endpoint"`
	At        int64   `json:"at"` // unix ms
	Up        bool    `json:"up"`
	LatencyMs float64 `json:"latencyMs"` // tempo do Status medido pelo app
	ErrorCode string  `json:"errorCode,omitempty"`
	MemberID  string  `json:"memberId"`
	DBSize    int64   `json:"dbSize"`
	DBInUse   int64   `json:"dbInUse"`
	Quota     int64   `json:"quota"` // 0: desconhecida
	Revision  int64   `json:"revision"`
	RaftTerm  uint64  `json:"raftTerm"`
	LeaderID  string  `json:"leaderId"`
	IsLeader  bool    `json:"isLeader"`
	// HasMetrics: o /metrics respondeu nesta coleta.
	HasMetrics bool     `json:"hasMetrics"`
	Reads      *float64 `json:"reads"`    // requisições de leitura/s
	Writes     *float64 `json:"writes"`   // requisições de escrita/s
	CPU        *float64 `json:"cpu"`      // % de um núcleo
	MemBytes   *float64 `json:"memBytes"` // memória residente
	FsyncMs    *float64 `json:"fsyncMs"`  // média do fsync do WAL no intervalo
	CommitMs   *float64 `json:"commitMs"` // média do commit do backend no intervalo
	Pending    *float64 `json:"pending"`  // propostas pendentes
}

// Counters são os contadores cumulativos lidos do /metrics de um endpoint.
type Counters struct {
	At                     int64
	Reads, Writes          float64
	HasOps                 bool
	CPUSeconds             float64
	HasCPU                 bool
	FsyncSum, FsyncCount   float64
	CommitSum, CommitCount float64
	HasDisk                bool
	MemBytes               float64
	HasMem                 bool
	Pending                float64
	HasPending             bool
	Quota                  float64
}

// Métodos gRPC do KV contados como leitura e escrita. Txn conta como
// escrita (pode ser só leitura, mas o etcd não separa).
var (
	readMethods  = map[string]bool{"Range": true}
	writeMethods = map[string]bool{"Put": true, "DeleteRange": true, "Txn": true}
)

// CountersOf lê os contadores do formato texto do Prometheus. ok é falso
// se o corpo não tem nenhuma amostra (não é /metrics do etcd).
//
// Leituras e escritas vêm de grpc_server_handled_total (requisições que
// este membro recebeu: a soma dos membros é a taxa do cluster); sem ele,
// dos contadores do MVCC (escritas aplicadas — iguais em todos os membros).
func CountersOf(body []byte, at int64) (c Counters, ok bool) {
	c.At = at
	var grpcR, grpcW, mvccR, mvccW float64
	var hasGRPC, hasMVCC bool
	n := 0
	admin.EachSample(body, func(s admin.Sample) {
		n++
		switch s.Name {
		case "grpc_server_handled_total":
			if !strings.Contains(s.Labels, `grpc_service="etcdserverpb.KV"`) {
				return
			}
			m := label(s.Labels, "grpc_method")
			switch {
			case readMethods[m]:
				grpcR += s.Value
				hasGRPC = true
			case writeMethods[m]:
				grpcW += s.Value
				hasGRPC = true
			}
		case "etcd_mvcc_range_total", "etcd_debugging_mvcc_range_total":
			mvccR += s.Value
			hasMVCC = true
		case "etcd_mvcc_put_total", "etcd_mvcc_delete_total", "etcd_mvcc_txn_total",
			"etcd_debugging_mvcc_put_total", "etcd_debugging_mvcc_delete_total", "etcd_debugging_mvcc_txn_total":
			mvccW += s.Value
			hasMVCC = true
		case "process_cpu_seconds_total":
			c.CPUSeconds, c.HasCPU = s.Value, true
		case "process_resident_memory_bytes":
			c.MemBytes, c.HasMem = s.Value, true
		case "etcd_server_proposals_pending":
			c.Pending, c.HasPending = s.Value, true
		case "etcd_server_quota_backend_bytes":
			c.Quota = s.Value
		case "etcd_disk_wal_fsync_duration_seconds_sum":
			c.FsyncSum += s.Value
			c.HasDisk = true
		case "etcd_disk_wal_fsync_duration_seconds_count":
			c.FsyncCount += s.Value
		case "etcd_disk_backend_commit_duration_seconds_sum":
			c.CommitSum += s.Value
		case "etcd_disk_backend_commit_duration_seconds_count":
			c.CommitCount += s.Value
		}
	})
	switch {
	case hasGRPC:
		c.Reads, c.Writes, c.HasOps = grpcR, grpcW, true
	case hasMVCC:
		c.Reads, c.Writes, c.HasOps = mvccR, mvccW, true
	}
	return c, n > 0
}

// label extrai o valor de um rótulo (formato name="valor",...).
func label(labels, name string) string {
	i := strings.Index(labels, name+`="`)
	if i < 0 || (i > 0 && labels[i-1] != ',' && labels[i-1] != ' ') {
		return ""
	}
	rest := labels[i+len(name)+2:]
	if j := strings.IndexByte(rest, '"'); j >= 0 {
		return rest[:j]
	}
	return ""
}

// ApplyRates preenche as taxas da amostra a partir de duas leituras dos
// contadores. Contador que diminuiu (processo reiniciou) não vira taxa.
func ApplyRates(s *Sample, prev, cur Counters) {
	if cur.HasMem {
		s.MemBytes = ptr(cur.MemBytes)
	}
	if cur.HasPending {
		s.Pending = ptr(cur.Pending)
	}
	dt := float64(cur.At-prev.At) / 1000
	if prev.At == 0 || dt <= 0 {
		return
	}
	rate := func(has, prevHas bool, a, b float64) *float64 {
		if !has || !prevHas || b < a {
			return nil
		}
		return ptr((b - a) / dt)
	}
	s.Reads = rate(cur.HasOps, prev.HasOps, prev.Reads, cur.Reads)
	s.Writes = rate(cur.HasOps, prev.HasOps, prev.Writes, cur.Writes)
	if r := rate(cur.HasCPU, prev.HasCPU, prev.CPUSeconds, cur.CPUSeconds); r != nil {
		s.CPU = ptr(*r * 100)
	}
	avg := func(s0, s1, c0, c1 float64) *float64 {
		if !cur.HasDisk || !prev.HasDisk || c1 <= c0 || s1 < s0 {
			return nil // sem operação no intervalo: média indefinida
		}
		return ptr((s1 - s0) / (c1 - c0) * 1000)
	}
	s.FsyncMs = avg(prev.FsyncSum, cur.FsyncSum, prev.FsyncCount, cur.FsyncCount)
	s.CommitMs = avg(prev.CommitSum, cur.CommitSum, prev.CommitCount, cur.CommitCount)
}

func ptr(v float64) *float64 { return &v }

// Regras de endpoint lento, sobre a mediana das últimas SlowWindow coletas.
const (
	SlowWindow = 5
	// SlowFactor: lento se a mediana for SlowFactor vezes a dos outros…
	SlowFactor = 3.0
	// SlowMinMs: …e passar disso (evita "lento" em 3 ms contra 1 ms).
	SlowMinMs = 50.0
	// SlowAbsMs: lento sempre a partir daqui, mesmo sem comparação.
	SlowAbsMs = 1000.0
)

// Median das amostras (0 se vazio).
func Median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	m := len(s) / 2
	if len(s)%2 == 1 {
		return s[m]
	}
	return (s[m-1] + s[m]) / 2
}

// SlowEndpoints devolve os endpoints lentos e a mediana de cada um, a
// partir das latências recentes (só coletas em que respondeu).
func SlowEndpoints(recent map[string][]float64) map[string]float64 {
	med := map[string]float64{}
	for ep, xs := range recent {
		if len(xs) > 0 {
			med[ep] = Median(xs)
		}
	}
	out := map[string]float64{}
	for ep, m := range med {
		if m >= SlowAbsMs {
			out[ep] = m
			continue
		}
		var others []float64
		for o, om := range med {
			if o != ep {
				others = append(others, om)
			}
		}
		if len(others) > 0 && m >= SlowMinMs && m >= SlowFactor*Median(others) {
			out[ep] = m
		}
	}
	return out
}

// Severidades dos alertas.
const (
	SevDanger  = "danger"
	SevWarning = "warning"
)

// Códigos dos alertas (chave i18n monitor.alert.<code>).
const (
	AlertUnreachable   = "unreachable"    // nenhum endpoint respondeu
	AlertNoQuorum      = "no_quorum"      // leitura linearizável falhou
	AlertNoLeader      = "no_leader"      // quem responde não vê líder
	AlertEndpointDown  = "endpoint_down"  // um endpoint não respondeu
	AlertAlarm         = "alarm"          // NOSPACE, CORRUPT
	AlertQuota         = "quota_high"     // banco perto da quota
	AlertLeaderChanged = "leader_changed" // troca de líder recente
	AlertSlow          = "slow_endpoint"
)

// Limites de alerta.
const (
	QuotaWarnPct   = 80.0
	QuotaDangerPct = 95.0
	// LeaderChangeWindowMs: por quanto tempo uma troca de líder fica em alerta.
	LeaderChangeWindowMs = 10 * 60 * 1000
)

// Alert é um alerta visual ativo.
type Alert struct {
	Code     string  `json:"code"`
	Severity string  `json:"severity"`
	Endpoint string  `json:"endpoint,omitempty"`
	Detail   string  `json:"detail,omitempty"`
	Value    float64 `json:"value,omitempty"`
	Since    int64   `json:"since,omitempty"` // unix ms
}

// Alarm é um alarme ativo no cluster.
type Alarm struct {
	MemberID string
	Type     string
}

// Input é o estado avaliado pelas regras de alerta.
type Input struct {
	Now       int64
	Endpoints []Sample // última coleta de cada endpoint
	// QuorumKnown: houve a leitura linearizável; Quorum: ela funcionou.
	QuorumKnown, Quorum bool
	Alarms              []Alarm
	LastLeaderChange    int64              // 0: nenhuma vista
	Slow                map[string]float64 // de SlowEndpoints
	DownSince           map[string]int64
}

// Evaluate aplica as regras e devolve os alertas, os graves primeiro.
func Evaluate(in Input) []Alert {
	out := []Alert{}
	if len(in.Endpoints) == 0 {
		return out
	}
	up := 0
	leaderSeen := false
	var quotaEp string
	quotaPct := -1.0
	for _, s := range in.Endpoints {
		if !s.Up {
			out = append(out, Alert{Code: AlertEndpointDown, Severity: SevDanger, Endpoint: s.Endpoint, Detail: s.ErrorCode, Since: in.DownSince[s.Endpoint]})
			continue
		}
		up++
		leaderSeen = leaderSeen || s.LeaderID != ""
		if s.Quota > 0 {
			if p := float64(s.DBSize) / float64(s.Quota) * 100; p > quotaPct {
				quotaPct, quotaEp = p, s.Endpoint
			}
		}
	}
	if up == 0 {
		return []Alert{{Code: AlertUnreachable, Severity: SevDanger, Since: minSince(in.DownSince)}}
	}
	if in.QuorumKnown && !in.Quorum {
		out = append(out, Alert{Code: AlertNoQuorum, Severity: SevDanger})
	}
	if !leaderSeen {
		out = append(out, Alert{Code: AlertNoLeader, Severity: SevDanger})
	}
	for _, a := range in.Alarms {
		out = append(out, Alert{Code: AlertAlarm, Severity: SevDanger, Detail: a.Type, Endpoint: a.MemberID})
	}
	if quotaPct >= QuotaWarnPct {
		sev := SevWarning
		if quotaPct >= QuotaDangerPct {
			sev = SevDanger
		}
		out = append(out, Alert{Code: AlertQuota, Severity: sev, Endpoint: quotaEp, Value: math.Round(quotaPct*10) / 10})
	}
	if in.LastLeaderChange > 0 && in.Now-in.LastLeaderChange < LeaderChangeWindowMs {
		out = append(out, Alert{Code: AlertLeaderChanged, Severity: SevWarning, Since: in.LastLeaderChange})
	}
	slow := make([]string, 0, len(in.Slow))
	for ep := range in.Slow {
		slow = append(slow, ep)
	}
	sort.Strings(slow)
	for _, ep := range slow {
		out = append(out, Alert{Code: AlertSlow, Severity: SevWarning, Endpoint: ep, Value: math.Round(in.Slow[ep])})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Severity == SevDanger && out[j].Severity != SevDanger })
	return out
}

func minSince(m map[string]int64) int64 {
	var v int64
	for _, t := range m {
		if t > 0 && (v == 0 || t < v) {
			v = t
		}
	}
	return v
}
