// Package tmpl são os templates de configuração (E16): um conjunto de
// chaves e valores com variáveis `{{nome}}` que, preenchidas, viram as
// chaves a criar — sempre por um plano de lote com Change Preview.
//
// Sintaxe, de propósito pequena (nada de laços ou condicionais):
//
//   - `{{nome}}` troca pelo valor da variável;
//   - `{{nome|json}}` troca pelo valor escapado para dentro de uma string
//     JSON (aspas, barras e controles), sem as aspas de fora;
//   - espaços dentro das chaves são aceitos: `{{ nome }}`;
//   - `\{{` escreve `{{` literal.
package tmpl

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Limites.
const (
	MaxTemplates = 200
	MaxEntries   = 500
	MaxVariables = 50
	MaxValueSize = 1 << 20
	MaxTotalSize = 8 << 20
	MaxName      = 100
	MaxVarValue  = 4096
)

// Variáveis preenchidas pelo app quando o template não as declara.
const (
	BuiltinEnv        = "env"        // ambiente da conexão (dev, hml, qa, prod…)
	BuiltinConnection = "connection" // nome da conexão
)

// Variable é uma variável declarada.
type Variable struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Default  string `json:"default"`
	Required bool   `json:"required"`
	// Pattern: expressão regular opcional que o valor tem que casar inteiro.
	Pattern string `json:"pattern"`
}

// Entry é uma chave do template (chave e valor com variáveis).
type Entry struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Template é um modelo de configuração.
type Template struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Variables   []Variable `json:"variables"`
	Entries     []Entry    `json:"entries"`
	UpdatedAt   int64      `json:"updatedAt"`
}

// Rendered é uma chave pronta.
type Rendered struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

var (
	nameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	refRE  = regexp.MustCompile(`\\?\{\{\s*([^{}|\s]*)\s*(?:\|\s*([^{}\s]*)\s*)?\}\}`)
)

// ValidName diz se o nome de variável é aceito.
func ValidName(n string) bool { return nameRE.MatchString(n) }

// Error é um problema de template com motivo e parâmetros (o frontend traduz).
type Error struct {
	Reason string
	Params map[string]string
}

func (e *Error) Error() string {
	keys := make([]string, 0, len(e.Params))
	for k := range e.Params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := []string{e.Reason}
	for _, k := range keys {
		parts = append(parts, k+"="+e.Params[k])
	}
	return strings.Join(parts, " ")
}

func fail(reason string, kv ...string) *Error {
	e := &Error{Reason: reason, Params: map[string]string{}}
	for i := 0; i+1 < len(kv); i += 2 {
		e.Params[kv[i]] = kv[i+1]
	}
	return e
}

// refs devolve as referências do texto: nome e filtro (sem os escapados).
func refs(s string) (out [][2]string) {
	for _, m := range refRE.FindAllStringSubmatch(s, -1) {
		if strings.HasPrefix(m[0], `\`) {
			continue
		}
		out = append(out, [2]string{m[1], m[2]})
	}
	return out
}

// Used devolve as variáveis usadas nas chaves e valores, em ordem de
// primeira aparição.
func Used(t Template) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range t.Entries {
		for _, s := range []string{e.Key, e.Value} {
			for _, r := range refs(s) {
				if !seen[r[0]] {
					seen[r[0]] = true
					out = append(out, r[0])
				}
			}
		}
	}
	return out
}

// Check confere o template: nomes, limites, variáveis declaradas e as usadas.
// Usar uma variável não declarada é aceito só para as embutidas.
func Check(t Template) error {
	switch {
	case strings.TrimSpace(t.Name) == "":
		return fail("template_name")
	case len([]rune(t.Name)) > MaxName:
		return fail("template_name_long", "max", fmt.Sprint(MaxName))
	case len(t.Entries) == 0:
		return fail("template_empty")
	case len(t.Entries) > MaxEntries:
		return fail("template_entries_many", "max", fmt.Sprint(MaxEntries))
	case len(t.Variables) > MaxVariables:
		return fail("template_vars_many", "max", fmt.Sprint(MaxVariables))
	}
	declared := map[string]bool{}
	for _, v := range t.Variables {
		if !ValidName(v.Name) {
			return fail("template_var_name", "name", v.Name)
		}
		if declared[v.Name] {
			return fail("template_var_repeated", "name", v.Name)
		}
		declared[v.Name] = true
		if v.Pattern != "" {
			if _, err := regexp.Compile("^(?:" + v.Pattern + ")$"); err != nil {
				return fail("template_var_pattern", "name", v.Name)
			}
		}
	}
	total := 0
	for i, e := range t.Entries {
		if strings.TrimSpace(e.Key) == "" {
			return fail("template_key_empty", "row", fmt.Sprint(i+1))
		}
		if len(e.Value) > MaxValueSize {
			return fail("template_value_size", "row", fmt.Sprint(i+1), "max", fmt.Sprint(MaxValueSize))
		}
		total += len(e.Key) + len(e.Value)
		for _, s := range []string{e.Key, e.Value} {
			for _, r := range refs(s) {
				switch {
				case !ValidName(r[0]):
					return fail("template_ref", "row", fmt.Sprint(i+1), "ref", r[0])
				case r[1] != "" && r[1] != "json":
					return fail("template_filter", "row", fmt.Sprint(i+1), "filter", r[1])
				case !declared[r[0]] && r[0] != BuiltinEnv && r[0] != BuiltinConnection:
					return fail("template_undeclared", "row", fmt.Sprint(i+1), "name", r[0])
				}
			}
		}
	}
	if total > MaxTotalSize {
		return fail("template_size", "max", fmt.Sprint(MaxTotalSize))
	}
	return nil
}

// Values completa os valores: o informado, senão o padrão da variável,
// senão o embutido; confere obrigatórias e padrões.
func Values(t Template, given, builtins map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range builtins {
		out[k] = v
	}
	for _, v := range t.Variables {
		val, ok := given[v.Name]
		if !ok || val == "" {
			val = v.Default
		}
		if val == "" {
			if b, ok := builtins[v.Name]; ok {
				val = b
			}
		}
		if len(val) > MaxVarValue {
			return nil, fail("template_var_long", "name", v.Name, "max", fmt.Sprint(MaxVarValue))
		}
		if val == "" && v.Required {
			return nil, fail("template_var_required", "name", v.Name)
		}
		if v.Pattern != "" && val != "" {
			re, err := regexp.Compile("^(?:" + v.Pattern + ")$")
			if err != nil || !re.MatchString(val) {
				return nil, fail("template_var_mismatch", "name", v.Name, "pattern", v.Pattern)
			}
		}
		out[v.Name] = val
	}
	return out, nil
}

// expand troca as referências do texto pelos valores.
func expand(s string, vals map[string]string) string {
	return refRE.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasPrefix(m, `\`) {
			return m[1:]
		}
		sub := refRE.FindStringSubmatch(m)
		v := vals[sub[1]]
		if sub[2] == "json" {
			// sem o escape de HTML do json.Marshal (`<` não vira `\u003c`)
			var b strings.Builder
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			_ = enc.Encode(v)
			s := strings.TrimSuffix(b.String(), "\n")
			return s[1 : len(s)-1]
		}
		return v
	})
}

// Render monta as chaves e valores com os valores das variáveis.
func Render(t Template, vals map[string]string) ([]Rendered, error) {
	if err := Check(t); err != nil {
		return nil, err
	}
	out := make([]Rendered, 0, len(t.Entries))
	seen := make(map[string]int, len(t.Entries))
	total := 0
	for i, e := range t.Entries {
		k := expand(e.Key, vals)
		if strings.TrimSpace(k) == "" {
			return nil, fail("template_key_empty", "row", fmt.Sprint(i+1))
		}
		if j, ok := seen[k]; ok {
			return nil, fail("template_key_repeated", "row", fmt.Sprint(i+1), "other", fmt.Sprint(j+1), "key", k)
		}
		seen[k] = i
		v := expand(e.Value, vals)
		// os tetos valem também depois de trocar as variáveis (cada {{x}}
		// pode virar milhares de caracteres)
		if len(v) > MaxValueSize {
			return nil, fail("template_value_size", "row", fmt.Sprint(i+1), "max", fmt.Sprint(MaxValueSize))
		}
		if total += len(k) + len(v); total > MaxTotalSize {
			return nil, fail("template_size", "max", fmt.Sprint(MaxTotalSize))
		}
		out = append(out, Rendered{Key: k, Value: v})
	}
	return out, nil
}

// Escape protege as referências `{{…}}` de um texto copiado do etcd (viram
// literais no template).
func Escape(s string) string {
	return refRE.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasPrefix(m, `\`) {
			return m // já escapada no texto original: fica como está
		}
		return `\` + m
	})
}
