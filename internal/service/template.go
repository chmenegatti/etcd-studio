package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/audit"
	"etcdstudio/internal/batch"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/store"
	"etcdstudio/internal/tmpl"
)

// TemplateService cadastra templates de configuração e cria as chaves deles
// por um plano de lote (Change Preview, schemas, audit trail) (E16).
type TemplateService struct {
	store    *store.TemplateStore
	sessions SessionSource
	batch    *BatchService
	log      *slog.Logger
	now      func() time.Time
}

func NewTemplateService(st *store.TemplateStore, s SessionSource, b *BatchService, log *slog.Logger) *TemplateService {
	return &TemplateService{store: st, sessions: s, batch: b, log: log, now: time.Now}
}

const maxTemplateDescription = 1000

// templateErr converte um problema do pacote tmpl em invalid_argument com
// reason e parâmetros (o frontend traduz).
func templateErr(err error) error {
	var te *tmpl.Error
	if !errors.As(err, &te) {
		return err
	}
	e := domain.NewError(domain.CodeInvalidArgument, "template inválido: "+te.Error()).WithDetail("reason", te.Reason)
	for k, v := range te.Params {
		e = e.WithDetail(k, v)
	}
	return e
}

// List devolve os templates do workspace.
func (s *TemplateService) List(ctx context.Context) ([]tmpl.Template, error) {
	list, err := s.store.List()
	if err != nil {
		return nil, domain.Wrap(domain.CodeInternal, "ler templates", err)
	}
	return list, nil
}

// Save cria (ID vazio) ou altera um template.
func (s *TemplateService) Save(ctx context.Context, t tmpl.Template) ([]tmpl.Template, error) {
	t.Name, t.Description = strings.TrimSpace(t.Name), strings.TrimSpace(t.Description)
	if len([]rune(t.Description)) > maxTemplateDescription {
		return nil, templateErr(&tmpl.Error{Reason: "template_description_long", Params: map[string]string{"max": strconv.Itoa(maxTemplateDescription)}})
	}
	entries := t.Entries[:0]
	for _, e := range t.Entries {
		if strings.TrimSpace(e.Key) == "" && e.Value == "" {
			continue // linha vazia do formulário
		}
		e.Key = strings.TrimSpace(e.Key)
		entries = append(entries, e)
	}
	t.Entries = entries
	vars := t.Variables[:0]
	for _, v := range t.Variables {
		v.Name, v.Label = strings.TrimSpace(v.Name), strings.TrimSpace(v.Label)
		if v.Name == "" && v.Label == "" && v.Default == "" {
			continue
		}
		vars = append(vars, v)
	}
	t.Variables = vars
	if t.Variables == nil {
		t.Variables = []tmpl.Variable{}
	}
	if err := tmpl.Check(t); err != nil {
		return nil, templateErr(err)
	}
	t.UpdatedAt = s.now().UnixMilli()
	list, err := s.store.Update(func(list []tmpl.Template) ([]tmpl.Template, error) {
		for _, x := range list {
			if x.ID != t.ID && strings.EqualFold(x.Name, t.Name) {
				return nil, templateErr(&tmpl.Error{Reason: "template_name_taken", Params: map[string]string{"name": t.Name}})
			}
		}
		if t.ID != "" {
			for i := range list {
				if list[i].ID == t.ID {
					list[i] = t
					return list, nil
				}
			}
			return nil, domain.NewError(domain.CodeNotFound, "template não encontrado")
		}
		if len(list) >= tmpl.MaxTemplates {
			return nil, templateErr(&tmpl.Error{Reason: "template_many", Params: map[string]string{"max": strconv.Itoa(tmpl.MaxTemplates)}})
		}
		var b [8]byte
		_, _ = rand.Read(b[:])
		t.ID = hex.EncodeToString(b[:])
		return append(list, t), nil
	})
	if err != nil {
		var de *domain.Error
		if errors.As(err, &de) {
			return nil, err
		}
		return nil, domain.Wrap(domain.CodeInternal, "gravar templates", err)
	}
	return list, nil
}

// Delete remove um template.
func (s *TemplateService) Delete(ctx context.Context, id string) ([]tmpl.Template, error) {
	list, err := s.store.Update(func(list []tmpl.Template) ([]tmpl.Template, error) {
		out := list[:0]
		for _, x := range list {
			if x.ID != id {
				out = append(out, x)
			}
		}
		return out, nil
	})
	if err != nil {
		return nil, domain.Wrap(domain.CodeInternal, "gravar templates", err)
	}
	return list, nil
}

// FromPrefixResult é o rascunho de template montado de uma pasta.
type FromPrefixResult struct {
	Template tmpl.Template `json:"template"`
	// Skipped: chaves com valor binário ou nome que não é texto (ficam fora).
	Skipped int `json:"skipped"`
}

// FromPrefix monta um rascunho (não salvo) com as chaves de uma pasta: a
// pasta vira a variável `base` e o resto fica literal (com `{{` escapado),
// para o usuário trocar trechos por variáveis.
func (s *TemplateService) FromPrefix(ctx context.Context, connID, prefixID string) (FromPrefixResult, error) {
	sess, err := s.sessions.Session(connID)
	if err != nil {
		return FromPrefixResult{}, err
	}
	prefix, err := explorer.FromID(prefixID)
	if err != nil || prefix == "" {
		return FromPrefixResult{}, domain.NewError(domain.CodeInvalidArgument, "pasta inválida")
	}
	resp, err := sess.KV.Get(ctx, prefix, clientv3.WithPrefix(), clientv3.WithLimit(tmpl.MaxEntries+1), clientv3.WithSort(clientv3.SortByKey, clientv3.SortAscend))
	if err != nil {
		return FromPrefixResult{}, wrapRead(err)
	}
	if len(resp.Kvs) > tmpl.MaxEntries {
		return FromPrefixResult{}, domain.NewError(domain.CodeTooManyKeys, "pasta com chaves demais para um template").WithDetail("max", strconv.Itoa(tmpl.MaxEntries))
	}
	base, _ := explorer.Display(prefix)
	name := strings.TrimSuffix(base, string(sep(sess)))
	if i := strings.LastIndexByte(name, sep(sess)); i >= 0 {
		name = name[i+1:]
	}
	if name == "" {
		name = base
	}
	out := FromPrefixResult{Template: tmpl.Template{
		Name:      name,
		Variables: []tmpl.Variable{{Name: "base", Label: "Pasta", Default: base, Required: true}},
		Entries:   []tmpl.Entry{},
	}}
	total := 0
	for _, kv := range resp.Kvs {
		k := string(kv.Key)
		if !utf8.ValidString(k) || !utf8.Valid(kv.Value) || len(kv.Value) > tmpl.MaxValueSize {
			out.Skipped++
			continue
		}
		total += len(k) + len(kv.Value)
		if total > tmpl.MaxTotalSize {
			return FromPrefixResult{}, domain.NewError(domain.CodeValueTooLarge, "valores grandes demais para um template").WithDetail("max", strconv.Itoa(tmpl.MaxTotalSize))
		}
		out.Template.Entries = append(out.Template.Entries, tmpl.Entry{Key: "{{base}}" + tmpl.Escape(k[len(prefix):]), Value: tmpl.Escape(string(kv.Value))})
	}
	return out, nil
}

// Render preenche o template (salvo ou rascunho) para a conexão, sem gravar
// nada: a lista de chaves e valores que o plano criaria.
func (s *TemplateService) Render(ctx context.Context, connID string, t tmpl.Template, vars map[string]string) ([]tmpl.Rendered, error) {
	sess, err := s.sessions.Session(connID)
	if err != nil {
		return nil, err
	}
	vals, err := tmpl.Values(t, vars, map[string]string{
		tmpl.BuiltinEnv:        string(sess.Conn.Environment),
		tmpl.BuiltinConnection: sess.Conn.Name,
	})
	if err != nil {
		return nil, templateErr(err)
	}
	out, err := tmpl.Render(t, vals)
	if err != nil {
		return nil, templateErr(err)
	}
	for i, r := range out {
		if err := explorer.ValidateNewKey(r.Key, sep(sess)); err != nil {
			return nil, domain.NewError(domain.CodeInvalidArgument, "chave inválida no template").
				WithDetail("reason", "template_key_invalid").WithDetail("row", strconv.Itoa(i+1)).WithDetail("key", r.Key)
		}
	}
	return out, nil
}

// Plan monta o plano de criar as chaves do template na conexão (Change
// Preview). overwrite: chaves que já existem com outro valor são
// sobrescritas (com a revisão vista), senão puladas.
func (s *TemplateService) Plan(ctx context.Context, connID, templateID string, vars map[string]string, overwrite bool) (Preview, error) {
	list, err := s.store.List()
	if err != nil {
		return Preview{}, domain.Wrap(domain.CodeInternal, "ler templates", err)
	}
	var t *tmpl.Template
	for i := range list {
		if list[i].ID == templateID {
			t = &list[i]
		}
	}
	if t == nil {
		return Preview{}, domain.NewError(domain.CodeNotFound, "template não encontrado")
	}
	rendered, err := s.Render(ctx, connID, *t, vars)
	if err != nil {
		return Preview{}, err
	}
	sess, err := s.sessions.Session(connID)
	if err != nil {
		return Preview{}, err
	}
	puts := make([]batch.Put, len(rendered))
	for i, r := range rendered {
		puts[i] = batch.Put{Key: r.Key, Value: []byte(r.Value)}
	}
	p, err := batch.PlanPut(ctx, sess.KV, puts, overwrite)
	if err != nil {
		return Preview{}, wrapRead(err)
	}
	p.Kind, p.Summary = audit.KindTemplate, t.Name
	return s.batch.store(ctx, connID, p)
}
