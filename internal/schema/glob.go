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
// Programação dinâmica sobre (posição no padrão, posição na chave): cada par
// é resolvido uma vez, então vários `*`/`**` não explodem em combinações.
func Match(pattern, key string, sep byte) bool {
	m := matcher{p: pattern, s: key, sep: sep, memo: map[[2]int]bool{}}
	return m.match(0, 0)
}

type matcher struct {
	p, s string
	sep  byte
	memo map[[2]int]bool
}

func (m *matcher) match(pi, si int) bool {
	k := [2]int{pi, si}
	if v, ok := m.memo[k]; ok {
		return v
	}
	v := m.step(pi, si)
	m.memo[k] = v
	return v
}

func (m *matcher) step(pi, si int) bool {
	p, s := m.p, m.s
	for pi < len(p) {
		switch {
		case strings.HasPrefix(p[pi:], "**"):
			rest := pi + 2
			// "**/" também casa com zero segmentos ("/a/**/b" casa "/a/b")
			if rest < len(p) && p[rest] == m.sep && m.match(rest+1, si) {
				return true
			}
			for i := si; i <= len(s); i++ {
				if m.match(rest, i) {
					return true
				}
			}
			return false
		case p[pi] == '*':
			for i := si; i <= len(s); i++ {
				if m.match(pi+1, i) {
					return true
				}
				if i < len(s) && s[i] == m.sep {
					return false
				}
			}
			return false
		case p[pi] == '?':
			if si >= len(s) || s[si] == m.sep {
				return false
			}
			_, n := utf8.DecodeRuneInString(s[si:])
			pi, si = pi+1, si+n
		default:
			if si >= len(s) || p[pi] != s[si] {
				return false
			}
			pi, si = pi+1, si+1
		}
	}
	return si == len(s)
}
