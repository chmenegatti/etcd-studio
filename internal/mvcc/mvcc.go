// Package mvcc lê o histórico que o etcd guarda (PLAN §3.3): as versões de
// uma chave (Get com WithRev, de mod_revision em mod_revision) e as
// alterações de uma pasta (Watch a partir de uma revisão).
//
// O etcd não guarda "a versão anterior" de forma direta: dentro de uma
// incarnação (da criação até a exclusão) a anterior está em mod_revision-1.
// Antes da criação a chave não existia, então achar a incarnação anterior
// (excluída e recriada) exige varrer eventos com Watch — mais caro, por isso
// é pedido explicitamente (Scans).
package mvcc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/format"
)

// Store é o que o histórico precisa do etcd (só leitura).
type Store interface {
	Get(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.GetResponse, error)
	Watch(ctx context.Context, key string, opts ...clientv3.OpOption) clientv3.WatchChan
	RequestProgress(ctx context.Context) error
}

const (
	// PageSize: versões por página na linha do tempo.
	PageSize = 50
	// ScanTimeout: teto de uma varredura de eventos (incarnação anterior ou
	// alterações de pasta). Clusters grandes com muita revisão retida podem
	// demorar; melhor avisar que deixar a tela presa.
	ScanTimeout = 20 * time.Second
	// progressEvery: de quanto em quanto tempo pedir progresso ao Watch para
	// saber que a varredura chegou ao fim (só vem com o watcher em dia).
	progressEvery = 200 * time.Millisecond
	// firstWindow: primeira janela (em revisões) da procura pela exclusão
	// anterior; dobra a cada volta. Um watcher que começa atrás faz o membro
	// ler todas as revisões retidas do início até a atual, de todas as
	// chaves: começar perto mantém barato o caso comum (exclusão recente).
	// PageBytes: teto de bytes de valores lidos por página da linha do tempo
	// (os valores são lidos só para tamanho e hash).
	PageBytes = 8 << 20
)

// firstWindow (variável só para os testes encurtarem).
var firstWindow int64 = 1000

// ProgressReliable diz se o servidor só envia aviso de progresso a watchers
// em dia. Versões anteriores à correção da issue etcd #15220 (3.4.25,
// 3.5.8) podem enviá-lo antes dos eventos pendentes, e a varredura
// terminaria cedo, em silêncio. Versão desconhecida: confia.
func ProgressReliable(version string) bool {
	var major, minor, patch int
	if n, _ := fmt.Sscanf(version, "%d.%d.%d", &major, &minor, &patch); n < 3 {
		return true
	}
	switch {
	case major != 3:
		return major > 3
	case minor < 4:
		return false
	case minor == 4:
		return patch >= 25
	case minor == 5:
		return patch >= 8
	}
	return true
}

// CompactHinter guarda a última revisão compactada conhecida de um cluster
// (a compactação só avança): validar o palpite custa uma leitura em vez de
// uma busca binária inteira.
type CompactHinter interface {
	CompactHint() int64
	SetCompactHint(int64)
}

// Version é uma versão de uma chave, sem o valor (que vem sob demanda).
type Version struct {
	ModRevision    int64  `json:"modRevision"`
	CreateRevision int64  `json:"createRevision"`
	Version        int64  `json:"version"`
	Lease          int64  `json:"lease"`
	Size           int    `json:"size"`
	Hash           string `json:"hash"` // sha256, 12 primeiros hex
	Format         string `json:"format"`
	// Deleted: a chave foi excluída em ModRevision (marca, sem valor).
	Deleted bool `json:"deleted"`
}

// Page é um trecho da linha do tempo, da mais nova para a mais antiga.
type Page struct {
	Versions []Version `json:"versions"`
	// Next: revisão onde continuar (0 = acabou).
	Next int64 `json:"next"`
	// NeedsScan: continuar exige procurar a incarnação anterior (a chave
	// foi criada em Next+1 e pode ter existido antes; varre eventos).
	NeedsScan bool `json:"needsScan"`
	// Compacted > 0: o histórico anterior a esta revisão foi compactado.
	Compacted int64 `json:"compacted"`
	// Revision do cluster na primeira leitura.
	Revision int64 `json:"revision"`
}

// WalkOptions controla uma caminhada pela linha do tempo.
type WalkOptions struct {
	Before int64 // começa nesta revisão (0 = atual)
	Limit  int   // máximo de versões (0 = PageSize)
	Scans  int   // varreduras de incarnação anterior permitidas
	// MaxBytes: para a página quando os valores lidos passam disso (0 = sem teto).
	MaxBytes int
}

// Versions devolve uma página da linha do tempo de key, sem valores.
func Versions(ctx context.Context, s Store, key string, o WalkOptions) (Page, error) {
	p := Page{Versions: []Version{}}
	err := Walk(ctx, s, key, o, &p, func(v Version, _ []byte) bool {
		p.Versions = append(p.Versions, v)
		return true
	})
	return p, err
}

// Walk percorre a linha do tempo de key chamando fn com cada versão e seu
// valor (nil nas exclusões). fn devolve false para parar. Preenche Next,
// NeedsScan, Compacted e Revision em p.
func Walk(ctx context.Context, s Store, key string, o WalkOptions, p *Page, fn func(Version, []byte) bool) error {
	limit := o.Limit
	if limit <= 0 {
		limit = PageSize
	}
	rev, scans, n, size := o.Before, o.Scans, 0, 0
	p.Next, p.NeedsScan = 0, false
	for {
		if rev < 0 {
			return nil
		}
		if n >= limit || o.MaxBytes > 0 && size >= o.MaxBytes {
			p.Next = rev
			return nil
		}
		var opts []clientv3.OpOption
		if rev > 0 {
			opts = append(opts, clientv3.WithRev(rev))
		}
		resp, err := s.Get(ctx, key, opts...)
		if errors.Is(err, rpctypes.ErrCompacted) {
			return compacted(ctx, s, key, p)
		}
		if err != nil {
			return err
		}
		if p.Revision == 0 {
			p.Revision = resp.Header.Revision
		}
		if rev == 0 {
			rev = resp.Header.Revision
		}
		if len(resp.Kvs) == 0 {
			// Não existia em rev: a anterior é a exclusão mais recente antes.
			if scans <= 0 {
				p.Next, p.NeedsScan = rev, true
				return nil
			}
			scans--
			ev, compact, err := lastEvent(ctx, s, key, rev)
			if err != nil {
				return err
			}
			if ev == nil {
				p.Compacted = compact
				return nil
			}
			if ev.Type == clientv3.EventTypeDelete {
				n++
				if !fn(Version{ModRevision: ev.Kv.ModRevision, Deleted: true}, nil) {
					p.Next = ev.Kv.ModRevision - 1
					return nil
				}
			}
			rev = ev.Kv.ModRevision - 1
			if ev.Type == clientv3.EventTypePut {
				rev = ev.Kv.ModRevision
			}
			continue
		}
		kv := resp.Kvs[0]
		n++
		size += len(kv.Value)
		if !fn(versionOf(kv.ModRevision, kv.CreateRevision, kv.Version, kv.Lease, kv.Value), kv.Value) {
			p.Next = kv.ModRevision - 1
			p.NeedsScan = kv.ModRevision == kv.CreateRevision
			return nil
		}
		rev = kv.ModRevision - 1
		if rev <= 0 {
			return nil
		}
		if kv.ModRevision == kv.CreateRevision && scans <= 0 {
			p.Next, p.NeedsScan = rev, true
			return nil
		}
	}
}

func versionOf(mod, create, ver, lease int64, v []byte) Version {
	h := sha256.Sum256(v)
	return Version{ModRevision: mod, CreateRevision: create, Version: ver, Lease: lease, Size: len(v), Hash: hex.EncodeToString(h[:6]), Format: string(format.Detect(v))}
}

// compacted marca até onde vai o histórico e encerra a caminhada.
func compacted(ctx context.Context, s Store, key string, p *Page) error {
	c, err := CompactRevision(ctx, s, key, p.Revision)
	if err != nil {
		return err
	}
	p.Compacted, p.Next, p.NeedsScan = c, 0, false
	return nil
}

// CompactRevision descobre a revisão compactada (0 = nada compactado). O
// etcd não a informa num Get; uma busca binária com WithRev + CountOnly
// acha a menor revisão ainda legível (~30 leituras baratas).
func CompactRevision(ctx context.Context, s Store, key string, current int64) (int64, error) {
	key = probeKey(key)
	if current <= 0 {
		resp, err := s.Get(ctx, key, clientv3.WithCountOnly())
		if err != nil {
			return 0, err
		}
		current = resp.Header.Revision
	}
	readable := func(rev int64) (bool, error) {
		_, err := s.Get(ctx, key, clientv3.WithRev(rev), clientv3.WithCountOnly())
		if errors.Is(err, rpctypes.ErrCompacted) {
			return false, nil
		}
		return err == nil, err
	}
	hinter, _ := s.(CompactHinter)
	lo := int64(1)
	if hinter != nil && hinter.CompactHint() > 1 && hinter.CompactHint() <= current {
		lo = hinter.CompactHint()
	}
	// readable(r) vale para r >= compactada; o palpite nunca passa dela
	// (só avança), então legível no palpite = é ele.
	if ok, err := readable(lo); ok || err != nil {
		if err != nil || lo == 1 {
			return 0, err
		}
		return lo, nil
	}
	hi := current // lo ilegível, hi legível
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		ok, err := readable(mid)
		if err != nil {
			return 0, err
		}
		if ok {
			hi = mid
		} else {
			lo = mid
		}
	}
	if hinter != nil {
		hinter.SetCompactHint(hi)
	}
	return hi, nil
}

// probeKey: o etcd recusa chave vazia num Get; a raiz vira o menor byte.
func probeKey(key string) string {
	if key == "" {
		return "\x00"
	}
	return key
}

// lastEvent acha o último evento de key em revisão <= before, varrendo com
// Watch desde a revisão compactada. Sem evento: nil e a revisão compactada
// (0 se não houve compactação — a chave nunca existiu antes).
func lastEvent(ctx context.Context, s Store, key string, before int64) (*clientv3.Event, int64, error) {
	compact, err := CompactRevision(ctx, s, key, 0)
	if err != nil {
		return nil, 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, ScanTimeout)
	defer cancel()
	var last *clientv3.Event
	until := before
	for w := firstWindow; until > compact; w *= 2 {
		start := max(until-w+1, compact+1)
		err := scan(ctx, s, key, start, until, nil, func(ev *clientv3.Event) bool {
			last = ev
			return true
		})
		if err != nil || last != nil {
			return last, compact, err
		}
		until = start - 1
	}
	return nil, compact, nil
}

// scan entrega os eventos de key (ou prefixo, por opts) de start até until,
// em ordem. fn devolve false para parar. Termina quando um evento passa de
// until ou quando o Watch informa progresso até until.
func scan(ctx context.Context, s Store, key string, start, until int64, opts []clientv3.OpOption, fn func(*clientv3.Event) bool) error {
	if start < 1 {
		start = 1
	}
	if until < start {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, ScanTimeout)
	defer cancel()
	ctx = clientv3.WithRequireLeader(ctx)
	wch := s.Watch(ctx, key, append([]clientv3.OpOption{clientv3.WithRev(start)}, opts...)...)
	go func() {
		t := time.NewTicker(progressEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_ = s.RequestProgress(ctx)
			}
		}
	}()
	for resp := range wch {
		if resp.CompactRevision > 0 {
			if h, ok := s.(CompactHinter); ok {
				h.SetCompactHint(resp.CompactRevision)
			}
			return CompactedError(resp.CompactRevision, nil)
		}
		if err := resp.Err(); err != nil {
			return err
		}
		for _, ev := range resp.Events {
			if ev.Kv.ModRevision > until {
				return nil
			}
			if !fn(ev) {
				return nil
			}
		}
		if resp.IsProgressNotify() && resp.Header.Revision >= until {
			return nil
		}
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return domain.NewError(domain.CodeTimeout, "a varredura do histórico demorou demais")
	case ctx.Err() != nil:
		return ctx.Err()
	}
	return domain.NewError(domain.CodeConnUnavailable, "o watch do histórico foi encerrado antes do fim")
}

// CompactedError é o erro de leitura numa revisão compactada, com a frase
// do PLAN §3.3 e a revisão no detalhe.
func CompactedError(rev int64, cause error) error {
	msg := fmt.Sprintf("histórico anterior à revisão %d foi compactado", rev)
	var e *domain.Error
	if cause != nil {
		e = domain.Wrap(domain.CodeCompacted, msg, cause)
	} else {
		e = domain.NewError(domain.CodeCompacted, msg)
	}
	return e.WithDetail("revision", strconv.FormatInt(rev, 10))
}

// Change é um evento numa pasta: uma chave gravada ou excluída.
type Change struct {
	Key         string `json:"key"`   // exibível
	KeyID       string `json:"keyId"` // chave exata (explorer.ID)
	Binary      bool   `json:"binary"`
	Deleted     bool   `json:"deleted"`
	ModRevision int64  `json:"modRevision"`
	Version     int64  `json:"version"` // 0 na exclusão
	Created     bool   `json:"created"` // primeira versão da incarnação
	Size        int    `json:"size"`
}

// ChangePage são as alterações de uma pasta em [From, Until].
type ChangePage struct {
	Changes []Change `json:"changes"`
	From    int64    `json:"from"`
	Until   int64    `json:"until"` // revisão do cluster na leitura
	// Next > 0: parou no teto; continuar a partir desta revisão.
	Next int64 `json:"next"`
	// Compacted > 0: From foi ajustada porque o anterior foi compactado.
	Compacted int64 `json:"compacted"`
	// Limited: From foi ajustada para dentro de MaxChangeWindow.
	Limited bool `json:"limited"`
}

const (
	// DefaultChangeWindow: sem revisão inicial, olha as últimas N revisões.
	DefaultChangeWindow = 1000
)

// MaxChangeWindow: até onde se volta. O custo no servidor é proporcional
// às revisões desde From até a atual (de todas as chaves), não à pasta.
var MaxChangeWindow int64 = 100_000

// Changes lista as alterações sob prefix de from até a revisão atual,
// no máximo limit (não corta uma revisão no meio: uma Txn fica inteira).
// name converte a chave crua em (exibível, id, binária).
func Changes(ctx context.Context, s Store, prefix string, from int64, limit int, name func(string) (string, string, bool)) (ChangePage, error) {
	p := ChangePage{Changes: []Change{}}
	resp, err := s.Get(ctx, probeKey(prefix), clientv3.WithCountOnly())
	if err != nil {
		return p, err
	}
	p.Until = resp.Header.Revision
	if from <= 0 {
		from = p.Until - DefaultChangeWindow + 1
	}
	if lim := p.Until - MaxChangeWindow + 1; from < lim {
		from, p.Limited = lim, true
	}
	if from < 1 {
		from = 1
	}
	compact, err := CompactRevision(ctx, s, prefix, p.Until)
	if err != nil {
		return p, err
	}
	if from <= compact {
		from, p.Compacted = compact+1, compact
	}
	p.From = from
	var opts []clientv3.OpOption
	if prefix == "" {
		prefix, opts = "\x00", []clientv3.OpOption{clientv3.WithFromKey()}
	} else {
		opts = []clientv3.OpOption{clientv3.WithPrefix()}
	}
	err = scan(ctx, s, prefix, from, p.Until, opts, func(ev *clientv3.Event) bool {
		rev := ev.Kv.ModRevision
		if len(p.Changes) >= limit && p.Changes[len(p.Changes)-1].ModRevision != rev {
			p.Next = rev
			return false
		}
		disp, id, bin := name(string(ev.Kv.Key))
		c := Change{Key: disp, KeyID: id, Binary: bin, ModRevision: rev}
		if ev.Type == clientv3.EventTypeDelete {
			c.Deleted = true
		} else {
			c.Version, c.Created, c.Size = ev.Kv.Version, ev.Kv.Version == 1, len(ev.Kv.Value)
		}
		p.Changes = append(p.Changes, c)
		return true
	})
	return p, err
}
