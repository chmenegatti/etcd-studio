import type { MessageKey } from "./i18n";

/** Códigos de erro do backend (internal/domain/errors.go). */
export type ErrorCode = "internal" | "invalid_argument" | "not_found" | "canceled";

const known: ErrorCode[] = ["internal", "invalid_argument", "not_found", "canceled"];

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
    if (cause && typeof cause.code === "string" && (known as string[]).includes(cause.code)) {
      return cause.code as ErrorCode;
    }
  }
  return "unknown";
}

export function errorKey(err: unknown): MessageKey {
  return `error.${errorCode(err)}` as MessageKey;
}

/** Detalhe técnico (para log/painel), sem traduzir. */
export function errorDetail(err: unknown): string {
  if (err && typeof err === "object") {
    const cause = (err as { cause?: { message?: string } }).cause;
    if (cause?.message) return cause.message;
    if (err instanceof Error) return err.message;
  }
  return String(err);
}
