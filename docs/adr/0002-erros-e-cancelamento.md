# 0002 — Modelo de erro e cancelamento

- **Data:** 2026-11-24
- **Status:** aceita

## Contexto

O frontend precisa mostrar erros traduzidos (D14) e distinguir casos (conflito de revisão, não encontrado, cancelado) sem interpretar texto. Operações longas (busca, lote, diff) precisam ser canceláveis.

## Decisão

- Serviços devolvem `*domain.Error{Code, Message, Details}`. `application.Options.MarshalError = domain.MarshalError` serializa qualquer erro como `{code, message, details}`; erros comuns viram `code: "internal"`.
- O frontend lê `err.cause.code` (`lib/errors.ts`) e traduz pela chave `error.<code>`; `message` aparece só como detalhe técnico.
- Todo método de serviço recebe `context.Context`. O Wails cancela esse contexto quando o frontend chama `.cancel()` na promise; o frontend recebe `CancelError`, mapeado para `canceled`.

## Consequências

- Novos códigos entram em `internal/domain/errors.go`, em `lib/errors.ts` e nos dois dicionários (o teste de i18n acusa chave faltando).
- Operações com progresso (E5+) usam eventos para progresso e o mesmo contexto para cancelar.
