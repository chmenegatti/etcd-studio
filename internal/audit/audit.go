// Package audit é o Audit Trail local (backlog 15.4, 12.6, 13.13): cada
// operação de escrita feita pelo app — editar, criar, excluir, duplicar,
// lote, mover, renomear e, nas próximas etapas, importar, exportar e
// sincronizar — com conexão, ambiente, chaves e o resultado de cada uma.
//
// Guarda nomes de chaves e resultados, nunca valores (esses ficam no
// histórico local cifrado), então funciona mesmo sem chaveiro. Sobrevive à
// exclusão da conexão (por isso guarda nome e ambiente): é registro.
package audit

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"etcdstudio/internal/sqlitedb"
)

// Tipos de operação.
const (
	KindSave          = "save"
	KindCreate        = "create"
	KindDelete        = "delete"
	KindDuplicate     = "duplicate"
	KindBatchDelete   = "batch-delete"
	KindMove          = "move"
	KindRename        = "rename"
	KindImport        = "import"
	KindExport        = "export"
	KindRestore       = "restore"    // restaurar backup .etcdstudio
	KindSync          = "sync"       // sincronizar a partir do Environment Diff
	KindRevert        = "revert"     // restaurar versão anterior de uma chave (MVCC)
	KindMemberAdd     = "member-add" // administração do cluster (E12)
	KindMemberRemove  = "member-remove"
	KindMemberUpdate  = "member-update"
	KindMemberPromote = "member-promote"
	KindCompact       = "compact"
	KindDefrag        = "defrag"
	KindAlarmDisarm   = "alarm-disarm"
	KindConfigBackup  = "config-backup"
	KindConfigRestore = "config-restore"
	KindTemplate      = "template" // criar chaves por um template (E16)
)

// Situação de uma operação ou item.
const (
	StatusOK       = "ok"      // tudo concluído
	StatusPartial  = "partial" // parte falhou ou foi pulada
	StatusFailed   = "failed"  // nada foi aplicado
	StatusCanceled = "canceled"

	ItemDone    = "done"
	ItemFailed  = "failed"
	ItemSkipped = "skipped"
)

// Retenção: as operações mais antigas saem (com seus itens) quando passar
// de KeepOperations operações ou de KeepItems linhas de chave no total. Só
// o número de operações não basta: uma exclusão de 100 mil chaves ocupa
// ~9 MB, e 2.000 delas seriam ~18 GB.
const (
	KeepOperations = 2000
	KeepItems      = 1_000_000
)

// Operation é uma operação registrada.
type Operation struct {
	ID          int64  `json:"id"`
	At          int64  `json:"at"` // unix ms (início)
	DurationMs  int64  `json:"durationMs"`
	ConnID      string `json:"connId"`
	ConnName    string `json:"connName"`
	Environment string `json:"environment"`
	Kind        string `json:"kind"`
	Summary     string `json:"summary"` // caminho principal (chave, prefixo ou "origem → destino")
	Status      string `json:"status"`
	Total       int    `json:"total"`
	Done        int    `json:"done"`
	Failed      int    `json:"failed"`
	Skipped     int    `json:"skipped"`
}

// Item é o resultado de uma chave dentro da operação.
type Item struct {
	Key       string `json:"key"`  // exibível (destino, ou a chave excluída)
	From      string `json:"from"` // origem (mover/renomear)
	Action    string `json:"action"`
	Status    string `json:"status"`
	ErrorCode string `json:"errorCode"`
	Error     string `json:"error"`
}

// Filter da listagem.
type Filter struct {
	ConnID string `json:"connId"` // vazio: todas
	Query  string `json:"query"`  // trecho do resumo ou de uma chave
	Limit  int    `json:"limit"`
}

// Store é o banco do audit trail.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

const schema = `
CREATE TABLE IF NOT EXISTS operations (
	id          INTEGER PRIMARY KEY,
	at          INTEGER NOT NULL,
	duration_ms INTEGER NOT NULL,
	conn_id     TEXT    NOT NULL,
	conn_name   TEXT    NOT NULL,
	environment TEXT    NOT NULL,
	kind        TEXT    NOT NULL,
	summary     TEXT    NOT NULL,
	status      TEXT    NOT NULL,
	total       INTEGER NOT NULL,
	done        INTEGER NOT NULL,
	failed      INTEGER NOT NULL,
	skipped     INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS operations_conn ON operations(conn_id, id);
CREATE TABLE IF NOT EXISTS items (
	op_id      INTEGER NOT NULL REFERENCES operations(id) ON DELETE CASCADE,
	seq        INTEGER NOT NULL,
	key        TEXT    NOT NULL,
	from_key   TEXT    NOT NULL,
	action     TEXT    NOT NULL,
	status     TEXT    NOT NULL,
	error_code TEXT    NOT NULL,
	error      TEXT    NOT NULL,
	PRIMARY KEY (op_id, seq)
);
PRAGMA user_version = 1;
`

// Open abre (ou cria) o banco em path.
func Open(ctx context.Context, path string) (*Store, error) {
	db, err := sqlitedb.Open(ctx, path, schema)
	if err != nil {
		return nil, err
	}
	return &Store{db: db, now: time.Now}, nil
}

// Close fecha o banco.
func (s *Store) Close() error { return s.db.Close() }

// StatusOf resume os contadores numa situação.
func StatusOf(total, done, failed, skipped int, canceled bool) string {
	switch {
	case canceled:
		return StatusCanceled
	case done == total:
		return StatusOK
	case done == 0:
		return StatusFailed
	}
	return StatusPartial
}

// Record grava a operação e seus itens numa transação; devolve o ID.
// Contadores e situação são calculados dos itens quando vierem zerados.
func (s *Store) Record(ctx context.Context, op Operation, items []Item) (int64, error) {
	if op.At == 0 {
		op.At = s.now().UnixMilli()
	}
	if op.Total == 0 && len(items) > 0 {
		op.Total = len(items)
		for _, it := range items {
			switch it.Status {
			case ItemDone:
				op.Done++
			case ItemFailed:
				op.Failed++
			case ItemSkipped:
				op.Skipped++
			}
		}
	}
	if op.Status == "" {
		op.Status = StatusOf(op.Total, op.Done, op.Failed, op.Skipped, false)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck // depois do Commit é no-op
	res, err := tx.ExecContext(ctx,
		`INSERT INTO operations (at, duration_ms, conn_id, conn_name, environment, kind, summary, status, total, done, failed, skipped)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		op.At, op.DurationMs, op.ConnID, op.ConnName, op.Environment, op.Kind, op.Summary, op.Status, op.Total, op.Done, op.Failed, op.Skipped)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if len(items) > 0 {
		stmt, err := tx.PrepareContext(ctx, `INSERT INTO items (op_id, seq, key, from_key, action, status, error_code, error) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return 0, err
		}
		defer func() { _ = stmt.Close() }()
		for i, it := range items {
			if _, err := stmt.ExecContext(ctx, id, i, it.Key, it.From, it.Action, it.Status, it.ErrorCode, it.Error); err != nil {
				return 0, err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM operations WHERE id <= ?`, id-KeepOperations); err != nil {
		return 0, err
	}
	// A operação mais nova a partir da qual a soma de itens passa do teto
	// (a recém-gravada fica sempre, mesmo que sozinha passe).
	var cut sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT MAX(id) FROM (
		SELECT id, SUM(total) OVER (ORDER BY id DESC) AS acc FROM operations
	) WHERE acc > ? AND id < ?`, KeepItems, id).Scan(&cut)
	if err != nil {
		return 0, err
	}
	if cut.Valid {
		if _, err := tx.ExecContext(ctx, `DELETE FROM operations WHERE id <= ?`, cut.Int64); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

// List devolve operações (mais nova primeiro).
func (s *Store) List(ctx context.Context, f Filter) ([]Operation, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 200
	}
	var where []string
	var args []any
	if f.ConnID != "" {
		where = append(where, "conn_id = ?")
		args = append(args, f.ConnID)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(q) + "%"
		where = append(where, `(summary LIKE ? ESCAPE '\' OR id IN (SELECT op_id FROM items WHERE key LIKE ? ESCAPE '\' OR from_key LIKE ? ESCAPE '\'))`)
		args = append(args, like, like, like)
	}
	sqlq := `SELECT id, at, duration_ms, conn_id, conn_name, environment, kind, summary, status, total, done, failed, skipped FROM operations`
	if len(where) > 0 {
		sqlq += " WHERE " + strings.Join(where, " AND ")
	}
	sqlq += " ORDER BY id DESC LIMIT ?"
	args = append(args, f.Limit)
	rows, err := s.db.QueryContext(ctx, sqlq, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Operation{}
	for rows.Next() {
		var o Operation
		if err := rows.Scan(&o.ID, &o.At, &o.DurationMs, &o.ConnID, &o.ConnName, &o.Environment, &o.Kind, &o.Summary, &o.Status, &o.Total, &o.Done, &o.Failed, &o.Skipped); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// ErrNotFound: operação inexistente (ou já podada).
var ErrNotFound = errors.New("operação não encontrada")

// Items devolve os itens de uma operação; onlyProblems filtra falhas e
// pulos. limit 0 = todos.
func (s *Store) Items(ctx context.Context, opID int64, onlyProblems bool, limit int) ([]Item, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM operations WHERE id = ?`, opID).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNotFound
	}
	q := `SELECT key, from_key, action, status, error_code, error FROM items WHERE op_id = ?`
	if onlyProblems {
		q += ` AND status != 'done'`
	}
	q += ` ORDER BY seq`
	args := []any{opID}
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Item{}
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.Key, &it.From, &it.Action, &it.Status, &it.ErrorCode, &it.Error); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}
