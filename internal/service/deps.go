package service

import (
	"context"
	"errors"
	"strings"

	"etcdstudio/internal/batch"
	"etcdstudio/internal/deps"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/store"
	"etcdstudio/internal/transfer"
)

// MaxDepKeys: chaves lidas para montar o grafo (o resto fica de fora, com aviso).
const MaxDepKeys = 20000

// DependencyService monta o grafo de dependências de uma pasta (E17): lê as
// chaves numa revisão só e junta as relações declaradas na documentação.
type DependencyService struct {
	sessions SessionSource
	docs     *store.KeyDocsStore
}

func NewDependencyService(s SessionSource, docs *store.KeyDocsStore) *DependencyService {
	return &DependencyService{sessions: s, docs: docs}
}

// DepNode é uma chave ou pasta do grafo.
type DepNode struct {
	deps.Node
	ID  string `json:"id"`  // explorer.ID (abre no explorador)
	Key string `json:"key"` // exibível
}

// DepEdge liga dois nós (IDs).
type DepEdge struct {
	deps.Edge
	From string `json:"from"`
	To   string `json:"to"`
}

// DepGraph é o grafo devolvido à tela (sem valores; Evidence é o caminho ou
// host citado).
type DepGraph struct {
	Nodes     []DepNode `json:"nodes"`
	Edges     []DepEdge `json:"edges"`
	Scanned   int       `json:"scanned"`
	Skipped   int       `json:"skipped"`
	Truncated bool      `json:"truncated"`
	// Limited: a pasta tem mais que MaxDepKeys chaves; só as primeiras entraram.
	Limited  bool  `json:"limited"`
	Revision int64 `json:"revision"`
}

var errDepLimit = errors.New("limite de chaves")

// Graph lê a pasta (vazio = tudo) e monta o grafo.
func (s *DependencyService) Graph(ctx context.Context, connID, prefixID string) (DepGraph, error) {
	sess, err := s.sessions.Session(connID)
	if err != nil {
		return DepGraph{}, err
	}
	prefix, err := explorer.FromID(prefixID)
	if err != nil {
		return DepGraph{}, err
	}
	var out DepGraph
	var entries []deps.Entry
	err = collect(ctx, sess.KV, []batch.Source{{ID: prefixID, IsDir: true}}, func(r int64) { out.Revision = r }, func(e transfer.Entry) error {
		if len(entries) >= MaxDepKeys {
			return errDepLimit
		}
		entries = append(entries, deps.Entry{Key: e.Key, Value: e.Value})
		return nil
	})
	if errors.Is(err, errDepLimit) {
		out.Limited, err = true, nil
	}
	if err != nil {
		return DepGraph{}, wrapRead(err)
	}
	declared := map[string][]string{}
	if s.docs != nil {
		all, err := s.docs.Connection(connID)
		if err != nil {
			return DepGraph{}, domain.Wrap(domain.CodeInternal, "ler documentação", err)
		}
		for id, d := range all {
			if len(d.Links) == 0 {
				continue
			}
			from, err := explorer.FromID(id)
			if err != nil {
				continue
			}
			links := []string{}
			for _, l := range d.Links {
				// entra se uma das pontas está na pasta lida
				if strings.HasPrefix(from, prefix) || strings.HasPrefix(l, prefix) {
					links = append(links, l)
				}
			}
			if len(links) > 0 {
				declared[from] = links
			}
		}
	}
	g := deps.Build(entries, sep(sess), declared)
	out.Scanned, out.Skipped, out.Truncated = g.Scanned, g.Skipped, g.Truncated
	out.Nodes = make([]DepNode, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		d, _ := explorer.Display(n.Key)
		out.Nodes = append(out.Nodes, DepNode{Node: n, ID: explorer.ID(n.Key), Key: d})
	}
	out.Edges = make([]DepEdge, 0, len(g.Edges))
	for _, e := range g.Edges {
		out.Edges = append(out.Edges, DepEdge{Edge: e, From: explorer.ID(e.From), To: explorer.ID(e.To)})
	}
	return out, nil
}
