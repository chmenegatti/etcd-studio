// Package schema valida valores (JSON ou YAML) com JSON Schemas cadastrados
// no app e associados a padrões de chave (E15). Não fala com o etcd nem com
// a rede: `$ref` só alcança os schemas cadastrados.
package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"gopkg.in/yaml.v3"
)

// Modos de um schema.
const (
	// ModeWarn mostra os problemas (editor, Change Preview) e deixa gravar.
	ModeWarn = "warn"
	// ModeBlock recusa a gravação no backend: editor, terminal, importação e
	// sincronização (no lote, a chave vira "pulada").
	ModeBlock = "block"
)

// Rule associa o schema a chaves: padrão (ver glob.go) e, opcionalmente,
// só em alguns ambientes ou conexões (vazio = todos).
type Rule struct {
	Pattern      string   `json:"pattern"`
	Environments []string `json:"environments"`
	ConnIDs      []string `json:"connIds"`
}

// Schema é um JSON Schema cadastrado.
type Schema struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Text: o documento do schema (JSON), guardado como foi escrito.
	Text      string `json:"text"`
	Rules     []Rule `json:"rules"`
	Mode      string `json:"mode"`
	UpdatedAt int64  `json:"updatedAt"`
}

// Ref identifica um schema que se aplica a uma chave.
type Ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Mode string `json:"mode"`
	// Error: o schema não compila (aparece, mas não valida nada).
	Error string `json:"error,omitempty"`
}

// Issue é um problema de validação.
type Issue struct {
	SchemaID string `json:"schemaId"`
	Schema   string `json:"schema"` // nome
	Mode     string `json:"mode"`
	// Pointer: JSON Pointer do valor com problema ("" = o documento).
	Pointer string `json:"pointer"`
	// Code: required, type, additional_properties, enum… (i18n no
	// frontend com Params); Message: texto da biblioteca (em inglês), para
	// os casos sem tradução.
	Code    string            `json:"code"`
	Params  map[string]string `json:"params"`
	Message string            `json:"message"`
	Line    int               `json:"line"`
	Column  int               `json:"column"`
}

// Result é a validação de um valor por todos os schemas da chave.
type Result struct {
	Schemas []Ref   `json:"schemas"`
	Issues  []Issue `json:"issues"`
	// ParseError: o valor não é JSON nem YAML (não dá para validar).
	ParseError string `json:"parseError,omitempty"`
	// Blocked: há problema num schema em modo "bloquear".
	Blocked bool `json:"blocked"`
	// Truncated: problemas além de MaxIssues foram omitidos.
	Truncated bool `json:"truncated"`
}

// Limites.
const (
	MaxIssues     = 200
	MaxSchemaSize = 1 << 20
	MaxValueSize  = 8 << 20 // valores maiores não são validados
	baseURL       = "https://etcd-studio.local/schemas/"
)

// Formatos aceitos como dica (o mesmo vocabulário do editor).
const (
	FormatJSON = "json"
	FormatYAML = "yaml"
)

// Registry guarda os schemas compilados.
type Registry struct {
	mu       sync.RWMutex
	schemas  []Schema
	compiled map[string]*jsonschema.Schema
	errs     map[string]string
}

func NewRegistry() *Registry {
	return &Registry{compiled: map[string]*jsonschema.Schema{}, errs: map[string]string{}}
}

// noRemote recusa carregar qualquer URL: só os schemas cadastrados (e os
// metaschemas embutidos na biblioteca) estão disponíveis.
type noRemote struct{}

func (noRemote) Load(url string) (any, error) {
	return nil, fmt.Errorf("referência externa não é carregada (%s): cadastre o schema no app e use o $id dele", url)
}

func urlOf(id string) string { return baseURL + id + ".json" }

func newCompiler() *jsonschema.Compiler {
	c := jsonschema.NewCompiler()
	c.UseLoader(noRemote{})
	c.AssertFormat()
	return c
}

// addAll registra os documentos dos schemas no compilador (os que não são
// JSON válido ficam de fora; o erro aparece quando forem compilados).
func addAll(c *jsonschema.Compiler, list []Schema, skip string) {
	for _, s := range list {
		if s.ID == skip {
			continue
		}
		if doc, err := jsonschema.UnmarshalJSON(strings.NewReader(s.Text)); err == nil {
			_ = c.AddResource(urlOf(s.ID), doc)
		}
	}
}

// Set troca a lista de schemas e recompila todos, num compilador só (cada
// documento é lido e processado uma vez, e os $ref entre eles são resolvidos
// do cache do compilador).
func (r *Registry) Set(list []Schema) {
	compiled, errs := map[string]*jsonschema.Schema{}, map[string]string{}
	c := newCompiler()
	ok := map[string]bool{}
	for _, s := range list {
		if len(s.Text) > MaxSchemaSize {
			errs[s.ID] = fmt.Sprintf("schema maior que %d bytes", MaxSchemaSize)
			continue
		}
		doc, err := jsonschema.UnmarshalJSON(strings.NewReader(s.Text))
		if err != nil {
			errs[s.ID] = fmt.Errorf("o schema não é JSON válido: %w", err).Error()
			continue
		}
		if err := c.AddResource(urlOf(s.ID), doc); err != nil {
			errs[s.ID] = cleanErr(err).Error()
			continue
		}
		ok[s.ID] = true
	}
	for _, s := range list {
		if !ok[s.ID] {
			continue
		}
		sch, err := c.Compile(urlOf(s.ID))
		if err != nil {
			errs[s.ID] = cleanErr(err).Error()
			continue
		}
		compiled[s.ID] = sch
	}
	r.mu.Lock()
	r.schemas, r.compiled, r.errs = append([]Schema(nil), list...), compiled, errs
	r.mu.Unlock()
}

// Errors devolve o erro de compilação de cada schema que não compila.
func (r *Registry) Errors() map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]string, len(r.errs))
	for k, v := range r.errs {
		out[k] = v
	}
	return out
}

// compile compila s no contexto dos outros schemas (para os $ref).
func compile(list []Schema, s Schema) (*jsonschema.Schema, error) {
	if len(s.Text) > MaxSchemaSize {
		return nil, fmt.Errorf("schema maior que %d bytes", MaxSchemaSize)
	}
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(s.Text))
	if err != nil {
		return nil, fmt.Errorf("o schema não é JSON válido: %w", err)
	}
	c := newCompiler()
	addAll(c, list, s.ID)
	if err := c.AddResource(urlOf(s.ID), doc); err != nil {
		return nil, err
	}
	sch, err := c.Compile(urlOf(s.ID))
	if err != nil {
		return nil, cleanErr(err)
	}
	return sch, nil
}

// cleanErr tira a URL interna das mensagens de compilação.
func cleanErr(err error) error {
	return errors.New(strings.ReplaceAll(err.Error(), baseURL, ""))
}

// Check compila um schema ainda não salvo (no contexto dos cadastrados) e
// devolve o erro, se houver.
func (r *Registry) Check(s Schema) error {
	r.mu.RLock()
	list := append([]Schema(nil), r.schemas...)
	r.mu.RUnlock()
	_, err := compile(append(list, s), s)
	return err
}

// Match devolve os schemas que se aplicam à chave na conexão.
func (r *Registry) Match(connID, env, key string, sep byte) []Ref {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []Ref
	for _, s := range r.schemas {
		if applies(s, connID, env, key, sep) {
			out = append(out, Ref{ID: s.ID, Name: s.Name, Mode: s.Mode, Error: r.errs[s.ID]})
		}
	}
	return out
}

func applies(s Schema, connID, env, key string, sep byte) bool {
	for _, rl := range s.Rules {
		if len(rl.Environments) > 0 && !contains(rl.Environments, env) {
			continue
		}
		if len(rl.ConnIDs) > 0 && !contains(rl.ConnIDs, connID) {
			continue
		}
		if Match(rl.Pattern, key, sep) {
			return true
		}
	}
	return false
}

func contains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// Empty diz se não há schema cadastrado (atalho para não validar nada).
func (r *Registry) Empty() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.schemas) == 0
}

// Validate valida o valor da chave com todos os schemas dela. hint é o
// formato escolhido no editor ("json", "yaml" ou "" para descobrir).
func (r *Registry) Validate(connID, env, key string, sep byte, value []byte, hint string) Result {
	res := Result{Schemas: r.Match(connID, env, key, sep), Issues: []Issue{}}
	if len(res.Schemas) == 0 {
		res.Schemas = []Ref{}
		return res
	}
	r.mu.RLock()
	compiled := map[string]*jsonschema.Schema{}
	for _, ref := range res.Schemas {
		compiled[ref.ID] = r.compiled[ref.ID]
	}
	r.mu.RUnlock()
	return validateWith(res, compiled, value, hint)
}

// Test valida um valor com um schema ainda não salvo (editor de schemas).
func (r *Registry) Test(s Schema, value []byte, hint string) (Result, error) {
	if s.ID == "" {
		s.ID = "_rascunho"
	}
	r.mu.RLock()
	list := append([]Schema(nil), r.schemas...)
	r.mu.RUnlock()
	sch, err := compile(append(list, s), s)
	if err != nil {
		return Result{}, err
	}
	if s.Mode == "" {
		s.Mode = ModeWarn
	}
	res := Result{Schemas: []Ref{{ID: s.ID, Name: s.Name, Mode: s.Mode}}, Issues: []Issue{}}
	return validateWith(res, map[string]*jsonschema.Schema{s.ID: sch}, value, hint), nil
}

func validateWith(res Result, compiled map[string]*jsonschema.Schema, value []byte, hint string) Result {
	if len(value) > MaxValueSize {
		res.ParseError = fmt.Sprintf("valor maior que %d MB: não validado", MaxValueSize>>20)
		return res
	}
	inst, locate, err := parseInstance(value, hint)
	var pos map[string]position // calculadas só se houver problema
	if err != nil {
		res.ParseError = err.Error()
		// um valor que nem é JSON/YAML não passa num schema em modo bloquear
		for _, ref := range res.Schemas {
			if ref.Mode == ModeBlock && ref.Error == "" {
				res.Blocked = true
			}
		}
		return res
	}
	for _, ref := range res.Schemas {
		sch := compiled[ref.ID]
		if sch == nil {
			continue
		}
		err := sch.Validate(inst)
		var ve *jsonschema.ValidationError
		if err == nil || !errors.As(err, &ve) {
			continue
		}
		// um schema em modo bloquear recusa mesmo se os problemas dele
		// passarem do teto (os de outro schema podem ter enchido a lista)
		if ref.Mode == ModeBlock {
			res.Blocked = true
		}
		for _, leaf := range leaves(ve) {
			if len(res.Issues) >= MaxIssues {
				res.Truncated = true
				break
			}
			if pos == nil {
				pos = locate()
			}
			is := issueOf(leaf, pos)
			is.SchemaID, is.Schema, is.Mode = ref.ID, ref.Name, ref.Mode
			res.Issues = append(res.Issues, is)
		}
	}
	sort.SliceStable(res.Issues, func(i, j int) bool {
		a, b := res.Issues[i], res.Issues[j]
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Column < b.Column
	})
	return res
}

// parseInstance lê o valor como JSON ou YAML (com as posições de cada
// ponteiro, calculadas sob demanda). Números ficam como json.Number (sem
// perder precisão).
func parseInstance(value []byte, hint string) (any, func() map[string]position, error) {
	text := string(value)
	asJSON := func() (any, func() map[string]position, error) {
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(value))
		if err != nil {
			return nil, nil, fmt.Errorf("JSON inválido: %w", err)
		}
		return v, func() map[string]position { return locateJSON(text) }, nil
	}
	switch {
	case hint == FormatJSON:
		return asJSON()
	case hint == "" && json.Valid(value):
		return asJSON()
	case hint == "" || hint == FormatYAML:
		var doc yaml.Node
		if err := yaml.Unmarshal(value, &doc); err != nil {
			return nil, nil, fmt.Errorf("nem JSON nem YAML: %w", err)
		}
		if len(doc.Content) == 0 {
			return nil, nil, errors.New("valor vazio")
		}
		var v any
		if err := doc.Decode(&v); err != nil {
			return nil, nil, fmt.Errorf("YAML inválido: %w", err)
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, nil, fmt.Errorf("YAML sem equivalente JSON (chaves que não são texto?): %w", err)
		}
		inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
		if err != nil {
			return nil, nil, err
		}
		return inst, func() map[string]position { return locateYAML(text, &doc) }, nil
	}
	return nil, nil, fmt.Errorf("formato %q não é validado por schema (só JSON e YAML)", hint)
}

// leaves devolve os erros finais (sem causas): os grupos (allOf, $ref,
// properties…) só agrupam.
func leaves(ve *jsonschema.ValidationError) []*jsonschema.ValidationError {
	if len(ve.Causes) == 0 {
		return []*jsonschema.ValidationError{ve}
	}
	var out []*jsonschema.ValidationError
	for _, c := range ve.Causes {
		out = append(out, leaves(c)...)
	}
	return out
}

var printer = message.NewPrinter(language.English)

func issueOf(ve *jsonschema.ValidationError, pos map[string]position) Issue {
	ptr := Pointer(ve.InstanceLocation)
	is := Issue{Pointer: ptr, Params: map[string]string{}, Message: ve.ErrorKind.LocalizedString(printer)}
	p, ok := pos[ptr]
	is.Line, is.Column = p.line, p.col
	set := func(code string, kv ...string) {
		is.Code = code
		for i := 0; i+1 < len(kv); i += 2 {
			is.Params[kv[i]] = kv[i+1]
		}
	}
	switch k := ve.ErrorKind.(type) {
	case *kind.Required:
		set("required", "missing", strings.Join(k.Missing, ", "))
	case *kind.Type:
		set("type", "got", k.Got, "want", strings.Join(k.Want, " | "))
	case *kind.AdditionalProperties:
		set("additional_properties", "properties", strings.Join(k.Properties, ", "))
		// marca a primeira propriedade a mais, não o objeto
		if q, ok := pos[ptr+Pointer([]string{k.Properties[0]})]; ok && q.keyLine > 0 {
			is.Line, is.Column = q.keyLine, q.keyCol
		}
	case *kind.Enum:
		set("enum", "got", js(k.Got), "want", jsList(k.Want))
	case *kind.Const:
		set("const", "got", js(k.Got), "want", js(k.Want))
	case *kind.Format:
		set("format", "got", js(k.Got), "want", k.Want)
	case *kind.MinLength:
		set("min_length", "got", strconv.Itoa(k.Got), "want", strconv.Itoa(k.Want))
	case *kind.MaxLength:
		set("max_length", "got", strconv.Itoa(k.Got), "want", strconv.Itoa(k.Want))
	case *kind.Pattern:
		set("pattern", "got", k.Got, "want", k.Want)
	case *kind.Minimum:
		set("minimum", "got", rat(k.Got), "want", rat(k.Want))
	case *kind.Maximum:
		set("maximum", "got", rat(k.Got), "want", rat(k.Want))
	case *kind.ExclusiveMinimum:
		set("exclusive_minimum", "got", rat(k.Got), "want", rat(k.Want))
	case *kind.ExclusiveMaximum:
		set("exclusive_maximum", "got", rat(k.Got), "want", rat(k.Want))
	case *kind.MultipleOf:
		set("multiple_of", "got", rat(k.Got), "want", rat(k.Want))
	case *kind.MinItems:
		set("min_items", "got", strconv.Itoa(k.Got), "want", strconv.Itoa(k.Want))
	case *kind.MaxItems:
		set("max_items", "got", strconv.Itoa(k.Got), "want", strconv.Itoa(k.Want))
	case *kind.UniqueItems:
		set("unique_items", "a", strconv.Itoa(k.Duplicates[0]), "b", strconv.Itoa(k.Duplicates[1]))
	case *kind.MinProperties:
		set("min_properties", "got", strconv.Itoa(k.Got), "want", strconv.Itoa(k.Want))
	case *kind.MaxProperties:
		set("max_properties", "got", strconv.Itoa(k.Got), "want", strconv.Itoa(k.Want))
	case *kind.DependentRequired:
		set("dependent_required", "prop", k.Prop, "missing", strings.Join(k.Missing, ", "))
	case *kind.Dependency:
		set("dependent_required", "prop", k.Prop, "missing", strings.Join(k.Missing, ", "))
	case *kind.FalseSchema:
		set("false_schema")
		if q, ok := pos[ptr]; ok && q.keyLine > 0 {
			is.Line, is.Column = q.keyLine, q.keyCol
		}
	case *kind.OneOf:
		set("one_of")
	default:
		set("other")
	}
	if !ok && is.Line == 0 {
		is.Line, is.Column = 1, 1
	}
	return is
}

func js(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	if len(b) > 80 {
		return string(b[:77]) + "…"
	}
	return string(b)
}

func jsList(vs []any) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = js(v)
	}
	s := strings.Join(parts, ", ")
	if len(s) > 200 {
		s = s[:197] + "…"
	}
	return s
}

func rat(r *big.Rat) string {
	if r == nil {
		return ""
	}
	if r.IsInt() {
		return r.Num().String()
	}
	f, _ := r.Float64()
	return strconv.FormatFloat(f, 'g', -1, 64)
}
