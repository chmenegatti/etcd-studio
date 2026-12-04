package monitor

import (
	"context"
	"database/sql"
	"sort"

	"etcdstudio/internal/sqlitedb"
)

// Tipos de evento guardados.
const (
	EventDown        = "down"        // endpoint deixou de responder
	EventUp          = "up"          // voltou
	EventStop        = "stop"        // coleta parou (desconectou, app fechou, desligada)
	EventLeader      = "leader"      // troca de líder (detail: "antigo→novo")
	EventAlarm       = "alarm"       // alarme apareceu (detail: tipo; endpoint: membro)
	EventAlarmClear  = "alarm_clear" // alarme sumiu
	EventQuorumLost  = "quorum_lost" // leitura linearizável passou a falhar
	EventQuorumBack  = "quorum_back" // voltou a funcionar
	maxEventsPerList = 500
)

// Event é uma mudança de estado observada.
type Event struct {
	At       int64  `json:"at"`
	Kind     string `json:"kind"`
	Endpoint string `json:"endpoint"`
	Detail   string `json:"detail"`
}

// Point é um intervalo da série (médias; máximos onde faz sentido).
type Point struct {
	At           int64    `json:"at"` // início do intervalo (unix ms)
	N            int      `json:"n"`  // coletas no intervalo
	Up           float64  `json:"up"` // fração das coletas em que respondeu
	LatencyMs    *float64 `json:"latencyMs"`
	LatencyMaxMs *float64 `json:"latencyMaxMs"`
	DBSize       *float64 `json:"dbSize"`
	DBInUse      *float64 `json:"dbInUse"`
	Quota        *float64 `json:"quota"`
	Reads        *float64 `json:"reads"`
	Writes       *float64 `json:"writes"`
	CPU          *float64 `json:"cpu"`
	MemBytes     *float64 `json:"memBytes"`
	FsyncMs      *float64 `json:"fsyncMs"`
	CommitMs     *float64 `json:"commitMs"`
	Pending      *float64 `json:"pending"`
}

// Series são os pontos de um endpoint.
type Series struct {
	Endpoint string  `json:"endpoint"`
	Points   []Point `json:"points"`
}

// Outage é um período sem resposta de um endpoint.
type Outage struct {
	Endpoint string `json:"endpoint"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"` // 0: ainda fora
	// Cut: o fim não foi visto — a coleta parou com o endpoint fora (End é
	// quando parou).
	Cut    bool   `json:"cut"`
	Detail string `json:"detail"` // código do erro ao cair
}

// Uptime é a disponibilidade de um endpoint no tempo monitorado.
type Uptime struct {
	Samples int     `json:"samples"`
	Pct     float64 `json:"pct"`
}

const schema = `
CREATE TABLE IF NOT EXISTS samples (
	conn_id     TEXT    NOT NULL,
	endpoint    TEXT    NOT NULL,
	at          INTEGER NOT NULL,
	up          INTEGER NOT NULL,
	latency_ms  REAL,
	error_code  TEXT    NOT NULL DEFAULT '',
	member_id   TEXT    NOT NULL DEFAULT '',
	db_size     INTEGER,
	db_in_use   INTEGER,
	quota       INTEGER,
	revision    INTEGER,
	raft_term   INTEGER,
	leader_id   TEXT    NOT NULL DEFAULT '',
	is_leader   INTEGER NOT NULL DEFAULT 0,
	has_metrics INTEGER NOT NULL DEFAULT 0,
	reads       REAL,
	writes      REAL,
	cpu         REAL,
	mem_bytes   REAL,
	fsync_ms    REAL,
	commit_ms   REAL,
	pending     REAL
);
CREATE INDEX IF NOT EXISTS samples_conn_at ON samples(conn_id, at);
CREATE TABLE IF NOT EXISTS events (
	id       INTEGER PRIMARY KEY,
	conn_id  TEXT    NOT NULL,
	at       INTEGER NOT NULL,
	kind     TEXT    NOT NULL,
	endpoint TEXT    NOT NULL DEFAULT '',
	detail   TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS events_conn_at ON events(conn_id, at);
PRAGMA user_version = 1;
`

// Store é o banco das séries e eventos.
type Store struct{ db *sql.DB }

// Open abre (ou cria) o banco em path.
func Open(ctx context.Context, path string) (*Store, error) {
	db, err := sqlitedb.Open(ctx, path, schema)
	if err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

// Close fecha o banco.
func (s *Store) Close() error { return s.db.Close() }

// Record grava uma coleta (amostras e eventos) numa transação.
func (s *Store) Record(ctx context.Context, connID string, samples []Sample, events []Event) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, x := range samples {
		var lat any
		if x.Up {
			lat = x.LatencyMs
		}
		var size, inUse, quota, rev, term any
		if x.Up {
			size, inUse, rev, term = x.DBSize, x.DBInUse, x.Revision, int64(x.RaftTerm)
			if x.Quota > 0 {
				quota = x.Quota
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO samples (conn_id, endpoint, at, up, latency_ms, error_code, member_id,
			db_size, db_in_use, quota, revision, raft_term, leader_id, is_leader, has_metrics,
			reads, writes, cpu, mem_bytes, fsync_ms, commit_ms, pending)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			connID, x.Endpoint, x.At, x.Up, lat, x.ErrorCode, x.MemberID,
			size, inUse, quota, rev, term, x.LeaderID, x.IsLeader, x.HasMetrics,
			nullable(x.Reads), nullable(x.Writes), nullable(x.CPU), nullable(x.MemBytes),
			nullable(x.FsyncMs), nullable(x.CommitMs), nullable(x.Pending)); err != nil {
			return err
		}
	}
	for _, e := range events {
		if _, err := tx.ExecContext(ctx, `INSERT INTO events (conn_id, at, kind, endpoint, detail) VALUES (?,?,?,?,?)`,
			connID, e.At, e.Kind, e.Endpoint, e.Detail); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func nullable(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func fromNull(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	v := n.Float64
	return &v
}

// Series devolve as séries desde from, agrupadas em intervalos de step ms.
func (s *Store) Series(ctx context.Context, connID string, from, step int64) ([]Series, error) {
	if step <= 0 {
		step = 1000
	}
	rows, err := s.db.QueryContext(ctx, `SELECT endpoint, (at / ?) * ? AS b, COUNT(*), AVG(up),
		AVG(latency_ms), MAX(latency_ms), MAX(db_size), MAX(db_in_use), MAX(quota),
		AVG(reads), AVG(writes), AVG(cpu), MAX(mem_bytes), AVG(fsync_ms), AVG(commit_ms), MAX(pending)
		FROM samples WHERE conn_id = ? AND at >= ? GROUP BY endpoint, b ORDER BY endpoint, b`, step, step, connID, from)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Series{}
	for rows.Next() {
		var ep string
		var p Point
		var lat, latMax, size, inUse, quota, reads, writes, cpu, mem, fsync, commit, pending sql.NullFloat64
		if err := rows.Scan(&ep, &p.At, &p.N, &p.Up, &lat, &latMax, &size, &inUse, &quota,
			&reads, &writes, &cpu, &mem, &fsync, &commit, &pending); err != nil {
			return nil, err
		}
		p.LatencyMs, p.LatencyMaxMs = fromNull(lat), fromNull(latMax)
		p.DBSize, p.DBInUse, p.Quota = fromNull(size), fromNull(inUse), fromNull(quota)
		p.Reads, p.Writes, p.CPU, p.MemBytes = fromNull(reads), fromNull(writes), fromNull(cpu), fromNull(mem)
		p.FsyncMs, p.CommitMs, p.Pending = fromNull(fsync), fromNull(commit), fromNull(pending)
		if len(out) == 0 || out[len(out)-1].Endpoint != ep {
			out = append(out, Series{Endpoint: ep, Points: []Point{}})
		}
		out[len(out)-1].Points = append(out[len(out)-1].Points, p)
	}
	return out, rows.Err()
}

// Uptimes devolve a disponibilidade de cada endpoint desde from.
func (s *Store) Uptimes(ctx context.Context, connID string, from int64) (map[string]Uptime, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT endpoint, COUNT(*), AVG(up) FROM samples
		WHERE conn_id = ? AND at >= ? GROUP BY endpoint`, connID, from)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]Uptime{}
	for rows.Next() {
		var ep string
		var u Uptime
		if err := rows.Scan(&ep, &u.Samples, &u.Pct); err != nil {
			return nil, err
		}
		u.Pct *= 100
		out[ep] = u
	}
	return out, rows.Err()
}

// Latest devolve a última coleta guardada de cada endpoint (painel aberto
// com a conexão fechada mostra o último estado conhecido).
func (s *Store) Latest(ctx context.Context, connID string) ([]Sample, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.endpoint, s.at, s.up, s.latency_ms, s.error_code, s.member_id,
		s.db_size, s.db_in_use, s.quota, s.revision, s.raft_term, s.leader_id, s.is_leader, s.has_metrics,
		s.reads, s.writes, s.cpu, s.mem_bytes, s.fsync_ms, s.commit_ms, s.pending
		FROM samples s JOIN (SELECT endpoint, MAX(at) AS at FROM samples WHERE conn_id = ? GROUP BY endpoint) m
		ON s.endpoint = m.endpoint AND s.at = m.at WHERE s.conn_id = ? ORDER BY s.endpoint`, connID, connID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Sample{}
	for rows.Next() {
		var x Sample
		var lat, reads, writes, cpu, mem, fsync, commit, pending sql.NullFloat64
		var size, inUse, quota, rev, term sql.NullInt64
		if err := rows.Scan(&x.Endpoint, &x.At, &x.Up, &lat, &x.ErrorCode, &x.MemberID,
			&size, &inUse, &quota, &rev, &term, &x.LeaderID, &x.IsLeader, &x.HasMetrics,
			&reads, &writes, &cpu, &mem, &fsync, &commit, &pending); err != nil {
			return nil, err
		}
		x.LatencyMs = lat.Float64
		x.DBSize, x.DBInUse, x.Quota, x.Revision, x.RaftTerm = size.Int64, inUse.Int64, quota.Int64, rev.Int64, uint64(term.Int64)
		x.Reads, x.Writes, x.CPU, x.MemBytes = fromNull(reads), fromNull(writes), fromNull(cpu), fromNull(mem)
		x.FsyncMs, x.CommitMs, x.Pending = fromNull(fsync), fromNull(commit), fromNull(pending)
		if len(out) > 0 && out[len(out)-1].Endpoint == x.Endpoint {
			continue // duas coletas no mesmo ms: fica uma
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Events devolve os eventos desde from, mais recentes primeiro.
func (s *Store) Events(ctx context.Context, connID string, from int64) ([]Event, error) {
	return s.events(ctx, `SELECT at, kind, endpoint, detail FROM events WHERE conn_id = ? AND at >= ?
		ORDER BY at DESC, id DESC LIMIT ?`, connID, from, maxEventsPerList)
}

func (s *Store) events(ctx context.Context, q string, args ...any) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Event{}
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.At, &e.Kind, &e.Endpoint, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Outages devolve os períodos sem resposta que tocam o intervalo desde
// from, mais recentes primeiro. Lê os eventos de queda, volta e parada de
// toda a retenção (uma queda pode ter começado antes de from).
func (s *Store) Outages(ctx context.Context, connID string, from int64) ([]Outage, error) {
	evs, err := s.events(ctx, `SELECT at, kind, endpoint, detail FROM events WHERE conn_id = ?
		AND kind IN ('down', 'up', 'stop') ORDER BY at, id`, connID)
	if err != nil {
		return nil, err
	}
	return PairOutages(evs, from), nil
}

// PairOutages junta quedas e voltas (eventos em ordem cronológica). Uma
// parada da coleta, ou nova queda sem volta (app fechado à força), fecha a
// queda aberta como "fim não visto".
func PairOutages(evs []Event, from int64) []Outage {
	open := map[string]*Outage{}
	var all []Outage
	closeAt := func(ep string, at int64, cut bool) {
		if o := open[ep]; o != nil {
			o.End, o.Cut = at, cut
			all = append(all, *o)
			delete(open, ep)
		}
	}
	for _, e := range evs {
		switch e.Kind {
		case EventDown:
			closeAt(e.Endpoint, e.At, true)
			open[e.Endpoint] = &Outage{Endpoint: e.Endpoint, Start: e.At, Detail: e.Detail}
		case EventUp:
			closeAt(e.Endpoint, e.At, false)
		case EventStop:
			for ep := range open {
				closeAt(ep, e.At, true)
			}
		}
	}
	for _, o := range open {
		all = append(all, *o)
	}
	out := []Outage{}
	for _, o := range all {
		if o.End == 0 || o.End >= from {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start > out[j].Start })
	return out
}

// Prune apaga o que é mais antigo que before (retenção).
func (s *Store) Prune(ctx context.Context, before int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM samples WHERE at < ?`, before); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM events WHERE at < ?`, before)
	return err
}

// DeleteConnection apaga tudo de uma conexão (conexão excluída ou "limpar").
func (s *Store) DeleteConnection(ctx context.Context, connID string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM samples WHERE conn_id = ?`, connID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM events WHERE conn_id = ?`, connID)
	return err
}
