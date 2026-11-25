package explorer

import (
	"context"
	"encoding/base64"
	"strconv"
	"strings"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
)

// Reader é o que o explorador precisa do etcd.
type Reader interface {
	Get(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.GetResponse, error)
}

// Node é um filho imediato de um prefixo: chave, pasta, ou as duas coisas
// (existem "a" e "a/b" ao mesmo tempo).
type Node struct {
	Name     string `json:"name"`     // segmento exibível ("" vira o separador)
	ID       string `json:"id"`       // chave exata (se HasValue)
	PrefixID string `json:"prefixId"` // prefixo da pasta (se IsDir)
	IsDir    bool   `json:"isDir"`
	HasValue bool   `json:"hasValue"`
	Binary   bool   `json:"binary"` // nome com bytes não-UTF-8

	// Metadados da chave exata (KeysOnly não traz o valor nem o tamanho).
	Version        int64 `json:"version"`
	CreateRevision int64 `json:"createRevision"`
	ModRevision    int64 `json:"modRevision"`
	Lease          int64 `json:"lease"`
}

// Page é uma página de filhos.
type Page struct {
	PrefixID string `json:"prefixId"`
	Prefix   string `json:"prefix"` // exibível
	Children []Node `json:"children"`
	Cursor   string `json:"cursor"` // vazio: acabou
	Revision int64  `json:"revision"`
	// Requests: leituras feitas no etcd para montar a página (diagnóstico/teste).
	Requests int `json:"requests"`
}

// Options ajusta a listagem.
type Options struct {
	PageSize  int // filhos por página
	BatchSize int // máximo de chaves por leitura (o lote real é adaptativo)
}

// Lote adaptativo: começa pequeno; dobra quando o lote rende vários filhos
// (folhas, pastas pequenas) e cai pela metade quando se perde dentro de uma
// pasta grande (só serviu para achar uma pasta antes do salto).
const (
	initialBatch = 64
	minBatch     = 16
)

func (o Options) norm() Options {
	if o.PageSize <= 0 || o.PageSize > 5000 {
		o.PageSize = 500
	}
	if o.BatchSize <= 0 {
		o.BatchSize = 1000
	}
	return o
}

// ListChildren lista os filhos imediatos de prefix pelo "skip-scan": lê as
// chaves do intervalo do prefixo em lotes ordenados (só chaves, sem
// valores) e, ao achar uma pasta, pula a subárvore inteira dela — a
// próxima leitura começa em rangeEnd(pasta). O custo cresce com o número
// de filhos, não com o tamanho das subárvores.
//
// cursor (de uma página anterior) fixa a revisão: todas as páginas mostram
// o mesmo instante do keyspace.
func ListChildren(ctx context.Context, r Reader, sep byte, prefix string, cursor string, o Options) (Page, error) {
	o = o.norm()
	start, end := prefix, clientv3.GetPrefixRangeEnd(prefix)
	if prefix == "" {
		start, end = "\x00", "\x00" // tudo (end "\x00" = sem limite superior)
	}
	var rev int64
	if cursor != "" {
		s, r, err := decodeCursor(cursor)
		if err != nil {
			return Page{}, err
		}
		start, rev = s, r
	}
	disp, _ := Display(prefix)
	page := Page{PrefixID: ID(prefix), Prefix: disp, Children: []Node{}}
	index := map[string]int{} // segmento → posição (junta chave "a" e pasta "a/")
	batch := min(initialBatch, o.BatchSize)

	for len(page.Children) < o.PageSize {
		opts := []clientv3.OpOption{clientv3.WithRange(end), clientv3.WithKeysOnly(), clientv3.WithLimit(int64(batch))}
		if rev > 0 {
			opts = append(opts, clientv3.WithRev(rev))
		}
		resp, err := r.Get(ctx, start, opts...)
		page.Requests++
		if err != nil {
			if err == rpctypes.ErrCompacted {
				return Page{}, domain.Wrap(domain.CodeInvalidArgument, "a revisão da listagem foi compactada; recarregue a pasta", err)
			}
			return Page{}, err
		}
		if rev == 0 {
			rev = resp.Header.Revision
		}
		page.Revision = rev
		if len(resp.Kvs) == 0 {
			return page, nil
		}
		next := ""
		full := false
		before := len(page.Children)
		for _, kv := range resp.Kvs {
			key := string(kv.Key)
			if next != "" && key < next {
				continue // dentro de uma pasta já registrada
			}
			if len(page.Children) >= o.PageSize {
				full = true
				start = key
				break
			}
			rest := key[len(prefix):]
			if i := strings.IndexByte(rest, sep); i >= 0 {
				dir := prefix + rest[:i+1]
				page.addDir(index, rest[:i], dir, sep)
				next = clientv3.GetPrefixRangeEnd(dir)
				if next == "\x00" { // pasta de bytes 0xff: vai até o fim
					return page, nil
				}
				continue
			}
			page.addKey(index, rest, key, kv.Version, kv.CreateRevision, kv.ModRevision, kv.Lease)
		}
		if full {
			page.Cursor = encodeCursor(start, rev)
			return page, nil
		}
		if !resp.More { // o intervalo acabou neste lote
			return page, nil
		}
		// Próxima leitura: depois da última chave lida ou, se ela estava
		// dentro de uma pasta, depois da pasta inteira.
		start = string(resp.Kvs[len(resp.Kvs)-1].Key) + "\x00"
		jumped := next > start
		if jumped {
			start = next
		}
		// 2+ filhos neste lote: as pastas são pequenas (ou são folhas) — lote
		// maior. Só 1 e salto: o lote se perdeu numa pasta grande — menor.
		switch found := len(page.Children) - before; {
		case found >= 2:
			batch = min(batch*2, o.BatchSize)
		case jumped:
			batch = max(batch/2, minBatch)
		}
	}
	page.Cursor = encodeCursor(start, rev)
	return page, nil
}

func (p *Page) addDir(index map[string]int, seg, dir string, sep byte) {
	name, bin := Display(seg)
	if seg == "" {
		name = string(sep)
	}
	if i, ok := index["d:"+seg]; ok {
		p.Children[i].IsDir, p.Children[i].PrefixID = true, ID(dir)
		return
	}
	if i, ok := index["k:"+seg]; ok { // já existe a chave "a": vira chave+pasta
		p.Children[i].IsDir, p.Children[i].PrefixID = true, ID(dir)
		index["d:"+seg] = i
		return
	}
	index["d:"+seg] = len(p.Children)
	p.Children = append(p.Children, Node{Name: name, PrefixID: ID(dir), IsDir: true, Binary: bin})
}

func (p *Page) addKey(index map[string]int, seg, key string, version, create, mod, lease int64) {
	name, bin := Display(seg)
	meta := func(n *Node) {
		n.HasValue, n.ID = true, ID(key)
		n.Version, n.CreateRevision, n.ModRevision, n.Lease = version, create, mod, lease
	}
	if i, ok := index["d:"+seg]; ok {
		meta(&p.Children[i])
		index["k:"+seg] = i
		return
	}
	index["k:"+seg] = len(p.Children)
	p.Children = append(p.Children, Node{Name: name, Binary: bin})
	meta(&p.Children[len(p.Children)-1])
}

func encodeCursor(start string, rev int64) string {
	return strconv.FormatInt(rev, 10) + "." + base64.RawURLEncoding.EncodeToString([]byte(start))
}

func decodeCursor(c string) (string, int64, error) {
	i := strings.IndexByte(c, '.')
	if i <= 0 {
		return "", 0, domain.NewError(domain.CodeInvalidArgument, "cursor inválido")
	}
	rev, err := strconv.ParseInt(c[:i], 10, 64)
	if err != nil || rev <= 0 {
		return "", 0, domain.NewError(domain.CodeInvalidArgument, "cursor inválido")
	}
	b, err := base64.RawURLEncoding.DecodeString(c[i+1:])
	if err != nil {
		return "", 0, domain.NewError(domain.CodeInvalidArgument, "cursor inválido")
	}
	return string(b), rev, nil
}
