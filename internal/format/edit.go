package format

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"
)

// MaxEdit: acima disso validar/formatar recusa (o editor continua
// funcionando, só sem as ferramentas). O etcd aceita 1,5 MiB por padrão.
const MaxEdit = 4 << 20

// Issue é um erro de sintaxe com posição (1-based; 0 = desconhecida).
type Issue struct {
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

// Editable diz se o formato tem validação/formatação.
func Editable(f Format) bool {
	switch f {
	case JSON, YAML, TOML, XML:
		return true
	}
	return false
}

// ErrUnsupported: formato sem validador/formatador.
var ErrUnsupported = errors.New("formato sem validação")

// ErrTooLarge: valor grande demais para as ferramentas do editor.
var ErrTooLarge = errors.New("valor grande demais para validar ou formatar")

// Validate devolve os erros de sintaxe (nil = válido). Texto puro, vazio e
// formatos sem parser são sempre válidos.
func Validate(f Format, text string) []Issue {
	if len(text) > MaxEdit {
		return nil
	}
	var err error
	switch f {
	case JSON:
		err = validateJSON(text)
	case YAML:
		_, err = yamlDocs(text)
	case TOML:
		var m map[string]any
		err = toml.Unmarshal([]byte(text), &m)
	case XML:
		err = validateXML(text)
	default:
		return nil
	}
	if err == nil {
		return nil
	}
	return []Issue{issueOf(text, err)}
}

func validateJSON(text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("documento vazio")
	}
	d := json.NewDecoder(strings.NewReader(text))
	var v json.RawMessage
	if err := d.Decode(&v); err != nil {
		return err
	}
	// Um segundo valor depois do primeiro é erro ("{}{}").
	end := int(d.InputOffset())
	if _, err := d.Token(); err != io.EOF {
		for end < len(text) && strings.ContainsRune(" \t\r\n", rune(text[end])) {
			end++
		}
		return trailingError{off: end}
	}
	return nil
}

func validateXML(text string) error {
	d := xml.NewDecoder(strings.NewReader(text))
	d.Strict = true
	root, depth := 0, 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			if root == 0 {
				return &xml.SyntaxError{Msg: "nenhum elemento raiz", Line: 1}
			}
			return nil
		}
		if err != nil {
			return err
		}
		switch tok.(type) {
		case xml.StartElement:
			if depth == 0 {
				if root++; root > 1 {
					line, _ := d.InputPos()
					return &xml.SyntaxError{Msg: "mais de um elemento raiz", Line: line}
				}
			}
			depth++
		case xml.EndElement:
			depth--
		}
	}
}

// yamlDocs lê todos os documentos de um stream YAML ("---"). Unmarshal só
// leria o primeiro: validar ignoraria erros nos seguintes e formatar
// apagaria os demais.
func yamlDocs(text string) ([]*yaml.Node, error) {
	d := yaml.NewDecoder(strings.NewReader(text))
	var docs []*yaml.Node
	for {
		var n yaml.Node
		err := d.Decode(&n)
		if err == io.EOF {
			return docs, nil
		}
		if err != nil {
			return nil, err
		}
		docs = append(docs, &n)
	}
}

// yamlValues decodifica todos os documentos (comparação de significado).
func yamlValues(text string) ([]any, error) {
	d := yaml.NewDecoder(strings.NewReader(text))
	var out []any
	for {
		var v any
		err := d.Decode(&v)
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
}

// trailingError: há conteúdo depois do primeiro valor JSON.
type trailingError struct{ off int }

func (trailingError) Error() string { return "conteúdo depois do fim do documento" }

var yamlLine = regexp.MustCompile(`line (\d+)`)

// issueOf extrai linha/coluna do erro de cada parser.
func issueOf(text string, err error) Issue {
	is := Issue{Message: err.Error()}
	var se *json.SyntaxError
	var te *json.UnmarshalTypeError
	var de *toml.DecodeError
	var xe *xml.SyntaxError
	var tr trailingError
	switch {
	case errors.As(err, &se):
		// Offset aponta para depois do caractere problemático.
		is.Line, is.Column = lineCol(text, int(se.Offset)-1)
	case errors.As(err, &tr):
		is.Line, is.Column = lineCol(text, tr.off)
	case errors.As(err, &te):
		is.Line, is.Column = lineCol(text, int(te.Offset))
	case errors.As(err, &de):
		is.Line, is.Column = de.Position()
	case errors.As(err, &xe):
		is.Line = xe.Line
		is.Message = xe.Msg
	default:
		if m := yamlLine.FindStringSubmatch(is.Message); m != nil {
			is.Line, _ = strconv.Atoi(m[1])
		}
		is.Message = strings.TrimPrefix(is.Message, "yaml: ")
	}
	if is.Line == 0 && errors.Is(err, io.ErrUnexpectedEOF) {
		is.Line, is.Column = lineCol(text, len(text))
		is.Message = "fim inesperado do documento"
	}
	return is
}

// lineCol converte um offset em bytes para linha/coluna (1-based; coluna em
// caracteres).
func lineCol(text string, off int) (int, int) {
	if off > len(text) {
		off = len(text)
	}
	if off < 0 {
		off = 0
	}
	before := text[:off]
	line := strings.Count(before, "\n") + 1
	start := strings.LastIndexByte(before, '\n') + 1
	return line, len([]rune(before[start:])) + 1
}

// Indent é a indentação usada ao formatar: número de espaços (1–8) ou 0
// para tabulação.
type Indent int

func (i Indent) unit() string {
	if i <= 0 {
		return "\t"
	}
	return strings.Repeat(" ", min(int(i), 8))
}

// Pretty formata o texto. JSON e XML preservam a ordem; YAML preserva
// comentários e ordem (reemitido pelo nó); TOML é reescrito pelo parser e
// perde comentários — por isso o editor sempre mostra o diff antes.
func Pretty(f Format, text string, indent Indent) (string, error) {
	out, err := pretty(f, text, indent)
	if err != nil {
		return "", err
	}
	// Rede de segurança: a saída precisa ser válida e significar o mesmo
	// (o reemissor de YAML/TOML pode mudar tags e tipos exóticos).
	if Validate(f, out) != nil || !sameData(f, text, out) {
		return "", ErrUnsafe
	}
	return out, nil
}

// ErrUnsafe: formatar mudaria o significado do documento; nada é aplicado.
var ErrUnsafe = errors.New("formatar alteraria o conteúdo; formatação recusada")

// sameData compara os dados decodificados de YAML e TOML antes e depois.
func sameData(f Format, a, b string) bool {
	var da, db any
	switch f {
	case YAML:
		var err error
		if da, err = yamlValues(a); err != nil {
			return false
		}
		if db, err = yamlValues(b); err != nil {
			return false
		}
	case TOML:
		var ma, mb map[string]any
		if toml.Unmarshal([]byte(a), &ma) != nil || toml.Unmarshal([]byte(b), &mb) != nil {
			return false
		}
		da, db = ma, mb
	default:
		return true
	}
	return reflect.DeepEqual(da, db)
}

func pretty(f Format, text string, indent Indent) (string, error) {
	if len(text) > MaxEdit {
		return "", ErrTooLarge
	}
	if is := Validate(f, text); is != nil {
		return "", invalid(is[0])
	}
	switch f {
	case JSON:
		var b bytes.Buffer
		if err := json.Indent(&b, []byte(strings.TrimSpace(text)), "", indent.unit()); err != nil {
			return "", err
		}
		return b.String() + "\n", nil
	case YAML:
		docs, err := yamlDocs(text)
		if err != nil {
			return "", err
		}
		var b bytes.Buffer
		e := yaml.NewEncoder(&b)
		e.SetIndent(max(int(indent), 2)) // YAML não aceita tabulação
		for _, n := range docs {         // o encoder separa os documentos com "---"
			if err := e.Encode(n); err != nil {
				return "", err
			}
		}
		_ = e.Close()
		return b.String(), nil
	case TOML:
		var m map[string]any
		if err := toml.Unmarshal([]byte(text), &m); err != nil {
			return "", err
		}
		var b bytes.Buffer
		e := toml.NewEncoder(&b)
		e.SetIndentSymbol(indent.unit())
		e.SetIndentTables(true)
		if err := e.Encode(m); err != nil {
			return "", err
		}
		return b.String(), nil
	case XML:
		return prettyXML(text, indent.unit())
	}
	return "", ErrUnsupported
}

// Minify compacta JSON (os outros formatos não têm forma mínima útil).
func Minify(f Format, text string) (string, error) {
	if len(text) > MaxEdit {
		return "", ErrTooLarge
	}
	if f != JSON {
		return "", ErrUnsupported
	}
	if is := Validate(f, text); is != nil {
		return "", invalid(is[0])
	}
	var b bytes.Buffer
	if err := json.Compact(&b, []byte(strings.TrimSpace(text))); err != nil {
		return "", err
	}
	return b.String(), nil
}

// InvalidError: o texto não é válido no formato pedido.
type InvalidError struct{ Issue Issue }

func (e *InvalidError) Error() string {
	return fmt.Sprintf("linha %d, coluna %d: %s", e.Issue.Line, e.Issue.Column, e.Issue.Message)
}

func invalid(is Issue) error { return &InvalidError{Issue: is} }

// prettyXML reindenta pelos tokens crus (preserva prefixos de namespace,
// comentários e instruções de processamento). Texto só de espaços entre
// elementos é descartado; texto com conteúdo fica como está e mantém o
// elemento numa linha só. Elemento vazio vira "<x/>". CDATA vira texto
// escapado (o diff mostra antes de aplicar).
func prettyXML(text, unit string) (string, error) {
	d := xml.NewDecoder(strings.NewReader(text))
	d.Strict = true
	var b strings.Builder
	depth := 0
	open := false      // "<x ..." escrito, falta ">" ou "/>"
	var hasText []bool // por nível: o elemento tem texto (não quebra linha)
	nl := func(level int) {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(strings.Repeat(unit, level))
	}
	closeOpen := func() {
		if open {
			b.WriteByte('>')
			open = false
		}
	}
	inText := func() bool { return len(hasText) > 0 && hasText[len(hasText)-1] }
	for {
		tok, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			closeOpen()
			if !inText() {
				nl(depth)
			}
			b.WriteString("<" + rawName(t.Name))
			for _, a := range t.Attr {
				b.WriteString(" " + rawName(a.Name) + `="`)
				escapeXML(&b, string(a.Value), true)
				b.WriteByte('"')
			}
			open = true
			depth++
			hasText = append(hasText, false)
		case xml.EndElement:
			depth--
			text := inText()
			hasText = hasText[:len(hasText)-1]
			if open {
				b.WriteString("/>")
				open = false
				continue
			}
			if !text {
				nl(depth)
			}
			b.WriteString("</" + rawName(t.Name) + ">")
		case xml.CharData:
			if len(bytes.TrimSpace(t)) == 0 {
				continue
			}
			closeOpen()
			if len(hasText) > 0 {
				hasText[len(hasText)-1] = true
			}
			escapeXML(&b, string(t), false)
		case xml.Comment:
			closeOpen()
			if !inText() {
				nl(depth)
			}
			b.WriteString("<!--" + string(t) + "-->")
		case xml.ProcInst:
			closeOpen()
			nl(depth)
			b.WriteString("<?" + t.Target)
			if len(t.Inst) > 0 {
				b.WriteString(" " + string(t.Inst))
			}
			b.WriteString("?>")
		case xml.Directive:
			closeOpen()
			nl(depth)
			b.WriteString("<!" + string(t) + ">")
		}
	}
	return b.String() + "\n", nil
}

// escapeXML escapa só o necessário. xml.EscapeText também escapa quebra de
// linha e tabulação (&#xA;, &#x9;), o que deixaria texto de várias linhas
// ilegível depois de formatar. Em atributos, quebras e tabs precisam do
// escape para sobreviver à normalização de valores de atributo.
func escapeXML(b *strings.Builder, s string, attr bool) {
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case attr && r == '"':
			b.WriteString("&quot;")
		case attr && r == '\n':
			b.WriteString("&#xA;")
		case attr && r == '\t':
			b.WriteString("&#x9;")
		case r == '\r':
			b.WriteString("&#xD;")
		default:
			b.WriteRune(r)
		}
	}
}

// rawName junta prefixo e nome local ("ns:x"): com RawToken, Space é o
// prefixo, não a URL do namespace.
func rawName(n xml.Name) string {
	if n.Space == "" {
		return n.Local
	}
	return n.Space + ":" + n.Local
}
