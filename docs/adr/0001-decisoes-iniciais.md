# 0001 — Decisões iniciais

- **Data:** 2026-11-24
- **Status:** aceita

## Contexto

Antes da Etapa 0 foram analisados os requisitos ([SPEC.md](../../SPEC.md)), o backlog ([BACKLOG.md](../../BACKLOG.md)) e a experiência do SessionFlow (mesma stack).

## Decisão

Adotar as decisões D1–D16 da tabela do [PLAN.md](../../PLAN.md) §2. As que mais pesam:

- **Wails v3.1** e **Go**; o frontend só conversa com serviços Go (D1, D3).
- **`go.etcd.io/etcd/client/v3` v3.7** (D2; o plano previa 3.6, a 3.7.4 já era a estável no início do código).
- **Escritas sempre por transação com comparação de revisão** (D7).
- **Segredos no chaveiro do SO** com chave de dados para arquivos cifrados (D8).
- **Interface bilíngue** pt-BR/en (D14), **túnel SSH embutido** (D15), **versão única v0.1.0** (D16).

## Consequências

Cada decisão revista ganha um ADR próprio que referencia esta.
