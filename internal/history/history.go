// Package history guarda o histórico local de edições (backlog 3.21): cada
// salvar, criar, excluir ou duplicar feito pelo app, com o valor antes e
// depois cifrados (AES-256-GCM com a chave de dados do chaveiro). Sem
// chaveiro, o histórico fica desligado: valores nunca vão ao disco em claro.
//
// É histórico do que este app fez, não do cluster: as revisões MVCC (E11)
// cobrem mudanças feitas por qualquer cliente.
package history

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"etcdstudio/internal/sqlitedb"
)

// Ações registradas.
const (
	ActionSave      = "save"
	ActionCreate    = "create"
	ActionDelete    = "delete"
	ActionDuplicate = "duplicate"
	ActionRevert    = "revert" // restaurar versão anterior (MVCC)
)

// KeepPerKey: entradas mantidas por chave (as mais antigas saem).
const KeepPerKey = 100

// Sealer cifra e decifra os valores (secrets.Vault).
type Sealer interface {
	Available() bool
	Seal(plain []byte) ([]byte, error)
	Open(ct []byte) ([]byte, error)
}

// Entry é uma alteração feita pelo app.
type Entry struct {
	ID         int64  `json:"id"`
	ConnID     string `json:"connId"`
	KeyID      string `json:"keyId"`
	Action     string `json:"action"`
	RevBefore  int64  `json:"revBefore"` // mod_revision antes (0: não existia)
	RevAfter   int64  `json:"revAfter"`  // mod_revision depois (0: excluída)
	At         int64  `json:"at"`        // unix ms
	HasBefore  bool   `json:"hasBefore"`
	HasAfter   bool   `json:"hasAfter"`
	SizeBefore int    `json:"sizeBefore"`
	SizeAfter  int    `json:"sizeAfter"`
}

// Values são os valores de uma entrada (decifrados sob demanda).
type Values struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

// Store é o banco do histórico.
type Store struct {
	db     *sql.DB
	sealer Sealer
	now    func() time.Time
}

// ErrDisabled: sem chaveiro, o histórico não grava nem lê valores.
var ErrDisabled = errors.New("histórico local desligado (sem chaveiro do sistema)")

const schema = `
CREATE TABLE IF NOT EXISTS edits (
	id          INTEGER PRIMARY KEY,
	conn_id     TEXT    NOT NULL,
	key_id      TEXT    NOT NULL,
	action      TEXT    NOT NULL,
	rev_before  INTEGER NOT NULL,
	rev_after   INTEGER NOT NULL,
	at          INTEGER NOT NULL,
	size_before INTEGER NOT NULL,
	size_after  INTEGER NOT NULL,
	before      BLOB,
	after       BLOB
);
CREATE INDEX IF NOT EXISTS edits_key ON edits(conn_id, key_id, id);
PRAGMA user_version = 1;
`

// Open abre (ou cria) o banco em path.
func Open(ctx context.Context, path string, s Sealer) (*Store, error) {
	db, err := sqlitedb.Open(ctx, path, schema)
	if err != nil {
		return nil, err
	}
	return &Store{db: db, sealer: s, now: time.Now}, nil
}

// Close fecha o banco.
func (s *Store) Close() error { return s.db.Close() }

// Enabled diz se o histórico grava (há chaveiro).
func (s *Store) Enabled() bool { return s.sealer.Available() }

// Record grava uma alteração. before/after nil = não existia / excluída.
// Sem chaveiro, não grava nada (e não é erro: o histórico é opcional).
func (s *Store) Record(ctx context.Context, e Entry, before, after []byte) error {
	if !s.Enabled() {
		return nil
	}
	seal := func(v []byte) ([]byte, error) {
		if v == nil {
			return nil, nil
		}
		return s.sealer.Seal(v)
	}
	b, err := seal(before)
	if err != nil {
		return err
	}
	a, err := seal(after)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // depois do Commit é no-op
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO edits (conn_id, key_id, action, rev_before, rev_after, at, size_before, size_after, before, after)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ConnID, e.KeyID, e.Action, e.RevBefore, e.RevAfter, s.now().UnixMilli(), len(before), len(after), b, a); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM edits WHERE conn_id = ? AND key_id = ? AND id NOT IN
		 (SELECT id FROM edits WHERE conn_id = ? AND key_id = ? ORDER BY id DESC LIMIT ?)`,
		e.ConnID, e.KeyID, e.ConnID, e.KeyID, KeepPerKey); err != nil {
		return err
	}
	return tx.Commit()
}

// Write é uma entrada com seus valores, para RecordMany.
type Write struct {
	Entry
	Before, After []byte
}

// RecordMany grava várias alterações numa transação (lote). Cada valor é
// cifrado; a poda por chave roda uma vez no fim, por conexão.
func (s *Store) RecordMany(ctx context.Context, ws []Write) error {
	if !s.Enabled() || len(ws) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // depois do Commit é no-op
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO edits (conn_id, key_id, action, rev_before, rev_after, at, size_before, size_after, before, after)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	at := s.now().UnixMilli()
	conns := map[string]bool{}
	for _, w := range ws {
		var b, a []byte
		if w.Before != nil {
			if b, err = s.sealer.Seal(w.Before); err != nil {
				return err
			}
		}
		if w.After != nil {
			if a, err = s.sealer.Seal(w.After); err != nil {
				return err
			}
		}
		if _, err := stmt.ExecContext(ctx, w.ConnID, w.KeyID, w.Action, w.RevBefore, w.RevAfter, at, len(w.Before), len(w.After), b, a); err != nil {
			return err
		}
		conns[w.ConnID] = true
	}
	for c := range conns {
		if _, err := tx.ExecContext(ctx, `DELETE FROM edits WHERE id IN (
			SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY key_id ORDER BY id DESC) AS rn FROM edits WHERE conn_id = ?)
			WHERE rn > ?)`, c, KeepPerKey); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// List devolve as entradas de uma chave, da mais nova para a mais antiga.
func (s *Store) List(ctx context.Context, connID, keyID string, limit int) ([]Entry, error) {
	if limit <= 0 || limit > KeepPerKey {
		limit = KeepPerKey
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, conn_id, key_id, action, rev_before, rev_after, at, size_before, size_after, before IS NOT NULL, after IS NOT NULL
		 FROM edits WHERE conn_id = ? AND key_id = ? ORDER BY id DESC LIMIT ?`, connID, keyID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.ConnID, &e.KeyID, &e.Action, &e.RevBefore, &e.RevAfter, &e.At, &e.SizeBefore, &e.SizeAfter, &e.HasBefore, &e.HasAfter); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Values decifra os valores de uma entrada (conferindo a conexão dona).
func (s *Store) Values(ctx context.Context, connID string, id int64) (Values, error) {
	if !s.Enabled() {
		return Values{}, ErrDisabled
	}
	var b, a []byte
	err := s.db.QueryRowContext(ctx, `SELECT before, after FROM edits WHERE id = ? AND conn_id = ?`, id, connID).Scan(&b, &a)
	if err != nil {
		return Values{}, err
	}
	var v Values
	if b != nil {
		p, err := s.sealer.Open(b)
		if err != nil {
			return Values{}, err
		}
		v.Before = string(p)
	}
	if a != nil {
		p, err := s.sealer.Open(a)
		if err != nil {
			return Values{}, err
		}
		v.After = string(p)
	}
	return v, nil
}

// DeleteConnection apaga o histórico de uma conexão excluída.
func (s *Store) DeleteConnection(ctx context.Context, connID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM edits WHERE conn_id = ?`, connID)
	return err
}
