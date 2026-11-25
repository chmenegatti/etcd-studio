package explorer

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/format"
)

// PreviewLimit: acima disso o valor vai truncado e o editor fica somente
// leitura (o IPC JSON do Wails sofre com valores grandes; ver PLAN §4). O
// etcd aceita 1,5 MiB por requisição no padrão, então quase todo valor real
// cabe inteiro.
const PreviewLimit = 2 << 20

// hexPreviewLimit: bytes mostrados no dump hexadecimal de valores binários.
const hexPreviewLimit = 4 << 10

// KeyValue é uma chave lida para o visualizador.
type KeyValue struct {
	ID             string        `json:"id"`
	Key            string        `json:"key"` // exibível
	BinaryKey      bool          `json:"binaryKey"`
	Size           int           `json:"size"`
	Format         format.Format `json:"format"`
	Text           string        `json:"text"`   // valor (texto), até PreviewLimit
	Base64         string        `json:"base64"` // valor (binário), até PreviewLimit
	Hex            string        `json:"hex"`    // dump dos primeiros bytes (binário)
	Truncated      bool          `json:"truncated"`
	Version        int64         `json:"version"`
	CreateRevision int64         `json:"createRevision"`
	ModRevision    int64         `json:"modRevision"`
	Lease          int64         `json:"lease"`
	LeaseTTL       int64         `json:"leaseTtl"` // segundos restantes; -1 se expirou/indisponível
	Revision       int64         `json:"revision"` // revisão do cluster na leitura
}

// LeaseTTLFunc consulta o TTL restante de um lease (nil: não consulta).
type LeaseTTLFunc func(ctx context.Context, lease int64) (int64, error)

// GetKey lê uma chave. Não altera nem formata o valor.
func GetKey(ctx context.Context, r Reader, key string, ttl LeaseTTLFunc) (KeyValue, error) {
	resp, err := r.Get(ctx, key)
	if err != nil {
		return KeyValue{}, err
	}
	if len(resp.Kvs) == 0 {
		return KeyValue{}, domain.NewError(domain.CodeNotFound, "chave não encontrada").WithDetail("key", key)
	}
	kv := resp.Kvs[0]
	out := toKeyValue(key, kv.Value, kv.Version, kv.CreateRevision, kv.ModRevision, kv.Lease, resp.Header.Revision)
	if kv.Lease != 0 && ttl != nil {
		if t, err := ttl(ctx, kv.Lease); err == nil {
			out.LeaseTTL = t
		}
	}
	return out, nil
}

// toKeyValue monta a visão de uma chave (valor truncado em PreviewLimit).
func toKeyValue(key string, value []byte, version, createRev, modRev, lease, rev int64) KeyValue {
	disp, bin := Display(key)
	out := KeyValue{
		ID: ID(key), Key: disp, BinaryKey: bin, Size: len(value), Format: format.Detect(value),
		Version: version, CreateRevision: createRev, ModRevision: modRev, Lease: lease,
		Revision: rev, LeaseTTL: -1,
	}
	v := value
	if len(v) > PreviewLimit {
		v, out.Truncated = v[:PreviewLimit], true
	}
	switch out.Format {
	case format.Binary, format.Kubernetes:
		out.Base64 = base64.StdEncoding.EncodeToString(v)
		out.Hex = HexDump(value, hexPreviewLimit)
	default:
		out.Text = string(v)
		if out.Truncated { // não cortar no meio de um caractere UTF-8
			out.Text = strings.ToValidUTF8(out.Text, "")
		}
	}
	return out
}

// HexDump formata até max bytes como "offset  hex  |ascii|".
func HexDump(v []byte, max int) string {
	if len(v) > max {
		v = v[:max]
	}
	var b strings.Builder
	for off := 0; off < len(v); off += 16 {
		end := min(off+16, len(v))
		fmt.Fprintf(&b, "%08x  ", off)
		for i := off; i < off+16; i++ {
			if i < end {
				fmt.Fprintf(&b, "%02x ", v[i])
			} else {
				b.WriteString("   ")
			}
			if i == off+7 {
				b.WriteByte(' ')
			}
		}
		b.WriteString(" |")
		for _, c := range v[off:end] {
			if c >= 0x20 && c < 0x7f {
				b.WriteByte(c)
			} else {
				b.WriteByte('.')
			}
		}
		b.WriteString("|\n")
	}
	return b.String()
}

// PathInfo diz o que existe num caminho digitado ("abrir por caminho").
type PathInfo struct {
	ID       string `json:"id"`
	Key      string `json:"key"`
	Exists   bool   `json:"exists"`   // existe a chave exata
	IsDir    bool   `json:"isDir"`    // existem chaves abaixo de caminho+separador
	PrefixID string `json:"prefixId"` // prefixo da pasta (caminho+separador)
}

// ResolvePath verifica se o caminho é uma chave, uma pasta, ou os dois.
// "a/b" testa a chave "a/b" e a pasta "a/b/"; "a/b/" testa a chave "a/b" e a
// mesma pasta. Usa leituras de no máximo uma chave (contar um prefixo
// grande varreria a subárvore inteira no servidor).
func ResolvePath(ctx context.Context, r Reader, sep byte, path string) (PathInfo, error) {
	if path == "" {
		return PathInfo{}, domain.NewError(domain.CodeInvalidArgument, "caminho vazio")
	}
	key, dir := path, path+string(sep)
	if path[len(path)-1] == sep {
		key, dir = path[:len(path)-1], path
	}
	disp, _ := Display(path)
	info := PathInfo{Key: disp, PrefixID: ID(dir)}
	if key != "" {
		info.ID = ID(key)
		k, err := r.Get(ctx, key, clientv3.WithKeysOnly())
		if err != nil {
			return info, err
		}
		info.Exists = len(k.Kvs) > 0
	}
	d, err := r.Get(ctx, dir, clientv3.WithPrefix(), clientv3.WithKeysOnly(), clientv3.WithLimit(1))
	if err != nil {
		return info, err
	}
	info.IsDir = len(d.Kvs) > 0
	if !info.Exists && !info.IsDir {
		return info, domain.NewError(domain.CodeNotFound, "nada encontrado nesse caminho").WithDetail("key", disp)
	}
	return info, nil
}
