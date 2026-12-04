package service

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/monitor"
	"etcdstudio/internal/settings"
)

// MonitorService é o monitoramento (E13): enquanto o app está aberto, coleta
// de cada conexão conectada a saúde e a latência de cada endpoint (medidas
// pelo app) e, se o endpoint servir /metrics, as taxas e a utilização.
// Guarda as séries no SQLite local (retenção configurável) e avisa o
// frontend dos alertas a cada coleta.
type MonitorService struct {
	sessions *etcd.Manager
	store    *monitor.Store
	emit     func(MonitorUpdate)
	log      *slog.Logger
	now      func() time.Time

	// endpointsOf: endpoints atuais da conexão (configuração), para o painel
	// com a conexão fechada não mostrar endpoint que já saiu dela.
	endpointsOf func(connID string) []string

	// rec serializa "conferir que a coleta vale + gravar" com limpar/excluir:
	// coleta em andamento não regrava o que acabou de ser apagado.
	rec   sync.Mutex
	mu    sync.Mutex
	cfg   settings.Monitor
	conns map[string]*monitorConn
	wake  chan struct{}
	// cache das séries e da disponibilidade por conexão e período: o painel
	// relê a cada coleta, e 7 dias de séries custam centenas de ms.
	cache map[string]seriesCache
}

type seriesCache struct {
	at     int64
	series []monitor.Series
	uptime map[string]monitor.Uptime
}

// EventMonitorUpdate: terminou uma coleta (ou a coleta da conexão parou).
const EventMonitorUpdate = "monitor:update"

// MonitorUpdate leva os alertas atuais de uma conexão.
type MonitorUpdate struct {
	ConnID string          `json:"connId"`
	At     int64           `json:"at"`
	Alerts []monitor.Alert `json:"alerts"`
	// Stopped: a coleta desta conexão parou (desconectou ou foi desligada).
	Stopped bool `json:"stopped"`
	// Manual: coleta pedida com a coleta automática desligada — os alertas
	// ficam só no painel (sem selo nem aviso, que ficariam velhos).
	Manual bool `json:"manual"`
}

// monitorConn é o estado em memória da coleta de uma conexão.
type monitorConn struct {
	running   bool
	lastRun   time.Time
	prev      map[string]monitor.Counters
	lastUp    map[string]bool
	downSince map[string]int64
	recent    map[string][]float64
	leaderID  string
	lastLead  int64
	alarms    map[string]monitor.Alarm // nil: ainda não lidos
	quorum    *bool
	latest    []monitor.Sample
	alerts    []monitor.Alert
	slow      map[string]float64
	// metricsErr: código do erro quando nenhum endpoint serviu /metrics.
	metricsErr string
	at         int64
}

func newMonitorConn() *monitorConn {
	return &monitorConn{prev: map[string]monitor.Counters{}, lastUp: map[string]bool{}, downSince: map[string]int64{},
		recent: map[string][]float64{}, slow: map[string]float64{}}
}

func NewMonitorService(s *etcd.Manager, st *monitor.Store, cfg settings.Monitor, emit func(MonitorUpdate), log *slog.Logger) *MonitorService {
	if emit == nil {
		emit = func(MonitorUpdate) {}
	}
	return &MonitorService{sessions: s, store: st, emit: emit, log: log, now: time.Now, cfg: cfg,
		conns: map[string]*monitorConn{}, wake: make(chan struct{}, 1), cache: map[string]seriesCache{}}
}

// pruneEvery: de quanto em quanto tempo aplica a retenção.
const pruneEvery = time.Hour

// StartMonitor inicia o laço de coleta; a função devolvida o encerra e
// marca a parada em cada conexão (fecha as quedas abertas como "fim não
// visto"). Funções, e não métodos: métodos do serviço viram bindings.
func StartMonitor(m *MonitorService) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		lastPrune := time.Time{}
		for {
			m.mu.Lock()
			cfg := m.cfg
			m.mu.Unlock()
			if time.Since(lastPrune) >= pruneEvery {
				lastPrune = time.Now()
				before := m.now().Add(-time.Duration(cfg.RetentionDays) * 24 * time.Hour).UnixMilli()
				if err := m.store.Prune(ctx, before); err != nil && ctx.Err() == nil {
					m.log.Warn("monitoramento: retenção", "err", err)
				}
			}
			m.tick(ctx, cfg)
			select {
			case <-ctx.Done():
				return
			case <-m.wake:
			case <-time.After(time.Duration(cfg.IntervalSec) * time.Second):
			}
		}
	}()
	return func() {
		cancel()
		<-done
		m.stopAll()
	}
}

// ConfigureMonitor aplica a preferência (ligar, intervalo, retenção).
func ConfigureMonitor(m *MonitorService, cfg settings.Monitor) {
	m.mu.Lock()
	changed := m.cfg != cfg
	m.cfg = cfg
	m.mu.Unlock()
	if !cfg.Enabled {
		m.stopAll()
	}
	if changed {
		m.kick()
	}
}

// NotifyMonitor recebe os eventos de estado das sessões: coleta logo ao
// conectar e marca a parada ao desconectar.
func NotifyMonitor(m *MonitorService, ev etcd.StatusEvent) {
	switch ev.State {
	case etcd.StateConnected:
		m.kick()
	case etcd.StateDisconnected:
		m.stop(ev.ID)
	}
}

// SetMonitorEndpoints informa como obter os endpoints atuais de uma conexão.
func SetMonitorEndpoints(m *MonitorService, fn func(connID string) []string) {
	m.mu.Lock()
	m.endpointsOf = fn
	m.mu.Unlock()
}

// ForgetMonitor apaga as séries de uma conexão excluída.
func ForgetMonitor(m *MonitorService, connID string) error {
	m.rec.Lock()
	defer m.rec.Unlock()
	m.mu.Lock()
	delete(m.conns, connID)
	clear(m.cache)
	m.mu.Unlock()
	return m.store.DeleteConnection(context.Background(), connID)
}

func (m *MonitorService) kick() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// tick dispara a coleta de cada sessão aberta que não esteja coletando e
// cuja última coleta tenha sido há pelo menos meio intervalo (o "conectou"
// acorda o laço sem duplicar a coleta das outras).
func (m *MonitorService) tick(ctx context.Context, cfg settings.Monitor) {
	open := map[string]bool{}
	for _, st := range m.sessions.Statuses() {
		if st.State != etcd.StateDisconnected && st.State != etcd.StateConnecting {
			open[st.ID] = true
		}
	}
	m.mu.Lock()
	var stale []string
	for id := range m.conns {
		if !open[id] {
			stale = append(stale, id)
		}
	}
	m.mu.Unlock()
	for _, id := range stale {
		m.stop(id)
	}
	if !cfg.Enabled {
		return
	}
	half := time.Duration(cfg.IntervalSec) * time.Second / 2
	for id := range open {
		sess := m.sessions.Get(id)
		if sess == nil {
			continue
		}
		m.mu.Lock()
		c := m.conns[id]
		if c == nil {
			c = newMonitorConn()
			m.conns[id] = c
		}
		skip := c.running || time.Since(c.lastRun) < half
		if !skip {
			c.running, c.lastRun = true, time.Now()
		}
		m.mu.Unlock()
		if !skip {
			go func() {
				m.collect(ctx, id, sess, c)
				m.mu.Lock()
				c.running = false
				m.mu.Unlock()
			}()
		}
	}
}

// stop encerra a coleta de uma conexão: grava a parada (se havia coleta)
// e avisa o frontend que os alertas dela saíram.
func (m *MonitorService) stop(id string) {
	m.mu.Lock()
	c := m.conns[id]
	delete(m.conns, id)
	m.mu.Unlock()
	if c == nil {
		return
	}
	at := m.now().UnixMilli()
	if c.at > 0 {
		if err := m.store.Record(context.Background(), id, nil, []monitor.Event{{At: at, Kind: monitor.EventStop}}); err != nil {
			m.log.Warn("monitoramento: gravar parada", "conn", id, "err", err)
		}
	}
	m.emit(MonitorUpdate{ConnID: id, At: at, Alerts: []monitor.Alert{}, Stopped: true})
}

func (m *MonitorService) stopAll() {
	m.mu.Lock()
	ids := slices.Collect(maps.Keys(m.conns))
	m.mu.Unlock()
	for _, id := range ids {
		m.stop(id)
	}
}

// quorumRead: uma leitura linearizável funcionou (ou foi negada por
// permissão — também passou pelo raft), logo o cluster tem quorum.
func quorumRead(ctx context.Context, sess *etcd.Session) bool {
	cctx, cancel := context.WithTimeout(ctx, sessTimeout(sess))
	defer cancel()
	_, err := sess.KV.Get(cctx, "\x00", clientv3.WithCountOnly())
	return err == nil || domain.CodeOf(etcd.Classify(err)) == domain.CodePermissionDenied
}

// collect faz uma coleta: Status de cada endpoint (a latência é a do app),
// alarmes, leitura de quorum e /metrics de quem respondeu; grava amostras
// e mudanças de estado e avisa os alertas.
func (m *MonitorService) collect(ctx context.Context, id string, sess *etcd.Session, c *monitorConn) {
	at := m.now().UnixMilli()
	var eps []etcd.EndpointStatus
	var alarms []etcd.Alarm
	var alarmsErr error
	var quorum bool
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); eps = sess.EndpointStatuses(ctx) }()
	go func() { defer wg.Done(); alarms, alarmsErr = sess.Alarms(ctx) }()
	go func() { defer wg.Done(); quorum = quorumRead(ctx, sess) }()
	wg.Wait()

	samples := make([]monitor.Sample, len(eps))
	counters := make([]*monitor.Counters, len(eps))
	metricErrs := make([]string, len(eps))
	for i, e := range eps {
		samples[i] = monitor.Sample{Endpoint: e.Endpoint, At: at, Up: e.OK, ErrorCode: e.ErrorCode}
		if !e.OK {
			continue
		}
		s := &samples[i]
		s.LatencyMs = float64(e.LatencyMs)
		s.MemberID, s.LeaderID, s.IsLeader = e.MemberID, e.LeaderID, e.IsLeader
		s.DBSize, s.DBInUse, s.Quota = e.DBSize, e.DBSizeInUse, e.DBSizeQuota
		s.Revision, s.RaftTerm = e.Revision, e.RaftTerm
		wg.Add(1)
		go func(i int, ep string) {
			defer wg.Done()
			body, _, err := sess.HTTPGet(ctx, ep, "/metrics", MaxMetricsBytes)
			if err != nil {
				metricErrs[i] = string(domain.CodeOf(err))
				return
			}
			// hora da resposta, não do início da coleta: o Status de um
			// endpoint morto atrasa a leitura até o tempo limite
			if cn, ok := monitor.CountersOf(body, m.now().UnixMilli()); ok {
				counters[i] = &cn
			} else {
				metricErrs[i] = string(domain.CodeUnsupported)
			}
		}(i, e.Endpoint)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return // app fechando: não grava coleta pela metade
	}

	m.rec.Lock()
	defer m.rec.Unlock()
	m.mu.Lock()
	if m.conns[id] != c { // desconectou ou foi limpo durante a coleta
		m.mu.Unlock()
		return
	}
	manual := !m.cfg.Enabled
	var events []monitor.Event
	c.metricsErr = ""
	anyMetrics := false
	for i := range samples {
		s := &samples[i]
		if cn := counters[i]; cn != nil {
			s.HasMetrics, anyMetrics = true, true
			monitor.ApplyRates(s, c.prev[s.Endpoint], *cn)
			c.prev[s.Endpoint] = *cn
			if s.Quota == 0 && cn.Quota > 0 {
				s.Quota = int64(cn.Quota) // etcd < 3.6: quota só pelas métricas
			}
		} else {
			delete(c.prev, s.Endpoint)
			if metricErrs[i] != "" && c.metricsErr == "" {
				c.metricsErr = metricErrs[i]
			}
		}
		// quedas e voltas (a primeira coleta já registra quem está fora)
		was, known := c.lastUp[s.Endpoint]
		switch {
		case !s.Up && (!known || was):
			events = append(events, monitor.Event{At: at, Kind: monitor.EventDown, Endpoint: s.Endpoint, Detail: s.ErrorCode})
			c.downSince[s.Endpoint] = at
		case s.Up && known && !was:
			events = append(events, monitor.Event{At: at, Kind: monitor.EventUp, Endpoint: s.Endpoint})
			delete(c.downSince, s.Endpoint)
		}
		c.lastUp[s.Endpoint] = s.Up
		if s.Up {
			r := append(c.recent[s.Endpoint], s.LatencyMs)
			if len(r) > monitor.SlowWindow {
				r = r[len(r)-monitor.SlowWindow:]
			}
			c.recent[s.Endpoint] = r
		}
	}
	if anyMetrics {
		c.metricsErr = ""
	}
	// troca de líder: o líder que os endpoints informam mudou
	for _, s := range samples {
		if s.Up && s.LeaderID != "" {
			if c.leaderID != "" && c.leaderID != s.LeaderID {
				events = append(events, monitor.Event{At: at, Kind: monitor.EventLeader, Detail: c.leaderID + "→" + s.LeaderID})
				c.lastLead = at
			}
			c.leaderID = s.LeaderID
			break
		}
	}
	// alarmes que apareceram e sumiram (sem permissão: fica como estava)
	if alarmsErr == nil {
		cur := map[string]monitor.Alarm{}
		for _, a := range alarms {
			cur[a.MemberID+"/"+a.Type] = monitor.Alarm{MemberID: a.MemberID, Type: a.Type}
		}
		for k, a := range cur {
			if _, ok := c.alarms[k]; !ok {
				events = append(events, monitor.Event{At: at, Kind: monitor.EventAlarm, Endpoint: a.MemberID, Detail: a.Type})
			}
		}
		for k, a := range c.alarms {
			if _, ok := cur[k]; !ok {
				events = append(events, monitor.Event{At: at, Kind: monitor.EventAlarmClear, Endpoint: a.MemberID, Detail: a.Type})
			}
		}
		c.alarms = cur
	}
	anyUp := slices.ContainsFunc(samples, func(s monitor.Sample) bool { return s.Up })
	if anyUp { // sem ninguém respondendo, a falha da leitura não diz nada do quorum
		if c.quorum != nil && *c.quorum != quorum {
			kind := monitor.EventQuorumLost
			if quorum {
				kind = monitor.EventQuorumBack
			}
			events = append(events, monitor.Event{At: at, Kind: kind})
		}
		c.quorum = &quorum
	}
	c.slow = monitor.SlowEndpoints(c.recent)
	for ep := range c.slow {
		if !c.lastUp[ep] {
			delete(c.slow, ep) // fora agora: o alerta é de queda, não de lentidão
		}
	}
	in := monitor.Input{Now: at, Endpoints: samples, QuorumKnown: anyUp, Quorum: quorum,
		LastLeaderChange: c.lastLead, Slow: c.slow, DownSince: c.downSince}
	for _, a := range c.alarms {
		in.Alarms = append(in.Alarms, a)
	}
	slices.SortFunc(in.Alarms, func(a, b monitor.Alarm) int {
		if a.MemberID+a.Type < b.MemberID+b.Type {
			return -1
		}
		return 1
	})
	c.alerts = monitor.Evaluate(in)
	c.latest, c.at = samples, at
	alerts := slices.Clone(c.alerts)
	m.mu.Unlock()

	if err := m.store.Record(context.Background(), id, samples, events); err != nil {
		m.log.Warn("monitoramento: gravar coleta", "conn", id, "err", err)
	}
	m.emit(MonitorUpdate{ConnID: id, At: at, Alerts: alerts, Manual: manual})
}

// Períodos do painel (segundos).
var monitorRanges = []int64{15 * 60, 3600, 6 * 3600, 24 * 3600, 7 * 24 * 3600}

// maxPoints: pontos por série no gráfico.
const maxPoints = 240

// EndpointHealth é um endpoint no painel: última coleta e o período.
type EndpointHealth struct {
	monitor.Sample
	Uptime   monitor.Uptime `json:"uptime"`
	MedianMs float64        `json:"medianMs"` // mediana das últimas coletas
	Slow     bool           `json:"slow"`
	Outages  int            `json:"outages"` // quedas no período
}

// MonitorDashboard é o painel de monitoramento de uma conexão.
type MonitorDashboard struct {
	ConnID string `json:"connId"`
	// Connected: sessão aberta; Collecting: e a coleta está ligada.
	Connected  bool               `json:"connected"`
	Collecting bool               `json:"collecting"`
	Config     settings.Monitor   `json:"config"`
	RangeSec   int64              `json:"rangeSec"`
	From       int64              `json:"from"`
	StepMs     int64              `json:"stepMs"`
	Endpoints  []EndpointHealth   `json:"endpoints"`
	Series     []monitor.Series   `json:"series"`
	Outages    []monitor.Outage   `json:"outages"`
	Events     []monitor.Event    `json:"events"`
	Alerts     []monitor.Alert    `json:"alerts"`
	// AlertsAt: coleta de onde vêm os alertas (0: não há alertas atuais —
	// coleta parada ou a primeira ainda não terminou).
	AlertsAt   int64              `json:"alertsAt"`
	HasMetrics bool               `json:"hasMetrics"`
	MetricsErr string             `json:"metricsErr"`
	At         int64              `json:"at"` // última coleta (0: nenhuma)
	Now        int64              `json:"now"`
	Quorum     *bool              `json:"quorum"`
	LeaderID   string             `json:"leaderId"`
	LastLeader int64              `json:"lastLeaderChange"`
	Ranges     []int64            `json:"ranges"`
	Thresholds map[string]float64 `json:"thresholds"`
}

// Dashboard monta o painel: estado atual (da memória se a coleta está
// rodando; senão a última coleta guardada), séries, quedas e eventos do
// período. Funciona com a conexão fechada (só histórico).
func (m *MonitorService) Dashboard(ctx context.Context, connID string, rangeSec int64) (MonitorDashboard, error) {
	if !slices.Contains(monitorRanges, rangeSec) {
		rangeSec = 3600
	}
	m.mu.Lock()
	cfg := m.cfg
	c := m.conns[connID]
	endpointsOf := m.endpointsOf
	var latest []monitor.Sample
	var alerts []monitor.Alert
	var downSince map[string]int64
	slow := map[string]float64{}
	recent := map[string][]float64{}
	d := MonitorDashboard{ConnID: connID, Config: cfg, RangeSec: rangeSec, Ranges: monitorRanges}
	if c != nil && c.at > 0 {
		latest, alerts, downSince = slices.Clone(c.latest), slices.Clone(c.alerts), maps.Clone(c.downSince)
		maps.Copy(slow, c.slow)
		for k, v := range c.recent {
			recent[k] = slices.Clone(v)
		}
		d.MetricsErr, d.At, d.Quorum, d.LeaderID, d.LastLeader = c.metricsErr, c.at, c.quorum, c.leaderID, c.lastLead
		d.AlertsAt = c.at
	}
	m.mu.Unlock()
	sess := m.sessions.Get(connID)
	d.Connected = sess != nil
	d.Collecting = d.Connected && cfg.Enabled
	now := m.now().UnixMilli()
	d.Now = now
	d.From = now - rangeSec*1000
	// no mínimo 2 intervalos: a coleta leva um pouco mais que o intervalo e
	// um intervalo do gráfico do mesmo tamanho às vezes ficaria vazio
	d.StepMs = max(2*int64(cfg.IntervalSec)*1000, rangeSec*1000/maxPoints)
	d.Thresholds = map[string]float64{"slowFactor": monitor.SlowFactor, "slowMinMs": monitor.SlowMinMs, "slowAbsMs": monitor.SlowAbsMs,
		"quotaWarnPct": monitor.QuotaWarnPct, "quotaDangerPct": monitor.QuotaDangerPct}

	var err error
	if latest == nil {
		if latest, err = m.store.Latest(ctx, connID); err != nil {
			return d, domain.Wrap(domain.CodeInternal, "ler monitoramento", err)
		}
		// só os endpoints que a conexão tem hoje (os antigos ficam nos gráficos)
		var current []string
		if sess != nil {
			current = sess.Endpoints()
		} else if endpointsOf != nil {
			current = endpointsOf(connID)
		}
		if len(current) > 0 {
			latest = slices.DeleteFunc(latest, func(s monitor.Sample) bool { return !slices.Contains(current, s.Endpoint) })
		}
		for _, s := range latest {
			d.At = max(d.At, s.At)
		}
	}
	if alerts == nil {
		alerts = []monitor.Alert{}
	}
	d.Alerts = alerts
	// séries e disponibilidade guardadas por 1/4 do intervalo do gráfico
	// (menos que uma célula de atraso)
	key := connID + "|" + strconv.FormatInt(rangeSec, 10) + "|" + strconv.FormatInt(d.StepMs, 10)
	m.mu.Lock()
	sc, ok := m.cache[key]
	m.mu.Unlock()
	if !ok || now-sc.at >= d.StepMs/4 || now < sc.at {
		sc = seriesCache{at: now}
		if sc.series, err = m.store.Series(ctx, connID, d.From, d.StepMs); err != nil {
			return d, domain.Wrap(domain.CodeInternal, "ler séries", err)
		}
		if sc.uptime, err = m.store.Uptimes(ctx, connID, d.From); err != nil {
			return d, domain.Wrap(domain.CodeInternal, "ler disponibilidade", err)
		}
		m.mu.Lock()
		m.cache[key] = sc
		m.mu.Unlock()
	}
	d.Series = sc.series
	if d.Events, err = m.store.Events(ctx, connID, d.From); err != nil {
		return d, domain.Wrap(domain.CodeInternal, "ler eventos", err)
	}
	if d.Outages, err = m.store.Outages(ctx, connID, d.From); err != nil {
		return d, domain.Wrap(domain.CodeInternal, "ler quedas", err)
	}
	for i, o := range d.Outages {
		// queda aberta sem coleta rodando com o endpoint fora: fim não visto
		if _, down := downSince[o.Endpoint]; o.End == 0 && !down {
			d.Outages[i].Cut = true
		}
	}
	up := sc.uptime
	for _, s := range latest {
		eh := EndpointHealth{Sample: s, Uptime: up[s.Endpoint], MedianMs: monitor.Median(recent[s.Endpoint])}
		_, eh.Slow = slow[s.Endpoint]
		for _, o := range d.Outages {
			if o.Endpoint == s.Endpoint {
				eh.Outages++
			}
		}
		d.HasMetrics = d.HasMetrics || s.HasMetrics
		d.Endpoints = append(d.Endpoints, eh)
	}
	if d.Endpoints == nil {
		d.Endpoints = []EndpointHealth{}
	}
	return d, nil
}

// Alerts devolve os alertas atuais de cada conexão em coleta (estado
// inicial da barra lateral; depois chegam por EventMonitorUpdate).
func (m *MonitorService) Alerts(ctx context.Context) map[string][]monitor.Alert {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string][]monitor.Alert{}
	if !m.cfg.Enabled {
		return out // coleta manual: alertas só no painel
	}
	for id, c := range m.conns {
		if c.at > 0 {
			out[id] = slices.Clone(c.alerts)
		}
	}
	return out
}

// CollectNow coleta agora a conexão (botão "atualizar"), mesmo com a
// coleta automática desligada.
func (m *MonitorService) CollectNow(ctx context.Context, connID string) error {
	sess, err := m.sessions.Session(connID)
	if err != nil {
		return err
	}
	m.mu.Lock()
	c := m.conns[connID]
	if c == nil {
		c = newMonitorConn()
		m.conns[connID] = c
	}
	if c.running {
		m.mu.Unlock()
		return nil // já está coletando: o resultado chega pelo evento
	}
	c.running, c.lastRun = true, time.Now()
	m.mu.Unlock()
	m.collect(ctx, connID, sess, c)
	m.mu.Lock()
	c.running = false
	m.mu.Unlock()
	return nil
}

// ClearHistory apaga as séries e eventos guardados de uma conexão. A
// coleta em andamento recomeça do zero (quem estiver fora volta a contar).
func (m *MonitorService) ClearHistory(ctx context.Context, connID string) error {
	m.rec.Lock()
	defer m.rec.Unlock()
	m.mu.Lock()
	if _, ok := m.conns[connID]; ok {
		m.conns[connID] = newMonitorConn()
	}
	clear(m.cache)
	m.mu.Unlock()
	if err := m.store.DeleteConnection(ctx, connID); err != nil {
		return domain.Wrap(domain.CodeInternal, "limpar monitoramento", err)
	}
	m.log.Info("monitoramento limpo", "conn", connID)
	return nil
}
