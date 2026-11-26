// Package format detecta (e, a partir da E4, valida e formata) o formato
// dos valores guardados no etcd. Detectar nunca altera o valor.
package format

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"
)

// Format de um valor.
type Format string

const (
	Empty      Format = "empty"
	JSON       Format = "json"
	YAML       Format = "yaml"
	TOML       Format = "toml"
	XML        Format = "xml"
	Text       Format = "text"
	Binary     Format = "binary"
	Kubernetes Format = "kubernetes" // protobuf do Kubernetes (prefixo "k8s\x00")
)

// maxDetect: acima disso, só o começo do valor é usado para decidir
// texto × binário; os parsers estruturados não rodam (custo).
const maxDetect = 1 << 20

// k8sMagic abre valores protobuf gravados pelo kube-apiserver.
var k8sMagic = []byte("k8s\x00")

// Detect devolve o formato mais provável. A ordem importa: JSON também é
// YAML válido; YAML aceita quase qualquer texto, por isso só conta como
// YAML se for um mapa ou lista.
func Detect(v []byte) Format {
	if len(v) == 0 {
		return Empty
	}
	if bytes.HasPrefix(v, k8sMagic) {
		return Kubernetes
	}
	if !IsText(v) {
		return Binary
	}
	if len(v) > maxDetect {
		return Text
	}
	trimmed := bytes.TrimSpace(v)
	if len(trimmed) == 0 {
		return Text
	}
	if (trimmed[0] == '{' || trimmed[0] == '[') && json.Valid(trimmed) {
		return JSON
	}
	if trimmed[0] == '<' && isXML(trimmed) {
		return XML
	}
	if looksTOML(trimmed) {
		return TOML
	}
	// Parece JSON mas não é válido: tratar como JSON (com erro) ajuda mais
	// que chamar de YAML. "[" de tabela TOML já foi tratado acima.
	if trimmed[0] == '{' || trimmed[0] == '[' {
		return JSON
	}
	if isYAMLCollection(trimmed) {
		return YAML
	}
	return Text
}

// IsKubernetes: valor protobuf gravado pelo kube-apiserver.
func IsKubernetes(v []byte) bool { return bytes.HasPrefix(v, k8sMagic) }

// IsText: UTF-8 válido e sem caracteres de controle além de tab/CR/LF.
func IsText(v []byte) bool {
	sample := v
	if len(sample) > maxDetect {
		sample = sample[:maxDetect]
		// não cortar no meio de uma runa
		for len(sample) > 0 && !utf8.Valid(sample) && len(v)-len(sample) < 4 {
			sample = v[:len(sample)+1]
		}
	}
	if !utf8.Valid(sample) {
		return false
	}
	for _, r := range string(sample) {
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			return false
		}
		if r == 0x7f {
			return false
		}
	}
	return true
}

func isXML(v []byte) bool {
	d := xml.NewDecoder(bytes.NewReader(v))
	d.Strict = true
	sawElement := false
	depth := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return sawElement && depth == 0
		}
		if err != nil {
			return false
		}
		switch tok.(type) {
		case xml.StartElement:
			if depth == 0 && sawElement {
				return false // dois elementos raiz
			}
			sawElement = true
			depth++
		case xml.EndElement:
			depth--
		}
	}
}

// looksTOML exige ao menos uma atribuição "chave = valor" ou tabela "[x]"
// e que o documento inteiro seja TOML válido.
func looksTOML(v []byte) bool {
	hasStructure := false
	for _, line := range strings.Split(string(v), "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if strings.HasPrefix(l, "[") || strings.Contains(l, "=") {
			hasStructure = true
			break
		}
	}
	if !hasStructure {
		return false
	}
	var m map[string]any
	return toml.Unmarshal(v, &m) == nil && len(m) > 0
}

func isYAMLCollection(v []byte) bool {
	var n yaml.Node
	if err := yaml.Unmarshal(v, &n); err != nil || len(n.Content) == 0 {
		return false
	}
	k := n.Content[0].Kind
	return k == yaml.MappingNode || k == yaml.SequenceNode
}
