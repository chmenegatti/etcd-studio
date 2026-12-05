// Package batch monta e aplica operações em lote: exclusão, mover e
// renomear (backlog 2.12, 2.16, 2.18, 2.21). O mesmo plano é o Change
// Preview (15.6): a lista exata do que será criado, alterado e excluído,
// com as revisões vistas. Aplicar executa esse plano e nada além dele —
// qualquer chave que mudou depois da prévia falha com conflito, nunca é
// sobrescrita em silêncio.
package batch

import (
	"bytes"
	"context"
	"strconv"
	"strings"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/schema"
)

// Ações de uma mudança.
const (
	Create = "create" // destino novo (mover: e a origem é excluída)
	Update = "update" // destino existente sobrescrito (mover com "sobrescrever")
	Delete = "delete"
	Skip   = "skip"
)

// Motivos de pulo.
const (
	ReasonExists    = "exists"      // destino já existe e a política é pular
	ReasonSame      = "same"        // origem e destino iguais
	ReasonDuplicate = "duplicate"   // duas origens iriam para o mesmo destino
	ReasonMissing   = "not_found"   // chave selecionada não existe mais
	ReasonUnchanged = "unchanged"   // importar: o valor no cluster já é igual
	ReasonInvalid   = "invalid_key" // importar: chave vazia ou longa demais
	// sincronizar: a origem ou o destino mudou desde a comparação (compare
	// de novo); chave só no destino mantida (sem "excluir as que sobram")
	ReasonSourceChanged = "source_changed"
	ReasonTargetChanged = "target_changed"
	ReasonKeptExtra     = "kept_extra"
	// ReasonSchema: o valor não passa num JSON Schema em modo "bloquear" (E15).
	ReasonSchema = "schema_invalid"
)

// MaxKeys: teto de chaves de uma operação (a prévia inteira fica em memória
// e cada chave vira uma linha no audit trail).
const MaxKeys = 100_000

// Source é um item selecionado: uma chave ou uma pasta inteira (prefixo).
type Source struct {
	ID    string `json:"id"` // explorer.ID da chave ou do prefixo (com separador)
	IsDir bool   `json:"isDir"`
}

// Options de mover/renomear (fazem parte da prévia: mudar exige nova prévia).
type Options struct {
	Overwrite     bool `json:"overwrite"`     // destino existente: sobrescrever (senão, pular)
	PreserveLease bool `json:"preserveLease"` // a cópia mantém o lease da origem
	// DeleteExtra (sincronizar): excluir do destino as chaves que não existem na origem.
	DeleteExtra bool `json:"deleteExtra"`
}

// Change é uma linha do Change Preview.
type Change struct {
	Action string `json:"action"`
	KeyID  string `json:"keyId"` // destino, ou a chave excluída
	Key    string `json:"key"`
	FromID string `json:"fromId,omitempty"` // mover/renomear: origem (excluída na mesma transação)
	From   string `json:"from,omitempty"`
	// Source (sincronizar): chave de onde vem o valor, exibível. Diferente
	// de From, a origem não é tocada.
	Source string `json:"source,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Schema: problemas do valor nos JSON Schemas da chave (nil = nenhum).
	Schema *SchemaMark `json:"schema,omitempty"`

	rev    int64  // mod_revision vista da origem (ou da chave excluída)
	dstRev int64  // Update: mod_revision vista do destino; Create: 0 (não pode existir)
	value  []byte // importar/restaurar: o valor a gravar
}

// SchemaMark resume a validação do valor de uma linha pelos schemas.
type SchemaMark struct {
	Issues int `json:"issues"`
	// Block: um schema em modo bloquear recusa o valor (a linha vira pulo).
	Block   bool          `json:"block"`
	Schemas []string      `json:"schemas"`
	First   *schema.Issue `json:"first,omitempty"`
	// ParseError: o valor não é JSON nem YAML.
	ParseError string `json:"parseError,omitempty"`
}

// SchemaCheck é a validação por schema usada nas prévias: Applies diz se a
// chave tem schema (para só ler valores que serão validados) e Check valida.
type SchemaCheck struct {
	Applies func(key string) bool
	Check   func(key string, value []byte) *SchemaMark
}

// Annotate valida os valores a gravar e marca as linhas; as recusadas por um
// schema em modo bloquear viram pulo com motivo schema_invalid.
//
//   - criar/alterar com valor conhecido (importar, restaurar, sincronizar):
//     valida o valor da linha;
//   - mover/renomear: lê o valor da origem das linhas cujo destino tem
//     schema. A aplicação compara a mod_revision da origem com a da prévia,
//     então o valor validado é o que será gravado; se a origem já mudou, a
//     linha dará conflito ao aplicar e não é validada aqui.
func Annotate(ctx context.Context, p *Plan, r explorer.Writer, sc SchemaCheck) error {
	changed := false
	mark := func(c *Change, key string, value []byte) {
		m := sc.Check(key, value)
		if m == nil {
			return
		}
		c.Schema = m
		if m.Block {
			c.Action, c.Reason, changed = Skip, ReasonSchema, true
		}
	}
	var moves []int
	var srcs []string
	for i := range p.Changes {
		c := &p.Changes[i]
		if c.Action != Create && c.Action != Update {
			continue
		}
		key, err := explorer.FromID(c.KeyID)
		if err != nil || !sc.Applies(key) {
			continue
		}
		switch {
		case c.value != nil:
			mark(c, key, c.value)
		case c.FromID != "":
			if src, err := explorer.FromID(c.FromID); err == nil {
				moves, srcs = append(moves, i), append(srcs, src)
			}
		}
	}
	if len(moves) > 0 {
		cur, _, err := current(ctx, r, srcs, 0)
		if err != nil {
			return err
		}
		for j, i := range moves {
			c := &p.Changes[i]
			kv, ok := cur[srcs[j]]
			if !ok || kv.rev != c.rev {
				continue
			}
			key, _ := explorer.FromID(c.KeyID)
			mark(c, key, kv.value)
		}
	}
	if changed {
		p.count()
	}
	return nil
}

// Counts resume a prévia. Mover conta como criar (ou alterar) + excluir.
type Counts struct {
	Create int `json:"create"`
	Update int `json:"update"`
	Delete int `json:"delete"`
	Skip   int `json:"skip"`
	Total  int `json:"total"` // linhas (chaves afetadas ou puladas)
}

// Plan é uma operação pronta para aplicar.
type Plan struct {
	Kind     string // audit.KindBatchDelete, KindMove, KindRename
	Summary  string
	Revision int64 // revisão do cluster na leitura
	Options  Options
	Changes  []Change
	Counts   Counts
	// KeepValues: bytes de valores excluídos a devolver para o histórico
	// local (0 = nenhum). Limita memória e disco numa exclusão grande.
	KeepValues int64
}

func (p *Plan) count() {
	p.Counts = Counts{Total: len(p.Changes)}
	for _, c := range p.Changes {
		switch c.Action {
		case Create:
			p.Counts.Create++
		case Update:
			p.Counts.Update++
		case Delete:
			p.Counts.Delete++
		case Skip:
			p.Counts.Skip++
		}
		if c.FromID != "" && c.Action != Skip {
			p.Counts.Delete++
		}
	}
}

type keyMeta struct {
	key string
	rev int64
}

// expand lista as chaves dos itens (pastas inteiras incluídas), sem
// repetir, numa revisão fixa. Chave selecionada que não existe vira pulo.
func expand(ctx context.Context, r explorer.Reader, items []Source) (keys []keyMeta, missing []string, rev int64, err error) {
	seen := map[string]bool{}
	for _, it := range items {
		k, err := explorer.FromID(it.ID)
		if err != nil {
			return nil, nil, 0, err
		}
		if !it.IsDir {
			resp, err := r.Get(ctx, k, revOpts(rev, clientv3.WithKeysOnly())...)
			if err != nil {
				return nil, nil, 0, err
			}
			if rev == 0 {
				rev = resp.Header.Revision
			}
			if len(resp.Kvs) == 0 {
				missing = append(missing, k)
				continue
			}
			if !seen[k] {
				seen[k] = true
				keys = append(keys, keyMeta{k, resp.Kvs[0].ModRevision})
			}
			continue
		}
		if k == "" {
			return nil, nil, 0, domain.NewError(domain.CodeInvalidArgument, "a raiz inteira não pode ser selecionada para operação em lote")
		}
		end := clientv3.GetPrefixRangeEnd(k)
		from := k
		for {
			resp, err := r.Get(ctx, from, revOpts(rev, clientv3.WithRange(end), clientv3.WithKeysOnly(), clientv3.WithLimit(1000))...)
			if err != nil {
				return nil, nil, 0, err
			}
			if rev == 0 {
				rev = resp.Header.Revision
			}
			for _, kv := range resp.Kvs {
				s := string(kv.Key)
				if !seen[s] {
					seen[s] = true
					keys = append(keys, keyMeta{s, kv.ModRevision})
				}
			}
			if len(keys) > MaxKeys {
				return nil, nil, 0, domain.NewError(domain.CodeTooManyKeys, "operação passaria do teto de chaves").WithDetail("max", strconv.Itoa(MaxKeys))
			}
			if !resp.More || len(resp.Kvs) == 0 {
				break
			}
			from = string(resp.Kvs[len(resp.Kvs)-1].Key) + "\x00"
		}
	}
	return keys, missing, rev, nil
}

func revOpts(rev int64, opts ...clientv3.OpOption) []clientv3.OpOption {
	if rev > 0 {
		opts = append(opts, clientv3.WithRev(rev))
	}
	return opts
}

// PlanDelete monta a exclusão das chaves e pastas selecionadas.
func PlanDelete(ctx context.Context, r explorer.Reader, items []Source) (*Plan, error) {
	keys, missing, rev, err := expand(ctx, r, items)
	if err != nil {
		return nil, err
	}
	p := &Plan{Revision: rev}
	for _, k := range keys {
		disp, _ := explorer.Display(k.key)
		p.Changes = append(p.Changes, Change{Action: Delete, KeyID: explorer.ID(k.key), Key: disp, rev: k.rev})
	}
	appendMissing(p, missing)
	p.count()
	return p, nil
}

func appendMissing(p *Plan, missing []string) {
	for _, k := range missing {
		disp, _ := explorer.Display(k)
		p.Changes = append(p.Changes, Change{Action: Skip, KeyID: explorer.ID(k), Key: disp, Reason: ReasonMissing})
	}
}

// MoveTarget calcula o destino de cada chave: mover para uma pasta mantém o
// último segmento do item (a chave, ou o nome da pasta com tudo dentro).
func MoveTarget(items []Source, dstPrefix string, sep byte) (func(src string) string, error) {
	type rule struct {
		prefix string // pasta de origem ("" para chave)
		key    string
		cut    int // bytes da origem trocados por dstPrefix
	}
	var rules []rule
	for _, it := range items {
		s, err := explorer.FromID(it.ID)
		if err != nil {
			return nil, err
		}
		if it.IsDir {
			if strings.HasPrefix(dstPrefix, s) {
				disp, _ := explorer.Display(s)
				return nil, domain.NewError(domain.CodeInvalidMove, "não dá para mover uma pasta para dentro dela mesma").WithDetail("key", disp)
			}
			rules = append(rules, rule{prefix: s, cut: parentLen(s, sep)})
		} else {
			rules = append(rules, rule{key: s, cut: parentLen(s, sep)})
		}
	}
	return func(src string) string {
		for _, r := range rules {
			if (r.prefix != "" && strings.HasPrefix(src, r.prefix)) || src == r.key {
				return dstPrefix + src[r.cut:]
			}
		}
		return src
	}, nil
}

// parentLen: tamanho do prefixo pai ("a/b/c" → len("a/b/"); "a/b/" → len("a/")).
func parentLen(s string, sep byte) int {
	t := s
	if len(t) > 0 && t[len(t)-1] == sep {
		t = t[:len(t)-1]
	}
	return strings.LastIndexByte(t, sep) + 1
}

// RenameTarget: uma chave ganha outro nome completo; uma pasta, outro
// prefixo (tudo dentro acompanha).
func RenameTarget(item Source, newPath string, sep byte) (func(src string) string, error) {
	s, err := explorer.FromID(item.ID)
	if err != nil {
		return nil, err
	}
	if !item.IsDir {
		if err := explorer.ValidateNewKey(newPath, sep); err != nil {
			return nil, err
		}
		return func(string) string { return newPath }, nil
	}
	if newPath == "" {
		return nil, domain.NewError(domain.CodeInvalidArgument, "novo nome vazio")
	}
	if newPath[len(newPath)-1] != sep {
		newPath += string(sep)
	}
	if strings.HasPrefix(newPath, s) && newPath != s {
		return nil, domain.NewError(domain.CodeInvalidMove, "não dá para renomear uma pasta para dentro dela mesma")
	}
	return func(src string) string { return newPath + src[len(s):] }, nil
}

// PlanMove monta mover/renomear: cada chave vai para target(chave); a
// existência dos destinos é conferida em transações só de leitura.
func PlanMove(ctx context.Context, r explorer.Writer, items []Source, target func(string) string, opts Options) (*Plan, error) {
	keys, missing, rev, err := expand(ctx, r, items)
	if err != nil {
		return nil, err
	}
	p := &Plan{Revision: rev, Options: opts}
	dsts := make([]string, len(keys))
	for i, k := range keys {
		dsts[i] = target(k.key)
	}
	existing, err := exists(ctx, r, dsts)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for i, k := range keys {
		dst := dsts[i]
		sd, _ := explorer.Display(k.key)
		dd, _ := explorer.Display(dst)
		c := Change{KeyID: explorer.ID(dst), Key: dd, FromID: explorer.ID(k.key), From: sd, rev: k.rev}
		dstRev, found := existing[dst]
		switch {
		case dst == k.key:
			c.Action, c.Reason = Skip, ReasonSame
		case used[dst]:
			c.Action, c.Reason = Skip, ReasonDuplicate
		case found && !opts.Overwrite:
			c.Action, c.Reason = Skip, ReasonExists
		case found:
			c.Action, c.dstRev = Update, dstRev
		default:
			c.Action = Create
		}
		used[dst] = true
		p.Changes = append(p.Changes, c)
	}
	appendMissing(p, missing)
	p.count()
	return p, nil
}

// readGroup: Gets por transação só de leitura (bem abaixo do max-txn-ops
// padrão de 128).
const readGroup = 100

// exists devolve a mod_revision de cada chave que existe.
func exists(ctx context.Context, r explorer.Writer, keys []string) (map[string]int64, error) {
	out := map[string]int64{}
	for i := 0; i < len(keys); i += readGroup {
		part := keys[i:min(i+readGroup, len(keys))]
		ops := make([]clientv3.Op, len(part))
		for j, k := range part {
			ops[j] = clientv3.OpGet(k, clientv3.WithKeysOnly())
		}
		resp, err := r.Txn(ctx).Then(ops...).Commit()
		if err != nil {
			return nil, err
		}
		for _, rr := range resp.Responses {
			for _, kv := range rr.GetResponseRange().Kvs {
				out[string(kv.Key)] = kv.ModRevision
			}
		}
	}
	return out, nil
}

// Put é uma chave a gravar com o valor de um arquivo (importar/restaurar).
type Put struct {
	Key   string
	Value []byte
}

// PlanPut monta a importação: chave nova é criada; existente com o mesmo
// valor é pulada (unchanged); existente com valor diferente é sobrescrita
// (com a revisão vista na prévia na comparação) se overwrite, senão pulada.
func PlanPut(ctx context.Context, r explorer.Writer, puts []Put, overwrite bool) (*Plan, error) {
	if len(puts) > MaxKeys {
		return nil, domain.NewError(domain.CodeTooManyKeys, "arquivo passaria do teto de chaves").WithDetail("max", strconv.Itoa(MaxKeys))
	}
	keys := make([]string, 0, len(puts))
	for _, p := range puts {
		if p.Key != "" && len(p.Key) <= 32<<10 {
			keys = append(keys, p.Key)
		}
	}
	cur, rev, err := current(ctx, r, keys, 0)
	if err != nil {
		return nil, err
	}
	p := &Plan{Revision: rev, Options: Options{Overwrite: overwrite}}
	seen := map[string]bool{}
	for _, in := range puts {
		disp, _ := explorer.Display(in.Key)
		c := Change{KeyID: explorer.ID(in.Key), Key: disp, value: in.Value}
		kv, exists := cur[in.Key]
		switch {
		case in.Key == "" || len(in.Key) > 32<<10:
			c.Action, c.Reason = Skip, ReasonInvalid
		case seen[in.Key]:
			c.Action, c.Reason = Skip, ReasonDuplicate
		case !exists:
			c.Action = Create
		case bytes.Equal(kv.value, in.Value):
			c.Action, c.Reason = Skip, ReasonUnchanged
		case overwrite:
			c.Action, c.dstRev = Update, kv.rev
		default:
			c.Action, c.Reason = Skip, ReasonExists
		}
		if c.Action == Skip {
			c.value = nil // não será gravado: não segura o valor na prévia guardada
		}
		seen[in.Key] = true
		p.Changes = append(p.Changes, c)
	}
	p.count()
	return p, nil
}

type curKV struct {
	rev   int64
	value []byte
}

// current lê valor e revisão das chaves que existem (transações só de
// leitura de readGroup Gets; valores para detectar "igual").
func current(ctx context.Context, r explorer.Writer, keys []string, maxBytes int) (map[string]curKV, int64, error) {
	out := map[string]curKV{}
	var rev int64
	held := 0
	for i := 0; i < len(keys); i += readGroup {
		part := keys[i:min(i+readGroup, len(keys))]
		ops := make([]clientv3.Op, len(part))
		for j, k := range part {
			ops[j] = clientv3.OpGet(k)
		}
		resp, err := r.Txn(ctx).Then(ops...).Commit()
		if err != nil {
			return nil, 0, err
		}
		if rev == 0 {
			rev = resp.Header.Revision
		}
		for _, rr := range resp.Responses {
			for _, kv := range rr.GetResponseRange().Kvs {
				out[string(kv.Key)] = curKV{kv.ModRevision, kv.Value}
				// maxBytes > 0: para de ler assim que passar (não acumula GBs para depois recusar)
				if held += len(kv.Value); maxBytes > 0 && held > maxBytes {
					return nil, 0, tooMuchToSync()
				}
			}
		}
	}
	return out, rev, nil
}
