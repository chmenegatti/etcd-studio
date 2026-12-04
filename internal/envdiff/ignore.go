package envdiff

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/format"
)

// Rule ignora campos de valores JSON/YAML na comparação. Prefix é o começo
// da chave relativa à pasta comparada ("" = todas as chaves); Pattern é um
// JSON Pointer com curingas por segmento: "*" casa um segmento, "**" casa
// zero ou mais. Ex.: "/metadata/updatedAt", "/items/*/id", "/**/timestamp".
// Campo chamado "*" de verdade se escreve "~2" (extensão: "~2" é um "*"
// literal, como "~1" é a "/").
type Rule struct {
	Prefix  string `json:"prefix"`
	Pattern string `json:"pattern"`
}

// Limites das regras (arquivo editado pela tela, mas validado aqui).
const (
	MaxRules      = 200
	maxRuleLength = 256
	// maxDeepWildcards: cada "**" multiplica as tentativas de casamento.
	maxDeepWildcards = 4
	// maxStructured: valores maiores não são interpretados para ignorar
	// campos nem para o diff estrutural (custo); comparam pelos bytes.
	maxStructured = 4 << 20
)

// ValidateRules confere e normaliza as regras (sem duplicadas).
func ValidateRules(rules []Rule) ([]Rule, error) {
	if len(rules) > MaxRules {
		return nil, domain.NewError(domain.CodeInvalidArgument, "regras de campos ignorados demais").WithDetail("max", strconv.Itoa(MaxRules))
	}
	out := make([]Rule, 0, len(rules))
	seen := map[Rule]bool{}
	for _, r := range rules {
		r.Pattern = strings.TrimSpace(r.Pattern)
		if r.Pattern == "" {
			continue
		}
		if !strings.HasPrefix(r.Pattern, "/") || len(r.Pattern) > maxRuleLength || len(r.Prefix) > maxRuleLength ||
			countDeep(compilePattern(r.Pattern)) > maxDeepWildcards {
			return nil, domain.NewError(domain.CodeInvalidArgument, "campo ignorado inválido (use um JSON Pointer, ex.: /metadata/updatedAt)").WithDetail("pattern", r.Pattern)
		}
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out, nil
}

func countDeep(p Pattern) int {
	n := 0
	for _, x := range p {
		if x.wild == wildDeep {
			n++
		}
	}
	return n
}

// Pattern é um padrão compilado: nomes literais e curingas separados (um
// campo chamado "*" não vira curinga).
type Pattern []seg

type seg struct {
	name string
	wild uint8
}

const (
	wildNone uint8 = iota
	wildOne        // "*"
	wildDeep       // "**"
)

// compilePattern: "*" e "**" sozinhos no segmento são curingas; o resto é
// nome (com ~0, ~1 e ~2 desfeitos).
func compilePattern(p string) Pattern {
	if p == "" || p == "/" {
		return Pattern{}
	}
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	out := make(Pattern, len(parts))
	for i, raw := range parts {
		switch raw {
		case "*":
			out[i] = seg{wild: wildOne}
		case "**":
			out[i] = seg{wild: wildDeep}
		default:
			out[i] = seg{name: unescapeSeg.Replace(raw)}
		}
	}
	return out
}

var (
	unescapeSeg = strings.NewReplacer("~1", "/", "~2", "*", "~0", "~")
	escapeSeg   = strings.NewReplacer("~", "~0", "/", "~1")
)

// Matcher diz quais padrões valem para uma chave relativa.
type Matcher struct{ rules []compiledRule }

type compiledRule struct {
	prefix string
	pat    Pattern
}

// NewMatcher compila regras já validadas.
func NewMatcher(rules []Rule) *Matcher {
	m := &Matcher{}
	for _, r := range rules {
		m.rules = append(m.rules, compiledRule{prefix: r.Prefix, pat: compilePattern(r.Pattern)})
	}
	return m
}

// For devolve os padrões que valem para a chave relativa.
func (m *Matcher) For(rel string) []Pattern {
	if m == nil {
		return nil
	}
	var out []Pattern
	for _, r := range m.rules {
		if strings.HasPrefix(rel, r.prefix) {
			out = append(out, r.pat)
		}
	}
	return out
}

// pointer monta o caminho de um campo (JSON Pointer; um nome que é só "*"
// ou "**" sai como "~2"/"~2~2" para não virar curinga ao ser ignorado).
func pointer(path []string) string {
	if len(path) == 0 {
		return ""
	}
	var b strings.Builder
	for _, s := range path {
		b.WriteByte('/')
		switch s {
		case "*":
			b.WriteString("~2")
		case "**":
			b.WriteString("~2~2")
		default:
			b.WriteString(escapeSeg.Replace(s))
		}
	}
	return b.String()
}

// matchPath: o caminho casa com o padrão (com "*" e "**").
func matchPath(pat Pattern, path []string) bool {
	if len(pat) == 0 {
		return len(path) == 0
	}
	if pat[0].wild == wildDeep {
		for i := 0; i <= len(path); i++ {
			if matchPath(pat[1:], path[i:]) {
				return true
			}
		}
		return false
	}
	if len(path) == 0 {
		return false
	}
	if pat[0].wild != wildOne && pat[0].name != path[0] {
		return false
	}
	return matchPath(pat[1:], path[1:])
}

func ignored(pats []Pattern, path []string) bool {
	for _, p := range pats {
		if matchPath(p, path) {
			return true
		}
	}
	return false
}

// parseTree interpreta o valor como JSON ou YAML numa árvore comum (mapas
// com chave texto, listas, números como json.Number). ok=false se não for
// estruturado.
func parseTree(v []byte) (any, bool) {
	if len(v) == 0 || len(v) > maxStructured {
		return nil, false
	}
	switch format.Detect(v) {
	case format.JSON:
		d := json.NewDecoder(bytes.NewReader(v))
		d.UseNumber()
		var out any
		if err := d.Decode(&out); err != nil {
			return nil, false
		}
		return out, true
	case format.YAML:
		var y any
		if err := yaml.Unmarshal(v, &y); err != nil {
			return nil, false
		}
		// Normaliza pela ida e volta em JSON: chaves não-texto ou tipos sem
		// JSON (datas) tornam o valor não estruturado para a comparação.
		b, err := json.Marshal(y)
		if err != nil {
			return nil, false
		}
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		var out any
		if err := d.Decode(&out); err != nil {
			return nil, false
		}
		_, isMap := out.(map[string]any)
		_, isList := out.([]any)
		return out, isMap || isList // escalar YAML é texto comum
	}
	return nil, false
}

// prune remove da árvore os nós que casam com os padrões.
func prune(v any, path []string, pats []Pattern) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, c := range t {
			p := append(path[:len(path):len(path)], k)
			if ignored(pats, p) {
				continue
			}
			out[k] = prune(c, p, pats)
		}
		return out
	case []any:
		out := make([]any, 0, len(t))
		for i, c := range t {
			p := append(path[:len(path):len(path)], strconv.Itoa(i))
			if ignored(pats, p) {
				continue
			}
			out = append(out, prune(c, p, pats))
		}
		return out
	case json.Number:
		// número pelo valor, como no diff estrutural: 1, 1.0 e 1e0 são iguais
		return json.Number(canonNumber(string(t)))
	}
	return v
}

// canonNumber escreve um número JSON numa forma única pelo valor exato
// (dígitos sem zeros nas pontas + expoente): "1.50" e "15e-1" → "15e-1",
// "0.0" → "0". Sem float64: inteiros grandes (IDs) não perdem precisão.
// Texto que não é número JSON volta como está.
func canonNumber(s string) string {
	neg := strings.HasPrefix(s, "-")
	t := strings.TrimPrefix(s, "-")
	mant, exp := t, 0
	if i := strings.IndexAny(t, "eE"); i >= 0 {
		e, err := strconv.Atoi(strings.TrimPrefix(t[i+1:], "+"))
		if err != nil || e > 1<<30 || e < -(1<<30) {
			return s
		}
		mant, exp = t[:i], e
	}
	intPart, frac, _ := strings.Cut(mant, ".")
	digits := intPart + frac
	if digits == "" || strings.Trim(digits, "0123456789") != "" {
		return s
	}
	exp -= len(frac)
	digits = strings.TrimLeft(digits, "0")
	if digits == "" {
		return "0"
	}
	trimmed := strings.TrimRight(digits, "0")
	exp += len(digits) - len(trimmed)
	out := trimmed + "e" + strconv.Itoa(exp)
	if neg {
		out = "-" + out
	}
	return out
}

// normHash é o hash do valor sem os campos ignorados (JSON canônico: chaves
// ordenadas, sem espaços). ok=false quando não há regra para a chave ou o
// valor não é estruturado: a comparação fica pelos bytes.
func normHash(v []byte, pats []Pattern) ([32]byte, bool) {
	if len(pats) == 0 {
		return [32]byte{}, false
	}
	tree, ok := parseTree(v)
	if !ok {
		return [32]byte{}, false
	}
	b, err := json.Marshal(prune(tree, []string{}, pats))
	if err != nil {
		return [32]byte{}, false
	}
	return sha256.Sum256(b), true
}
