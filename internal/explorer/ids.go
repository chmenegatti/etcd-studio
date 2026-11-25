// Package explorer navega o keyspace do etcd como uma árvore de pastas
// derivada dos prefixos (o etcd não tem diretórios) e lê chaves para o
// visualizador. Só leitura: escritas entram na E4.
package explorer

import (
	"encoding/base64"
	"strconv"
	"unicode/utf8"

	"etcdstudio/internal/domain"
)

// ID é a forma de uma chave (ou prefixo) atravessar o JSON sem perder bytes:
// base64url dos bytes crus. Chaves não-UTF-8 existem e o JSON as corromperia.
func ID(raw string) string { return base64.RawURLEncoding.EncodeToString([]byte(raw)) }

// FromID decodifica um ID.
func FromID(id string) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return "", domain.Wrap(domain.CodeInvalidArgument, "identificador de chave inválido", err)
	}
	return string(b), nil
}

// Display devolve o texto exibível: a própria chave se for UTF-8 válido;
// senão, com os bytes inválidos escapados (\xff).
func Display(raw string) (text string, binary bool) {
	if utf8.ValidString(raw) {
		return raw, false
	}
	q := strconv.Quote(raw)
	return q[1 : len(q)-1], true
}
