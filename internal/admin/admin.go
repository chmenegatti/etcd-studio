// Package admin tem a lógica pura da administração do cluster (E12):
// quorum, impacto de mudanças de membros, saúde e leitura das métricas
// Prometheus. Não fala com o etcd nem com o Wails.
package admin

import (
	"bufio"
	"bytes"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Quorum resume quantos membros votantes o cluster tem e quantos podem cair.
type Quorum struct {
	Voters        int `json:"voters"`
	Learners      int `json:"learners"`
	Quorum        int `json:"quorum"`    // votantes necessários
	Tolerance     int `json:"tolerance"` // quantos podem cair com todos de pé ((n-1)/2)
	HealthyVoters int `json:"healthyVoters"`
	// UnknownVoters: votantes cuja saúde o app não consegue ver daqui
	// (URL anunciada fora do alcance da conexão). Não contam como caídos.
	UnknownVoters int `json:"unknownVoters"`
	// Exact: a saúde de todos os votantes é conhecida; só então as contas
	// de "pode perder" e de impacto são certas.
	Exact bool `json:"exact"`
	// CanLose: quantos votantes ainda podem cair agora (saudáveis - quorum).
	// Com votantes desconhecidos é um piso. Negativo e exato: sem quorum.
	CanLose int `json:"canLose"`
	// HasQuorum: pelas contas, ou (no painel) por uma leitura linearizável.
	HasQuorum bool `json:"hasQuorum"`
}

// Member é o mínimo que o cálculo de quorum precisa saber de um membro.
type Member struct {
	ID      string
	Learner bool
	Healthy bool // respondeu ao Status agora
	// Unknown: não foi possível ver daqui (não é o mesmo que caído).
	Unknown bool
}

// QuorumOf calcula o quorum dos membros.
func QuorumOf(ms []Member) Quorum {
	var q Quorum
	for _, m := range ms {
		if m.Learner {
			q.Learners++
			continue
		}
		q.Voters++
		switch {
		case m.Healthy:
			q.HealthyVoters++
		case m.Unknown:
			q.UnknownVoters++
		}
	}
	if q.Voters > 0 {
		q.Quorum = q.Voters/2 + 1
		q.Tolerance = (q.Voters - 1) / 2
	}
	q.Exact = q.UnknownVoters == 0
	q.CanLose = q.HealthyVoters - q.Quorum
	q.HasQuorum = q.Voters > 0 && q.CanLose >= 0
	return q
}

// Impact é o efeito de uma mudança de membros sobre o quorum.
type Impact struct {
	Before Quorum `json:"before"`
	After  Quorum `json:"after"`
	// Uncertain: há votantes que o app não vê; as contas abaixo não são
	// certas e quem decide é o etcd (--strict-reconfig-check).
	Uncertain bool `json:"uncertain"`
	// LosesQuorum: depois da mudança os votantes saudáveis não bastam
	// (só afirmado quando a saúde de todos é conhecida).
	LosesQuorum bool `json:"losesQuorum"`
	// ReducesTolerance: depois da mudança menos membros podem cair.
	ReducesTolerance bool `json:"reducesTolerance"`
	// LastVoter: remover deixaria o cluster sem votantes (sempre recusado).
	LastVoter bool `json:"lastVoter"`
	IsLeader  bool `json:"isLeader"`
	IsLearner bool `json:"isLearner"`
	// Unhealthy: o membro removido sabidamente não responde (remover um
	// membro morto é o uso normal e não piora nada).
	Unhealthy bool `json:"unhealthy"`
}

// RemovalImpact calcula o efeito de remover o membro id.
func RemovalImpact(ms []Member, id string, leaderID string) (Impact, bool) {
	var rest []Member
	var target *Member
	for i := range ms {
		if ms[i].ID == id {
			target = &ms[i]
			continue
		}
		rest = append(rest, ms[i])
	}
	if target == nil {
		return Impact{}, false
	}
	im := Impact{Before: QuorumOf(ms), After: QuorumOf(rest), IsLeader: id == leaderID, IsLearner: target.Learner, Unhealthy: !target.Healthy && !target.Unknown}
	if !target.Learner {
		im.LastVoter = im.After.Voters == 0
		im.Uncertain = !im.Before.Exact
		if !im.Uncertain {
			im.LosesQuorum = !im.LastVoter && im.Before.HasQuorum && !im.After.HasQuorum
			im.ReducesTolerance = im.After.CanLose < im.Before.CanLose
		}
	}
	return im, true
}

// AdditionImpact calcula o efeito de adicionar um membro que ainda não está
// rodando (o caso normal: adiciona no cluster e depois sobe o processo).
func AdditionImpact(ms []Member, learner bool) Impact {
	after := append(append([]Member(nil), ms...), Member{ID: "new", Learner: learner})
	im := Impact{Before: QuorumOf(ms), After: QuorumOf(after), IsLearner: learner}
	if !learner {
		im.Uncertain = !im.Before.Exact
		if !im.Uncertain {
			im.LosesQuorum = im.Before.HasQuorum && !im.After.HasQuorum
			im.ReducesTolerance = im.After.CanLose < im.Before.CanLose
		}
	}
	return im
}

// Health de um endpoint, como o `etcdctl endpoint health`.
type Health struct {
	Endpoint string `json:"endpoint"`
	Healthy  bool   `json:"healthy"`
	// Source: "http" (/health do próprio etcd) ou "status" (sem HTTP:
	// deduzido do Status — respondeu, tem líder, sem erros).
	Source    string `json:"source"`
	Reason    string `json:"reason"`
	LatencyMs int64  `json:"latencyMs"`
}

// ParseHealth lê a resposta do /health ({"health":"true","reason":""}).
func ParseHealth(body []byte) (healthy bool, reason string, ok bool) {
	var h struct {
		Health string `json:"health"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(bytes.TrimSpace(body), &h) != nil || h.Health == "" {
		return false, "", false
	}
	return h.Health == "true", h.Reason, true
}

// Fragmentation é o espaço que a desfragmentação devolveria.
type Fragmentation struct {
	Endpoint   string  `json:"endpoint"`
	DBSize     int64   `json:"dbSize"`
	InUse      int64   `json:"inUse"`
	Free       int64   `json:"free"`    // dbSize - inUse
	FreePct    float64 `json:"freePct"` // 0–100
	Recommend  bool    `json:"recommend"`
	QuotaPct   float64 `json:"quotaPct"` // uso da quota (0 se desconhecida)
	NearQuota  bool    `json:"nearQuota"`
	QuotaBytes int64   `json:"quotaBytes"`
}

// Limiares da recomendação de desfragmentação: metade do arquivo livre e
// pelo menos 64 MiB a ganhar (abaixo disso o bloqueio do membro não compensa);
// ou perto da quota (80%), quando qualquer espaço devolvido importa.
const (
	RecommendFreePct = 50
	RecommendMinFree = 64 << 20
	NearQuotaPct     = 80
)

// FragmentationOf calcula a fragmentação de um banco.
func FragmentationOf(endpoint string, dbSize, inUse, quota int64) Fragmentation {
	f := Fragmentation{Endpoint: endpoint, DBSize: dbSize, InUse: inUse, QuotaBytes: quota}
	if dbSize > 0 && inUse <= dbSize {
		f.Free = dbSize - inUse
		f.FreePct = round1(float64(f.Free) * 100 / float64(dbSize))
	}
	if quota > 0 {
		f.QuotaPct = round1(float64(dbSize) * 100 / float64(quota))
		f.NearQuota = f.QuotaPct >= NearQuotaPct
	}
	f.Recommend = f.Free > 0 && (f.FreePct >= RecommendFreePct && f.Free >= RecommendMinFree || f.NearQuota && f.Free >= dbSize/10)
	return f
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// MetricFamily é uma família de métricas Prometheus.
type MetricFamily struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"` // counter, gauge, histogram, summary, untyped
	Help    string   `json:"help"`
	Samples []Sample `json:"samples"` // até MaxSamples
	Total   int      `json:"total"`   // amostras na família
}

// Sample é uma linha de amostra.
type Sample struct {
	Name   string  `json:"name"` // com sufixo (_bucket, _sum, _count)
	Labels string  `json:"labels"`
	Value  float64 `json:"value"`
}

// MaxSamples por família (histogramas de gRPC têm milhares de linhas).
const MaxSamples = 40

// ParseMetrics lê o formato texto do Prometheus. Linhas que não entende são
// ignoradas (o endpoint é de terceiros; não confiar no formato). totals soma
// todas as amostras de cada nome (inclusive além de MaxSamples).
func ParseMetrics(body []byte) (families []MetricFamily, totals map[string]float64) {
	totals = map[string]float64{}
	fams := map[string]*MetricFamily{}
	get := func(name string) *MetricFamily {
		f := fams[name]
		if f == nil {
			f = &MetricFamily{Name: name, Type: "untyped", Samples: []Sample{}}
			fams[name] = f
		}
		return f
	}
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			fields := strings.SplitN(strings.TrimSpace(line[1:]), " ", 3)
			if len(fields) < 3 {
				continue
			}
			switch fields[0] {
			case "HELP":
				get(fields[1]).Help = fields[2]
			case "TYPE":
				get(fields[1]).Type = fields[2]
			}
			continue
		}
		s, ok := parseSample(line)
		if !ok {
			continue
		}
		f := fams[familyOf(s.Name, fams)]
		if f == nil {
			f = get(s.Name)
		}
		f.Total++
		totals[s.Name] += s.Value
		if len(f.Samples) < MaxSamples {
			f.Samples = append(f.Samples, s)
		}
	}
	out := make([]MetricFamily, 0, len(fams))
	for _, f := range fams {
		if f.Total > 0 {
			out = append(out, *f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, totals
}

// EachSample chama fn para cada amostra do formato texto do Prometheus (com
// os rótulos crus), sem montar famílias: usado pela coleta periódica.
func EachSample(body []byte, fn func(Sample)) {
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		if s, ok := parseSample(line); ok {
			fn(s)
		}
	}
}

func familyOf(name string, fams map[string]*MetricFamily) string {
	if fams[name] != nil {
		return name
	}
	for _, suf := range []string{"_bucket", "_sum", "_count", "_total", "_created"} {
		if base, ok := strings.CutSuffix(name, suf); ok && fams[base] != nil {
			return base
		}
	}
	return name
}

func parseSample(line string) (Sample, bool) {
	var s Sample
	var rest string
	if i := strings.IndexAny(line, "{ "); i < 0 {
		return s, false
	} else if line[i] == '{' {
		j := closingBrace(line, i)
		if j < 0 {
			return s, false
		}
		s.Name, s.Labels, rest = line[:i], line[i+1:j], strings.TrimSpace(line[j+1:])
	} else {
		s.Name, rest = line[:i], strings.TrimSpace(line[i+1:])
	}
	val, _, _ := strings.Cut(rest, " ") // descarta o timestamp opcional
	v, err := strconv.ParseFloat(val, 64)
	if err != nil || s.Name == "" {
		return s, false
	}
	s.Value = v
	return s, true
}

// closingBrace acha o "}" que fecha os rótulos, respeitando aspas.
func closingBrace(line string, open int) int {
	inQuote, esc := false, false
	for i := open + 1; i < len(line); i++ {
		c := line[i]
		switch {
		case esc:
			esc = false
		case c == '\\':
			esc = true
		case c == '"':
			inQuote = !inQuote
		case c == '}' && !inQuote:
			return i
		}
	}
	return -1
}

// Highlight é uma métrica conhecida resumida para o painel.
type Highlight struct {
	Key   string  `json:"key"` // chave i18n (metric.<key>)
	Value float64 `json:"value"`
	Unit  string  `json:"unit"` // bytes, seconds, count, bool
}

// Highlights extrai as métricas do etcd que interessam a quem administra,
// das somas de ParseMetrics. Médias de histogramas vêm de _sum/_count (desde
// que o processo subiu).
func Highlights(totals map[string]float64) []Highlight {
	var out []Highlight
	add := func(key, name, unit string) {
		if v, ok := totals[name]; ok {
			out = append(out, Highlight{key, v, unit})
		}
	}
	avg := func(key, name string) {
		s, ok1 := totals[name+"_sum"]
		c, ok2 := totals[name+"_count"]
		if ok1 && ok2 && c > 0 {
			out = append(out, Highlight{key, s / c, "seconds"})
		}
	}
	add("hasLeader", "etcd_server_has_leader", "bool")
	add("leaderChanges", "etcd_server_leader_changes_seen_total", "count")
	add("proposalsCommitted", "etcd_server_proposals_committed_total", "count")
	add("proposalsPending", "etcd_server_proposals_pending", "count")
	add("proposalsFailed", "etcd_server_proposals_failed_total", "count")
	add("dbTotal", "etcd_mvcc_db_total_size_in_bytes", "bytes")
	add("dbInUse", "etcd_mvcc_db_total_size_in_use_in_bytes", "bytes")
	add("quota", "etcd_server_quota_backend_bytes", "bytes")
	add("keys", "etcd_debugging_mvcc_keys_total", "count")
	add("watchers", "etcd_debugging_mvcc_watcher_total", "count")
	avg("walFsync", "etcd_disk_wal_fsync_duration_seconds")
	avg("backendCommit", "etcd_disk_backend_commit_duration_seconds")
	add("memory", "process_resident_memory_bytes", "bytes")
	add("openFds", "process_open_fds", "count")
	return out
}
