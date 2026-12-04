package envdiff

import (
	"encoding/json"
	"sort"
	"strconv"
	"unicode/utf8"
)

// Change é uma diferença entre dois valores estruturados, num caminho
// (JSON Pointer). Left/Right em JSON compacto, cortados para exibição.
type Change struct {
	Path    string `json:"path"`
	Kind    string `json:"kind"` // added | removed | changed
	Left    string `json:"left,omitempty"`
	Right   string `json:"right,omitempty"`
	Ignored bool   `json:"ignored"` // caminho em campo ignorado: não conta como diferença
}

// Structural é o diff estrutural de um par de valores.
type Structural struct {
	OK        bool     `json:"ok"` // os dois lados são JSON/YAML estruturado
	Changes   []Change `json:"changes"`
	Truncated bool     `json:"truncated"`
	// Differs: há mudança fora dos campos ignorados.
	Differs bool `json:"differs"`
}

const (
	maxChanges   = 2000
	maxShownJSON = 300
)

// Diff compara dois valores JSON/YAML campo a campo. Mudanças em campos
// ignorados (padrões já filtrados para a chave) vêm marcadas.
func Diff(a, b []byte, pats [][]string) Structural {
	ta, okA := parseTree(a)
	tb, okB := parseTree(b)
	if !okA || !okB {
		return Structural{Changes: []Change{}}
	}
	d := &differ{pats: pats, out: Structural{OK: true, Changes: []Change{}}}
	d.walk(ta, tb, []string{})
	return d.out
}

type differ struct {
	pats [][]string
	out  Structural
}

func (d *differ) add(path []string, kind string, l, r any, have bool) {
	ig := ignored(d.pats, path)
	if !ig {
		d.out.Differs = true
	}
	if len(d.out.Changes) >= maxChanges {
		d.out.Truncated = true
		return
	}
	c := Change{Path: pointer(path), Kind: kind, Ignored: ig}
	if kind != "added" {
		c.Left = shown(l)
	}
	if kind != "removed" && have {
		c.Right = shown(r)
	}
	d.out.Changes = append(d.out.Changes, c)
}

func (d *differ) walk(a, b any, path []string) {
	child := func(s string) []string { return append(path[:len(path):len(path)], s) }
	switch ta := a.(type) {
	case map[string]any:
		tb, ok := b.(map[string]any)
		if !ok {
			d.add(path, "changed", a, b, true)
			return
		}
		keys := make([]string, 0, len(ta)+len(tb))
		for k := range ta {
			keys = append(keys, k)
		}
		for k := range tb {
			if _, in := ta[k]; !in {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			va, inA := ta[k]
			vb, inB := tb[k]
			switch {
			case !inB:
				d.add(child(k), "removed", va, nil, false)
			case !inA:
				d.add(child(k), "added", nil, vb, true)
			default:
				d.walk(va, vb, child(k))
			}
		}
	case []any:
		tb, ok := b.([]any)
		if !ok {
			d.add(path, "changed", a, b, true)
			return
		}
		for i := 0; i < max(len(ta), len(tb)); i++ {
			p := child(strconv.Itoa(i))
			switch {
			case i >= len(tb):
				d.add(p, "removed", ta[i], nil, false)
			case i >= len(ta):
				d.add(p, "added", nil, tb[i], true)
			default:
				d.walk(ta[i], tb[i], p)
			}
		}
	default:
		if !sameScalar(a, b) {
			d.add(path, "changed", a, b, true)
		}
	}
}

// sameScalar compara escalares; números pelo valor (1 e 1.0 são iguais).
func sameScalar(a, b any) bool {
	na, okA := a.(json.Number)
	nb, okB := b.(json.Number)
	if okA && okB {
		if na == nb {
			return true
		}
		fa, errA := na.Float64()
		fb, errB := nb.Float64()
		return errA == nil && errB == nil && fa == fb
	}
	if _, isMap := b.(map[string]any); isMap {
		return false
	}
	if _, isList := b.([]any); isList {
		return false
	}
	return a == b
}

func shown(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	s := string(b)
	if len(s) <= maxShownJSON {
		return s
	}
	cut := maxShownJSON
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}
