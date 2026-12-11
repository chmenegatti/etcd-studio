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
| `main.go` | Flags de linha de comando (`--version`, `--help`); com `ETCD_STUDIO_WAIT_PID` (reinício depois de atualizar), espera o processo antigo sair (`waitpid_unix.go`/`waitpid_windows.go`, até 60 s) antes de `run()`; no Linux, sonda o sandbox do WebKitGTK antes de abrir a janela (`sandbox_linux.go`: userns bloqueado pelo AppArmor vira mensagem com o comando para liberar). Erro de inicialização vira caixa de diálogo no Windows (`fatal_windows.go`) e no Linux (`fatal_linux.go`: zenity, kdialog ou notify-send). |
| `app.go` | Wiring explícito: caminhos → log → stores → serviços → Wails (janela, instância única, `MarshalError`). |
| `devscript.go` | Harness de verificação: `ETCD_STUDIO_SCRIPT` executa JS na janela, `ETCD_STUDIO_QUIT_AFTER` encerra. |
| `tray.go` | Ícone na bandeja (preferência aplicada na hora): abrir, número de rotinas agendadas e sair; com ele ligado, fechar a janela principal só a esconde. |
| `internal/domain` | Tipos compartilhados e o modelo de erro (`Error{Code, Message, Details}`). Não importa nada do projeto. |
| `internal/config` | Diretórios por sistema (`os.UserConfigDir`/`UserCacheDir`); `ETCD_STUDIO_HOME` concentra tudo numa pasta; `portable.txt` ao lado do executável usa `<pasta do exe>/data` (Windows portable). |
| `internal/logging` | `slog` JSON em arquivo com **redação** de atributos sensíveis (senha, token, chave privada, valor de chave, e `args`/`result` que o Wails loga em nível Debug) e rotação simples. |
| `internal/settings` | Preferências em `settings.json`: leitura tolerante (corrompido → `.bak` + padrões), gravação atômica `0600`, normalização. |
| `internal/fsutil` | Gravação atômica (temporário + rename) usada por todos os stores. |
| `internal/store` | `connections.json` (perfis **sem segredos**, grupos, ordem) e exportação/importação de perfis (`etcd-studio/profiles`, sem senha nem chave). |
| `internal/secrets` | Cofre: senhas no chaveiro do SO (`go-keyring`); chave privada importada cifrada com AES-256-GCM em `data/keys/<id>.key.enc`, chave de dados de 32 bytes no chaveiro. Sem chaveiro: senhas só na memória da sessão, nada sensível em disco. |
| `internal/etcd` | Infraestrutura do etcd: `ClientConfig` (TLS ≥1.2 com validação sempre ligada, mTLS, auth, keepalive, discador trocável para o túnel SSH), sondagem paralela de transporte por endpoint (diagnóstico preciso: DNS, recusa, TLS, timeout), `Inspect` (status, membros, líder, auth), `ReadOnly` (recusa escritas no backend), `Manager` (várias sessões simultâneas, monitor de saúde a cada 5 s, eventos de estado). |
| `internal/sshtunnel` | Túnel SSH: cliente SSH por sessão (bastion + saltos ProxyJump), canal `direct-tcpip` por conexão gRPC (sem porta local), autenticação por senha/keyboard-interactive, chave (OpenSSH/PKCS, com passphrase) ou ssh-agent (socket Unix ou pipe do OpenSSH no Windows). `HostKeys`: lê `~/.ssh/known_hosts` (nunca escreve) e grava as confirmações em `known_hosts` próprio; host desconhecido → `ssh_host_unknown` com impressão digital (a chave fica pendente por 10 min e só ela pode ser confirmada); chave trocada → `ssh_host_changed` (bloqueia). Abertura da conexão fora do mutex e cancelável. Keepalive, detecção de queda e reconexão com backoff (1–30 s). Leitor do subconjunto útil do `~/.ssh/config`. |
| `internal/explorer` | Navegação e escrita. `ListChildren`: filhos imediatos de um prefixo por skip-scan (lotes `KeysOnly` ordenados; ao achar uma pasta, a próxima leitura salta para `rangeEnd(pasta)` — custo ∝ filhos, não ∝ subárvore), paginado por cursor que fixa a revisão. `GetKey`: metadados, formato, valor até 2 MiB (acima, truncado e não editável), hex para binário, TTL do lease. `Save`/`Create`/`Delete`/`Duplicate`: sempre `Txn` com comparação de revisão (ADR 0006); conflito devolve o valor atual. `ResolvePath`: chave/pasta/ambos com leituras de no máximo 1 chave. Chaves trafegam como **ID** (base64url dos bytes) — nomes não-UTF-8 não se corrompem no JSON. |
| `internal/format` | Detecção de formato (JSON, YAML só se mapa/lista, TOML, XML, texto, binário, protobuf do Kubernetes); valores > 1 MB não passam pelos parsers. Validação com linha/coluna, formatação (indentação 2/4/tab) e minificação de JSON; a saída formatada precisa ser válida e, em YAML/TOML, significar o mesmo, senão é recusada. |
| `internal/batch` | Operações em lote: `PlanDelete`/`PlanMove` montam o Change Preview (chaves explícitas com a revisão vista; pastas expandidas numa revisão fixa; destino existente pula ou sobrescreve) e `Apply` executa em grupos por `Txn` com comparação, refazendo chave a chave o grupo que falhar; relatório por chave (concluída/falhou/pulada). ADR 0007. |
| `internal/transfer` | Arquivos de exportação/importação: JSON/YAML (mapa chave → valor; binário em base64), `.etcdstudio` (metadados, revisões, SHA-256 por valor e do arquivo; validação recusa adulteração), `.env`/`.properties`/`.toml`/JSON e YAML aninhados → chaves. Escrita em fluxo; não fala com o etcd. ADR 0009. |
| `internal/search` | Busca por nome, caminho ou conteúdo (contém, exata, começa com, regex RE2; com ou sem maiúsculas), num escopo e numa revisão fixa, com teto de varredura e de resultados; "começa com" no caminho vira leitura por intervalo; cancelável a qualquer momento. ADR 0008. |
| `internal/envdiff` | Environment Diff: `Source` ordenada por chave relativa (etcd em páginas numa revisão fixa, ou entradas de arquivo), `Run` faz o merge de N lados guardando só SHA-256 e metadados, regras de campos ignorados (JSON Pointer com `*`/`**`, por pasta) e diff estrutural de JSON/YAML. Não fala com o Wails. ADR 0011. |
| `internal/mvcc` | Histórico guardado pelo etcd (só leitura): linha do tempo da chave por `Get` com `WithRev` (de `mod_revision` em `mod_revision` até a criação), incarnações anteriores por varredura de `Watch` com fim detectado por `RequestProgress` (só quando pedida), `CompactRevision` por busca binária, alterações de uma pasta a partir de uma revisão. ADR 0013. |
| `internal/admin` | Lógica pura da administração do cluster: quorum (votantes, tolerância, quantos podem cair agora), impacto de remover/adicionar membro, leitura do `/health`, fragmentação e recomendação de desfragmentação, parser do formato texto do Prometheus e destaques. As chamadas ao etcd (status por endpoint ou URL de membro, membros, alarmes, compactação, desfragmentação, HTTP pelo transporte da sessão) ficam em `internal/etcd/admin.go`, com escrita recusada em somente leitura. ADR 0014. |
| `internal/monitor` | Monitoramento: contadores Prometheus → taxas (gRPC do KV por método, fallback MVCC), regras de endpoint lento e de alertas, pareamento de quedas, e o `Store` em `monitor.db` (amostra por endpoint por coleta, eventos de transição, séries agrupadas no SQLite, retenção). O coletor fica em `service/monitor.go`. ADR 0015. |
| `internal/etcdctl` | Terminal: leitura da linha como no shell (aspas simples/duplas, `\`, sem expansão), especificação do subconjunto do `etcdctl` (comandos, argumentos, flags, recusados e de contexto), `Parse` com motivo e parâmetros em cada erro, `Analyze` do cursor para o autocomplete (posição em UTF-16), `Redact` do valor do `put` para o histórico e a saída formatada (chaves, tabela, JSON como o `etcdctl`, texto; binário em hex, tetos por valor e total). Não fala com o etcd. ADR 0016. |
| `internal/schema` | Validação por JSON Schema: glob de chave (`*`, `**`, `?`), registro compilado com `santhosh-tekuri/jsonschema/v6` (sem rede; `$ref` entre schemas cadastrados), regras por ambiente/conexão, validação de JSON ou YAML com problemas por código, JSON Pointer e posição (linha/coluna UTF-16). |
| `internal/workspace` | Workspaces: lista em `workspaces.json`, diretório ativo (o padrão é o próprio diretório de configuração; os outros em `workspaces/<id hex>/`), `File(name)` devolve o caminho resolvido a cada operação; criar, renomear, ativar e remover com nome único e tetos. |
| `internal/tmpl` | Templates: `{{nome}}`, `{{nome|json}}`, `\{{` literal, embutidas `env` e `connection`; `Check` (declaração, formato, tetos), `Values` (informado → padrão → embutido, obrigatórias e regex), `Render` (chave vazia ou repetida recusada) e `Escape`. |
| `internal/automation` | Rotinas: tipos (`export`, `compare`, `sync`, `backup`), agendamento (`manual`, `interval`, `daily`, `weekly`, hora local), `Check` com motivos `auto_*`, `Next`, nome de arquivo com data e `Prune` (manter N arquivos da rotina). |
| `internal/deps` | Grafo de dependências: `Build` com relações por caminho citado, host com nome de pasta e declaradas; ignora a própria chave e pastas acima, IPs e hosts genéricos; tetos de valor, referências, arestas e nós (corte pelos mais ligados). |
| `internal/update` | Atualizações: `Detect` (AppImage, portable, DEB, RPM, DMG, Flatpak, dev), nome do pacote da release, `Compare` semver, cliente da API de releases do GitHub (teto de tamanho, User-Agent genérico), download conferido pelo `SHA256SUMS`, `Install` que troca o executável com `.old` e desfaz se falhar (AppImage, portable) ou instala o DEB/RPM pelo gerenciador de pacotes via `pkexec` (`Target.Installer`, escolhido no `Detect`). |
| `internal/audit` | Audit Trail em SQLite: operação (conexão, ambiente, tipo, resultado) e itens por chave; sem valores; sobrevive à exclusão da conexão. |
| `internal/sqlitedb` | Abertura comum dos bancos locais (WAL, busy_timeout, caminho escapado, `0600`). |
| `internal/history` | Histórico local de edições em SQLite (`modernc.org/sqlite`): ação, revisões e valores antes/depois cifrados com a chave de dados do chaveiro; desligado sem chaveiro; 100 entradas por chave. |
| `internal/discovery` | Lista contêineres etcd pela API do Docker/Podman no socket Unix (só leitura) e sugere endpoints pelas portas publicadas. |
| `internal/service` | Serviços expostos ao frontend. Dependem de interfaces declaradas onde são usadas (`SettingsStore`, `FileManager`). |
| `internal/testutil/etcdtest` | etcd real embutido no processo de teste (`embed.StartEtcd`). Só testes importam. |
| `cmd/mkzip` | Zip determinístico (ordem e datas fixas) do Windows portable. `scripts/dist.sh` gera todos os pacotes (`make dist`, workflow `release.yml`). |
| `build/appicon.svg` | Fonte única dos ícones (a marca do `Logo` da barra superior, nas cores do Studio Dark). `scripts/icons.sh` gera `appicon.png` (bandeja), os PNG do Linux, o `.ico` e os `.icns` (grade da Apple). Sem `Assets.car`: o macOS usa o `icons.icns`. |
| `site/` | Site do projeto no GitHub Pages (HTML, CSS e JS sem build; workflow `pages.yml`). `site/themes.js` sai dos temas do app (`make site-themes`); downloads e versão vêm da API de releases no navegador. `make site` serve local. |
| `cmd/seed` | Gera chaves de **demonstração** em `/demo/` no etcd de desenvolvimento; recusa clusters com outras chaves. |
| `cmd/devetcd` | etcd embutido para desenvolvimento sem Docker (`-port`, `-auth`). |
| `cmd/devssh` | Bastion SSH local para desenvolvimento (só encaminha TCP; senha e/ou chave pública). |
| `internal/testutil/sshtest` | Servidor SSH mínimo (senha, chave, `direct-tcpip`, queda simulada) usado por testes e pelo `devssh`. |

Regra de dependência: `service` → interfaces ← implementações (`settings`, futuramente `etcd`, `secrets`, `store`). `domain` é folha.

### Contratos com o frontend

- **Chamadas**: métodos exportados dos serviços viram funções TypeScript geradas em `frontend/bindings` (`make bindings`). Todo método recebe `context.Context`: cancelar a promise no frontend cancela o contexto no Go.
- **Erros**: `domain.MarshalError` serializa qualquer erro como `{code, message, details}`; o Wails entrega em `err.cause`. O frontend traduz `code` (`lib/errors.ts` + i18n) e mostra `message` só como detalhe técnico.
- **Erros (detalhe)**: no Wails v3 o `MarshalError` global não vale para serviços; cada serviço é registrado com `NewServiceWithOptions(svc, serviceOpts)` — chamada direta, com o tipo concreto, para o gerador de bindings enxergar.
- **Eventos**: registrados com `application.RegisterEvent`. `connection:status` leva `etcd.StatusEvent{id, state, info, errorCode}` a cada mudança e a cada checagem de saúde.

### Conexões (E1)

```
Connect(id) ─► credenciais (cofre / senha digitada) ─► sondagem TCP+TLS de todos os endpoints em paralelo
           ─► clientv3.New ─► Inspect (Status nos alcançáveis, Get p/ validar auth, MemberList)
           ─► Session{Client, KV (ReadOnly se marcado)} ─► monitor (5 s) ─► eventos connection:status
```

- Sem senha disponível e com usuário configurado: erro `password_required` → o frontend pede a senha (opção de guardar no chaveiro).
- Somente leitura é aplicado no `KV` da sessão: `Put`, `Delete` e `Txn` com escrita devolvem `read_only` antes de chegar ao etcd. O `*clientv3.Client` da sessão **não é exportado**: capacidades novas entram como métodos de `Session` (hoje `Watch`), para que nenhum serviço contorne o guarda.
- O cliente da sessão não herda o `ctx` da chamada: o Wails cancela esse contexto quando o método retorna, e o clientv3 usa `Config.Context` para token, autosync e o pacote `concurrency`. O `ctx` da chamada vale só para sondagem e `Inspect` (cancelamento do usuário).
- **Explorador (E3)**: `KeysService` (ListChildren, GetKey, ResolvePath, KeyPrefs, ToggleBookmark, SetAutoRefresh). A atualização automática usa **um watch por sessão** sobre o keyspace inteiro (a árvore sempre mostra a raiz; qualquer prefixo observado cobriria os descendentes). Eventos agrupados a cada 250 ms em `keys:changed {connId, keys, overflow}`; acima de 500 chaves por janela, `overflow` e o frontend recarrega o que tem aberto. Compactação no meio do watch: reabre do mais antigo disponível.
- **Editor e escrita (E4)**: `EditService` (Validate, Pretty, Minify, Save, Create, Delete, Duplicate, History, HistoryValues). Escritas só por `Txn` com comparação; somente leitura recusa no `KV`; cada escrita bem-sucedida vai para o histórico local. Conflito ao salvar não é erro: `WriteResult{ok:false, conflict:{deleted, current}}`.
- **Lote e audit (E5)**: `BatchService` (PlanDelete, PlanMove, PlanRename, Apply, Discard): a prévia fica no backend por ID (15 min, uso único); `Apply` emite `batch:progress {planId, done, total}` e grava o audit trail. `AuditService` (List, Items) alimenta a aba Operações. Edições individuais também vão para o audit.
- **Importação, exportação e backup (E7)**: `TransferService` (Export, Inspect, PlanImport, BackupConfig, RestoreConfig). Exportar lê em páginas numa revisão fixa e grava em fluxo. Importar e restaurar montam o plano com `batch.PlanPut` e entregam ao `BatchService` (mesmo Change Preview e `Apply`).
- **Produtividade (E8)**: `SessionService` (Get, Save) guarda `session.json` (abas, conexões abertas, pastas expandidas; normalizado no Go). `WindowService` (Detach, Reattach, Detached) abre abas em janelas nativas próprias; eventos `window:reattach`, `window:detached-closed` e `window:open-tab` (pedido da janela destacada). `SettingsService.Save` emite `settings:changed` para as outras janelas. Temas, aparência e atalhos ficam em `settings.json` (validados em `internal/settings`). ADR 0010.
- **Environment Diff (E9)**: `EnvDiffService` (Start, Cancel, Rows, Values, CompareKeys, Export, IgnoreRules, SaveIgnoreRules). A comparação roda em goroutine e avisa pelo evento `envdiff:update` (no máximo a cada 200 ms). O frontend pagina as linhas e só recebe valores ao abrir uma linha. As 4 últimas comparações ficam na memória e as regras em `diff-ignores.json`. ADR 0011.
- **Sincronização (E10)**: `EnvDiffService.PlanSync` transforma linhas da comparação em `batch.PlanSync` (revisões da comparação; o que mudou desde então sai pulado) e guarda a prévia no `BatchService`. `BatchService.Apply` aplica com conflito por revisão, histórico local e audit trail (`sync`, na conexão de destino). O diálogo de Change Preview exige o nome do destino digitado (`confirmName`). ADR 0012.
- **Busca (E6)**: `SearchService` (Start, Cancel, Export, Saved, SaveFavorite, RemoveSaved, ClearHistory). `Start` devolve o ID e roda uma varredura por conexão; resultados parciais e o fim de cada conexão chegam por `search:update`. Histórico e favoritos em `searches.json`.
- **Terminal (E14)**: `TerminalService` (Spec, Complete, Run, StopWatch, History, ClearHistory, Favorites, SaveFavorite, DeleteFavorite). Nunca shell: a linha passa por `internal/etcdctl` e cada comando chama o caminho do app — `put` pelo `EditService` (revisão conferida; em PROD, chave digitada), `del` devolve as fontes para o Change Preview, administração pelo `AdminService` (confirmação digitada, impacto no quorum, audit trail). Endpoints, credenciais e TLS vêm da conexão da aba; as flags deles são recusadas. `watch` emite `terminal:watch` em lotes (150 ms, teto de 10 000 eventos) até parar, cair a sessão ou fechar o app.
- **Schemas (E15)**: `SchemaService` (List, Save, Delete, Test, Matches, Validate, ReadFile) sobre `schemas.json`. `EditService` (Save/Create/Duplicate) e o plano dos lotes (`batch.Annotate`) recebem a checagem do registro: modo bloquear dá `schema_invalid` na escrita e vira pular (`schema_invalid`) na importação, restauração, sincronização, mover e renomear (a prévia lê o valor da origem quando o destino tem schema); avisos marcam a linha do Change Preview.
- **Workspaces, templates e documentação (E16)**: `WorkspaceService` (List, Create, Update, Switch, Delete, MoveConnection). Os stores de workspace recebem `wsMgr.File(nome)`; `Switch` recusa com `confirmation_required` (`unsaved`) se há editor sujo, depois fecha janelas destacadas, watches e sessões, troca o ativo, reconfigura o monitor e emite `workspace:changed` (o frontend recarrega). Excluir conexão ou workspace só limpa chaveiro, histórico e monitor de IDs que não aparecem em outro workspace (`ConnectionElsewhere`). `TemplateService` (List, Save, Delete, FromPrefix, Render, Plan): `Plan` renderiza e monta `batch.PlanPut` do tipo `template`, anotado pelos schemas e guardado no `BatchService` para o Change Preview. `KeyDocsService` (Get, Save, AddComment, DeleteComment, List) sobre `keydocs.json`, por conexão e ID da chave; nada vai ao etcd.
- **Automações e dependências (E17)**: `AutomationService` (List, Save, Delete, Runs, Run, Cancel, PlanSync, Applied, Dismiss) sobre `automations.json` e `automation-runs.json` do workspace (`store.ListFile`). Executa pelos serviços existentes (`TransferService`, `EnvDiffService` com diff em segundo plano fora das vagas da interface, `BatchService`); sync termina `pending` e só aplica direto com "sem confirmação" em destino não-PROD gravável. Agendador (`StartAutomations`/`StopAutomations`, tick de 15 s) por workspace, parado na troca e na saída; evento `automation:run`. `DependencyService.Graph` lê a pasta (até 20 mil chaves), junta os `links` da documentação e chama `deps.Build`. `KeyDoc` ganhou `links` ("Depende de"). `AppService.RevealFile` abre a pasta de um arquivo gerado.
- **Túnel SSH (E2)**: com `ssh.enabled`, o `Manager` cria um `sshtunnel.Tunnel` e usa `Tunnel.Dial` como discador do gRPC e da sondagem — o resto do fluxo é o mesmo. Erros da fase SSH (`ssh_*`) chegam intactos ao frontend; os da fase etcd continuam `conn_*`. O `StatusEvent` traz `tunnel` (estado, bastion, nº de reconexões).
- Fluxos interativos no frontend: `password_required` (com `details.kind` = `etcd` ou `ssh`), `ssh_passphrase_required` e `ssh_host_unknown` abrem o diálogo certo e refazem a conexão levando os segredos já digitados. Segredo só é guardado depois de conectar.
- Superfície de bindings: todo método exportado de serviço vira função do frontend; `internal/service/bindings_test.go` fixa a lista (configuração interna é função de pacote, ex. `ConfigureSSH`).
- Monitor: `Inspect` a cada 5 s; sondagem TCP+TLS só para endpoints que falharam na última leitura (sem handshake TLS periódico nos saudáveis).
- Editar uma conexão fecha a sessão aberta (a configuração antiga deixa de valer).

### Arquivos do usuário

| Caminho | Conteúdo |
|---------|----------|
| `<UserConfigDir>/etcd-studio/settings.json` | idioma, tema, aparência, atalhos personalizados, layout, bandeja, verificação de atualizações |
| `<UserConfigDir>/etcd-studio/session.json` | abas, conexões abertas e pastas expandidas da última sessão (sem valores) |
| `<UserConfigDir>/etcd-studio/connections.json` | perfis de conexão e grupos — nunca senhas nem chaves |
| `<UserConfigDir>/etcd-studio/data/keys/<id>.key.enc` | chaves privadas importadas, cifradas (AES-256-GCM) |
| `<UserConfigDir>/etcd-studio/keyprefs.json` | favoritos e chaves fixadas por conexão (nada vai para o etcd) |
| `<UserConfigDir>/etcd-studio/searches.json` | histórico (30) e favoritos de pesquisa (só o texto e as opções) |
| `<UserConfigDir>/etcd-studio/terminal.json` | terminal: histórico (1000, valor do `put` omitido) e favoritos (200, a linha como foi digitada) |
| `<UserConfigDir>/etcd-studio/schemas.json` | JSON Schemas cadastrados com regras e modo (entra no backup de configuração; relido se o arquivo mudar) |
| `<UserConfigDir>/etcd-studio/workspaces.json` | lista de workspaces e o ativo; os arquivos `settings`, `session`, `connections`, `keyprefs`, `searches`, `terminal`, `diff-ignores`, `schemas`, `templates`, `keydocs`, `automations` e `automation-runs` são do workspace (o padrão na raiz, os outros em `workspaces/<id>/`) |
| `<UserConfigDir>/etcd-studio/templates.json` | templates de configuração com variáveis e entradas (entra no backup de configuração) |
| `<UserConfigDir>/etcd-studio/keydocs.json` | documentação local das chaves por conexão: descrição, dono, tags, comentários (entra no backup; nunca no etcd) |
| `<UserConfigDir>/etcd-studio/automations.json` | rotinas (tipo, conexões, pastas, formato, pasta de saída, agendamento; entra no backup de configuração) |
| `<UserConfigDir>/etcd-studio/automation-runs.json` | últimas 50 execuções por rotina (status, contadores, arquivo gerado, erro) |
| `<UserConfigDir>/etcd-studio/known_hosts` | chaves de host SSH confirmadas no app (o `~/.ssh/known_hosts` só é lido) |
| `<UserConfigDir>/etcd-studio/data/keys/<id>.ssh-key.enc` | chave SSH importada, cifrada |
| chaveiro do sistema, serviço `etcd-studio` | `conn/<id>/password`, `conn/<id>/ssh-password`, `conn/<id>/ssh-passphrase` e `data-key` |
| `<UserConfigDir>/etcd-studio/data/history.db` | histórico local de edições (valores cifrados; só com chaveiro) |
| `<UserConfigDir>/etcd-studio/data/audit.db` | audit trail: operações de escrita e resultado por chave (sem valores) |
| `<UserConfigDir>/etcd-studio/data/monitor.db` | monitoramento: séries por endpoint e eventos (só métricas; retenção configurável) |
| `<UserConfigDir>/etcd-studio/data/updates/<tag>/` | pacote baixado pela atualização (apagado depois de instalar, ao abrir se a versão já não é nova e ao baixar outra) e `last-check` (hora da última verificação) |
| `<UserCacheDir>/etcd-studio/logs/etcd-studio.log` | log JSON redigido (rotaciona acima de 5 MB) |

## Frontend (React)

| Pasta | Responsabilidade |
|-------|------------------|
| `src/components/ui` | Design system da referência visual (`design/DESIGN.md`): `Button` (normal, selected, selected-2, highlight, ghost, danger), `Segmented`, `Switch`, `Card`, `Skeleton`, `Kbd`, `Toaster`. |
| `src/components/layout` | Shell: `TopBar`, `Sidebar`, `Workspace` (abas), `BottomPanel` (atividade), `StatusBar`, `AppShell` (painéis redimensionáveis/recolhíveis com `react-resizable-panels`). |
| `src/features/explorer` | Árvore da barra lateral (virtualizada com `@tanstack/react-virtual`, teclado, seleção múltipla, favoritos, campo `Ctrl+L` que filtra as chaves pelo caminho enquanto se digita (`TreeFind.tsx`, `SearchService.Find`: até 200 resultados, fora do histórico) e abre um caminho exato no Enter), vista de diretório (tabela virtualizada com voltar/avançar/subir e filtro). `rows.ts` (montagem das linhas, ordenação, junção de páginas) e `lib/keys.ts` (IDs em bytes, ancestrais, breadcrumb) são puros e testados. |
| `src/features/editor` | Aba de chave: CodeMirror 6 (JSON/YAML/XML/TOML/texto, realce pelos tokens do tema, numeração, dobra, buscar/substituir, desfazer/refazer, Ctrl+S, Ctrl+Shift+F), formato automático ou manual, validação com atraso pelo backend, bruto × formatado, diff antes de salvar/formatar (`@codemirror/merge`), conflito em três vias, histórico local, criar chave. Abas de chave ficam montadas para não perder edição. Modo "Visual" (`editor/visual`): árvore virtualizada sobre um AST com posições (`jsonast.ts`), cada edição vira troca mínima aplicada no CodeMirror; selo de schema com os problemas e diagnósticos. |
| `src/features/history` | Histórico do etcd (MVCC): painel "Linha do tempo" na aba da chave (páginas, exclusões e incarnações, aviso de compactação, marcar duas versões), diálogo de comparação de revisões (texto ou estrutural) com restauração e nome digitado em PROD, diálogo de alterações recentes de uma pasta. Painel aberto por aba em `stores/timeline`. |
| `src/features/admin` | Aba "Administração" (tipo `cluster`): Status (endpoint status/health, quorum, alarmes com desarme), Membros (adicionar com impacto e configuração para subir, trocar URLs, promover, remover com o nome do membro), Manutenção (compactação, desfragmentação), Métricas (destaques e lista filtrável). |
| `src/features/monitor` | Aba "Monitoramento" (tipo `monitor`): alertas, números do momento, tabela de endpoints (latência, mediana, lento, disponibilidade, taxas), faixa de disponibilidade, gráficos de linha em SVG próprio (`LineChart`, régua e tooltip), quedas, eventos e métricas Prometheus. Alertas por conexão em `stores/monitor` (selo da barra lateral, aviso na transição). |
| `src/features/terminal` | Aba "Terminal" (tipo `terminal`, não destacável): linha com prompt da conexão, autocomplete (comandos, flags, valores, chaves da pasta, membros, leases) com o uso do comando, ↑/↓ da sessão, saída formatada por tipo (chaves com metadados, tabela, JSON, texto, avisos), watch ao vivo com Parar, confirmação digitada e Change Preview, painel de favoritos e histórico, copiar comando/saída, "Abrir no terminal" na árvore e nas conexões, `Ctrl+`` `. |
| `src/features/schemas` | Aba "Schemas" (tipo `schemas`, não destacável): lista, formulário com regras (padrão, ambientes, conexões), documento, importar arquivo, painel de teste com chave lida; textos traduzidos dos problemas e do erro `schema_invalid`. |
| `src/features/workspaces` | Seletor de workspace no topo (nome só com mais de um), diálogo de gerenciar (criar, renomear, trocar, excluir com nome digitado), mover conexão, troca com `flushSession` e recarga em `workspace:changed`. |
| `src/features/templates` | Aba "Templates" (tipo `templates`): lista, formulário com variáveis e entradas, criar da pasta; diálogo "Aplicar template" com valores, prévia renderizada e Change Preview. |
| `src/features/keydocs` | Documentação local: painel no editor da chave, diálogo para pastas, marcador na árvore e aba "Documentação" da conexão (tipo `docs`) com busca por texto, dono e tag. |
| `src/features/automations` | Aba "Automações" (tipo `automations`, não destacável): lista com próxima execução e status, formulário por tipo, agendamento, histórico com "Mostrar arquivo", "Revisar e aplicar" (Change Preview com nome digitado) e notificações das execuções agendadas. |
| `src/features/deps` | Aba "Dependências" (tipo `deps`, por conexão): pasta, filtro por relação, busca, grafo SVG (`lib/forcelayout`: forças por componente conexo, componentes empacotados em prateleiras, pan/zoom, destaque de vizinhos), lista com evidência e painel do nó com "usa"/"usada por". |
| `src/features/updates` | Seção "Atualizações" das Preferências: ligar a verificação, verificar agora, baixar com progresso, instalar e reiniciar (grava a sessão; pergunta com edição não salva, `install.ts`) ou mostrar o pacote; `VersionButton`: a versão no rodapé abre um painel que verifica na hora e atualiza com um clique; aviso de versão nova (`stores/updates.ts`). |
| `src/features/batch` | Change Preview e relatório (diálogo único, listas virtualizadas, opções que refazem a prévia, digitação do nome em PROD, progresso e interrupção) e ações de lote (seleção da árvore → itens, excluir, mover, renomear). Arrastar e soltar fica na árvore. |
| `src/features/transfer` | Exportar (menus da árvore: JSON, YAML, backup .etcdstudio), diálogo de importação/restauração (inspeção e validação de integridade, estrutura, pasta de destino, troca de prefixo, estratégia) e backup das configurações (Configurações). |
| `src/features/search` | Aba de busca: formulário (campo, comparação, maiúsculas, pasta, conexões com filtro por ambiente, limites), favoritos e recentes, resultados agrupados por conexão (virtualizados, com destaque), navegação ↑↓/Enter/F3 e exportação JSON/CSV. |
| `src/features/operations` | Aba "Operações" do painel inferior: audit trail com busca, filtro por conexão e resultado por chave. |
| `src/features/*` | Telas por área: `welcome` (ações e recentes), `settings`, `connections` (lista com grupos/favoritas/filtro, editor com teste cancelável e descoberta de contêineres, seletor por ambiente, visão geral do cluster, senha, confirmação com digitação para PROD). |
| `src/features/commands` | Registro de comandos, Command Palette (itens dos menus de contexto + contribuições das telas) e atalhos efetivos. |
| `src/features/session`, `src/features/windows` | Gravar/reabrir a sessão; destacar aba em janela própria (`DetachedApp`). |
| `src/lib/themes.ts` | Os 15 temas (paletas) e os pares de contraste AA exigidos (`npm run contrast`). |
| `src/stores` | Zustand: `settings` (carrega/salva com debounce e proteção contra resposta fora de ordem), `tabs` (abas por conexão), `activity` (painel + avisos), `layout`, `connections` (perfis + estado das sessões via evento), `dialogs`, `editors` (não salvo por aba), `explorer` (árvore, pastas virtuais), `batch` (prévia → aplicar → relatório), `operations` (aba do painel e recarga do audit). |
| `src/lib/i18n` | Dicionários `pt-BR` (referência) e `en`; o tipo `Record<MessageKey, string>` e um teste garantem que nenhum idioma fica sem chave. |
| `src/lib/theme.ts` | Resolve tema (sistema/escuro/claro) e aplica `data-theme`, `data-motion` e `lang` no `<html>`. |
| `src/index.css` | Tokens de tema como variáveis CSS, expostos ao Tailwind (`bg-surface`, `text-muted`, `border-line`…). Animações respeitam `prefers-reduced-motion` e a preferência do app. |

Erros de renderização ficam isolados por aba (`ErrorBoundary`) e, como erros globais (`window.onerror`, promises rejeitadas), são enviados ao log do backend por `AppService.ReportError`.

## Desenvolvimento e verificação

- `make check` = CI local (vet, golangci-lint, testes com `-race`, typecheck, vitest). `.github/workflows/ci.yml` faz o mesmo em Linux/Windows/macOS quando houver repositório próprio.
- `dev/docker-compose.yml`: etcd de nó único (12379), cluster de 3 (12381–12383), mTLS (12389) e bastion SSH (12222) com etcd privado. Sem Docker: `go run ./cmd/devetcd` e `go run ./cmd/devssh`.
- `ETCD_STUDIO_KEYRING=memory` usa um chaveiro em memória (verificação sem tocar no chaveiro real).
- Capturas e checagens de interface: `ETCD_STUDIO_HOME=<tmp> ETCD_STUDIO_SCRIPT=<js> ETCD_STUDIO_QUIT_AFTER=10 GDK_BACKEND=x11 ./bin/etcd-studio` e `import -window` (o Wayland não aceita cliques do `xdotool`).
