package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/audit"
	"etcdstudio/internal/batch"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/fsutil"
	"etcdstudio/internal/transfer"
)

// TransferService exporta, importa e faz backup (backlog 7.x). Importar e
// restaurar passam pelo Change Preview do BatchService: a prévia mostra o que
// será criado, sobrescrito ou pulado, e Apply executa exatamente isso.
type TransferService struct {
	sessions SessionSource
	batch    *BatchService
	audit    AuditRecorder
	version  string
	// configFiles: arquivos do backup de configurações (nome → caminho,
	// calculado na hora: o workspace ativo muda).
	configFiles map[string]func() string
	log         *slog.Logger
	now         func() time.Time
	progress    func(TransferProgress) // pode ser nil
}

// EventTransferProgress informa o andamento de uma exportação.
const EventTransferProgress = "transfer:progress"

// TransferProgress é o andamento de Export (por arquivo de destino).
type TransferProgress struct {
	Path  string `json:"path"`
	Keys  int    `json:"keys"`
	Bytes int64  `json:"bytes"`
}

// progressEvery: intervalo mínimo entre avisos de andamento.
var progressEvery = 200 * time.Millisecond

func NewTransferService(s SessionSource, b *BatchService, a AuditRecorder, appVersion string, configFiles map[string]func() string, progress func(TransferProgress), log *slog.Logger) *TransferService {
	return &TransferService{sessions: s, batch: b, audit: a, version: appVersion, configFiles: configFiles, progress: progress, log: log, now: time.Now}
}

// ExportResult resume um arquivo gravado.
type ExportResult struct {
	Keys   int    `json:"keys"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"` // do arquivo inteiro (para conferir fora do app)
}

// countingWriter conta bytes e calcula o SHA-256 do arquivo gravado.
type countingWriter struct {
	w   io.Writer
	n   int64
	sum interface {
		io.Writer
		Sum([]byte) []byte
	}
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	_, _ = c.sum.Write(p[:n]) // hash.Hash nunca devolve erro
	return n, err
}

// Export grava as chaves e pastas selecionadas em JSON, YAML ou .etcdstudio.
// Lê em páginas numa revisão fixa e grava em fluxo; o arquivo só aparece no
// caminho final se tudo der certo. O andamento vai pelo evento
// transfer:progress; cancelar a chamada (contexto) interrompe entre páginas e
// não deixa arquivo nenhum.
func (s *TransferService) Export(ctx context.Context, connID string, items []batch.Source, format, path string) (ExportResult, error) {
	sess, err := s.sessions.Session(connID)
	if err != nil {
		return ExportResult{}, err
	}
	if len(items) == 0 {
		return ExportResult{}, domain.NewError(domain.CodeInvalidArgument, "nada selecionado")
	}
	var res ExportResult
	var rev int64
	started := s.now()
	prefixes := make([]string, 0, len(items))
	for _, it := range items {
		k, err := explorer.FromID(it.ID)
		if err != nil {
			return res, err
		}
		d, _ := explorer.Display(k)
		prefixes = append(prefixes, d)
	}
	err = fsutil.WriteAtomic(path, 0o600, func(f io.Writer) error {
		cw := &countingWriter{w: f, sum: sha256.New()}
		meta := transfer.StudioMeta{App: s.version, CreatedAt: started.UnixMilli(), Connection: sess.Conn.Name,
			Environment: string(sess.Conn.Environment), Prefixes: prefixes}
		var w transfer.Writer
		// Itens que se sobrepõem (pasta e chave dentro dela) dariam a mesma
		// chave duas vezes; com um item só não há como, e o mapa não cresce.
		var lastProgress time.Time
		var seen map[string]struct{}
		if len(items) > 1 {
			seen = map[string]struct{}{}
		}
		err := collect(ctx, sess.KV, items, func(r int64) { rev = r }, func(e transfer.Entry) error {
			if seen != nil {
				if _, dup := seen[e.Key]; dup {
					return nil
				}
				seen[e.Key] = struct{}{}
			}
			if w == nil { // o cabeçalho leva a revisão da leitura
				meta.Revision = rev
				var err error
				if w, err = transfer.NewWriter(cw, format, meta); err != nil {
					return err
				}
			}
			res.Keys++
			if err := w.Write(e); err != nil {
				return err
			}
			if s.progress != nil && s.now().Sub(lastProgress) >= progressEvery {
				lastProgress = s.now()
				s.progress(TransferProgress{Path: path, Keys: res.Keys, Bytes: cw.n})
			}
			return nil
		})
		if err != nil {
			return err
		}
		if w == nil { // nada encontrado: arquivo vazio, mas válido
			meta.Revision = rev
			if w, err = transfer.NewWriter(cw, format, meta); err != nil {
				return err
			}
		}
		if err := w.Close(); err != nil {
			return err
		}
		res.Bytes, res.SHA256 = cw.n, hex.EncodeToString(cw.sum.Sum(nil))
		return nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return res, domain.NewError(domain.CodeCanceled, "exportação cancelada")
		}
		if domain.CodeOf(err) == domain.CodeInternal {
			return res, wrapExportErr(err, path)
		}
		return res, err
	}
	if s.progress != nil {
		s.progress(TransferProgress{Path: path, Keys: res.Keys, Bytes: res.Bytes})
	}
	s.record(ctx, audit.Operation{ConnID: connID, ConnName: sess.Conn.Name, Environment: string(sess.Conn.Environment), Kind: audit.KindExport,
		Summary: sourcesSummary(items) + " → " + filepath.Base(path), Total: res.Keys, Done: res.Keys, Status: audit.StatusOK, At: started.UnixMilli(),
		DurationMs: s.now().Sub(started).Milliseconds()}, nil)
	return res, nil
}

func wrapExportErr(err error, path string) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return domain.Wrap(domain.CodeInternal, "gravar arquivo", err).WithDetail("file", path)
	}
	return wrapRead(err)
}

// collect lê chaves e valores dos itens (pastas inteiras incluídas) numa
// revisão fixa, em páginas.
func collect(ctx context.Context, r explorer.Reader, items []batch.Source, onRev func(int64), fn func(transfer.Entry) error) error {
	var rev int64
	opts := func(extra ...clientv3.OpOption) []clientv3.OpOption {
		if rev > 0 {
			extra = append(extra, clientv3.WithRev(rev))
		}
		return extra
	}
	emit := func(resp *clientv3.GetResponse) error {
		if rev == 0 {
			rev = resp.Header.Revision
			onRev(rev)
		}
		for _, kv := range resp.Kvs {
			if err := fn(transfer.Entry{Key: string(kv.Key), Value: kv.Value, CreateRevision: kv.CreateRevision,
				ModRevision: kv.ModRevision, Version: kv.Version, Lease: kv.Lease}); err != nil {
				return err
			}
		}
		return nil
	}
	for _, it := range items {
		k, err := explorer.FromID(it.ID)
		if err != nil {
			return err
		}
		if !it.IsDir {
			resp, err := r.Get(ctx, k, opts()...)
			if err != nil {
				return err
			}
			if err := emit(resp); err != nil {
				return err
			}
			continue
		}
		end := clientv3.GetPrefixRangeEnd(k)
		if k == "" {
			k, end = "\x00", "\x00"
		}
		from := k
		for {
			o := opts(clientv3.WithLimit(200))
			if end == "\x00" {
				o = append(o, clientv3.WithFromKey())
			} else {
				o = append(o, clientv3.WithRange(end))
			}
			resp, err := r.Get(ctx, from, o...)
			if err != nil {
				return err
			}
			if err := emit(resp); err != nil {
				return err
			}
			if !resp.More || len(resp.Kvs) == 0 {
				break
			}
			from = string(resp.Kvs[len(resp.Kvs)-1].Key) + "\x00"
		}
	}
	if rev == 0 {
		onRev(0)
	}
	return nil
}

// FileInfo descreve um arquivo de importação/backup (e valida a integridade
// do .etcdstudio).
type FileInfo struct {
	Path      string               `json:"path"`
	Name      string               `json:"name"`
	Kind      string               `json:"kind"`
	Size      int64                `json:"size"`
	Entries   int                  `json:"entries"`
	Valid     bool                 `json:"valid"`
	ErrorCode string               `json:"errorCode,omitempty"`
	Message   string               `json:"message,omitempty"`
	ErrorKey  string               `json:"errorKey,omitempty"` // chave que falhou na integridade
	Meta      *transfer.StudioMeta `json:"meta,omitempty"`
	SHA256    string               `json:"sha256,omitempty"`  // declarado no .etcdstudio
	Mapping   string               `json:"mapping,omitempty"` // JSON/YAML/TOML: "keys" ou "tree" (auto já resolvido)
	// CommonPrefix: pasta comum a todas as chaves completas (origem sugerida
	// para a troca de prefixo).
	CommonPrefix string   `json:"commonPrefix,omitempty"`
	Sample       []string `json:"sample"` // primeiras chaves (exibíveis)
}

// ImportRequest descreve uma importação ou restauração.
type ImportRequest struct {
	Path      string                `json:"path"`
	Kind      string                `json:"kind"` // vazio = detectar
	Parse     transfer.ParseOptions `json:"parse"`
	Overwrite bool                  `json:"overwrite"` // existente com valor diferente: sobrescrever (senão, só novas)
	// RemapFrom/RemapTo: troca de prefixo das chaves completas (restaurar em
	// outro lugar). Chaves fora de RemapFrom ficam como estão.
	RemapFrom string `json:"remapFrom"`
	RemapTo   string `json:"remapTo"`
}

// readImport lê e interpreta o arquivo (o .etcdstudio é validado inteiro).
// imported é um arquivo de importação lido.
type imported struct {
	entries []transfer.Entry
	kind    string
	mapping string // JSON/YAML/TOML: transfer.MapKeys ou MapTree
	studio  *transfer.StudioFile
}

func (s *TransferService) readImport(req ImportRequest) (imported, error) {
	st, err := os.Stat(req.Path)
	if err != nil {
		return imported{}, domain.Wrap(domain.CodeNotFound, "arquivo não encontrado", err).WithDetail("file", req.Path)
	}
	if st.Size() > transfer.MaxFile {
		return imported{}, domain.NewError(domain.CodeValueTooLarge, "arquivo grande demais para importar").WithDetail("file", req.Path)
	}
	data, err := os.ReadFile(req.Path)
	if err != nil {
		return imported{}, domain.Wrap(domain.CodeInternal, "ler arquivo", err).WithDetail("file", req.Path)
	}
	im := imported{kind: req.Kind}
	if im.kind == "" {
		im.kind = transfer.DetectKind(req.Path, data)
	}
	if im.kind == transfer.KindStudio {
		im.studio, err = transfer.ReadStudio(data)
		if err != nil {
			return im, err
		}
		im.entries, im.mapping = im.studio.Entries, transfer.MapKeys
		return im, nil
	}
	im.entries, im.mapping, err = transfer.ParseMapping(im.kind, data, req.Parse)
	return im, err
}

// Inspect lê o arquivo, detecta o formato e valida (integridade do
// .etcdstudio: SHA-256 de cada valor e do arquivo). Não fala com o etcd.
func (s *TransferService) Inspect(ctx context.Context, path string, parse transfer.ParseOptions) (FileInfo, error) {
	info := FileInfo{Path: path, Name: filepath.Base(path), Sample: []string{}}
	if st, err := os.Stat(path); err == nil {
		info.Size = st.Size()
	}
	im, err := s.readImport(ImportRequest{Path: path, Parse: parse})
	info.Kind = im.kind
	if err != nil {
		var de *domain.Error
		if errors.As(err, &de) {
			info.ErrorCode, info.Message, info.ErrorKey = string(de.Code), de.Message, de.Details["key"]
			if de.Code == domain.CodeNotFound {
				return info, err
			}
			return info, nil // arquivo inválido é resultado, não falha da chamada
		}
		return info, err
	}
	info.Valid, info.Entries, info.Mapping = true, len(im.entries), im.mapping
	if im.studio != nil {
		info.Meta, info.SHA256 = &im.studio.Meta, im.studio.SHA256
	}
	if im.mapping == transfer.MapKeys {
		sep := parse.Separator
		if sep == "" {
			sep = "/"
		}
		info.CommonPrefix, _ = explorer.Display(transfer.CommonPrefix(im.entries, sep))
	}
	for _, e := range im.entries[:min(len(im.entries), 20)] {
		d, _ := explorer.Display(e.Key)
		info.Sample = append(info.Sample, d)
	}
	return info, nil
}

// PlanImport monta o Change Preview da importação (ou restauração de um
// .etcdstudio). Arquivo adulterado é recusado aqui, antes de qualquer prévia.
func (s *TransferService) PlanImport(ctx context.Context, connID string, req ImportRequest) (Preview, error) {
	sess, err := s.batch.writable(connID)
	if err != nil {
		return Preview{}, err
	}
	if req.Parse.Separator == "" {
		req.Parse.Separator = string(sep(sess))
	}
	im, err := s.readImport(req)
	if err != nil {
		return Preview{}, err
	}
	kind := im.kind
	puts := make([]batch.Put, len(im.entries))
	for i, e := range im.entries {
		k := e.Key
		if req.RemapFrom != "" && strings.HasPrefix(k, req.RemapFrom) {
			k = req.RemapTo + strings.TrimPrefix(k, req.RemapFrom)
		}
		puts[i] = batch.Put{Key: k, Value: e.Value}
	}
	p, err := batch.PlanPut(ctx, sess.KV, puts, req.Overwrite)
	if err != nil {
		return Preview{}, wrapRead(err)
	}
	p.Kind = audit.KindImport
	if kind == transfer.KindStudio {
		p.Kind = audit.KindRestore
	}
	p.Summary = filepath.Base(req.Path)
	if req.RemapTo != "" {
		p.Summary += " → " + req.RemapTo
	} else if req.Parse.Prefix != "" && kind != transfer.KindStudio {
		p.Summary += " → " + req.Parse.Prefix
	}
	return s.batch.store(ctx, connID, p)
}

// ---- backup das configurações do app ---------------------------------------

const configFormat = "etcd-studio-config"

type configBackup struct {
	Format    string            `json:"format"`
	Version   int               `json:"version"`
	App       string            `json:"app"`
	CreatedAt int64             `json:"createdAt"`
	Files     map[string]string `json:"files"` // nome → conteúdo em base64
	SHA256    string            `json:"sha256"`
}

func configHash(files map[string]string) string {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		h.Write([]byte(n))
		h.Write([]byte{0})
		h.Write([]byte(files[n]))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// files resolve os caminhos do backup no workspace ativo.
func (s *TransferService) files() map[string]string {
	out := make(map[string]string, len(s.configFiles))
	for name, f := range s.configFiles {
		out[name] = f()
	}
	return out
}

// BackupConfig grava as configurações do app (preferências, conexões sem
// segredos, marcações, pesquisas, known_hosts do app) num arquivo com SHA-256.
// Senhas e chaves privadas nunca entram: ficam no chaveiro do sistema.
func (s *TransferService) BackupConfig(ctx context.Context, path string) (int, error) {
	b := configBackup{Format: configFormat, Version: 1, App: s.version, CreatedAt: s.now().UnixMilli(), Files: map[string]string{}}
	for name, p := range s.files() {
		data, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, domain.Wrap(domain.CodeInternal, "ler configuração", err).WithDetail("file", p)
		}
		b.Files[name] = base64.StdEncoding.EncodeToString(data)
	}
	b.SHA256 = configHash(b.Files)
	out, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return 0, err
	}
	if err := fsutil.WriteFileAtomic(path, out, 0o600); err != nil {
		return 0, domain.Wrap(domain.CodeInternal, "gravar backup", err).WithDetail("file", path)
	}
	s.record(ctx, audit.Operation{Kind: audit.KindConfigBackup, Summary: filepath.Base(path), Total: len(b.Files), Done: len(b.Files), Status: audit.StatusOK}, nil)
	return len(b.Files), nil
}

// RestoreConfig valida o backup (formato e SHA-256) e só então substitui os
// arquivos; os atuais ficam ao lado com sufixo .antes-da-restauracao.
func (s *TransferService) RestoreConfig(ctx context.Context, path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, domain.Wrap(domain.CodeNotFound, "ler backup", err).WithDetail("file", path)
	}
	var b configBackup
	if err := json.Unmarshal(data, &b); err != nil || b.Format != configFormat {
		return 0, domain.NewError(domain.CodeInvalidArgument, "não é um backup de configurações do ETCD Studio")
	}
	if b.SHA256 == "" || configHash(b.Files) != b.SHA256 {
		return 0, domain.NewError(domain.CodeIntegrity, "SHA-256 do backup não confere (arquivo alterado ou corrompido)")
	}
	files := s.files()
	decoded := map[string][]byte{}
	for name, enc := range b.Files {
		if _, ok := files[name]; !ok {
			return 0, domain.NewError(domain.CodeInvalidArgument, "backup com arquivo desconhecido").WithDetail("file", name)
		}
		v, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return 0, domain.NewError(domain.CodeIntegrity, "conteúdo inválido no backup").WithDetail("file", name)
		}
		if strings.HasSuffix(name, ".json") && !json.Valid(v) {
			return 0, domain.NewError(domain.CodeIntegrity, "arquivo JSON inválido no backup").WithDetail("file", name)
		}
		decoded[name] = v
	}
	// Cópia dos atuais antes de trocar qualquer um: se a cópia falhar, nada é
	// substituído (restaurar sem poder voltar atrás perderia as configurações).
	for name := range decoded {
		p := files[name]
		cur, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err == nil {
			err = fsutil.WriteFileAtomic(p+".antes-da-restauracao", cur, 0o600)
		}
		if err != nil {
			return 0, domain.Wrap(domain.CodeInternal, "guardar a configuração atual antes de restaurar", err).WithDetail("file", p)
		}
	}
	for name, v := range decoded {
		p := files[name]
		if err := fsutil.WriteFileAtomic(p, v, 0o600); err != nil {
			return 0, domain.Wrap(domain.CodeInternal, "gravar configuração", err).WithDetail("file", p)
		}
	}
	s.record(ctx, audit.Operation{Kind: audit.KindConfigRestore, Summary: filepath.Base(path), Total: len(decoded), Done: len(decoded), Status: audit.StatusOK}, nil)
	return len(decoded), nil
}

func (s *TransferService) record(ctx context.Context, op audit.Operation, items []audit.Item) {
	if s.audit == nil {
		return
	}
	if _, err := s.audit.Record(context.WithoutCancel(ctx), op, items); err != nil {
		s.log.Warn("audit trail", "kind", op.Kind, "err", err)
	}
}
