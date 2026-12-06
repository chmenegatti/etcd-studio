// Package domain reúne os tipos compartilhados entre os serviços e o
// frontend. Não importa nenhum outro pacote do projeto.
package domain

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Code identifica a categoria de um erro. O frontend traduz o código para o
// idioma escolhido; a mensagem em Message é só detalhe técnico.
type Code string

const (
	CodeInternal         Code = "internal"
	CodeInvalidArgument  Code = "invalid_argument"
	CodeNotFound         Code = "not_found"
	CodeCanceled         Code = "canceled"
	CodeReadOnly         Code = "read_only"
	CodePermissionDenied Code = "permission_denied"

	// Edição e escrita (E4).
	CodeConflict      Code = "conflict"       // a chave mudou desde que foi carregada
	CodeAlreadyExists Code = "already_exists" // criar/duplicar sobre chave existente
	CodeNotEditable   Code = "not_editable"   // valor binário/Kubernetes
	CodeValueTooLarge Code = "value_too_large"
	CodeInvalidFormat Code = "invalid_format" // texto inválido no formato escolhido
	CodeFormatUnsafe  Code = "format_unsafe"  // formatar mudaria o significado

	// Lote (E5).
	CodeTooManyKeys Code = "too_many_keys" // a operação passaria do teto de chaves
	CodePlanExpired Code = "plan_expired"  // prévia expirou ou já foi aplicada
	CodeInvalidMove Code = "invalid_move"  // mover pasta para dentro dela mesma etc.
	// CodeConfirmation: a operação exige digitar o nome da conexão de destino
	// (sincronizar; qualquer lote em PROD) e o texto não confere.
	CodeConfirmation Code = "confirmation_required"

	// CodeCompacted: a revisão de uma leitura paginada foi compactada no
	// meio (prévia, busca, listagem): refazer a operação resolve.
	CodeCompacted Code = "compacted"

	// CodeTimeout: uma varredura longa (histórico MVCC) passou do teto.
	CodeTimeout Code = "timeout"

	// CodeUnsupported: o servidor não suporta a operação com segurança
	// (ex.: varrer o histórico num etcd antigo).
	CodeUnsupported Code = "unsupported"

	// Administração do cluster (E12).
	// CodeQuorumRisk: a mudança de membros deixaria o cluster sem quorum
	// (recusada pelo app antes, ou pelo próprio etcd).
	CodeQuorumRisk Code = "quorum_risk"
	// CodeLearnerNotReady: promover um learner que ainda não alcançou o líder.
	CodeLearnerNotReady Code = "learner_not_ready"
	// CodeTooManyLearners: o cluster já tem o máximo de learners.
	CodeTooManyLearners Code = "too_many_learners"

	// CodeIntegrity: arquivo de backup/exportação não confere com os
	// próprios checksums (adulterado, truncado ou corrompido).
	CodeIntegrity Code = "integrity"

	// CodeSchemaInvalid: o valor não passa num JSON Schema associado à chave
	// em modo "bloquear" (E15). details: schema, issues, pointer, code.
	CodeSchemaInvalid Code = "schema_invalid"

	// CodeUpdate: verificar, baixar ou conferir a atualização falhou (rede,
	// API do GitHub, SHA256).
	CodeUpdate Code = "update_failed"

	// Conexão: o teste de conexão e o connect usam estes códigos para o
	// diagnóstico legível no frontend.
	CodeConnDNS            Code = "conn_dns"
	CodeConnRefused        Code = "conn_refused"
	CodeConnTLS            Code = "conn_tls"
	CodeConnAuth           Code = "conn_auth"
	CodeConnTimeout        Code = "conn_timeout"
	CodeConnUnavailable    Code = "conn_unavailable"
	CodeConnCertFile       Code = "conn_cert_file"
	CodePasswordRequired   Code = "password_required"
	CodeSecretsUnavailable Code = "secrets_unavailable"
	CodeNotConnected       Code = "not_connected"

	// Túnel SSH: fase SSH do diagnóstico (antes de falar com o etcd).
	CodeSSHAuth               Code = "ssh_auth"
	CodeSSHHostUnknown        Code = "ssh_host_unknown"
	CodeSSHHostChanged        Code = "ssh_host_changed"
	CodeSSHUnreachable        Code = "ssh_unreachable"
	CodeSSHForward            Code = "ssh_forward"
	CodeSSHKey                Code = "ssh_key"
	CodeSSHAgent              Code = "ssh_agent"
	CodeSSHPassphraseRequired Code = "ssh_passphrase_required"
)

// Error é o erro devolvido pelos serviços ao frontend.
type Error struct {
	Code    Code              `json:"code"`
	Message string            `json:"message"`
	Details map[string]string `json:"details,omitempty"`
	cause   error
}

func (e *Error) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error { return e.cause }

// NewError cria um erro com código e mensagem técnica.
func NewError(code Code, message string) *Error {
	return &Error{Code: code, Message: message}
}

// WithDetail devolve o erro com um detalhe extra (ex.: endpoint, arquivo).
func (e *Error) WithDetail(k, v string) *Error {
	if e.Details == nil {
		e.Details = map[string]string{}
	}
	e.Details[k] = v
	return e
}

// Wrap anexa um código a um erro existente.
func Wrap(code Code, message string, cause error) *Error {
	return &Error{Code: code, Message: message, cause: cause}
}

// CodeOf devolve o código de err, ou CodeInternal se não houver.
func CodeOf(err error) Code {
	var de *Error
	if errors.As(err, &de) {
		return de.Code
	}
	return CodeInternal
}

// MarshalError serializa qualquer erro no formato que o frontend espera
// ({code, message, details}). Usado em application.Options.MarshalError.
func MarshalError(err error) []byte {
	var de *Error
	if !errors.As(err, &de) {
		de = &Error{Code: CodeInternal, Message: err.Error()}
	}
	out := struct {
		Code    Code              `json:"code"`
		Message string            `json:"message"`
		Details map[string]string `json:"details,omitempty"`
	}{de.Code, de.Error(), de.Details}
	b, jerr := json.Marshal(out)
	if jerr != nil {
		return nil
	}
	return b
}
