package envdiff

import (
	"context"
	"crypto/sha256"
	"sort"
	"strings"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/explorer"
)

// Item é uma chave de um lado da comparação: só o hash do valor sai daqui
// (o valor é descartado assim que o hash é calculado).
type Item struct {
	Rel         string // chave relativa à pasta comparada (bytes crus)
	Hash        [32]byte
	Norm        [32]byte // hash sem os campos ignorados (se HasNorm)
	HasNorm     bool
	ModRevision int64
	Version     int64
	Size        int
}

// Source entrega os itens de um lado em ordem crescente de chave relativa.
type Source interface {
	// Next devolve o próximo item; ok=false no fim.
	Next(ctx context.Context) (it Item, ok bool, err error)
	// Revision é a revisão lida (0 para arquivo).
	Revision() int64
}

func makeItem(rel string, value []byte, m *Matcher) Item {
	it := Item{Rel: rel, Hash: sha256.Sum256(value), Size: len(value)}
	it.Norm, it.HasNorm = normHash(value, m.For(rel))
	return it
}

// ---- etcd ----------------------------------------------------------------

// etcdPage: chaves por leitura (com valores). Páginas pequenas: valores
// podem ter até 1,5 MB e o cancelamento precisa ser rápido.
const etcdPage = 256

type page struct {
	items []Item
	err   error
}

// etcdSource lê um prefixo numa revisão fixa, em páginas, num goroutine à
// frente do merge (até duas páginas de folga): os lados leem em paralelo e a
// memória fica constante.
type etcdSource struct {
	pages <-chan page
	cur   []Item
	rev   chan int64
	revV  int64
	done  bool
}

// NewEtcdSource varre `root` (bytes crus; "" = keyspace inteiro) em r.
func NewEtcdSource(ctx context.Context, r explorer.Reader, root string, m *Matcher) Source {
	ch := make(chan page, 2)
	rev := make(chan int64, 1)
	go func() {
		defer close(ch)
		from, end := root, clientv3.GetPrefixRangeEnd(root)
		if root == "" {
			from, end = "\x00", "\x00"
		}
		var revision int64
		for {
			opts := []clientv3.OpOption{clientv3.WithLimit(etcdPage)}
			if end == "\x00" {
				opts = append(opts, clientv3.WithFromKey())
			} else {
				opts = append(opts, clientv3.WithRange(end))
			}
			if revision > 0 {
				opts = append(opts, clientv3.WithRev(revision))
			}
			resp, err := r.Get(ctx, from, opts...)
			if err != nil {
				if revision == 0 {
					rev <- 0
				}
				select {
				case ch <- page{err: err}:
				case <-ctx.Done():
				}
				return
			}
			if revision == 0 {
				revision = resp.Header.Revision
				rev <- revision
			}
			items := make([]Item, 0, len(resp.Kvs))
			for _, kv := range resp.Kvs {
				it := makeItem(strings.TrimPrefix(string(kv.Key), root), kv.Value, m)
				it.ModRevision, it.Version = kv.ModRevision, kv.Version
				items = append(items, it)
			}
			select {
			case ch <- page{items: items}:
			case <-ctx.Done():
				return
			}
			if !resp.More || len(resp.Kvs) == 0 {
				return
			}
			from = string(resp.Kvs[len(resp.Kvs)-1].Key) + "\x00"
		}
	}()
	return &etcdSource{pages: ch, rev: rev}
}

func (s *etcdSource) Next(ctx context.Context) (Item, bool, error) {
	for len(s.cur) == 0 {
		if s.done {
			return Item{}, false, nil
		}
		select {
		case p, open := <-s.pages:
			if !open {
				s.done = true
				return Item{}, false, nil
			}
			if p.err != nil {
				return Item{}, false, p.err
			}
			s.cur = p.items
		case <-ctx.Done():
			return Item{}, false, ctx.Err()
		}
	}
	it := s.cur[0]
	s.cur = s.cur[1:]
	return it, true, nil
}

func (s *etcdSource) Revision() int64 {
	if s.revV == 0 {
		select {
		case s.revV = <-s.rev:
		default:
		}
	}
	return s.revV
}

// ---- arquivo (backup) ----------------------------------------------------

// Entry é uma chave lida de arquivo.
type Entry struct {
	Key   string
	Value []byte
	// ModRevision do backup .etcdstudio (0 nos outros formatos).
	ModRevision int64
	Version     int64
}

// entriesSource compara um arquivo (backup) como se fosse um cluster.
type entriesSource struct {
	items []Item
}

// NewEntriesSource ordena as entradas sob `root` pela chave relativa.
func NewEntriesSource(entries []Entry, root string, m *Matcher) Source {
	items := make([]Item, 0, len(entries))
	for _, e := range entries {
		if !strings.HasPrefix(e.Key, root) {
			continue
		}
		it := makeItem(strings.TrimPrefix(e.Key, root), e.Value, m)
		it.ModRevision, it.Version = e.ModRevision, e.Version
		items = append(items, it)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Rel < items[j].Rel })
	// chave repetida no arquivo: vale a última (como na importação)
	out := items[:0]
	for i, it := range items {
		if i+1 < len(items) && items[i+1].Rel == it.Rel {
			continue
		}
		out = append(out, it)
	}
	return &entriesSource{items: out}
}

func (s *entriesSource) Next(ctx context.Context) (Item, bool, error) {
	if len(s.items) == 0 {
		return Item{}, false, nil
	}
	it := s.items[0]
	s.items = s.items[1:]
	return it, true, nil
}

func (s *entriesSource) Revision() int64 { return 0 }
