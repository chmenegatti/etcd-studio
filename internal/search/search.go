// Package search varre o keyspace de uma conexão procurando chaves por
// nome, caminho ou conteúdo (PLAN §3.2, backlog 4.x). Toda varredura roda
// no backend, num escopo (prefixo), numa revisão fixa, com teto de chaves
// varridas e de resultados, e para assim que o contexto é cancelado — o
// frontend nunca recebe o banco, só os resultados.
package search

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/format"
)

// Onde procurar.
const (
	FieldName  = "name"  // último segmento da chave
	FieldKey   = "key"   // caminho completo
	FieldValue = "value" // conteúdo (só valores de texto)
	FieldAny   = "any"   // caminho ou conteúdo
)

// Como comparar.
const (
	MatchContains   = "contains" // parcial
	MatchExact      = "exact"
	MatchStartsWith = "startsWith" // em FieldKey vira leitura por intervalo (busca por prefixo nativa)
	MatchRegex      = "regex"      // RE2: tempo linear, sem retrocesso catastrófico
)

// Tetos padrão por cluster.
const (
	DefaultMaxScanned = 500_000
	DefaultMaxResults = 2_000
	// Tetos máximos aceitos (o usuário pode pedir mais que o padrão, não ilimitado):
	// os resultados ficam em memória para exportar e vão todos ao frontend.
	CapMaxScanned = 20_000_000
	CapMaxResults = 50_000
	MaxPattern    = 1_000
	// maxValueScan: valores maiores são lidos só até aqui na busca por conteúdo.
	maxValueScan  = 1 << 20
	snippetRadius = 60
)

// Query descreve uma busca (igual para todas as conexões da pesquisa).
type Query struct {
	Text          string `json:"text"`
	Field         string `json:"field"`
	Match         string `json:"match"`
	CaseSensitive bool   `json:"caseSensitive"`
	PrefixID      string `json:"prefixId"` // escopo (pasta); vazio = keyspace inteiro
	MaxScanned    int    `json:"maxScanned"`
	MaxResults    int    `json:"maxResults"`
}

// Result é uma chave encontrada.
type Result struct {
	KeyID   string `json:"keyId"`
	Key     string `json:"key"`
	MatchIn string `json:"matchIn"` // "key" ou "value"
	Snippet string `json:"snippet,omitempty"`
	// Posição do trecho encontrado (em runas) na chave ou no snippet, para destacar.
	Start       int   `json:"start"`
	End         int   `json:"end"`
	Size        int   `json:"size"`
	ModRevision int64 `json:"modRevision"`
}

// Progress é o andamento de uma varredura.
type Progress struct {
	Scanned   int   `json:"scanned"`
	Found     int   `json:"found"`
	Revision  int64 `json:"revision"`
	Truncated bool  `json:"truncated"` // parou no teto (chaves varridas ou resultados)
}

// matcher compara um texto e devolve onde casou (bytes).
type matcher func(s string) (start, end int, ok bool)

// Compile valida a consulta e monta o comparador.
func Compile(q Query) (matcher, error) {
	if q.Text == "" {
		return nil, domain.NewError(domain.CodeInvalidArgument, "texto da busca vazio")
	}
	if len(q.Text) > MaxPattern {
		return nil, domain.NewError(domain.CodeInvalidArgument, "texto da busca longo demais")
	}
	switch q.Field {
	case FieldName, FieldKey, FieldValue, FieldAny:
	default:
		return nil, domain.NewError(domain.CodeInvalidArgument, "campo de busca inválido").WithDetail("field", q.Field)
	}
	switch q.Match {
	case MatchRegex:
		expr := q.Text
		if !q.CaseSensitive {
			expr = "(?i)" + expr
		}
		re, err := regexp.Compile(expr)
		if err != nil {
			return nil, domain.Wrap(domain.CodeInvalidArgument, "expressão regular inválida", err).WithDetail("detail", err.Error())
		}
		return func(s string) (int, int, bool) {
			loc := re.FindStringIndex(s)
			if loc == nil {
				return 0, 0, false
			}
			return loc[0], loc[1], true
		}, nil
	case MatchContains, MatchExact, MatchStartsWith:
	default:
		return nil, domain.NewError(domain.CodeInvalidArgument, "tipo de comparação inválido").WithDetail("match", q.Match)
	}
	needle := q.Text
	fold := func(s string) string { return s }
	if !q.CaseSensitive {
		fold = strings.ToLower
		needle = strings.ToLower(needle)
	}
	// Minúsculas podem mudar o tamanho em bytes (ex.: "İ"): aí as posições
	// do texto convertido não valem no original, e o resultado vai sem destaque.
	span := func(s, f string, start, end int) (int, int, bool) {
		if len(f) != len(s) {
			return 0, 0, true
		}
		return start, end, true
	}
	switch q.Match {
	case MatchExact:
		return func(s string) (int, int, bool) {
			if f := fold(s); f == needle {
				return span(s, f, 0, len(s))
			}
			return 0, 0, false
		}, nil
	case MatchStartsWith:
		return func(s string) (int, int, bool) {
			if f := fold(s); strings.HasPrefix(f, needle) {
				return span(s, f, 0, len(needle))
			}
			return 0, 0, false
		}, nil
	}
	return func(s string) (int, int, bool) {
		f := fold(s)
		i := strings.Index(f, needle)
		if i < 0 {
			return 0, 0, false
		}
		return span(s, f, i, i+len(needle))
	}, nil
}

// Emit recebe resultados conforme aparecem (lotes) e o andamento.
type Emit func(results []Result, p Progress)

// Run varre o escopo e chama emit a cada página com o que achou. Para no
// cancelamento do ctx (a leitura em andamento é abortada pelo gRPC), no teto
// de chaves varridas ou no de resultados.
func Run(ctx context.Context, r explorer.Reader, sep byte, q Query, emit Emit) (Progress, error) {
	match, err := Compile(q)
	if err != nil {
		return Progress{}, err
	}
	if q.MaxScanned <= 0 {
		q.MaxScanned = DefaultMaxScanned
	}
	if q.MaxResults <= 0 {
		q.MaxResults = DefaultMaxResults
	}
	q.MaxScanned, q.MaxResults = min(q.MaxScanned, CapMaxScanned), min(q.MaxResults, CapMaxResults)
	scope, err := explorer.FromID(q.PrefixID)
	if err != nil {
		return Progress{}, err
	}
	from, end := scope, clientv3.GetPrefixRangeEnd(scope)
	if scope == "" {
		from, end = "\x00", "\x00" // keyspace inteiro (WithFromKey)
	}
	// Busca por prefixo no caminho, diferenciando maiúsculas: só o intervalo.
	if q.Field == FieldKey && q.Match == MatchStartsWith && q.CaseSensitive {
		if strings.HasPrefix(q.Text, scope) {
			from, end = q.Text, clientv3.GetPrefixRangeEnd(q.Text)
		} else if !strings.HasPrefix(scope, q.Text) {
			return Progress{}, nil // escopo e prefixo não se cruzam
		}
	}
	needValue := q.Field == FieldValue || q.Field == FieldAny
	page := int64(1000)
	if needValue {
		page = 200 // páginas com valores: menores, para cancelar rápido
	}
	var p Progress
	for {
		if err := ctx.Err(); err != nil {
			return p, err
		}
		opts := []clientv3.OpOption{clientv3.WithLimit(page)}
		if end == "\x00" {
			opts = append(opts, clientv3.WithFromKey())
		} else {
			opts = append(opts, clientv3.WithRange(end))
		}
		if !needValue {
			opts = append(opts, clientv3.WithKeysOnly())
		}
		if p.Revision > 0 {
			opts = append(opts, clientv3.WithRev(p.Revision))
		}
		resp, err := r.Get(ctx, from, opts...)
		if err != nil {
			return p, err
		}
		if p.Revision == 0 {
			p.Revision = resp.Header.Revision
		}
		var found []Result
		for i, kv := range resp.Kvs {
			if i%64 == 0 && ctx.Err() != nil { // páginas com valores grandes: confere no meio também
				return p, ctx.Err()
			}
			p.Scanned++
			if res, ok := check(kv.Key, kv.Value, sep, q.Field, match); ok {
				res.Size, res.ModRevision = len(kv.Value), kv.ModRevision
				if !needValue {
					res.Size = -1 // KeysOnly não traz o tamanho
				}
				found = append(found, res)
				p.Found++
				if p.Found >= q.MaxResults {
					p.Truncated = true
					emit(found, p)
					return p, nil
				}
			}
			if p.Scanned >= q.MaxScanned {
				p.Truncated = resp.More || i < len(resp.Kvs)-1
				emit(found, p)
				return p, nil
			}
		}
		emit(found, p)
		if !resp.More || len(resp.Kvs) == 0 {
			return p, nil
		}
		from = string(resp.Kvs[len(resp.Kvs)-1].Key) + "\x00"
	}
}

func check(key, value []byte, sep byte, field string, match matcher) (Result, bool) {
	k := string(key)
	disp, _ := explorer.Display(k)
	res := Result{KeyID: explorer.ID(k), Key: disp, MatchIn: "key"}
	switch field {
	case FieldName:
		t := k
		if len(t) > 1 && t[len(t)-1] == sep {
			t = t[:len(t)-1]
		}
		off := strings.LastIndexByte(t, sep) + 1
		if s, e, ok := match(t[off:]); ok {
			res.Start, res.End = runeSpan(k, off+s, off+e)
			return res, true
		}
	case FieldKey:
		if s, e, ok := match(k); ok {
			res.Start, res.End = runeSpan(k, s, e)
			return res, true
		}
	case FieldAny, FieldValue:
		if field == FieldAny {
			if s, e, ok := match(k); ok {
				res.Start, res.End = runeSpan(k, s, e)
				return res, true
			}
		}
		// Só valores de texto. format.Detect rodaria os parsers (JSON, YAML,
		// TOML) em cada valor — caro numa varredura; basta saber se é texto.
		v := value
		if len(v) > maxValueScan {
			v = v[:maxValueScan]
		}
		if len(v) == 0 || format.IsKubernetes(v) || !format.IsText(v) {
			return res, false
		}
		text := string(bytes.ToValidUTF8(v, nil))
		if s, e, ok := match(text); ok {
			res.MatchIn = "value"
			res.Snippet, res.Start, res.End = snippet(text, s, e)
			return res, true
		}
	}
	return res, false
}

// runeSpan converte posições em bytes para runas (o frontend destaca por caractere).
func runeSpan(s string, start, end int) (int, int) {
	if !utf8.ValidString(s) || end > len(s) || start > end {
		return 0, 0 // nome com bytes inválidos: exibido escapado, sem destaque
	}
	return utf8.RuneCountInString(s[:start]), utf8.RuneCountInString(s[:end])
}

// snippet recorta o texto em volta do trecho encontrado (uma linha, sem quebras).
func snippet(text string, start, end int) (string, int, int) {
	if end > len(text) || start > end {
		start, end = 0, 0
	}
	from := max(0, start-snippetRadius)
	to := min(len(text), end+snippetRadius)
	for from > 0 && !utf8.RuneStart(text[from]) {
		from--
	}
	for to < len(text) && !utf8.RuneStart(text[to]) {
		to++
	}
	pre, hit, post := text[from:start], text[start:end], text[end:to]
	clean := func(s string) string {
		return strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(s)
	}
	lead := ""
	if from > 0 {
		lead = "…"
	}
	tail := ""
	if to < len(text) {
		tail = "…"
	}
	out := lead + clean(pre)
	s := utf8.RuneCountInString(out)
	out += clean(hit)
	e := utf8.RuneCountInString(out)
	return out + clean(post) + tail, s, e
}
