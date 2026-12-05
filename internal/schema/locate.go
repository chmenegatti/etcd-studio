package schema

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Posições no texto do valor para cada JSON Pointer, para o editor marcar a
// linha do problema. Linhas e colunas começam em 1; a coluna conta unidades
// UTF-16 (como o CodeMirror e o JavaScript).

// position de um valor e da chave que o nomeia (membros de objeto).
type position struct {
	line, col       int
	keyLine, keyCol int // 0 quando não é membro de objeto
}

var pointerEsc = strings.NewReplacer("~", "~0", "/", "~1")

// Pointer monta o JSON Pointer (RFC 6901) de um caminho.
func Pointer(path []string) string {
	if len(path) == 0 {
		return ""
	}
	var b strings.Builder
	for _, p := range path {
		b.WriteByte('/')
		if strings.ContainsAny(p, "~/") {
			p = pointerEsc.Replace(p)
		}
		b.WriteString(p)
	}
	return b.String()
}

// locateJSON mapeia cada ponteiro para a posição do valor (texto JSON já
// validado; em texto inválido devolve o que conseguiu).
func locateJSON(text string) map[string]position {
	l := &jsonLocator{s: text, out: map[string]position{}}
	l.ws()
	l.value(nil, -1)
	return l.out
}

type jsonLocator struct {
	s   string
	i   int
	out map[string]position
	// cursor de linha/coluna: as posições pedidas só avançam, então cada
	// byte é contado uma vez (recontar do início seria quadrático)
	at, line, col int
}

// lineCol devolve linha e coluna (UTF-16) do deslocamento off >= o último pedido.
func (l *jsonLocator) lineCol(off int) (int, int) {
	if off > len(l.s) {
		off = len(l.s)
	}
	if l.line == 0 {
		l.line = 1
	}
	for l.at < off {
		r, n := utf8.DecodeRuneInString(l.s[l.at:])
		if r == '\n' {
			l.line, l.col = l.line+1, 0
		} else if r >= 0x10000 {
			l.col += 2
		} else {
			l.col++
		}
		l.at += n
	}
	return l.line, l.col + 1
}

func (l *jsonLocator) ws() {
	for l.i < len(l.s) && strings.IndexByte(" \t\r\n", l.s[l.i]) >= 0 {
		l.i++
	}
}

func (l *jsonLocator) value(path []string, keyOff int) {
	if l.i >= len(l.s) {
		return
	}
	p := position{}
	if keyOff >= 0 {
		p.keyLine, p.keyCol = l.lineCol(keyOff)
	}
	p.line, p.col = l.lineCol(l.i)
	l.out[Pointer(path)] = p
	switch l.s[l.i] {
	case '{':
		l.i++
		l.ws()
		for l.i < len(l.s) && l.s[l.i] != '}' {
			ko := l.i
			raw := l.str()
			var key string
			if err := json.Unmarshal([]byte(raw), &key); err != nil {
				return
			}
			l.ws()
			if l.i < len(l.s) && l.s[l.i] == ':' {
				l.i++
			}
			l.ws()
			l.value(append(path[:len(path):len(path)], key), ko)
			l.ws()
			if l.i < len(l.s) && l.s[l.i] == ',' {
				l.i++
				l.ws()
			} else {
				break
			}
		}
		l.i++
	case '[':
		l.i++
		l.ws()
		for n := 0; l.i < len(l.s) && l.s[l.i] != ']'; n++ {
			l.value(append(path[:len(path):len(path)], strconv.Itoa(n)), -1)
			l.ws()
			if l.i < len(l.s) && l.s[l.i] == ',' {
				l.i++
				l.ws()
			} else {
				break
			}
		}
		l.i++
	case '"':
		l.str()
	default:
		for l.i < len(l.s) && strings.IndexByte(",]} \t\r\n", l.s[l.i]) < 0 {
			l.i++
		}
	}
}

// str avança sobre uma string JSON e devolve o trecho com as aspas.
func (l *jsonLocator) str() string {
	start := l.i
	if l.i >= len(l.s) || l.s[l.i] != '"' {
		return ""
	}
	l.i++
	for l.i < len(l.s) {
		switch l.s[l.i] {
		case '\\':
			l.i += 2
			continue
		case '"':
			l.i++
			return l.s[start:l.i]
		}
		l.i++
	}
	return l.s[start:]
}

// locateYAML mapeia ponteiros para posições num documento YAML.
func locateYAML(text string, doc *yaml.Node) map[string]position {
	out := map[string]position{}
	lines := strings.Split(text, "\n")
	conv := func(line, col int) (int, int) {
		// o yaml.v3 conta a coluna em caracteres; o editor, em UTF-16
		if line < 1 || line > len(lines) {
			return line, col
		}
		s, n := lines[line-1], 0
		for i := 0; i < col-1 && len(s) > 0; i++ {
			r, size := utf8.DecodeRuneInString(s)
			n += len(utf16.Encode([]rune{r}))
			s = s[size:]
		}
		return line, n + 1
	}
	var walk func(n *yaml.Node, path []string, key *yaml.Node)
	walk = func(n *yaml.Node, path []string, key *yaml.Node) {
		p := position{}
		p.line, p.col = conv(n.Line, n.Column)
		if key != nil {
			p.keyLine, p.keyCol = conv(key.Line, key.Column)
		}
		out[Pointer(path)] = p
		switch n.Kind {
		case yaml.DocumentNode:
			if len(n.Content) > 0 {
				walk(n.Content[0], path, nil)
			}
		case yaml.MappingNode:
			for i := 0; i+1 < len(n.Content); i += 2 {
				walk(n.Content[i+1], append(path[:len(path):len(path)], n.Content[i].Value), n.Content[i])
			}
		case yaml.SequenceNode:
			for i, c := range n.Content {
				walk(c, append(path[:len(path):len(path)], strconv.Itoa(i)), nil)
			}
		}
	}
	walk(doc, nil, nil)
	return out
}
