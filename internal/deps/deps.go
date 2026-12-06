// Package deps monta o grafo de dependências entre chaves: inferidas do
// valor (cita o caminho de outra chave ou pasta, ou um host que é o nome de
// uma pasta) e declaradas na documentação local das chaves.
package deps

import (
	"net"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Tipos de aresta.
const (
	EdgePath     = "path"     // o valor cita o caminho de outra chave/pasta
	EdgeHost     = "host"     // o valor cita um host com o nome de uma pasta
	EdgeDeclared = "declared" // declarada na documentação da chave
)

// Tetos.
const (
	MaxValue      = 256 << 10 // valores maiores não são lidos
	MaxNodes      = 400
	MaxEdges      = 2000
	MaxPerValue   = 50 // referências aproveitadas de um valor
	MaxHostFolder = 3  // pastas com o mesmo nome que um host liga
)

// Entry é uma chave lida (bytes crus).
type Entry struct {
	Key   string
	Value []byte
}

// Node é uma chave ou pasta no grafo. Key é o caminho cru; o serviço
// converte para ID e texto exibível.
type Node struct {
	Key     string `json:"-"`
	Folder  bool   `json:"folder"`
	Outside bool   `json:"outside"` // fora da pasta lida (só declarada)
	In      int    `json:"in"`
	Out     int    `json:"out"`
}

// Edge liga duas chaves (caminhos crus).
type Edge struct {
	From     string `json:"-"`
	To       string `json:"-"`
	Kind     string `json:"kind"`
	Evidence string `json:"evidence"` // o trecho que gerou a relação (caminho ou host)
}

// Graph é o resultado.
type Graph struct {
	Nodes     []Node
	Edges     []Edge
	Scanned   int  // chaves lidas
	Skipped   int  // valores binários ou grandes demais (não lidos)
	Truncated bool // nós ou arestas acima do teto
}

// tokenRE: trechos com cara de caminho, host ou URL.
var tokenRE = regexp.MustCompile(`[A-Za-z0-9_.\-~@:/]+`)

// hostRE: host de URL (esquema://host) ou host:porta.
var hostRE = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.\-]*://(?:[^@/\s]*@)?([a-z0-9][a-z0-9.\-]*))|(?:\b([a-z][a-z0-9.\-]*):\d{2,5}\b)`)

var ignoredHosts = map[string]bool{"localhost": true, "example": true, "www": true}

// index guarda as chaves e pastas conhecidas.
type index struct {
	sep     byte
	keys    map[string]bool
	folders map[string]bool
	byName  map[string][]string // nome da pasta (minúsculas) → pastas
}

func newIndex(entries []Entry, sep byte) *index {
	ix := &index{sep: sep, keys: map[string]bool{}, folders: map[string]bool{}, byName: map[string][]string{}}
	for _, e := range entries {
		ix.keys[e.Key] = true
		for i := 0; i < len(e.Key); i++ {
			if e.Key[i] == sep && i > 0 {
				f := e.Key[:i+1]
				if !ix.folders[f] {
					ix.folders[f] = true
					name := strings.ToLower(lastSegment(f, sep))
					if name != "" {
						ix.byName[name] = append(ix.byName[name], f)
					}
				}
			}
		}
	}
	for _, list := range ix.byName {
		sort.Strings(list)
	}
	return ix
}

func lastSegment(folder string, sep byte) string {
	s := strings.TrimSuffix(folder, string(sep))
	if i := strings.LastIndexByte(s, sep); i >= 0 {
		return s[i+1:]
	}
	return s
}

// related: a referência é a própria chave ou uma pasta acima dela (sem
// graça: todo valor "cita" a própria pasta).
func related(key, target string) bool {
	return key == target || strings.HasPrefix(key, target)
}

// resolvePath acha a chave ou pasta citada pelo trecho.
func (ix *index) resolvePath(tok string) (string, bool) {
	tok = strings.TrimRight(tok, ".,:;")
	if tok == "" || strings.IndexByte(tok, ix.sep) < 0 {
		return "", false
	}
	if ix.keys[tok] {
		return tok, false
	}
	f := tok
	if f[len(f)-1] != ix.sep {
		f += string(ix.sep)
	}
	if ix.folders[f] {
		return f, true
	}
	// caminho mais fundo que o conhecido (ex.: …/pagamentos/url): a pasta
	// conhecida mais funda, se tiver pelo menos dois níveis
	for i := len(tok) - 1; i > 0; i-- {
		if tok[i] == ix.sep {
			p := tok[:i+1]
			if ix.folders[p] && strings.Count(strings.Trim(p, string(ix.sep)), string(ix.sep)) >= 1 {
				return p, true
			}
		}
	}
	return "", false
}

// resolveDeclared: o caminho escrito na documentação vira a chave exata ou,
// se não há chave, a pasta com o separador no fim ("/svc/banco" → "/svc/banco/").
// Fora da pasta lida fica como escrito.
func (ix *index) resolveDeclared(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || ix.keys[p] {
		return p
	}
	f := strings.TrimRight(p, string(ix.sep)) + string(ix.sep)
	if ix.folders[f] {
		return f
	}
	return p
}

type edgeKey struct{ from, to, kind string }

// Build monta o grafo. declared: chave (crua) → caminhos citados na
// documentação (crus). Só entram nós com alguma relação.
func Build(entries []Entry, sep byte, declared map[string][]string) Graph {
	ix := newIndex(entries, sep)
	g := Graph{Scanned: len(entries)}
	seen := map[edgeKey]bool{}
	add := func(from, to, kind, evidence string) bool {
		k := edgeKey{from, to, kind}
		if seen[k] {
			return true
		}
		if len(g.Edges) >= MaxEdges {
			g.Truncated = true
			return false
		}
		seen[k] = true
		g.Edges = append(g.Edges, Edge{From: from, To: to, Kind: kind, Evidence: evidence})
		return true
	}
	for _, e := range entries {
		if len(e.Value) > MaxValue || !utf8.Valid(e.Value) {
			g.Skipped++
			continue
		}
		v := string(e.Value)
		n := 0
		for _, tok := range tokenRE.FindAllString(v, -1) {
			if n >= MaxPerValue {
				break
			}
			if strings.Contains(tok, "://") {
				continue // URL: o host é tratado abaixo
			}
			if to, _ := ix.resolvePath(tok); to != "" && !related(e.Key, to) {
				if !add(e.Key, to, EdgePath, strings.TrimRight(tok, ".,:;")) {
					break
				}
				n++
			}
		}
		for _, m := range hostRE.FindAllStringSubmatch(v, -1) {
			if n >= MaxPerValue {
				break
			}
			host := strings.ToLower(m[1] + m[2])
			if net.ParseIP(host) != nil {
				continue
			}
			label := host
			if i := strings.IndexByte(host, '.'); i > 0 {
				label = host[:i]
			}
			if ignoredHosts[label] {
				continue
			}
			for i, f := range ix.byName[label] {
				if i >= MaxHostFolder {
					break
				}
				if related(e.Key, f) {
					continue
				}
				if !add(e.Key, f, EdgeHost, host) {
					break
				}
				n++
			}
		}
	}
	keys := make([]string, 0, len(declared))
	for k := range declared {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, from := range keys {
		for _, raw := range declared[from] {
			to := ix.resolveDeclared(raw)
			if to != "" && to != from {
				add(from, to, EdgeDeclared, strings.TrimSpace(raw))
			}
		}
	}

	// nós: os que aparecem nas arestas
	nodes := map[string]*Node{}
	node := func(k string) *Node {
		if n := nodes[k]; n != nil {
			return n
		}
		n := &Node{Key: k, Folder: k != "" && k[len(k)-1] == sep && !ix.keys[k]}
		n.Outside = !ix.keys[k] && !ix.folders[k]
		nodes[k] = n
		return n
	}
	for _, e := range g.Edges {
		node(e.From).Out++
		node(e.To).In++
	}
	list := make([]*Node, 0, len(nodes))
	for _, n := range nodes {
		list = append(list, n)
	}
	// os mais ligados primeiro (o corte, se houver, tira os de menos relações)
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i].In+list[i].Out, list[j].In+list[j].Out
		if a != b {
			return a > b
		}
		return list[i].Key < list[j].Key
	})
	if len(list) > MaxNodes {
		g.Truncated = true
		keep := map[string]bool{}
		for _, n := range list[:MaxNodes] {
			keep[n.Key] = true
		}
		list = list[:MaxNodes]
		edges := g.Edges[:0]
		for _, e := range g.Edges {
			if keep[e.From] && keep[e.To] {
				edges = append(edges, e)
			}
		}
		g.Edges = edges
	}
	if g.Truncated {
		for _, n := range list {
			n.In, n.Out = 0, 0
		}
		for _, e := range g.Edges {
			nodes[e.From].Out++
			nodes[e.To].In++
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Key < list[j].Key })
	for _, n := range list {
		g.Nodes = append(g.Nodes, *n)
	}
	return g
}
