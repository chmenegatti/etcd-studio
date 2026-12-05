package explorer

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/format"
)

// Writer é o que as escritas precisam do etcd: toda escrita é uma Txn com
// comparação (PLAN D7), nunca um Put/Delete solto.
type Writer interface {
	Reader
	Txn(ctx context.Context) clientv3.Txn
}

// WriteResult é o resultado de salvar, excluir ou duplicar.
type WriteResult struct {
	OK          bool  `json:"ok"`
	ModRevision int64 `json:"modRevision"` // da chave escrita (0 ao excluir)
	Revision    int64 `json:"revision"`    // do cluster depois da escrita
	// Conflict: a chave mudou desde que foi carregada. Current traz o valor
	// atual (nil se foi excluída) para o diff de três vias.
	Conflict *Conflict `json:"conflict,omitempty"`
	// KeyID da chave escrita (criar/duplicar: a nova chave).
	KeyID string `json:"keyId"`

	// Before/After: valores antes e depois, para o histórico local (nunca
	// vão ao frontend). nil = não existia / foi excluída.
	Before []byte `json:"-"`
	After  []byte `json:"-"`
}

// Conflict descreve o estado atual de uma chave que mudou.
type Conflict struct {
	Deleted bool      `json:"deleted"`
	Current *KeyValue `json:"current,omitempty"`
}

// ValidateNewKey confere um nome digitado para criar/duplicar.
func ValidateNewKey(key string, sep byte) error {
	switch {
	case key == "":
		return domain.NewError(domain.CodeInvalidArgument, "nome da chave vazio")
	case !utf8.ValidString(key):
		return domain.NewError(domain.CodeInvalidArgument, "nome da chave não é UTF-8")
	case key[len(key)-1] == sep:
		return domain.NewError(domain.CodeInvalidArgument, "nome da chave termina com o separador (isso é um prefixo)").WithDetail("key", key)
	case strings.ContainsFunc(key, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		return domain.NewError(domain.CodeInvalidArgument, "nome da chave com caractere de controle")
	case len(key) > 32<<10:
		return domain.NewError(domain.CodeInvalidArgument, "nome da chave longo demais")
	}
	return nil
}

func checkValue(text string) error {
	if len(text) > PreviewLimit {
		return domain.NewError(domain.CodeValueTooLarge, "valor grande demais para o editor")
	}
	if !utf8.ValidString(text) {
		return domain.NewError(domain.CodeInvalidArgument, "valor não é UTF-8")
	}
	return nil
}

// Save grava text sobre key só se a chave ainda estiver na revisão
// carregada (expect). Preserva o lease. Recusa sobrescrever valor binário
// ou maior que o editor carrega (o texto do editor seria um recorte).
//
// expect == 0 recria uma chave que foi excluída enquanto era editada: grava
// só se ela continuar inexistente (mesma comparação de Create).
func Save(ctx context.Context, w Writer, key, text string, expect int64) (WriteResult, error) {
	if expect < 0 {
		return WriteResult{}, domain.NewError(domain.CodeInvalidArgument, "revisão inválida")
	}
	if expect == 0 {
		return Create(ctx, w, key, text)
	}
	if err := checkValue(text); err != nil {
		return WriteResult{}, err
	}
	cur, err := w.Get(ctx, key)
	if err != nil {
		return WriteResult{}, err
	}
	if len(cur.Kvs) == 0 {
		return WriteResult{Conflict: &Conflict{Deleted: true}, Revision: cur.Header.Revision}, nil
	}
	kv := cur.Kvs[0]
	if kv.ModRevision != expect {
		return conflictFrom(key, cur), nil
	}
	if f := format.Detect(kv.Value); f == format.Binary || f == format.Kubernetes {
		return WriteResult{}, domain.NewError(domain.CodeNotEditable, "valor binário não é editável como texto").WithDetail("key", key)
	}
	if len(kv.Value) > PreviewLimit {
		return WriteResult{}, domain.NewError(domain.CodeValueTooLarge, "valor atual maior que o editor carrega")
	}
	var opts []clientv3.OpOption
	if kv.Lease != 0 {
		opts = append(opts, clientv3.WithIgnoreLease())
	}
	resp, err := w.Txn(ctx).
		If(clientv3.Compare(clientv3.ModRevision(key), "=", expect)).
		Then(clientv3.OpPut(key, text, opts...)).
		Else(clientv3.OpGet(key)).
		Commit()
	if err != nil {
		return WriteResult{}, err
	}
	if !resp.Succeeded {
		return conflictFrom(key, (*clientv3.GetResponse)(resp.Responses[0].GetResponseRange())), nil
	}
	return WriteResult{OK: true, KeyID: ID(key), ModRevision: resp.Header.Revision, Revision: resp.Header.Revision, Before: kv.Value, After: []byte(text)}, nil
}

// Create cria key só se ela não existir.
func Create(ctx context.Context, w Writer, key, text string) (WriteResult, error) {
	if err := checkValue(text); err != nil {
		return WriteResult{}, err
	}
	resp, err := w.Txn(ctx).
		If(clientv3.Compare(clientv3.CreateRevision(key), "=", 0)).
		Then(clientv3.OpPut(key, text)).
		Commit()
	if err != nil {
		return WriteResult{}, err
	}
	if !resp.Succeeded {
		disp, _ := Display(key)
		return WriteResult{}, domain.NewError(domain.CodeAlreadyExists, "a chave já existe").WithDetail("key", disp)
	}
	return WriteResult{OK: true, KeyID: ID(key), ModRevision: resp.Header.Revision, Revision: resp.Header.Revision, After: []byte(text)}, nil
}

// Delete exclui key. Com expect > 0, só se a chave ainda estiver nessa
// revisão (conflito caso contrário); com 0, exclui a versão que existir.
func Delete(ctx context.Context, w Writer, key string, expect int64) (WriteResult, error) {
	cmp := clientv3.Compare(clientv3.CreateRevision(key), ">", 0)
	if expect > 0 {
		cmp = clientv3.Compare(clientv3.ModRevision(key), "=", expect)
	}
	resp, err := w.Txn(ctx).If(cmp).Then(clientv3.OpDelete(key, clientv3.WithPrevKV())).Else(clientv3.OpGet(key)).Commit()
	if err != nil {
		return WriteResult{}, err
	}
	if !resp.Succeeded {
		cur := (*clientv3.GetResponse)(resp.Responses[0].GetResponseRange())
		if len(cur.Kvs) == 0 {
			disp, _ := Display(key)
			return WriteResult{}, domain.NewError(domain.CodeNotFound, "chave não encontrada").WithDetail("key", disp)
		}
		return conflictFrom(key, cur), nil
	}
	res := WriteResult{OK: true, KeyID: ID(key), Revision: resp.Header.Revision}
	if prev := resp.Responses[0].GetResponseDeleteRange().PrevKvs; len(prev) > 0 {
		res.Before = prev[0].Value
	}
	return res, nil
}

// Duplicate copia o valor de src para dst (nova chave, sem lease). Os
// bytes vão como estão: binário também se duplica.
func Duplicate(ctx context.Context, w Writer, src, dst string) (WriteResult, error) {
	return DuplicateChecked(ctx, w, src, dst, nil)
}

// DuplicateChecked é Duplicate com uma verificação do valor lido antes de
// gravar (schema do destino). A transação compara a mod_revision lida, então
// o valor verificado é o que é gravado.
func DuplicateChecked(ctx context.Context, w Writer, src, dst string, check func(value []byte) error) (WriteResult, error) {
	if src == dst {
		return WriteResult{}, domain.NewError(domain.CodeInvalidArgument, "origem e destino iguais")
	}
	for range 3 { // a origem pode mudar entre a leitura e a transação
		cur, err := w.Get(ctx, src)
		if err != nil {
			return WriteResult{}, err
		}
		if len(cur.Kvs) == 0 {
			disp, _ := Display(src)
			return WriteResult{}, domain.NewError(domain.CodeNotFound, "chave de origem não encontrada").WithDetail("key", disp)
		}
		kv := cur.Kvs[0]
		if check != nil {
			if err := check(kv.Value); err != nil {
				return WriteResult{}, err
			}
		}
		resp, err := w.Txn(ctx).
			If(clientv3.Compare(clientv3.ModRevision(src), "=", kv.ModRevision),
				clientv3.Compare(clientv3.CreateRevision(dst), "=", 0)).
			Then(clientv3.OpPut(dst, string(kv.Value))).
			Else(clientv3.OpGet(dst, clientv3.WithKeysOnly())).
			Commit()
		if err != nil {
			return WriteResult{}, err
		}
		if resp.Succeeded {
			return WriteResult{OK: true, KeyID: ID(dst), ModRevision: resp.Header.Revision, Revision: resp.Header.Revision, After: kv.Value}, nil
		}
		if len(resp.Responses[0].GetResponseRange().Kvs) > 0 {
			disp, _ := Display(dst)
			return WriteResult{}, domain.NewError(domain.CodeAlreadyExists, "a chave de destino já existe").WithDetail("key", disp)
		}
	}
	return WriteResult{}, domain.NewError(domain.CodeConflict, "a chave de origem mudou durante a cópia; tente de novo")
}

func conflictFrom(key string, cur *clientv3.GetResponse) WriteResult {
	res := WriteResult{Revision: cur.Header.Revision, Conflict: &Conflict{Deleted: len(cur.Kvs) == 0}}
	if len(cur.Kvs) > 0 {
		kv := toKeyValue(key, cur.Kvs[0].Value, cur.Kvs[0].Version, cur.Kvs[0].CreateRevision, cur.Kvs[0].ModRevision, cur.Kvs[0].Lease, cur.Header.Revision)
		res.Conflict.Current = &kv
	}
	return res
}

// Revert grava de volta o valor que key tinha na revisão rev (bytes
// exatos, inclusive binário), só se a chave ainda estiver em expect (0: só
// se continuar excluída). Preserva o lease atual. Recusa se o valor atual já
// é igual ao daquela versão.
func Revert(ctx context.Context, w Writer, key string, rev, expect int64) (WriteResult, error) {
	if rev <= 0 || expect < 0 {
		return WriteResult{}, domain.NewError(domain.CodeInvalidArgument, "revisão inválida")
	}
	old, err := w.Get(ctx, key, clientv3.WithRev(rev))
	if err != nil {
		return WriteResult{}, err
	}
	if len(old.Kvs) == 0 || old.Kvs[0].ModRevision != rev {
		return WriteResult{}, domain.NewError(domain.CodeNotFound, "a chave não tem versão nessa revisão").WithDetail("revision", strconv.FormatInt(rev, 10))
	}
	value := old.Kvs[0].Value
	cur, err := w.Get(ctx, key)
	if err != nil {
		return WriteResult{}, err
	}
	var before []byte
	cmp := clientv3.Compare(clientv3.CreateRevision(key), "=", 0)
	var opts []clientv3.OpOption
	switch {
	case expect == 0 && len(cur.Kvs) > 0, expect > 0 && len(cur.Kvs) > 0 && cur.Kvs[0].ModRevision != expect:
		return conflictFrom(key, cur), nil
	case expect > 0 && len(cur.Kvs) == 0:
		return WriteResult{Conflict: &Conflict{Deleted: true}, Revision: cur.Header.Revision}, nil
	case expect > 0:
		kv := cur.Kvs[0]
		if bytes.Equal(kv.Value, value) {
			return WriteResult{}, domain.NewError(domain.CodeInvalidArgument, "o valor atual já é igual a essa versão")
		}
		before = kv.Value
		cmp = clientv3.Compare(clientv3.ModRevision(key), "=", expect)
		if kv.Lease != 0 {
			opts = append(opts, clientv3.WithIgnoreLease())
		}
	}
	resp, err := w.Txn(ctx).If(cmp).Then(clientv3.OpPut(key, string(value), opts...)).Else(clientv3.OpGet(key)).Commit()
	if err != nil {
		return WriteResult{}, err
	}
	if !resp.Succeeded {
		return conflictFrom(key, (*clientv3.GetResponse)(resp.Responses[0].GetResponseRange())), nil
	}
	return WriteResult{OK: true, KeyID: ID(key), ModRevision: resp.Header.Revision, Revision: resp.Header.Revision, Before: before, After: value}, nil
}
