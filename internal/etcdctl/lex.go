// Package etcdctl é o terminal integrado (E14): um subconjunto do etcdctl
// interpretado pelo app. Lê a linha com regras de aspas parecidas com as do
// shell, mas nunca executa nada no sistema: a linha vira um comando da
// tabela (spec.go) ou um erro. Aqui ficam só as partes puras — lexer,
// parser, contexto do autocomplete e a renderização da saída; quem fala com
// o etcd é o TerminalService.
package etcdctl

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Token é uma palavra da linha. Start/End são offsets em bytes na linha
// original (incluem as aspas); Text é o valor já sem aspas e escapes.
type Token struct {
	Text   string
	Start  int
	End    int
	Quoted bool
}

// Tokenize separa a linha em palavras. Aspas simples são literais; aspas
// duplas aceitam \" e \\; fora de aspas, \ protege o caractere seguinte.
// open é verdadeiro se a linha termina dentro de aspas (o último token vai
// até o fim — útil ao autocompletar).
func Tokenize(line string) (toks []Token, open bool) {
	i := 0
	for i < len(line) {
		for i < len(line) && isSpace(line[i]) {
			i++
		}
		if i >= len(line) {
			break
		}
		start := i
		var b strings.Builder
		quoted := false
		for i < len(line) && !isSpace(line[i]) {
			switch c := line[i]; c {
			case '\'':
				quoted = true
				j := strings.IndexByte(line[i+1:], '\'')
				if j < 0 {
					b.WriteString(line[i+1:])
					i = len(line)
					open = true
					continue
				}
				b.WriteString(line[i+1 : i+1+j])
				i += j + 2
			case '"':
				quoted = true
				i++
				closed := false
				for i < len(line) {
					if line[i] == '\\' && i+1 < len(line) && (line[i+1] == '"' || line[i+1] == '\\') {
						b.WriteByte(line[i+1])
						i += 2
						continue
					}
					if line[i] == '"' {
						i++
						closed = true
						break
					}
					b.WriteByte(line[i])
					i++
				}
				if !closed {
					open = true
				}
			case '\\':
				if i+1 < len(line) {
					b.WriteByte(line[i+1])
					i += 2
				} else {
					i++
				}
			default:
				b.WriteByte(c)
				i++
			}
		}
		toks = append(toks, Token{Text: b.String(), Start: start, End: i, Quoted: quoted})
	}
	return toks, open
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// Quote devolve a palavra pronta para a linha: sem aspas se não precisar.
func Quote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n\r'\"\\") {
		return s
	}
	if !strings.Contains(s, "'") {
		return "'" + s + "'"
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// UTF16ToByte converte um offset em unidades UTF-16 (como o JavaScript
// conta) para bytes da string.
func UTF16ToByte(s string, u int) int {
	n := 0
	for i, r := range s {
		if n >= u {
			return i
		}
		n += len(utf16.Encode([]rune{r}))
	}
	return len(s)
}

// ByteToUTF16 converte um offset em bytes para unidades UTF-16.
func ByteToUTF16(s string, b int) int {
	if b > len(s) {
		b = len(s)
	}
	n := 0
	for _, r := range s[:b] {
		if r == utf8.RuneError {
			n++
			continue
		}
		n += len(utf16.Encode([]rune{r}))
	}
	return n
}
