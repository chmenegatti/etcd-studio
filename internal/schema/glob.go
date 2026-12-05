package schema

import (
	"strings"
	"unicode/utf8"
)

// Padrões de chave das regras: casam com a chave inteira (texto exibível).
//
//   - `*`  qualquer trecho dentro de um segmento (não atravessa o separador);
//   - `**` qualquer trecho, inclusive vários segmentos;
//   - `?`  um caractere que não é o separador;
//   - o resto é literal.
//
// Ex.: "/config/*/app.json", "/services/**", "/svc/?/limits".

// ValidPattern recusa padrão vazio, longo demais ou com `***`.
func ValidPattern(p string) bool {
	return p != "" && len(p) <= 1024 && !strings.Contains(p, "***")
}

// Match diz se a chave casa com o padrão (sep: separador da conexão).
func Match(pattern, key string, sep byte) bool {
	return match(pattern, key, sep)
}

func match(p, s string, sep byte) bool {
	for len(p) > 0 {
		switch {
		case strings.HasPrefix(p, "**"):
			rest := p[2:]
			// "**/" também casa com zero segmentos ("/a/**/b" casa "/a/b")
			if len(rest) > 0 && rest[0] == sep && match(rest[1:], s, sep) {
				return true
			}
			for i := 0; i <= len(s); i++ {
				if match(rest, s[i:], sep) {
					return true
				}
			}
			return false
		case p[0] == '*':
			rest := p[1:]
			for i := 0; i <= len(s); i++ {
				if match(rest, s[i:], sep) {
					return true
				}
				if i < len(s) && s[i] == sep {
					return false
				}
			}
			return false
		case p[0] == '?':
			if len(s) == 0 || s[0] == sep {
				return false
			}
			_, n := utf8.DecodeRuneInString(s)
			p, s = p[1:], s[n:]
		default:
			if len(s) == 0 || p[0] != s[0] {
				return false
			}
			p, s = p[1:], s[1:]
		}
	}
	return len(s) == 0
}
