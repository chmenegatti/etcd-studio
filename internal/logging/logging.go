// Package logging configura o slog do app: JSON em arquivo, com redação de
// qualquer atributo sensível (senhas, tokens, chaves privadas, valores de
// chaves do etcd). Nada disso pode chegar ao log, nem por engano.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// Redacted substitui o conteúdo de atributos sensíveis.
const Redacted = "[redacted]"

// maxLogBytes: acima disso o log atual vira .1 ao iniciar.
const maxLogBytes = 5 << 20

// sensitive lista trechos de nomes de atributo cujo valor nunca é logado.
// A comparação ignora maiúsculas e separadores ("privateKey", "private_key").
var sensitive = []string{
	"password", "passwd", "passphrase", "secret", "token", "privatekey",
	"keypem", "credential", "authorization", "cookie", "value",
	// O Wails, em nível Debug, loga argumentos e resultado de toda chamada
	// ("Binding call complete"): senha do Connect, valores de chaves…
	"args", "result",
}

// IsSensitive diz se um atributo com esse nome deve ser ocultado.
func IsSensitive(key string) bool {
	k := strings.NewReplacer("_", "", "-", "", ".", "").Replace(strings.ToLower(key))
	for _, s := range sensitive {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

func redact(_ []string, a slog.Attr) slog.Attr {
	if IsSensitive(a.Key) {
		return slog.String(a.Key, Redacted)
	}
	return a
}

// Options configura New.
type Options struct {
	Level    slog.Level
	FilePath string    // vazio: sem arquivo
	Console  io.Writer // nil: sem console
}

// New cria o logger. O io.Closer fecha o arquivo de log.
func New(o Options) (*slog.Logger, io.Closer, error) {
	var writers []io.Writer
	var closer io.Closer = nopCloser{}
	if o.FilePath != "" {
		if err := os.MkdirAll(filepath.Dir(o.FilePath), 0o700); err != nil {
			return nil, nil, fmt.Errorf("diretório de log: %w", err)
		}
		rotate(o.FilePath)
		f, err := os.OpenFile(o.FilePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return nil, nil, fmt.Errorf("abrir log: %w", err)
		}
		writers = append(writers, f)
		closer = f
	}
	if o.Console != nil {
		writers = append(writers, o.Console)
	}
	if len(writers) == 0 {
		writers = append(writers, io.Discard)
	}
	h := slog.NewJSONHandler(io.MultiWriter(writers...), &slog.HandlerOptions{
		Level:       o.Level,
		ReplaceAttr: redact,
	})
	return slog.New(h), closer, nil
}

func rotate(path string) {
	if st, err := os.Stat(path); err == nil && st.Size() > maxLogBytes {
		_ = os.Rename(path, path+".1")
	}
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }
