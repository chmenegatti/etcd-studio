package batch

import (
	"context"
	"strconv"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/explorer"
)

// MaxSyncBytes: teto dos valores de uma sincronização (o plano guarda os
// valores da origem até ser aplicado ou expirar). Variável só para testes.
var MaxSyncBytes = 256 << 20

func tooMuchToSync() error {
	return domain.NewError(domain.CodeValueTooLarge, "valores demais para sincronizar de uma vez (escolha menos chaves)").WithDetail("max", strconv.Itoa(MaxSyncBytes))
}

// SyncItem é uma chave a sincronizar, com as revisões vistas na comparação
// (Environment Diff). Qualquer mudança desde então pula a chave na prévia
// (source_changed / target_changed); depois da prévia, a comparação da
// transação transforma a mudança em conflito.
type SyncItem struct {
	Src    string // chave na origem ("" quando só existe no destino)
	Dst    string // chave no destino
	SrcRev int64  // mod_revision da origem na comparação (0: arquivo ou ausente)
	DstRev int64  // mod_revision do destino na comparação (0: ausente)
	// Value: valor de origem já conhecido (backup). Sem ele, o valor é lido
	// da origem na prévia, e a revisão lida precisa ser SrcRev.
	Value    []byte
	HasValue bool
	// Delete: a chave só existe no destino e deve ser excluída.
	Delete bool
	// Skip: motivo para mostrar a linha como pulada (ex.: kept_extra).
	Skip string
}

// PlanSync monta a sincronização unidirecional origem → destino. src é nil
// quando todos os valores vêm prontos (backup).
func PlanSync(ctx context.Context, src, dst explorer.Writer, items []SyncItem) (*Plan, error) {
	if len(items) > MaxKeys {
		return nil, domain.NewError(domain.CodeTooManyKeys, "chaves demais para sincronizar de uma vez").WithDetail("max", strconv.Itoa(MaxKeys))
	}
	var srcKeys, dstKeys []string
	for _, it := range items {
		if it.Skip != "" {
			continue
		}
		if it.Src != "" && !it.HasValue {
			srcKeys = append(srcKeys, it.Src)
		}
		dstKeys = append(dstKeys, it.Dst)
	}
	srcCur := map[string]curKV{}
	if len(srcKeys) > 0 {
		if src == nil {
			return nil, domain.NewError(domain.CodeInvalidArgument, "origem sem leitura")
		}
		var err error
		if srcCur, _, err = current(ctx, src, srcKeys, MaxSyncBytes); err != nil {
			return nil, err
		}
	}
	dstCur, rev, err := revisions(ctx, dst, dstKeys)
	if err != nil {
		return nil, err
	}
	p := &Plan{Revision: rev}
	var bytesHeld int
	for _, it := range items {
		dd, _ := explorer.Display(it.Dst)
		c := Change{KeyID: explorer.ID(it.Dst), Key: dd}
		if it.Src != "" {
			c.Source, _ = explorer.Display(it.Src)
		}
		dstRev := dstCur[it.Dst]
		switch {
		case it.Skip != "":
			c.Action, c.Reason = Skip, it.Skip
		case dstRev != it.DstRev:
			c.Action, c.Reason = Skip, ReasonTargetChanged
		case it.Delete:
			c.Action, c.rev = Delete, it.DstRev
		default:
			value, ok := it.Value, it.HasValue
			if !ok {
				kv, exists := srcCur[it.Src]
				if exists && kv.rev == it.SrcRev {
					value, ok = kv.value, true
				}
			}
			if !ok {
				c.Action, c.Reason = Skip, ReasonSourceChanged
				break
			}
			c.value = value
			c.Action, c.dstRev = Create, 0
			if it.DstRev != 0 {
				c.Action, c.dstRev = Update, it.DstRev
			}
			if bytesHeld += len(value); bytesHeld > MaxSyncBytes {
				return nil, tooMuchToSync()
			}
		}
		p.Changes = append(p.Changes, c)
	}
	p.count()
	return p, nil
}

// revisions lê a mod_revision atual das chaves que existem (só chaves, sem
// valores), em transações de leitura de readGroup Gets.
func revisions(ctx context.Context, r explorer.Writer, keys []string) (map[string]int64, int64, error) {
	out := map[string]int64{}
	var rev int64
	for i := 0; i < len(keys); i += readGroup {
		part := keys[i:min(i+readGroup, len(keys))]
		ops := make([]clientv3.Op, len(part))
		for j, k := range part {
			ops[j] = clientv3.OpGet(k, clientv3.WithKeysOnly())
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
				out[string(kv.Key)] = kv.ModRevision
			}
		}
	}
	return out, rev, nil
}
