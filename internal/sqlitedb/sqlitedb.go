// Package sqlitedb abre os bancos locais do app (histórico de edições,
// audit trail) com os mesmos PRAGMAs. Driver puro Go (modernc.org/sqlite).
package sqlitedb

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // driver "sqlite"
)

// Open abre (ou cria) o banco em path e aplica o esquema (idempotente).
// Uma conexão só: um processo, escritas curtas — evita SQLITE_BUSY.
func Open(ctx context.Context, path, schema string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	q := url.Values{}
	for _, p := range []string{"journal_mode(WAL)", "busy_timeout(5000)", "synchronous(NORMAL)", "foreign_keys(1)"} {
		q.Add("_pragma", p)
	}
	q.Set("_txlock", "immediate")
	// O caminho é escapado: "?", "#" e "%" num diretório abririam outro arquivo.
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%s: criar esquema: %w", filepath.Base(path), err)
	}
	_ = os.Chmod(path, 0o600)
	return db, nil
}
