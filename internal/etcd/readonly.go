package etcd

import (
	"context"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
)

// KV é o subconjunto do cliente usado pelos serviços de chaves.
type KV interface {
	Get(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.GetResponse, error)
	Put(ctx context.Context, key, val string, opts ...clientv3.OpOption) (*clientv3.PutResponse, error)
	Delete(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.DeleteResponse, error)
	Txn(ctx context.Context) clientv3.Txn
}

// ErrReadOnly é devolvido em qualquer escrita numa conexão somente leitura.
func ErrReadOnly() error {
	return domain.NewError(domain.CodeReadOnly, "conexão em modo somente leitura")
}

// ReadOnly envolve um KV e recusa escritas no backend — não basta esconder
// botões na interface.
func ReadOnly(kv KV) KV { return readOnlyKV{kv} }

type readOnlyKV struct{ kv KV }

func (r readOnlyKV) Get(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.GetResponse, error) {
	return r.kv.Get(ctx, key, opts...)
}

func (r readOnlyKV) Put(context.Context, string, string, ...clientv3.OpOption) (*clientv3.PutResponse, error) {
	return nil, ErrReadOnly()
}

func (r readOnlyKV) Delete(context.Context, string, ...clientv3.OpOption) (*clientv3.DeleteResponse, error) {
	return nil, ErrReadOnly()
}

func (r readOnlyKV) Txn(ctx context.Context) clientv3.Txn { return &readOnlyTxn{inner: r.kv.Txn(ctx)} }

// readOnlyTxn deixa passar transações só de leitura (comparações + Get).
type readOnlyTxn struct {
	inner clientv3.Txn
	write bool
}

func (t *readOnlyTxn) If(cs ...clientv3.Cmp) clientv3.Txn { t.inner = t.inner.If(cs...); return t }

func (t *readOnlyTxn) Then(ops ...clientv3.Op) clientv3.Txn {
	t.check(ops)
	t.inner = t.inner.Then(ops...)
	return t
}

func (t *readOnlyTxn) Else(ops ...clientv3.Op) clientv3.Txn {
	t.check(ops)
	t.inner = t.inner.Else(ops...)
	return t
}

func (t *readOnlyTxn) check(ops []clientv3.Op) {
	for _, op := range ops {
		if !op.IsGet() {
			t.write = true
		}
	}
}

func (t *readOnlyTxn) Commit() (*clientv3.TxnResponse, error) {
	if t.write {
		return nil, ErrReadOnly()
	}
	return t.inner.Commit()
}
