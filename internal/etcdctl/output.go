package etcdctl

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"etcdstudio/internal/explorer"
)

// Tipos de saída (como o frontend desenha).
const (
	KindKVs   = "kvs"   // chaves e valores
	KindTable = "table" // tabela
	KindText  = "text"  // texto
	KindJSON  = "json"  // JSON formatado
)

// Limites da saída: o terminal mostra, não exporta (para isso há a exportação).
const (
	MaxValueBytes  = 64 << 10 // valor maior aparece cortado
	MaxOutputBytes = 4 << 20  // a saída para de crescer aqui
	DefaultLimit   = 1000     // get sem --limit traz no máximo isto
)

// Notice é um aviso junto da saída (chave i18n term.notice.<code>).
type Notice struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params,omitempty"`
}

// KV é uma chave na saída.
type KV struct {
	Key            string `json:"key"`
	KeyBinary      bool   `json:"keyBinary"`
	Value          string `json:"value"`
	Binary         bool   `json:"binary"` // Value é um hexdump
	Size           int    `json:"size"`
	Truncated      bool   `json:"truncated"`
	CreateRevision int64  `json:"createRevision"`
	ModRevision    int64  `json:"modRevision"`
	Version        int64  `json:"version"`
	Lease          int64  `json:"lease"`
}

// Table é uma saída tabular.
type Table struct {
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
}

// Output é o resultado de um comando, pronto para mostrar. Text é a mesma
// saída em texto (o que "copiar saída" copia), no formato pedido com -w.
type Output struct {
	Kind       string   `json:"kind"`
	Text       string   `json:"text"`
	KVs        []KV     `json:"kvs,omitempty"`
	KeysOnly   bool     `json:"keysOnly,omitempty"`
	ValuesOnly bool     `json:"valuesOnly,omitempty"`
	Table      *Table   `json:"table,omitempty"`
	Count      int64    `json:"count"`
	More       bool     `json:"more"`
	Revision   int64    `json:"revision"`
	Notices    []Notice `json:"notices"`
}

// Notify acrescenta um aviso.
func (o *Output) Notify(code string, kv ...string) {
	n := Notice{Code: code}
	if len(kv) > 0 {
		n.Params = map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			n.Params[kv[i]] = kv[i+1]
		}
	}
	o.Notices = append(o.Notices, n)
}

// RawKV é uma chave como o etcd devolve.
type RawKV struct {
	Key, Value                                  []byte
	CreateRevision, ModRevision, Version, Lease int64
}

// KVOptions são as flags de exibição do get.
type KVOptions struct {
	Mode       string // -w
	KeysOnly   bool
	ValuesOnly bool
	CountOnly  bool
}

// KVOutput monta a saída do get.
func KVOutput(kvs []RawKV, revision, count int64, more bool, o KVOptions) Output {
	out := Output{Kind: KindKVs, Count: count, More: more, Revision: revision, KeysOnly: o.KeysOnly, ValuesOnly: o.ValuesOnly, KVs: []KV{}, Notices: []Notice{}}
	if o.CountOnly {
		out.Kind, out.Text = KindText, strconv.FormatInt(count, 10)
		if o.Mode == OutJSON {
			out.Kind, out.Text = KindJSON, mustJSON(map[string]any{"header": map[string]any{"revision": revision}, "count": count})
		}
		return out
	}
	var text strings.Builder
	size := 0
	shown := 0
	for _, kv := range kvs {
		size += len(kv.Key) + min(len(kv.Value), MaxValueBytes)
		if size > MaxOutputBytes && shown > 0 {
			out.Notify("output_cut", "shown", strconv.Itoa(shown), "total", strconv.Itoa(len(kvs)))
			break
		}
		shown++
		k := KV{CreateRevision: kv.CreateRevision, ModRevision: kv.ModRevision, Version: kv.Version, Lease: kv.Lease, Size: len(kv.Value)}
		k.Key, k.KeyBinary = explorer.Display(string(kv.Key))
		if !o.KeysOnly {
			v := kv.Value
			if len(v) > MaxValueBytes {
				v, k.Truncated = v[:MaxValueBytes], true
			}
			if isText(v) {
				k.Value = string(v)
			} else {
				k.Value, k.Binary = explorer.HexDump(v, 4096), true
			}
		}
		out.KVs = append(out.KVs, k)
		switch {
		case o.KeysOnly:
			text.WriteString(k.Key + "\n")
		case o.ValuesOnly:
			text.WriteString(k.Value + "\n")
		default:
			text.WriteString(k.Key + "\n" + k.Value + "\n")
		}
	}
	switch o.Mode {
	case OutJSON:
		out.Kind, out.Text = KindJSON, kvJSON(kvs[:shown], revision, count, more, o.KeysOnly)
	case OutTable:
		t := &Table{Columns: []string{"KEY", "CREATE", "MODIFY", "VERSION", "LEASE"}}
		if !o.KeysOnly {
			t.Columns = append(t.Columns, "VALUE")
		}
		for _, k := range out.KVs {
			row := []string{k.Key, i64(k.CreateRevision), i64(k.ModRevision), i64(k.Version), leaseHex(k.Lease)}
			if !o.KeysOnly {
				row = append(row, oneLine(k.Value, 80))
			}
			t.Rows = append(t.Rows, row)
		}
		out.Kind, out.Table, out.Text = KindTable, t, ASCIITable(t)
	default:
		out.Text = strings.TrimSuffix(text.String(), "\n")
	}
	return out
}

// isText: UTF-8 válido e sem caracteres de controle além de \t \n \r.
func isText(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for _, c := range b {
		if c < 0x20 && c != '\t' && c != '\n' && c != '\r' {
			return false
		}
	}
	return true
}

// kvJSON segue o formato do etcdctl -w json, com chave e valor em texto
// quando são texto (o etcdctl usa sempre base64) e "*_base64" quando não.
func kvJSON(kvs []RawKV, revision, count int64, more, keysOnly bool) string {
	list := make([]map[string]any, 0, len(kvs))
	for _, kv := range kvs {
		m := map[string]any{"create_revision": kv.CreateRevision, "mod_revision": kv.ModRevision, "version": kv.Version}
		putBytes(m, "key", kv.Key)
		if !keysOnly {
			putBytes(m, "value", kv.Value)
		}
		if kv.Lease != 0 {
			m["lease"] = kv.Lease
		}
		list = append(list, m)
	}
	return mustJSON(map[string]any{"header": map[string]any{"revision": revision}, "kvs": list, "count": count, "more": more})
}

func putBytes(m map[string]any, name string, b []byte) {
	if isText(b) {
		m[name] = string(b)
	} else {
		m[name+"_base64"] = base64.StdEncoding.EncodeToString(b)
	}
}

func mustJSON(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(b)
}

// TableOutput monta a saída de um comando tabular: tabela no app; em texto,
// linhas separadas por vírgula (simple, como o etcdctl), tabela ASCII
// (table) ou JSON (json, a partir de data).
func TableOutput(t *Table, mode string, data any) Output {
	out := Output{Kind: KindTable, Table: t, Notices: []Notice{}, Count: int64(len(t.Rows))}
	switch mode {
	case OutJSON:
		out.Kind, out.Table, out.Text = KindJSON, nil, mustJSON(data)
	case OutTable:
		out.Text = ASCIITable(t)
	default:
		lines := make([]string, len(t.Rows))
		for i, r := range t.Rows {
			lines[i] = strings.Join(r, ", ")
		}
		out.Text = strings.Join(lines, "\n")
	}
	return out
}

// TextOutput é uma saída de texto (em -w json, data vira o JSON).
func TextOutput(text, mode string, data any) Output {
	if mode == OutJSON && data != nil {
		return Output{Kind: KindJSON, Text: mustJSON(data), Notices: []Notice{}}
	}
	return Output{Kind: KindText, Text: text, Notices: []Notice{}}
}

// ASCIITable desenha a tabela como o etcdctl -w table.
func ASCIITable(t *Table) string {
	w := make([]int, len(t.Columns))
	for i, c := range t.Columns {
		w[i] = utf8.RuneCountInString(c)
	}
	for _, r := range t.Rows {
		for i, c := range r {
			if i < len(w) {
				w[i] = max(w[i], utf8.RuneCountInString(c))
			}
		}
	}
	var b strings.Builder
	sep := func() {
		b.WriteString("+")
		for _, n := range w {
			b.WriteString(strings.Repeat("-", n+2) + "+")
		}
		b.WriteString("\n")
	}
	row := func(r []string) {
		b.WriteString("|")
		for i, n := range w {
			c := ""
			if i < len(r) {
				c = r[i]
			}
			b.WriteString(" " + c + strings.Repeat(" ", n-utf8.RuneCountInString(c)) + " |")
		}
		b.WriteString("\n")
	}
	sep()
	row(t.Columns)
	sep()
	for _, r := range t.Rows {
		row(r)
	}
	sep()
	return strings.TrimSuffix(b.String(), "\n")
}

func i64(n int64) string { return strconv.FormatInt(n, 10) }

func leaseHex(l int64) string {
	if l == 0 {
		return "0"
	}
	return strconv.FormatInt(l, 16)
}

func oneLine(s string, n int) string {
	s = strings.NewReplacer("\n", "↵", "\r", "", "\t", " ").Replace(s)
	if utf8.RuneCountInString(s) > n {
		r := []rune(s)
		return string(r[:n-1]) + "…"
	}
	return s
}
