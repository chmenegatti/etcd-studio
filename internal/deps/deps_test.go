package deps

import (
	"fmt"
	"testing"
)

func find(g Graph, from, to, kind string) *Edge {
	for i, e := range g.Edges {
		if e.From == from && e.To == to && e.Kind == kind {
			return &g.Edges[i]
		}
	}
	return nil
}

func TestBuild(t *testing.T) {
	entries := []Entry{
		{"/services/pagamentos/config", []byte(`{"db":"/services/banco/url","fila":"amqp://fila.interno:5672","self":"/services/pagamentos/"}`)},
		{"/services/pagamentos/owner", []byte("time")},
		{"/services/banco/url", []byte("postgres://10.0.0.1:5432/app")},
		{"/services/fila/hosts", []byte("localhost:5672 pagamentos:8080")},
		{"/services/api/config", []byte("upstream=/services/pagamentos/config/extra, raiz=/")},
		{"/bin", []byte{0xff, 0xfe}},
	}
	g := Build(entries, '/', map[string][]string{"/services/api/config": {"/externo/cache"}, "/services/fila/hosts": {"/services/banco", " /services/banco/url "}})
	if g.Scanned != 6 || g.Skipped != 1 {
		t.Fatalf("lidas %d puladas %d", g.Scanned, g.Skipped)
	}
	if e := find(g, "/services/fila/hosts", "/services/banco/", EdgeDeclared); e == nil || e.Evidence != "/services/banco" {
		t.Fatalf("declarada sem a barra final liga à pasta: %+v", g.Edges)
	}
	if find(g, "/services/fila/hosts", "/services/banco/url", EdgeDeclared) == nil {
		t.Fatal("declarada com espaços liga à chave")
	}
	if e := find(g, "/services/pagamentos/config", "/services/banco/url", EdgePath); e == nil || e.Evidence != "/services/banco/url" {
		t.Fatalf("caminho exato: %+v", g.Edges)
	}
	if find(g, "/services/pagamentos/config", "/services/fila/", EdgeHost) == nil {
		t.Fatal("host de URL com o nome da pasta")
	}
	if find(g, "/services/pagamentos/config", "/services/pagamentos/", EdgePath) != nil {
		t.Fatal("a própria pasta não conta")
	}
	if find(g, "/services/fila/hosts", "/services/pagamentos/", EdgeHost) == nil {
		t.Fatal("host:porta")
	}
	// caminho mais fundo que a chave existente cai na pasta conhecida mais funda
	if find(g, "/services/api/config", "/services/pagamentos/", EdgePath) == nil {
		t.Fatalf("pasta mais funda: %+v", g.Edges)
	}
	if find(g, "/services/api/config", "/externo/cache", EdgeDeclared) == nil {
		t.Fatal("declarada")
	}
	for _, e := range g.Edges {
		if e.To == "/" || e.To == "/services/" {
			t.Fatalf("raiz ou pasta rasa demais: %+v", e)
		}
	}
	var out *Node
	for i, n := range g.Nodes {
		if n.Key == "/externo/cache" {
			out = &g.Nodes[i]
		}
		if n.Key == "/services/pagamentos/owner" {
			t.Fatal("chave sem relação virou nó")
		}
	}
	if out == nil || !out.Outside || out.In != 1 {
		t.Fatalf("nó de fora: %+v", out)
	}
}

func TestBuildLimits(t *testing.T) {
	var entries []Entry
	for i := 0; i < MaxNodes+50; i++ {
		entries = append(entries, Entry{fmt.Sprintf("/a/k%04d", i), []byte(fmt.Sprintf("/b/k%04d", i))}, Entry{fmt.Sprintf("/b/k%04d", i), []byte("x")})
	}
	g := Build(entries, '/', nil)
	if !g.Truncated || len(g.Nodes) > MaxNodes {
		t.Fatalf("corte: %v %d", g.Truncated, len(g.Nodes))
	}
	in := map[string]int{}
	for _, e := range g.Edges {
		in[e.To]++
	}
	for _, n := range g.Nodes {
		if n.In != in[n.Key] {
			t.Fatalf("contagem depois do corte: %+v", n)
		}
	}
}
