# ETCD Studio — Arquitetura

Visão dos componentes, responsabilidades e comunicação frontend ↔ backend. Decisões e justificativas: [PLAN.md](PLAN.md) §2 e [docs/adr/](docs/adr/). Este documento descreve **o que existe no código**; cada etapa o atualiza.

## Visão geral

```
┌──────────────────────────── processo único (binário Go) ────────────────────────────┐
│                                                                                      │
│  WebView (WebKitGTK / WebView2 / WKWebView)          Go                              │
│  ┌──────────────────────────────┐   bindings   ┌──────────────────────────────────┐  │
│  │ React + Zustand              │ ───────────► │ internal/service  (casos de uso) │  │
│  │  components/  features/      │  Call.ByID   │   SettingsService, AppService…   │  │
│  │  stores/      lib/i18n       │ ◄─────────── │        │                         │  │
│  └──────────────────────────────┘  eventos /   │        ▼ interfaces              │  │
│                                    erros JSON  │ internal/settings, config,       │  │
│                                                │ logging, (etcd, secrets… nas     │  │
│                                                │ próximas etapas)                 │  │
│                                                └───────────────┬──────────────────┘  │
└────────────────────────────────────────────────────────────────┼─────────────────────┘
                                                                 │ gRPC (clientv3) — E1+
                                                                 ▼
                                                          clusters etcd
```

- **O frontend nunca fala com o etcd.** Credenciais, certificados e conexões vivem só no Go.
- Um binário só: o frontend compilado (`frontend/dist`) é embutido via `embed`.

## Backend (Go)

| Pacote | Responsabilidade |
|--------|------------------|
| `main.go` | Flags de linha de comando (`--version`, `--help`) e chamada de `run()`. |
| `app.go` | Wiring explícito: caminhos → log → stores → serviços → Wails (janela, instância única, `MarshalError`). |
| `devscript.go` | Harness de verificação: `ETCD_STUDIO_SCRIPT` executa JS na janela, `ETCD_STUDIO_QUIT_AFTER` encerra. |
| `internal/domain` | Tipos compartilhados e o modelo de erro (`Error{Code, Message, Details}`). Não importa nada do projeto. |
| `internal/config` | Diretórios por sistema (`os.UserConfigDir`/`UserCacheDir`); `ETCD_STUDIO_HOME` concentra tudo numa pasta. |
| `internal/logging` | `slog` JSON em arquivo com **redação** de atributos sensíveis (senha, token, chave privada, valor de chave) e rotação simples. |
| `internal/settings` | Preferências em `settings.json`: leitura tolerante (corrompido → `.bak` + padrões), gravação atômica `0600`, normalização. |
| `internal/service` | Serviços expostos ao frontend. Dependem de interfaces declaradas onde são usadas (`SettingsStore`, `FileManager`). |
| `internal/testutil/etcdtest` | etcd real embutido no processo de teste (`embed.StartEtcd`). Só testes importam. |
| `cmd/seed` | Gera chaves de **demonstração** em `/demo/` no etcd de desenvolvimento; recusa clusters com outras chaves. |

Regra de dependência: `service` → interfaces ← implementações (`settings`, futuramente `etcd`, `secrets`, `store`). `domain` é folha.

### Contratos com o frontend

- **Chamadas**: métodos exportados dos serviços viram funções TypeScript geradas em `frontend/bindings` (`make bindings`). Todo método recebe `context.Context`: cancelar a promise no frontend cancela o contexto no Go.
- **Erros**: `domain.MarshalError` serializa qualquer erro como `{code, message, details}`; o Wails entrega em `err.cause`. O frontend traduz `code` (`lib/errors.ts` + i18n) e mostra `message` só como detalhe técnico.
- **Eventos**: registrados com `application.RegisterEvent` (a partir da E1: status de conexão, watch, progresso de operações).

### Arquivos do usuário

| Caminho | Conteúdo |
|---------|----------|
| `<UserConfigDir>/etcd-studio/settings.json` | idioma, tema, animações, layout |
| `<UserConfigDir>/etcd-studio/data/` | bancos locais (histórico, audit trail — próximas etapas) |
| `<UserCacheDir>/etcd-studio/logs/etcd-studio.log` | log JSON redigido (rotaciona acima de 5 MB) |

## Frontend (React)

| Pasta | Responsabilidade |
|-------|------------------|
| `src/components/ui` | Design system da referência visual (`design/DESIGN.md`): `Button` (normal, selected, selected-2, highlight, ghost, danger), `Segmented`, `Switch`, `Card`, `Skeleton`, `Kbd`, `Toaster`. |
| `src/components/layout` | Shell: `TopBar`, `Sidebar`, `Workspace` (abas), `BottomPanel` (atividade), `StatusBar`, `AppShell` (painéis redimensionáveis/recolhíveis com `react-resizable-panels`). |
| `src/features/*` | Telas por área (`welcome`, `settings`; nas próximas etapas `connections`, `explorer`, `editor`…). |
| `src/stores` | Zustand: `settings` (carrega/salva com debounce e proteção contra resposta fora de ordem), `tabs`, `activity` (painel + avisos), `layout` (ações dos painéis). |
| `src/lib/i18n` | Dicionários `pt-BR` (referência) e `en`; o tipo `Record<MessageKey, string>` e um teste garantem que nenhum idioma fica sem chave. |
| `src/lib/theme.ts` | Resolve tema (sistema/escuro/claro) e aplica `data-theme`, `data-motion` e `lang` no `<html>`. |
| `src/index.css` | Tokens de tema como variáveis CSS, expostos ao Tailwind (`bg-surface`, `text-muted`, `border-line`…). Animações respeitam `prefers-reduced-motion` e a preferência do app. |

Erros de renderização ficam isolados por aba (`ErrorBoundary`) e, como erros globais (`window.onerror`, promises rejeitadas), são enviados ao log do backend por `AppService.ReportError`.

## Desenvolvimento e verificação

- `make check` = CI local (vet, golangci-lint, testes com `-race`, typecheck, vitest). `.github/workflows/ci.yml` faz o mesmo em Linux/Windows/macOS quando houver repositório próprio.
- `dev/docker-compose.yml`: etcd de nó único (12379), cluster de 3 (12381–12383), mTLS (12389) e bastion SSH (12222) com etcd privado.
- Capturas e checagens de interface: `ETCD_STUDIO_HOME=<tmp> ETCD_STUDIO_SCRIPT=<js> ETCD_STUDIO_QUIT_AFTER=10 GDK_BACKEND=x11 ./bin/etcd-studio` e `import -window` (o Wayland não aceita cliques do `xdotool`).
