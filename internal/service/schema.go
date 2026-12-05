package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"etcdstudio/internal/batch"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/schema"
	"etcdstudio/internal/store"
)

// SchemaService cadastra JSON Schemas, associa a padrões de chave e valida
// valores (E15). A validação também é usada, sem binding, pelo EditService
// (gravar no editor e no terminal) e pelo BatchService (importar,
// restaurar, sincronizar): ver SchemaWriteCheck e SchemaPlanCheck.
type SchemaService struct {
	store    *store.SchemaStore
	path     func() string // schemas.json do workspace ativo
	sessions SessionSource
	reg      *schema.Registry
	log      *slog.Logger
	now      func() time.Time

	mu    sync.Mutex
	stamp string // tamanho+mtime do arquivo da última leitura
}

// Limites do cadastro.
const (
	maxSchemas     = 500
	maxSchemaRules = 50
	maxSchemaName  = 100
)

func NewSchemaService(st *store.SchemaStore, path func() string, s SessionSource, log *slog.Logger) *SchemaService {
	svc := &SchemaService{store: st, path: path, sessions: s, reg: schema.NewRegistry(), log: log, now: time.Now}
	svc.fresh()
	return svc
}

// fresh recarrega os schemas se o arquivo mudou (restauração de backup
// troca o arquivo por fora do serviço; trocar de workspace troca o caminho).
func (s *SchemaService) fresh() {
	st := s.stampOf()
	s.mu.Lock()
	defer s.mu.Unlock()
	if st == s.stamp {
		return
	}
	list, err := s.store.List()
	if err != nil {
		s.log.Warn("schemas: leitura", "err", err)
		return
	}
	s.reg.Set(list)
	s.stamp = st
}

// SchemaView é um schema com o erro de compilação, se houver.
type SchemaView struct {
	schema.Schema
	Error string `json:"error,omitempty"`
}

// List devolve os schemas cadastrados.
func (s *SchemaService) List(ctx context.Context) ([]SchemaView, error) {
	s.fresh()
	list, err := s.store.List()
	if err != nil {
		return nil, domain.Wrap(domain.CodeInternal, "ler schemas", err)
	}
	return s.views(list), nil
}

func (s *SchemaService) views(list []schema.Schema) []SchemaView {
	// os erros vêm da última compilação do registro (recompilar cada um
	// aqui custaria n compilações com n documentos cada)
	errs := s.reg.Errors()
	out := make([]SchemaView, len(list))
	for i, sc := range list {
		out[i] = SchemaView{Schema: sc, Error: errs[sc.ID]}
	}
	return out
}

func invalidSchema(reason string, kv ...string) error {
	e := domain.NewError(domain.CodeInvalidArgument, "schema inválido: "+reason).WithDetail("reason", reason)
	for i := 0; i+1 < len(kv); i += 2 {
		e = e.WithDetail(kv[i], kv[i+1])
	}
	return e
}

var validEnvs = map[string]bool{string(domain.EnvNone): true, string(domain.EnvDev): true, string(domain.EnvHml): true, string(domain.EnvQA): true, string(domain.EnvProd): true}

// normalize confere os campos e o documento do schema.
func (s *SchemaService) normalize(sc *schema.Schema) error {
	sc.Name, sc.Description = strings.TrimSpace(sc.Name), strings.TrimSpace(sc.Description)
	switch {
	case sc.Name == "":
		return invalidSchema("schema_name")
	case len([]rune(sc.Name)) > maxSchemaName:
		return invalidSchema("schema_name_long", "max", strconv.Itoa(maxSchemaName))
	}
	if sc.Mode == "" {
		sc.Mode = schema.ModeWarn
	}
	if sc.Mode != schema.ModeWarn && sc.Mode != schema.ModeBlock {
		return invalidSchema("schema_mode")
	}
	if len(sc.Rules) > maxSchemaRules {
		return invalidSchema("schema_rules_many", "max", strconv.Itoa(maxSchemaRules))
	}
	rules := sc.Rules[:0]
	for _, r := range sc.Rules {
		r.Pattern = strings.TrimSpace(r.Pattern)
		if r.Pattern == "" && len(r.Environments) == 0 && len(r.ConnIDs) == 0 {
			continue // linha vazia do formulário
		}
		if !schema.ValidPattern(r.Pattern) {
			return invalidSchema("schema_pattern", "pattern", r.Pattern)
		}
		for _, e := range r.Environments {
			if !validEnvs[e] {
				return invalidSchema("schema_env", "env", e)
			}
		}
		if r.Environments == nil {
			r.Environments = []string{}
		}
		if r.ConnIDs == nil {
			r.ConnIDs = []string{}
		}
		rules = append(rules, r)
	}
	sc.Rules = rules
	if len(sc.Text) > schema.MaxSchemaSize {
		return invalidSchema("schema_size", "max", strconv.Itoa(schema.MaxSchemaSize))
	}
	if err := s.reg.Check(*sc); err != nil {
		return invalidSchema("schema_compile", "error", err.Error())
	}
	return nil
}

// Save cria (ID vazio) ou altera um schema. O documento precisa compilar;
// `$ref` só alcança os outros schemas cadastrados (pelo $id ou "<id>.json").
func (s *SchemaService) Save(ctx context.Context, sc schema.Schema) ([]SchemaView, error) {
	s.fresh()
	if err := s.normalize(&sc); err != nil {
		return nil, err
	}
	sc.UpdatedAt = s.now().UnixMilli()
	list, err := s.store.Update(func(list []schema.Schema) ([]schema.Schema, error) {
		for _, x := range list {
			if x.ID != sc.ID && strings.EqualFold(x.Name, sc.Name) {
				return nil, invalidSchema("schema_name_taken", "name", sc.Name)
			}
		}
		if sc.ID != "" {
			for i := range list {
				if list[i].ID == sc.ID {
					list[i] = sc
					return list, nil
				}
			}
			return nil, domain.NewError(domain.CodeNotFound, "schema não encontrado")
		}
		if len(list) >= maxSchemas {
			return nil, invalidSchema("schema_many", "max", strconv.Itoa(maxSchemas))
		}
		var b [8]byte
		_, _ = rand.Read(b[:])
		sc.ID = hex.EncodeToString(b[:])
		return append(list, sc), nil
	})
	if err != nil {
		return nil, err
	}
	s.reload(list)
	return s.views(list), nil
}

// Delete remove um schema.
func (s *SchemaService) Delete(ctx context.Context, id string) ([]SchemaView, error) {
	list, err := s.store.Update(func(list []schema.Schema) ([]schema.Schema, error) {
		out := list[:0]
		for _, x := range list {
			if x.ID != id {
				out = append(out, x)
			}
		}
		return out, nil
	})
	if err != nil {
		return nil, domain.Wrap(domain.CodeInternal, "gravar schemas", err)
	}
	s.reload(list)
	return s.views(list), nil
}

func (s *SchemaService) reload(list []schema.Schema) {
	s.reg.Set(list)
	s.mu.Lock()
	s.stamp = s.stampOf()
	s.mu.Unlock()
}

// stampOf identifica o arquivo lido: caminho, tamanho e mtime (ausente
// também é um estado, para trocar de workspace para um sem schemas).
func (s *SchemaService) stampOf() string {
	p := s.path()
	if fi, err := os.Stat(p); err == nil {
		return fmt.Sprint(p, "|", fi.Size(), "|", fi.ModTime().UnixNano())
	}
	return p + "|ausente"
}

// Test valida um valor com um schema ainda não salvo (editor de schemas).
func (s *SchemaService) Test(ctx context.Context, sc schema.Schema, value, format string) (schema.Result, error) {
	s.fresh()
	res, err := s.reg.Test(sc, []byte(value), hintOf(format))
	if err != nil {
		return schema.Result{}, invalidSchema("schema_compile", "error", err.Error())
	}
	return res, nil
}

// Matches devolve os schemas que se aplicam a um caminho (texto), numa
// conexão — para a tela de schemas mostrar o alcance de uma regra.
func (s *SchemaService) Matches(ctx context.Context, connID, key string) ([]schema.Ref, error) {
	s.fresh()
	sess, err := s.sessions.Session(connID)
	if err != nil {
		return nil, err
	}
	out := s.reg.Match(connID, string(sess.Conn.Environment), key, sep(sess))
	if out == nil {
		out = []schema.Ref{}
	}
	return out, nil
}

// Validate valida o texto do editor para a chave (todos os schemas dela).
// format: o formato escolhido no editor (json, yaml; outro = descobrir).
func (s *SchemaService) Validate(ctx context.Context, connID, keyID, format, text string) (schema.Result, error) {
	s.fresh()
	sess, err := s.sessions.Session(connID)
	if err != nil {
		return schema.Result{}, err
	}
	key, err := explorer.FromID(keyID)
	if err != nil {
		return schema.Result{}, domain.Wrap(domain.CodeInvalidArgument, "chave inválida", err)
	}
	return s.reg.Validate(connID, string(sess.Conn.Environment), key, sep(sess), []byte(text), hintOf(format)), nil
}

// ReadFile lê um arquivo de schema escolhido no diálogo (até 1 MB).
func (s *SchemaService) ReadFile(ctx context.Context, path string) (string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", domain.Wrap(domain.CodeNotFound, "ler arquivo", err).WithDetail("file", path)
	}
	if fi.Size() > schema.MaxSchemaSize {
		return "", invalidSchema("schema_size", "max", strconv.Itoa(schema.MaxSchemaSize))
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", domain.Wrap(domain.CodeInternal, "ler arquivo", err).WithDetail("file", path)
	}
	return string(b), nil
}

func hintOf(format string) string {
	switch format {
	case schema.FormatJSON, schema.FormatYAML:
		return format
	}
	return ""
}

// check valida um valor que vai ser gravado (sem dica de formato).
func (s *SchemaService) check(sess *etcd.Session, key string, value []byte) schema.Result {
	s.fresh()
	if s.reg.Empty() {
		return schema.Result{}
	}
	return s.reg.Validate(sess.Conn.ID, string(sess.Conn.Environment), key, sep(sess), value, "")
}

// schemaError: o erro de gravação recusada por schema em modo bloquear.
func schemaError(key string, res schema.Result) error {
	e := domain.NewError(domain.CodeSchemaInvalid, "o valor não passa no schema da chave").WithDetail("key", key).
		WithDetail("issues", strconv.Itoa(len(res.Issues)))
	for _, is := range res.Issues {
		if is.Mode == schema.ModeBlock {
			e = e.WithDetail("schema", is.Schema).WithDetail("pointer", is.Pointer).WithDetail("code", is.Code).WithDetail("message", is.Message)
			for k, v := range is.Params { // o frontend traduz com code + params
				e = e.WithDetail("param."+k, v)
			}
			return e
		}
	}
	for _, r := range res.Schemas {
		if r.Mode == schema.ModeBlock {
			e = e.WithDetail("schema", r.Name)
			break
		}
	}
	return e.WithDetail("message", res.ParseError)
}

// SchemaWriteCheck devolve a verificação usada pelo EditService antes de
// gravar: erro schema_invalid se um schema em modo bloquear recusa o valor.
// Função, não método: não vira binding.
func SchemaWriteCheck(s *SchemaService) func(sess *etcd.Session, key string, value []byte) error {
	return func(sess *etcd.Session, key string, value []byte) error {
		if res := s.check(sess, key, value); res.Blocked {
			return schemaError(key, res)
		}
		return nil
	}
}

// SchemaPlanCheck devolve a verificação dos valores de um lote (importar,
// restaurar, sincronizar, mover/renomear) para o Change Preview.
func SchemaPlanCheck(s *SchemaService) func(sess *etcd.Session) batch.SchemaCheck {
	return func(sess *etcd.Session) batch.SchemaCheck {
		s.fresh() // uma vez por prévia, não por linha
		env, sp := string(sess.Conn.Environment), sep(sess)
		return batch.SchemaCheck{
			Applies: func(key string) bool { return len(s.reg.Match(sess.Conn.ID, env, key, sp)) > 0 },
			Check: func(key string, value []byte) *batch.SchemaMark {
				res := s.reg.Validate(sess.Conn.ID, env, key, sp, value, "")
				if len(res.Issues) == 0 && res.ParseError == "" && !res.Blocked || len(res.Schemas) == 0 {
					return nil
				}
				m := &batch.SchemaMark{Issues: len(res.Issues), Block: res.Blocked, ParseError: res.ParseError}
				for _, r := range res.Schemas {
					m.Schemas = append(m.Schemas, r.Name)
				}
				if len(res.Issues) > 0 {
					f := res.Issues[0]
					m.First = &f
				}
				return m
			},
		}
	}
}
