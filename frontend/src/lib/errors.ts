import type { MessageKey } from "./i18n";

/** Códigos de erro do backend (internal/domain/errors.go). */
export const errorCodes = [
  "internal",
  "invalid_argument",
  "not_found",
  "canceled",
  "read_only",
  "permission_denied",
  "conflict",
  "already_exists",
  "not_editable",
  "value_too_large",
  "invalid_format",
  "format_unsafe",
  "too_many_keys",
  "plan_expired",
  "invalid_move",
  "confirmation_required",
  "compacted",
  "timeout",
  "unsupported",
  "integrity",
  "schema_invalid",
  "update_failed",
  "quorum_risk",
  "learner_not_ready",
  "too_many_learners",
  "conn_dns",
  "conn_refused",
  "conn_tls",
  "conn_auth",
  "conn_timeout",
  "conn_unavailable",
  "conn_cert_file",
  "password_required",
  "secrets_unavailable",
  "not_connected",
  "ssh_auth",
  "ssh_host_unknown",
  "ssh_host_changed",
  "ssh_unreachable",
  "ssh_forward",
  "ssh_key",
  "ssh_agent",
  "ssh_passphrase_required",
] as const;
export type ErrorCode = (typeof errorCodes)[number];

const known: readonly string[] = errorCodes;

/**
 * Extrai o código de um erro vindo de uma chamada ao backend. O Wails põe o
 * JSON de domain.MarshalError em `cause`; cancelamento do lado do frontend
 * chega como CancelError.
 */
export function errorCode(err: unknown): ErrorCode | "unknown" {
  if (err && typeof err === "object") {
    const e = err as { name?: string; cause?: unknown };
    if (e.name === "CancelError") return "canceled";
    const cause = e.cause as { code?: string } | undefined;
    if (cause && typeof cause.code === "string" && known.includes(cause.code)) {
      return cause.code as ErrorCode;
    }
  }
  return "unknown";
}

export function errorKey(err: unknown): MessageKey {
  return `error.${errorCode(err)}` as MessageKey;
}

/** Detalhe técnico (para log/painel), sem traduzir. */
/** Detalhe legível por código (ex.: schema_invalid), registrado pela feature. */
const detailFormatters: Record<string, (d: Record<string, string>) => string> = {};
export function setDetailFormatter(code: string, fn: (d: Record<string, string>) => string) {
  detailFormatters[code] = fn;
}

export function errorDetail(err: unknown): string {
  if (err && typeof err === "object") {
    const c = (err as { cause?: { code?: string; details?: Record<string, string> } }).cause;
    const fmt = c?.code ? detailFormatters[c.code] : undefined;
    if (fmt && c?.details) return fmt(c.details);
    const cause = (err as { cause?: { message?: string } }).cause;
    if (cause?.message) return cause.message;
    if (err instanceof Error) return err.message;
  }
  return String(err);
}

/** Detalhes estruturados do erro do backend (details). */
export function errorDetails(err: unknown): Record<string, string> {
  const cause = (err as { cause?: { details?: Record<string, string> } } | undefined)?.cause;
  return cause?.details ?? {};
}

/** Campo do formulário apontado pelo backend (details.field). */
export function errorField(err: unknown): string | undefined {
  const cause = (err as { cause?: { details?: Record<string, string> } } | undefined)?.cause;
  return cause?.details?.field;
}
