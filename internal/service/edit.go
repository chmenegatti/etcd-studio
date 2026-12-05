package service

import (
	"context"
	"errors"
	"log/slog"

	"etcdstudio/internal/audit"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/format"
	"etcdstudio/internal/history"
)

// History é o histórico local de edições (history.Store).
type History interface {
	Enabled() bool
	Record(ctx context.Context, e history.Entry, before, after []byte) error
	List(ctx context.Context, connID, keyID string, limit int) ([]history.Entry, error)
	Values(ctx context.Context, connID string, id int64) (history.Values, error)
}

// EditService escreve chaves (sempre por Txn com comparação, PLAN D7),
// valida/formata valores e consulta o histórico local de edições.
type EditService struct {
	sessions SessionSource
	history  History
	audit    AuditRecorder
	log      *slog.Logger
	// schemaCheck recusa valores fora de um schema em modo bloquear (E15).
	schemaCheck func(sess *etcd.Session, key string, value []byte) error
}

// SetEditSchemaCheck liga a verificação por schema antes de gravar (editor
// e terminal). Função, não método: não vira binding.
func SetEditSchemaCheck(s *EditService, fn func(sess *etcd.Session, key string, value []byte) error) {
	s.schemaCheck = fn
}

func NewEditService(s SessionSource, h History, a AuditRecorder, log *slog.Logger) *EditService {
	return &EditService{sessions: s, history: h, audit: a, log: log}
}

// HistoryList é o histórico de uma chave.
type HistoryList struct {
	Enabled bool            `json:"enabled"` // false: sem chaveiro, nada é gravado
	Entries []history.Entry `json:"entries"`
}

// Validate devolve os erros de sintaxe do texto no formato (vazio = válido).
func (s *EditService) Validate(f format.Format, text string) []format.Issue {
	is := format.Validate(f, text)
	if is == nil {
		return []format.Issue{}
	}
	return is
}

// Pretty formata o texto (o frontend mostra o diff antes de aplicar).
func (s *EditService) Pretty(f format.Format, text string, indent int) (string, error) {
	out, err := format.Pretty(f, text, format.Indent(indent))
	return out, formatErr(err)
}

// Minify compacta JSON.
func (s *EditService) Minify(f format.Format, text string) (string, error) {
	out, err := format.Minify(f, text)
	return out, formatErr(err)
}

// Save grava o texto se a chave ainda estiver na revisão carregada. Em
// conflito devolve OK=false com o valor atual (não é erro). Revisão 0
// recria uma chave excluída (só se continuar inexistente).
func (s *EditService) Save(ctx context.Context, connID, keyID, text string, expectModRevision int64) (explorer.WriteResult, error) {
	sess, key, err := s.target(connID, keyID)
	if err != nil {
		return explorer.WriteResult{}, err
	}
	if s.schemaCheck != nil {
		if err := s.schemaCheck(sess, key, []byte(text)); err != nil {
			return explorer.WriteResult{}, err
		}
	}
	res, err := explorer.Save(ctx, sess.KV, key, text, expectModRevision)
	if err != nil {
		return res, wrapRead(err)
	}
	action := history.ActionSave
	if expectModRevision == 0 {
		action = history.ActionCreate // recriou chave excluída durante a edição
	}
	s.record(ctx, connID, action, expectModRevision, res)
	return res, nil
}

// Create cria uma chave nova (falha se já existir).
func (s *EditService) Create(ctx context.Context, connID, path, text string) (explorer.WriteResult, error) {
	sess, err := s.sessions.Session(connID)
	if err != nil {
		return explorer.WriteResult{}, err
	}
	if err := explorer.ValidateNewKey(path, sep(sess)); err != nil {
		return explorer.WriteResult{}, err
	}
	if s.schemaCheck != nil {
		if err := s.schemaCheck(sess, path, []byte(text)); err != nil {
			return explorer.WriteResult{}, err
		}
	}
	res, err := explorer.Create(ctx, sess.KV, path, text)
	if err != nil {
		return res, wrapRead(err)
	}
	s.record(ctx, connID, history.ActionCreate, 0, res)
	return res, nil
}

// Delete exclui uma chave. expectModRevision > 0: só se ainda estiver nessa
// revisão (o editor manda a carregada); 0: a versão que existir (menu da
// árvore, depois da confirmação).
func (s *EditService) Delete(ctx context.Context, connID, keyID string, expectModRevision int64) (explorer.WriteResult, error) {
	sess, key, err := s.target(connID, keyID)
	if err != nil {
		return explorer.WriteResult{}, err
	}
	res, err := explorer.Delete(ctx, sess.KV, key, expectModRevision)
	if err != nil {
		return res, wrapRead(err)
	}
	s.record(ctx, connID, history.ActionDelete, expectModRevision, res)
	return res, nil
}

// Duplicate copia o valor de uma chave para um caminho novo.
func (s *EditService) Duplicate(ctx context.Context, connID, keyID, dstPath string) (explorer.WriteResult, error) {
	sess, key, err := s.target(connID, keyID)
	if err != nil {
		return explorer.WriteResult{}, err
	}
	if err := explorer.ValidateNewKey(dstPath, sep(sess)); err != nil {
		return explorer.WriteResult{}, err
	}
	var check func([]byte) error
	if s.schemaCheck != nil {
		check = func(v []byte) error { return s.schemaCheck(sess, dstPath, v) }
	}
	res, err := explorer.DuplicateChecked(ctx, sess.KV, key, dstPath, check)
	if err != nil {
		return res, wrapRead(err)
	}
	s.record(ctx, connID, history.ActionDuplicate, 0, res)
	return res, nil
}

// History lista as edições locais de uma chave (mais nova primeiro).
func (s *EditService) History(ctx context.Context, connID, keyID string) (HistoryList, error) {
	out := HistoryList{Enabled: s.history.Enabled(), Entries: []history.Entry{}}
	if !out.Enabled {
		return out, nil
	}
	e, err := s.history.List(ctx, connID, keyID, 0)
	if err != nil {
		return out, domain.Wrap(domain.CodeInternal, "ler histórico local", err)
	}
	out.Entries = e
	return out, nil
}

// HistoryValues decifra os valores antes/depois de uma entrada.
func (s *EditService) HistoryValues(ctx context.Context, connID string, entryID int64) (history.Values, error) {
	v, err := s.history.Values(ctx, connID, entryID)
	switch {
	case errors.Is(err, history.ErrDisabled):
		return v, domain.Wrap(domain.CodeSecretsUnavailable, "histórico local desligado", err)
	case err != nil:
		return v, domain.Wrap(domain.CodeNotFound, "entrada do histórico", err)
	}
	return v, nil
}

func (s *EditService) target(connID, keyID string) (*etcd.Session, string, error) {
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

// record grava a escrita bem-sucedida no histórico local. Falha no
// histórico não desfaz nem falha a escrita (já aconteceu no cluster).
func (s *EditService) record(ctx context.Context, connID, action string, revBefore int64, res explorer.WriteResult) {
	if !res.OK {
		return
	}
	ctx = context.WithoutCancel(ctx)
	e := history.Entry{ConnID: connID, KeyID: res.KeyID, Action: action, RevBefore: revBefore, RevAfter: res.ModRevision}
	if err := s.history.Record(ctx, e, res.Before, res.After); err != nil {
		s.log.Warn("histórico local", "conn", connID, "action", action, "err", err)
	}
	if s.audit == nil {
		return
	}
	key, _ := explorer.FromID(res.KeyID)
	disp, _ := explorer.Display(key)
	op := audit.Operation{ConnID: connID, Kind: action, Summary: disp, Total: 1, Done: 1, Status: audit.StatusOK}
	if sess, err := s.sessions.Session(connID); err == nil {
		op.ConnName, op.Environment = sess.Conn.Name, string(sess.Conn.Environment)
	}
	itemAction := map[string]string{history.ActionSave: "update", history.ActionDelete: "delete", history.ActionRevert: "update"}[action]
	if itemAction == "" || action == history.ActionRevert && revBefore == 0 {
		itemAction = "create"
	}
	if _, err := s.audit.Record(ctx, op, []audit.Item{{Key: disp, Action: itemAction, Status: audit.ItemDone}}); err != nil {
		s.log.Warn("audit trail", "conn", connID, "action", action, "err", err)
	}
}

func formatErr(err error) error {
	var ie *format.InvalidError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ie):
		return domain.Wrap(domain.CodeInvalidFormat, ie.Error(), err)
	case errors.Is(err, format.ErrUnsafe):
		return domain.Wrap(domain.CodeFormatUnsafe, "formatação recusada", err)
	case errors.Is(err, format.ErrTooLarge):
		return domain.Wrap(domain.CodeValueTooLarge, "valor grande demais para formatar", err)
	case errors.Is(err, format.ErrUnsupported):
		return domain.Wrap(domain.CodeInvalidArgument, "formato sem formatação", err)
	}
	return domain.Wrap(domain.CodeInternal, "formatar", err)
}
