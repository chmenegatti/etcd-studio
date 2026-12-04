package service

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"time"
	"unicode/utf8"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/envdiff"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/fsutil"
	"etcdstudio/internal/history"
	"etcdstudio/internal/mvcc"
)

// MVCCService lê o histórico que o etcd guarda (linha do tempo da chave,
// valor por revisão, comparação, alterações de uma pasta) e restaura
// versões anteriores (PLAN §3.3, E11).
type MVCCService struct {
	sessions SessionSource
	edit     *EditService // histórico local e audit trail das restaurações
	log      *slog.Logger
	hints    compactHints
}

func NewMVCCService(s SessionSource, e *EditService, log *slog.Logger) *MVCCService {
	return &MVCCService{sessions: s, edit: e, log: log, hints: compactHints{m: map[*etcd.Session]int64{}}}
}

// compactHints: última revisão compactada vista por sessão (cada sessão é
// um cluster; reconectar ou editar a conexão cria outra).
type compactHints struct {
	mu sync.Mutex
	m  map[*etcd.Session]int64
}

func (h *compactHints) get(s *etcd.Session) int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.m[s]
}

func (h *compactHints) set(s *etcd.Session, rev int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.m) > 64 { // sessões encerradas não ficam para sempre
		clear(h.m)
	}
	if rev > h.m[s] {
		h.m[s] = rev
	}
}

const (
	// maxExportVersions / maxExportBytes: teto de uma exportação de versões.
	maxExportVersions = 1000
	maxExportBytes    = 64 << 20
	// exportScans: incarnações anteriores procuradas ao exportar.
	exportScans = 20
	// maxChanges: alterações de pasta por página.
	maxChanges = 500
)

// sessionStore adapta a sessão ao mvcc.Store (Get pelo KV da sessão,
// Watch e progresso pelo cliente; tudo leitura) e guarda o palpite da
// revisão compactada.
type sessionStore struct {
	*etcd.Session
	hints *compactHints
}

func (s sessionStore) Get(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.GetResponse, error) {
	return s.KV.Get(ctx, key, opts...)
}

func (s sessionStore) CompactHint() int64                    { return s.hints.get(s.Session) }
func (s sessionStore) SetCompactHint(rev int64)              { s.hints.set(s.Session, rev) }
func (s *MVCCService) store(sess *etcd.Session) sessionStore { return sessionStore{sess, &s.hints} }

// canScan: varreduras de Watch só em servidores cujo aviso de progresso é
// confiável (mvcc.ProgressReliable); senão terminariam cedo, em silêncio.
func canScan(sess *etcd.Session) error {
	v := ""
	if st := sess.Status(); st.Info != nil {
		v = st.Info.Version
	}
	if mvcc.ProgressReliable(v) {
		return nil
	}
	return domain.NewError(domain.CodeUnsupported, "este etcd é antigo demais para varrer o histórico com segurança (precisa de 3.4.25, 3.5.8 ou mais novo)").WithDetail("version", v)
}

func (s *MVCCService) target(connID, keyID string) (*etcd.Session, string, error) {
	sess, err := s.sessions.Session(connID)
	if err != nil {
		return nil, "", err
	}
	key, err := explorer.FromID(keyID)
	if err != nil {
		return nil, "", err
	}
	return sess, key, nil
}

// readErr traduz a compactação para "histórico anterior à revisão X foi
// compactado" (nunca um erro genérico, PLAN §3.3).
func (s *MVCCService) readErr(ctx context.Context, sess *etcd.Session, key string, err error) error {
	if !errors.Is(err, rpctypes.ErrCompacted) {
		return wrapRead(err)
	}
	c, cerr := mvcc.CompactRevision(ctx, s.store(sess), key, 0)
	if cerr != nil || c == 0 {
		return wrapRead(err)
	}
	return mvcc.CompactedError(c, err)
}

// Versions devolve uma página da linha do tempo, da mais nova para a mais
// antiga, a partir de before (0 = atual). scan permite procurar a
// incarnação anterior (chave excluída e recriada), que varre eventos.
func (s *MVCCService) Versions(ctx context.Context, connID, keyID string, before int64, scan bool) (mvcc.Page, error) {
	sess, key, err := s.target(connID, keyID)
	if err != nil {
		return mvcc.Page{}, err
	}
	o := mvcc.WalkOptions{Before: before, MaxBytes: mvcc.PageBytes}
	if scan {
		if err := canScan(sess); err != nil {
			return mvcc.Page{}, err
		}
		o.Scans = 1
	}
	p, err := mvcc.Versions(ctx, s.store(sess), key, o)
	if err != nil {
		return p, s.readErr(ctx, sess, key, err)
	}
	return p, nil
}

// ValueAt devolve o valor da chave na revisão rev (0 = atual).
func (s *MVCCService) ValueAt(ctx context.Context, connID, keyID string, rev int64) (SideValue, error) {
	sess, key, err := s.target(connID, keyID)
	if err != nil {
		return SideValue{}, err
	}
	v, sv, err := s.valueAt(ctx, sess, key, rev)
	if err != nil {
		return sv, err
	}
	if sv.Present {
		fillShown(&sv, v)
	}
	return sv, nil
}

func (s *MVCCService) valueAt(ctx context.Context, sess *etcd.Session, key string, rev int64) ([]byte, SideValue, error) {
	if rev < 0 {
		return nil, SideValue{}, domain.NewError(domain.CodeInvalidArgument, "revisão inválida")
	}
	var opts []clientv3.OpOption
	if rev > 0 {
		opts = append(opts, clientv3.WithRev(rev))
	}
	resp, err := sess.KV.Get(ctx, key, opts...)
	if err != nil {
		return nil, SideValue{}, s.readErr(ctx, sess, key, err)
	}
	if len(resp.Kvs) == 0 {
		return nil, SideValue{}, nil
	}
	kv := resp.Kvs[0]
	return kv.Value, SideValue{Present: true, ModRevision: kv.ModRevision}, nil
}

// CompareRevisions compara a chave em duas revisões (0 = atual): valores e
// diff estrutural de b contra a.
func (s *MVCCService) CompareRevisions(ctx context.Context, connID, keyID string, revA, revB int64) (ValueCompare, error) {
	sess, key, err := s.target(connID, keyID)
	if err != nil {
		return ValueCompare{}, err
	}
	raws := make([][]byte, 2)
	vals := make([]SideValue, 2)
	for i, rev := range []int64{revA, revB} {
		v, sv, err := s.valueAt(ctx, sess, key, rev)
		if err != nil {
			return ValueCompare{}, err
		}
		if sv.Present {
			raws[i] = v
			fillShown(&sv, v)
		}
		vals[i] = sv
	}
	return ValueCompare{Values: vals, Structural: structural(raws, envdiff.NewMatcher(nil).For(""))}, nil
}

// Revert grava de volta o valor da revisão rev, só se a chave ainda estiver
// em expectModRevision (0: só se continuar excluída). Em PROD exige o nome
// da conexão digitado (conferido aqui, não só na interface). Conflito não é
// erro: volta OK=false com o valor atual. Fica no histórico local e no
// audit trail como "revert".
func (s *MVCCService) Revert(ctx context.Context, connID, keyID string, rev, expectModRevision int64, confirm string) (explorer.WriteResult, error) {
	sess, key, err := s.target(connID, keyID)
	if err != nil {
		return explorer.WriteResult{}, err
	}
	if sess.Conn.ReadOnly {
		return explorer.WriteResult{}, etcd.ErrReadOnly()
	}
	if sess.Conn.Environment == domain.EnvProd && confirm != sess.Conn.Name {
		return explorer.WriteResult{}, domain.NewError(domain.CodeConfirmation, "digite o nome da conexão para confirmar").WithDetail("connection", sess.Conn.Name)
	}
	res, err := explorer.Revert(ctx, sess.KV, key, rev, expectModRevision)
	if err != nil {
		return res, s.readErr(ctx, sess, key, err)
	}
	s.edit.record(ctx, connID, history.ActionRevert, expectModRevision, res)
	return res, nil
}

// exportVersion é uma versão no arquivo exportado.
type exportVersion struct {
	mvcc.Version
	SHA256      string `json:"sha256,omitempty"`
	Value       string `json:"value,omitempty"`
	ValueBase64 string `json:"valueBase64,omitempty"`
}

// ExportVersions grava as versões da chave (com valores) num JSON, da mais
// nova para a mais antiga, incluindo incarnações anteriores. Devolve
// quantas versões gravou. Teto de 1000 versões ou 64 MiB de valores; o
// arquivo diz se parou no teto e até onde o histórico foi compactado.
func (s *MVCCService) ExportVersions(ctx context.Context, connID, keyID, path string) (int, error) {
	sess, key, err := s.target(connID, keyID)
	if err != nil {
		return 0, err
	}
	if path == "" {
		return 0, domain.NewError(domain.CodeInvalidArgument, "caminho do arquivo vazio")
	}
	disp, _ := explorer.Display(key)
	scans := exportScans
	if canScan(sess) != nil {
		scans = 0 // servidor antigo: só a incarnação atual
	}
	n := 0
	err = fsutil.WriteAtomic(path, 0o600, func(w io.Writer) error {
		bw := bufio.NewWriter(w) // erros ficam no bufio e voltam no Flush
		put := func(b ...string) {
			for _, x := range b {
				_, _ = bw.WriteString(x)
			}
		}
		head, _ := json.Marshal(map[string]any{
			"format": "etcd-studio-versions", "formatVersion": 1, "key": disp, "keyBase64": base64.StdEncoding.EncodeToString([]byte(key)),
			"connection": sess.Conn.Name, "environment": sess.Conn.Environment, "exportedAt": time.Now().UTC().Format(time.RFC3339),
		})
		put(string(head[:len(head)-1]), `,"versions":[`)
		var p mvcc.Page
		var size int
		var werr error
		err := mvcc.Walk(ctx, s.store(sess), key, mvcc.WalkOptions{Limit: maxExportVersions, Scans: scans}, &p, func(v mvcc.Version, value []byte) bool {
			ev := exportVersion{Version: v}
			if !v.Deleted {
				ev.SHA256 = sha256Hex(value)
				if utf8.Valid(value) {
					ev.Value = string(value)
				} else {
					ev.ValueBase64 = base64.StdEncoding.EncodeToString(value)
				}
			}
			b, err := json.Marshal(ev)
			if err != nil {
				werr = err
				return false
			}
			if n > 0 {
				put(",")
			}
			put("\n", string(b))
			n++
			size += len(value)
			return size < maxExportBytes
		})
		if err == nil {
			err = werr
		}
		if err != nil {
			return err
		}
		tail, _ := json.Marshal(map[string]any{"revision": p.Revision, "compacted": p.Compacted, "truncated": p.Next > 0, "olderScanned": scans > 0})
		put("\n],", string(tail[1:]), "\n")
		return bw.Flush()
	})
	if err != nil {
		return 0, s.readErr(ctx, sess, key, err)
	}
	return n, nil
}

// Changes lista as alterações sob a pasta prefixID desde a revisão from
// (0 = últimas 1000 revisões), até 500 por página.
func (s *MVCCService) Changes(ctx context.Context, connID, prefixID string, from int64) (mvcc.ChangePage, error) {
	sess, prefix, err := s.target(connID, prefixID)
	if err != nil {
		return mvcc.ChangePage{}, err
	}
	if err := canScan(sess); err != nil {
		return mvcc.ChangePage{}, err
	}
	p, err := mvcc.Changes(ctx, s.store(sess), prefix, from, maxChanges, func(k string) (string, string, bool) {
		disp, bin := explorer.Display(k)
		return disp, explorer.ID(k), bin
	})
	if err != nil {
		return p, s.readErr(ctx, sess, prefix, err)
	}
	return p, nil
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
