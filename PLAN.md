# ETCD Studio — Plano

Análise técnica, decisões, riscos e etapas de implementação. Requisitos originais em [SPEC.md](SPEC.md); **funcionalidades a entregar em [BACKLOG.md](BACKLOG.md)** (parâmetro do projeto); visual em [design/DESIGN.md](design/DESIGN.md).

## 1. Leitura dos requisitos

O núcleo do produto é **navegar e editar chaves com segurança**. Tudo o mais (temas, console, admin) gira em torno disso. Três características do etcd moldam a arquitetura:

1. **Não há diretórios.** O keyspace é plano e ordenado por bytes. "Pastas" são uma visão derivada dos prefixos, e listar "filhos imediatos" não é uma operação nativa.
2. **Não há busca por conteúdo.** Só existem `Get` por chave, por intervalo (`range`) e por prefixo. Buscar dentro dos valores exige varrer intervalos.
3. **MVCC e transações são o que garante integridade.** Todo par chave/valor tem `create_revision`, `mod_revision`, `version` e `lease`; `Txn` com comparações dá concorrência otimista sem travas. Revisões antigas existem até a compactação.

Limites padrão do servidor que afetam o desenho: requisição de até **1,5 MiB** (`--max-request-bytes`), **128 operações por transação** (`--max-txn-ops`) e banco de até 2 GiB (`--quota-backend-bytes`), todos configuráveis no cluster, então o app lê/infere esses valores em vez de fixá-los.

## 2. Decisões de arquitetura

| # | Decisão | Por quê |
|---|---------|---------|
| D1 | **Wails v3** (v3.1.x), não v2 | Já validado em produção no SessionFlow (mesmo autor, mesma máquina, pipeline de release pronto). v3 traz services com bindings tipados, eventos, várias janelas e menus de contexto nativos. Misturar APIs v2/v3 é proibido. |
| D2 | **Cliente oficial `go.etcd.io/etcd/client/v3`** (v3.7), só API v3 | API v2 foi removida no etcd 3.6; suportá-la custaria muito e serve a quase ninguém. |
| D3 | **Todo acesso ao etcd no backend Go**; o frontend só chama services | Exigência da spec e da segurança: credenciais e certificados nunca passam para o WebView. |
| D4 | **CodeMirror 6**, não Monaco | Monaco pesa ~5 MB+ e workers; CM6 é modular (~300–500 KB com JSON/YAML/XML/TOML), carrega rápido no WebKitGTK e tem busca, numeração e lint embutidos. |
| D5 | **Detecção, validação, formatação e minificação em Go** (`internal/format`) | Uma fonte da verdade testável em Go (`encoding/json`, `yaml.v3` por nó para preservar comentários, `pelletier/go-toml/v2`, tokenizer de `encoding/xml`). O frontend só destaca sintaxe. |
| D6 | **Árvore por "skip-scan" de prefixos** (ver §3) | Lista filhos imediatos sem baixar todas as chaves de uma subárvore. |
| D7 | **Escritas sempre por `Txn` com comparação** | Criar: `If create_revision == 0`. Salvar: `If mod_revision == carregado`. Mover: `If mod_revision(origem) == X && create_revision(destino) == 0 Then Put destino, Delete origem`. Nunca sobrescreve em silêncio. |
| D8 | **Segredos no chaveiro do SO** (`zalando/go-keyring`) + chave de dados | Senhas vão direto ao chaveiro. Arquivos maiores (chave privada importada, histórico local) são cifrados com AES-GCM usando uma chave de dados de 32 bytes guardada no chaveiro (o Credential Manager do Windows limita ~2,5 KB por item). Sem chaveiro disponível: nada sensível é salvo, a senha é pedida a cada sessão. |
| D9 | **Configuração em JSON; histórico local em SQLite** (`modernc.org/sqlite`, sem cgo) | `connections.json`, `settings.json`, `layout.json` em `os.UserConfigDir()/etcd-studio`. SQLite só para o histórico local de edições e pesquisas (já usado no SessionFlow). |
| D10 | **Estado com Zustand; listas com `@tanstack/react-virtual`; painéis com `react-resizable-panels`** (o Resizable do shadcn) | Leves e já cobrem o necessário. TanStack Table só onde houver tabela de verdade (membros, resultados de busca, prévia de importação). |
| D11 | **Temas como tokens CSS** (variáveis em `:root[data-theme]`), tema do CodeMirror gerado dos mesmos tokens | Um tema novo é um arquivo de tokens; nada de CSS duplicado. |
| D12 | **Logs `slog` em JSON com redação** (`ReplaceAttr` remove `password`, `token`, chave privada, valores) | Credenciais e valores de chave nunca em log. O painel de operações na UI recebe eventos, não o log bruto. |
| D13 | **Testes de integração com etcd embutido** (`go.etcd.io/etcd/server/v3/embed`) | Sobe um etcd real dentro do `go test`, com TLS e auth, sem Docker. Só dependência de teste. Docker Compose (nó único, cluster de 3, TLS) fica para testes manuais. |
| D14 | **Interface bilíngue (pt-BR e inglês), troca em Configurações sem reiniciar** | Dicionário por idioma desde a Etapa 0; padrão segue o idioma do sistema. Erros do backend vão como códigos e são traduzidos no frontend, nunca texto fixo em Go. Teste falha se faltar chave em algum idioma. |
| D15 | **Túnel SSH embutido** (`golang.org/x/crypto/ssh`), sem porta local | O gRPC do cliente etcd disca pela conexão SSH (`grpc.WithContextDialer` → `ssh.Client.Dial`). Nenhuma porta aberta na máquina; o TLS do etcd continua validando o nome real do servidor. Detalhes em §3.5. |
| D16 | **Desenvolvimento dentro de `ideias/etcd-studio`**; versão única **v0.1.0** com todas as etapas | Sem releases intermediários: empacotamento é a última etapa, mas o CI compila desde a Etapa 0. |

### Melhorias propostas em relação à spec (com justificativa)

- **Vários endpoints por conexão** em vez de só endereço + porta: clusters reais têm 3–5 membros e o cliente faz failover entre eles. Endereço + porta vira o caso de um endpoint. Protocolo HTTP/HTTPS é derivado do TLS.
- **Watch das chaves abertas e prefixos expandidos**: o editor avisa "alterado fora do app" antes de você salvar e a árvore se atualiza sozinha. Complementa o D7 (que já bloqueia a sobrescrita) com aviso antecipado.
- **Mover chave honesto e mais seguro do que a spec pede**: para uma chave, cópia + exclusão vão na mesma transação (ou as duas acontecem, ou nenhuma). A UI chama de "Mover (copiar e excluir)" e explica que **mover um prefixo inteiro não é atômico**: vai em lotes de até `max-txn-ops / 2` chaves, com relatório por chave. A opção de preservar o lease é explícita.
- **"Criar prefixo" é um nó virtual** na árvore até a primeira chave ser criada nele (etcd não guarda pastas vazias). Opcionalmente cria uma chave marcadora, desligado por padrão.
- **Detecção de valores do Kubernetes** (prefixo `k8s\0` em protobuf): mostra aviso e visualização hexadecimal só leitura, em vez de parecer lixo binário.
- **Túnel SSH** (decidido depois da spec): clusters remotos quase nunca ficam expostos; o acesso costuma passar por um bastion.
- **Descoberta de containers** (backlog 1.5): lista containers etcd pela API do Docker/Podman (socket local) para preencher o endpoint; a conexão em si continua sendo por endpoint acessível.
- **Para avaliar depois da v0.1.0**: gestão de leases, usuários e roles do etcd.

## 3. Pontos técnicos críticos

### 3.1 Árvore de prefixos sob demanda (skip-scan)

Para listar os filhos imediatos de `P` com separador `/`:

1. `Get(P, rangeEnd(P), KeysOnly, Limit=N)` (as chaves vêm ordenadas).
2. Para cada chave, pega o segmento depois de `P` até o próximo `/`. Sem `/`: é uma folha. Com `/`: é a pasta `P+seg/`.
3. Ao achar uma pasta, **pula a subárvore inteira**: a próxima leitura começa em `rangeEnd(P+seg+"/")` (incrementa o último byte; `/` vira `0`).
4. Para quando terminar o intervalo de `P` ou quando chegar ao tamanho da página da UI (gera "carregar mais").

Custo proporcional ao número de **filhos**, não ao tamanho da subárvore. Contagem de chaves por pasta é opcional e preguiçosa (`CountOnly`). O separador é configurável por conexão. Casos de borda com teste: chaves com e sem `/` inicial na mesma raiz, `//` (segmento vazio), chave igual a um prefixo (`a` e `a/b` juntos), bytes não UTF-8 no nome.

### 3.2 Busca

| Tipo | Como | Nativo? |
|------|------|---------|
| Prefixo | `Get` com prefixo, paginado | sim |
| Intervalo | `Get(from, to)` | sim |
| Nome parcial, padrão (glob/regex), case-insensitive | varre só as chaves (`KeysOnly`) do escopo, filtra em Go | varredura barata |
| Conteúdo | varre chave + valor do escopo em páginas, filtra em Go | varredura |

Toda varredura roda no backend, com escopo (prefixo), teto de chaves varridas e de resultados (configuráveis), cancelamento por `context` e resultados enviados por eventos conforme chegam. O frontend nunca recebe o banco.

### 3.3 Revisões (MVCC)

- Versões anteriores de uma chave: `Get(key, WithRev(mod_revision - 1))` repetido até `create_revision` (e, se a chave foi excluída e recriada, continua na encarnação anterior). Para histórico de um prefixo: `Watch(prefix, WithRev(r))` reexecuta os eventos desde `r`.
- Ao bater na compactação (`ErrCompacted`), a UI mostra "histórico anterior à revisão X foi compactado", nunca erro genérico.
- Restaurar = `Put` do valor antigo com `If mod_revision == atual`.

### 3.4 Conflitos ao salvar

Salvar compara `mod_revision`. Se outra pessoa alterou, a transação cai no `Else`, devolve o valor atual, e a UI abre um diff em três vias (original carregado, seu texto, valor atual no servidor) com: sobrescrever (nova comparação com a revisão atual), recarregar ou copiar seu texto.

### 3.5 Túnel SSH

- Configuração por conexão: host, porta, usuário; autenticação por chave privada (passphrase no chaveiro), senha (no chaveiro) ou **ssh-agent**; cadeia de saltos (ProxyJump), opcional.
- Importar host de `~/.ssh/config` (alias, usuário, porta, `IdentityFile`, `ProxyJump`) para não redigitar.
- **Verificação de host obrigatória**: lê `~/.ssh/known_hosts`; host desconhecido mostra a impressão digital e pede confirmação (TOFU), gravando num `known_hosts` próprio do app; chave diferente da conhecida bloqueia a conexão. Nunca `InsecureIgnoreHostKey`.
- Keepalive SSH e reconexão: se o SSH cair, o status mostra "túnel caído", reabre com backoff e o cliente etcd volta sozinho.
- Testar conexão diagnostica em duas fases: SSH (DNS, auth, host key) e depois etcd através do túnel.
- Testes: servidor SSH em processo (`x/crypto/ssh` como servidor) encaminhando para o etcd embutido.

### 3.6 Environment Diff e sincronização

- Comparação no backend, por prefixo, em páginas paralelas nos dois (ou N) clusters, ordenadas por chave (merge de listas ordenadas, memória constante).
- Primeiro compara só `chave + hash do valor` (SHA-256 calculado no backend); valores só vão ao frontend quando o usuário abre uma diferença.
- Diff estrutural de JSON com campos ignorados (JSON Pointer/glob); YAML convertido para a mesma árvore.
- O resultado guarda a `mod_revision` de cada lado; a sincronização usa essas revisões nas comparações da transação, então qualquer mudança feita depois do diff vira conflito em vez de sobrescrita.
- Prefixo de origem e destino podem diferir (ex.: `/app/dev/` × `/app/hml/`), com mapeamento de caminho.

## 4. Riscos

| Risco | Impacto | Mitigação |
|-------|---------|-----------|
| Chaveiro ausente no Linux (sem Secret Service, ex.: servidor/WSL/i3 puro) | não salvar credenciais | Detectar na inicialização; pedir senha por sessão; nunca cair para texto puro. |
| Limite de tamanho do Credential Manager do Windows | chave privada não cabe | D8: chave de dados no chaveiro, arquivo cifrado em disco. |
| Valores grandes atravessando o IPC JSON do Wails (já visto no Zeno: lento no WebKitGTK) | travamento | Valor acima de um limite (padrão 256 KB) abre como prévia; edição completa sob confirmação; binário vai como base64 só quando pedido. |
| Prefixos com centenas de milhares de filhos diretos | árvore lenta | Paginação do skip-scan + virtualização; filtro dentro da pasta. Meta medida em teste (§6). |
| Busca por conteúdo em banco grande sobrecarrega o cluster | impacto em produção | Escopo obrigatório, tetos, pausa entre páginas (rate limit) e aviso antes de varrer além de N chaves. |
| Compactação/defrag executados por engano em produção | indisponibilidade | Área administrativa separada; confirmação digitando o nome da conexão; marcação "produção" por conexão muda a cor da barra de status e exige confirmação extra. |
| Operações em lote parcialmente aplicadas | dados inconsistentes | Lotes em transações; relatório por chave; nada de "sucesso" quando houve falha. |
| Túnel SSH: host key trocada, agent ausente no Windows, chaves em formatos antigos | falha de conexão ou risco de MITM | Verificação estrita com mensagem clara; agent via pipe do OpenSSH no Windows e socket no Linux/macOS; testes com chaves ed25519, RSA e ECDSA, com e sem passphrase. |
| Sincronização errada em PROD | incidente | Somente leitura padrão em PROD, confirmação digitada, Change Preview obrigatório, conflito por revisão, audit trail. |
| Assinatura de binários exige certificados pagos (Apple Developer ID ~US$ 99/ano + notarização; certificado de code signing no Windows) | sem assinatura, alertas do SmartScreen/Gatekeeper | v0.1.0 sai com ad-hoc no macOS e sem assinatura no Windows se o certificado não existir; pipeline já pronto para receber as credenciais como secrets. Decidir antes da E18. |
| Verificação de atualizações contradiz "offline" | chamada externa não desejada | Desligada por padrão, opt-in explícito, só consulta releases; nunca envia dados. |
| Backups/automações agendados só rodam com o app aberto | expectativa frustrada | Deixar claro na UI; opção de bandeja; agendador do SO fica para depois. |
| Métricas Prometheus nem sempre acessíveis (porta separada, firewall) | dashboard incompleto | Endpoint de métricas configurável por conexão (pode passar pelo túnel); sem métricas, mostrar só o medido pelo app e dizer isso. |
| Remover membro derruba quorum | cluster indisponível | Calcular quorum antes, bloquear se a remoção deixar o cluster sem maioria, confirmação digitada. |
| Escopo grande para uma única versão | v0.1.0 demora | Etapas fecham funcionando e marcadas no backlog; ensaios de release ao longo do caminho; reavaliar corte se necessário. |
| Wails v3 recente (menos material que v2) | travas pontuais | Experiência do SessionFlow; travar versão; atualizar só com teste. |
| WebKitGTK difere de WebView2/WKWebView (fontes, blur, selects nativos) | visual inconsistente | Componentes próprios (sem `<select>` nativo); transparência só onde suportada; capturas nas três plataformas no CI de release. |
| Formatação que perde informação (TOML e XML não preservam todos os comentários/espaços) | dado alterado sem querer | Formatar sempre gera um diff para confirmar antes de salvar; visualização nunca reescreve o valor. |
| Histórico local guarda valores que podem ser segredos | vazamento em disco | Cifrado com a chave de dados (D8), limite por chave/total, pode ser desligado, limpar por conexão. |

## 5. Estrutura de diretórios (alvo)

```
etcd-studio/
├── main.go                    # bootstrap Wails, registro dos services
├── internal/
│   ├── domain/                # tipos e erros: Connection, KeyNode, KeyValue, Revision, OpResult, códigos de erro
│   ├── etcd/                  # infraestrutura: fábrica de clientes, TLS, KV, cluster, maintenance, watch
│   ├── sshtunnel/             # dialer SSH, known_hosts, agent, ProxyJump, ~/.ssh/config
│   ├── secrets/               # chaveiro + chave de dados + cifra AES-GCM
│   ├── store/                 # config JSON, histórico local (SQLite)
│   ├── format/                # detectar, validar, formatar, minificar, diff estrutural, JSON Schema
│   ├── diff/                  # motor do Environment Diff (merge ordenado, hash, campos ignorados)
│   ├── transfer/              # import/export, formato .etcdstudio, backup e integridade
│   ├── monitor/               # coleta de saúde/latência, parser Prometheus, séries locais
│   ├── automation/            # rotinas e agendador
│   ├── audit/                 # audit trail / histórico de operações
│   ├── service/               # casos de uso expostos ao frontend (um service por área)
│   │   ├── connections.go  explorer.go  keys.go  search.go
│   │   ├── history.go  transfer.go  diff.go  sync.go  cluster.go  monitor.go
│   │   ├── console.go  automation.go  workspace.go  settings.go
│   └── testutil/              # etcd embutido, geradores de chaves
├── frontend/
│   └── src/
│       ├── app/               # shell, rotas, layout, atalhos
│       ├── features/          # connections, explorer, editor, search, history, transfer, cluster, console, settings
│       ├── components/ui/     # shadcn
│       ├── lib/               # bindings gerados, i18n, temas, formatadores de bytes/datas
│       └── stores/            # Zustand
├── packaging/                 # nfpm, AppImage, NSIS, DMG, ícones (base: SessionFlow)
├── dev/                       # docker-compose (nó único, cluster 3 nós, TLS) + gerador de chaves de demonstração
├── docs/adr/                  # decisões arquiteturais numeradas
├── PLAN.md  ARCHITECTURE.md  README.md  CHANGELOG.md  VERSION
└── .github/workflows/         # ci.yml, release.yml
```

Regra de dependência: `service` depende de interfaces (`KV`, `Cluster`, `Secrets`, `Store`) declaradas onde são usadas; `etcd`, `secrets` e `store` implementam. `domain` não importa nada do projeto.

## 6. Metas de performance (medidas, não promessas)

- Abrir o app até a tela utilizável: < 1 s (Linux, máquina de dev).
- Memória parado com uma conexão aberta: < 150 MB (inclui o WebView).
- Binário: < 30 MB.
- Expandir uma pasta com 10 mil filhos diretos num etcd local: < 300 ms até a primeira página.
- Árvore rolando com 100 mil nós visíveis carregados sem queda perceptível (virtualização).

Cada meta vira teste ou benchmark na etapa em que a funcionalidade nasce.

## 7. Etapas

O **[BACKLOG.md](BACKLOG.md) é o parâmetro de funcionalidades**: cada item tem ID e a etapa que o entrega (`E0`–`E18`). As etapas seguem as 6 fases do roadmap do backlog. Cada etapa termina **funcional, testada e documentada**, sem botão sem comportamento e sem dado falso, e marca seus itens no backlog. Só se avança com a anterior estável.

Não há release intermediário: **todas as etapas entram na v0.1.0**, publicada quando a E18 fechar. Até lá o CI compila e testa a cada mudança, e o workflow de release pode rodar como ensaio (`workflow_dispatch`) para testar no Windows/macOS.

Visual: tema padrão "Studio Dark" conforme [design/DESIGN.md](design/DESIGN.md), desde a E0.

### Fase 1 — Fundação, arquitetura e conexões (Essencial)

#### E0 — Fundação e design system
- Scaffold Wails v3 + React/TS/Vite/Tailwind/shadcn/Lucide/Zustand (base do SessionFlow), em `ideias/etcd-studio`.
- **Design system** a partir da referência: tokens Studio Dark/Studio Light, tema automático conforme o SO, componentes base (botões com os 4 estados, abas em pílula, toggles, campos, cards, progresso, skeleton, toasts de feedback), profundidade e animações com `prefers-reduced-motion`.
- Shell: barra superior, sidebar redimensionável/recolhível, área central com abas, painel inferior, barra de status; persistência de preferências e layout.
- i18n pt-BR/en com troca em tempo real (0.2).
- Infra transversal: `slog` com redação (nenhuma senha em log), registro de erros, cancelamento por `context` em toda operação longa, etcd embutido em `internal/testutil`.
- `dev/docker-compose.yml`: nó único, cluster de 3, TLS, bastion SSH, endpoint de métricas; gerador de chaves de demonstração (marcado como demo).
- CI (GitHub Actions): `go test`, `go vet`, `golangci-lint`, `tsc`, `vitest`, build Linux.
- `ARCHITECTURE.md`, `README.md` de desenvolvimento, ADRs.

**Pronto quando:** `make dev` abre o shell no visual Studio Dark; troca de idioma e de tema claro/escuro sem reiniciar; `make check` verde (o workflow de CI roda o mesmo quando houver repositório próprio).

**Concluída em 2026-11-24.** Notas: etcd 3.7.4; compose em portas 12xxx (2379 da máquina já era usado por outro etcd); o "cancelamento de operações" tem a infraestrutura (contexto em todo serviço, ADR 0002) e é comprovado na E1 com o teste de conexão.

#### E1 — Conexões e ambientes
- CRUD de conexões: tipo (local/remota/container), vários endpoints, HTTP/HTTPS, TLS + mTLS (CA, certificado, chave), usuário/senha, timeouts, keepalive, separador.
- **Ambiente por conexão: DEV, HML, QA, PROD** com cor e rótulo (DESIGN.md); PROD destacada na janela inteira.
- **Modo somente leitura** por conexão (padrão ligado para PROD), aplicado no backend: nenhuma escrita passa, não só botões escondidos.
- Grupos, duplicar, favoritos de conexões, importar/exportar perfis (sem segredos; segredos pedidos na importação).
- Segredos no chaveiro do SO (D8); ocultação de campos sensíveis.
- Testar conexão com diagnóstico legível; status ao vivo; reconexão automática.
- Gerenciador com **várias conexões abertas ao mesmo tempo** (base para busca multi-cluster e Diff).
- Barra de status: endpoint, versão, cluster ID, líder, revisão atual.
- Tela inicial com conexões recentes; alternar rápido entre conexões e ambientes.

**Pronto quando:** conecta sem TLS, com TLS + mTLS e com auth; conexão somente leitura recusa escrita em teste de integração; nenhuma senha em arquivo ou log (teste procura).

**Concluída em 2026-11-24.** Notas: descoberta de contêineres só via socket Unix (Linux/macOS); no Windows, endpoint à mão. Sondagem paralela de transporte antes do gRPC (ADR 0003) para diagnóstico preciso e para não travar em endpoint morto. `cmd/devetcd` criado porque a rede Docker do host de desenvolvimento não alcança contêineres novos.

#### E2 — Túnel SSH
- Conforme §3.5: chave/senha/agent, ProxyJump, `~/.ssh/config`, known_hosts com confirmação, status do túnel, reconexão, teste em duas fases.

**Pronto quando:** conecta pelo bastion do compose com chave, senha e agent; host key trocada bloqueia; queda do SSH reconecta sozinha.

**Concluída em 2026-11-25.** Verificado com servidor SSH dentro do processo (testes) e `cmd/devssh` no app real, já que a rede Docker do host de desenvolvimento não alcança contêineres novos. Coberto: senha, chaves ed25519/RSA/ECDSA com e sem passphrase, agent, ProxyJump, host desconhecido/trocado, encaminhamento negado, mTLS pelo túnel, queda e reconexão. Windows: agent pelo pipe do OpenSSH (não testado em máquina Windows).

### Fase 2 — Explorador, CRUD e editor (Essencial)

#### E3 — Explorador de chaves
- Skip-scan (§3.1), paginação, cache; árvore virtualizada; navegação por teclado; breadcrumb com caminho completo.
- Seleção simples e múltipla; menu de contexto com ações rápidas; copiar caminho com um clique; copiar valor; abrir chave por caminho.
- Ordenação por nome e por tipo (prefixo/chave/formato); atualização manual e automática configurável (watch).
- Favoritos, chaves fixadas, histórico de navegação (voltar/avançar), abas para diretórios diferentes.
- Visualizador: tamanho, `create_revision`, `mod_revision`, `version`, lease; binário/Kubernetes em hex só leitura.

**Pronto quando:** benchmark de 10 mil filhos atende a meta; casos de borda de §3.1 testados; mudança externa aparece sozinha com atualização automática ligada.

**Concluída em 2026-11-25.** 10 mil filhos: primeira página em ~2 ms no etcd embutido (meta 300 ms). Skip-scan provado por contagem de leituras. Mudança externa aparece em ~1 s na árvore e no visualizador. Decisões em `docs/adr/0005`.

#### E4 — Editor e escrita
- CodeMirror 6: JSON/YAML/XML/TOML/texto, detecção automática e seleção manual, realce, numeração, indentação configurável, buscar e **substituir**, desfazer/refazer, copiar/colar, atalhos.
- Validar/formatar/minificar no backend, sempre com diff antes de aplicar; bruto ↔ formatado.
- Indicador de não salvo; **diff original × editado**; salvar com confirmação; conflito por revisão (§3.4).
- Criar chave, criar prefixo, excluir com confirmação, duplicar — tudo por transação (D7).
- Histórico local de alterações (SQLite cifrado).

**Pronto quando:** duas edições concorrentes geram conflito, não perda; binário não fica editável por acidente.

**Concluída em 2026-11-25.** Duas edições da mesma revisão: a segunda vira conflito com o valor atual (teste e app real: escrita externa durante a edição → diff de três vias → sobrescrever explícito). Binário e protobuf do Kubernetes sem editor, e o backend recusa `not_editable` mesmo com a revisão certa. Histórico local em SQLite com valores cifrados (desligado sem chaveiro). Decisões em `docs/adr/0006`.

#### E5 — Lote, movimentação, Change Preview e Audit Trail
- Seleção de diretórios completos; exclusão em lote; mover entre prefixos; renomear (cópia + exclusão controlada); drag and drop.
- **Change Preview** único, reutilizado por lote, importação, sincronização e automações: lista exata do que será criado, alterado e excluído.
- **Audit Trail / histórico de operações** local (SQLite): criação, alteração, exclusão, importação, exportação, sincronização, com conexão, ambiente, chaves e resultado. Base do painel de operações.
- Relatório por chave (concluída/falhou/pulada).

**Pronto quando:** falha injetada no meio do lote aparece exatamente no relatório e no audit trail.

**Concluída em 2026-11-25.** Teste: falha injetada numa chave do meio de 150 (e um conflito em outra) aparece exatamente no relatório, enquanto as vizinhas do mesmo grupo são aplicadas; o mesmo cenário pelo serviço aparece no audit trail. No app real, uma chave alterada entre a prévia e a aplicação falhou sozinha (11/12, "parcial", com o motivo no painel de operações). Mover por arrastar e soltar, com sobrescrita, concluiu 12/12. Decisões em `docs/adr/0007`.

### Fase 3 — Busca, importação, exportação e UX (Alta)

#### E6 — Busca e filtros
- Nome, prefixo, conteúdo, parcial, regex, case-sensitive/insensitive (§3.2); filtros por diretório, ambiente e conexão.
- **Busca simultânea em vários clusters** (mesmos tetos por cluster, resultados agrupados por conexão).
- Histórico e favoritos de pesquisa; navegação entre resultados; exportar resultados (JSON/CSV).

**Pronto quando:** cancelar para a varredura em < 200 ms; busca em 3 clusters retorna agrupada; testes com 100 mil chaves.

**Concluída em 2026-11-25.** 100 mil chaves no etcd embutido: busca por nome em ~0,45 s e por conteúdo em ~2,5 s. Cancelar com leitura em andamento para em 0,1 a 0,3 ms. Teste com 3 clusters (mais uma conexão fechada) retorna os resultados agrupados por conexão, sem misturar. No app real, a busca em DEV e HML ao mesmo tempo voltou agrupada, a regex no conteúdo destacou o trecho e F3 abriu o resultado. Decisões em `docs/adr/0008`.

#### E7 — Importação, exportação e backup
- Exportar chave, várias ou prefixo em JSON, YAML e **formato próprio** (`.etcdstudio`: metadados, revisões, checksums).
- Importar JSON, YAML e arquivos de configuração (`.env`, `.properties`, `.toml` mapeados para chaves); prévia pelo Change Preview; conflitos; estratégia de sobrescrita (pular, sobrescrever com comparação, só novas).
- Backup de prefixos e de configurações do app; restaurar; **validar integridade** (SHA-256 por chave e do arquivo).

**Pronto quando:** exportar → reimportar dá o mesmo conteúdo (inclusive binário); arquivo adulterado é recusado na validação.

**Concluída em 2026-11-25.** Exportar → reimportar devolve os mesmos bytes em JSON, YAML e `.etcdstudio`: teste com binário, CRLF, controles e chave não-UTF-8, fuzz de 120 s e app real (12 chaves exportadas, apagadas e restauradas, idênticas). Arquivo adulterado (valor, checksum, chave, ordem, contagem, truncado) é recusado com `integrity` antes de qualquer prévia. Decisões em `docs/adr/0009`.

#### E8 — Produtividade e personalização
- **Command Palette** (Ctrl+Shift+P) com busca rápida de comandos; atalhos personalizáveis.
- Abas persistentes e reabertura da sessão anterior.
- 10 temas escuros + 5 claros (Studio Dark/Light incluídos), personalização de cores, fontes, tamanhos, altura de linha, densidade, ícones, transparência; layout personalizável e restaurar padrão.
- **Vários monitores**: destacar painel/aba em janela própria (multi-janela do Wails v3).

**Pronto quando:** toda ação dos menus está na palette; contraste AA dos 15 temas verificado por script; sessão reabre como foi fechada.

**Concluída em 2026-11-26.** A palette monta os itens com as mesmas funções dos menus de contexto; um teste confere item a item (chave, pasta, conexão, barra lateral, grupos, aba). `npm run contrast` (também no `make check`) verifica 42 pares AA em cada um dos 15 temas. A sessão (abas, histórico da pasta, conexões abertas, pastas expandidas) reabre como foi fechada, em teste e no app real. Uma aba pode ser destacada em janela própria e voltar. Decisões em `docs/adr/0010`.

### Fase 4 — Diff entre ambientes e sincronização (Alta) — o diferencial

#### E9 — Environment Diff
- Motor de comparação no backend (§3.6) entre quaisquer conexões abertas (DEV×HML, HML×PROD, N ambientes).
- Comparar prefixos inteiros e chaves individuais; classificar: só na origem, só no destino, diferentes, idênticas.
- Visual: matriz chave × ambiente (como o exemplo do backlog), lado a lado, inline e **diff estrutural de JSON** com campos ignorados (JSON Pointer/glob, salvos por prefixo).
- Exportar relatório (HTML/JSON/CSV/Markdown); comparar backup com cluster atual.

**Pronto quando:** diff de prefixos com 10 mil chaves em 2 clusters termina sem carregar valores iguais no frontend; campos ignorados não geram diferença.

**Concluída em 2026-12-04.** 10 mil chaves em 2 clusters embutidos em ~70 ms. O teste confere que nenhum valor aparece nas linhas nem no andamento e que o campo ignorado (`/deployedAt`) deixa as linhas idênticas. No app real, 1.000 × 998 chaves: 995 diferentes, 5 só na origem e 3 só no destino, em ~100 ms. Depois de "Ignorar este campo" no diff estrutural, ficaram 10 diferentes e 985 idênticas, com 26 linhas no DOM (lista virtual). Backup `.etcdstudio` × cluster coberto no teste do serviço. Decisões em `docs/adr/0011`.

#### E10 — Sincronização
- Sincronizar uma chave, várias ou prefixo inteiro, **unidirecional** (origem → destino).
- Prévia pelo Change Preview; confirmação explícita digitando o nome do destino; destino somente leitura bloqueia.
- Conflito: cada escrita compara a `mod_revision` do destino lida no diff — se mudou desde a comparação, a chave vira conflito, não é sobrescrita.
- Relatório de concluídas e falhas; registro no audit trail.

**Pronto quando:** alteração no destino entre diff e sync é detectada como conflito em teste de integração.

**Concluída em 2026-12-04.** Em teste de integração com 2 etcd embutidos:

- destino e origem alterados depois do diff saem como pulados na prévia (`target_changed`/`source_changed`);
- destino alterado depois da prévia falha como `conflict` no relatório e no audit trail, sem ser sobrescrito, enquanto a vizinha é gravada;
- destino somente leitura é recusado;
- backup → cluster grava o valor do arquivo.

No app real, DEV → HML com 2 linhas marcadas: "Aplicar" só liberou depois de digitar "Local HML", a chave alterada por fora depois da prévia falhou como conflito, a outra foi gravada e a comparação refeita mostrou 994 diferentes. Decisões em `docs/adr/0012`.

### Fase 5 — MVCC, administração e monitoramento (Média)

#### E11 — Histórico e MVCC
- Linha do tempo da chave, valores por revisão, comparar revisões, restaurar com comparação, exportar versões; aviso de compactação (§3.3).

**Concluída em 2026-12-04.** A linha do tempo desce por `Get` com `WithRev` até a criação. A incarnação anterior (chave excluída e recriada) é procurada com `Watch` só quando pedida, ou de imediato se a chave está excluída agora. A compactação é achada por busca binária e vira o aviso "histórico anterior à revisão X foi compactado", nunca um erro genérico. Restaurar parte da comparação versão × atual: grava os bytes exatos só se a chave continuar na revisão mostrada, exige o nome digitado em PROD (conferido no backend) e entra no histórico local e no audit trail como `revert`. Também há exportação JSON das versões e "Alterações recentes" de uma pasta (`Watch` a partir de uma revisão). No app real, no etcd dev: incarnação anterior encontrada (exclusão na rev 8, revs 7/6/5), restauração da rev 6 gravada como rev 12 com o mesmo hash, aviso de compactação na rev 3 e 7 alterações listadas na pasta. Decisões em `docs/adr/0013`.

#### E12 — Administração do cluster
- Saúde, membros, líder, endpoints, versão, tamanho e status do banco, revisão, alarmes, métricas disponíveis, quorum (quantos membros podem cair).
- **Adicionar, remover e atualizar membros**; compactação; consultar e executar desfragmentação — área separada, confirmação digitada, bloqueio em somente leitura, aviso de perda de quorum antes de remover membro.

**Pronto quando:** painel bate com `etcdctl endpoint status`; adicionar/remover membro testado no cluster de 3 do compose.

**Concluída em 2026-12-04.** Aba "Administração" por conexão com Status (o `endpoint status` e o `endpoint health` de cada endpoint, quorum, líder, revisão e compactada, alarmes com desarme), Membros (adicionar como learner ou votante com a configuração para subir o processo, trocar URLs de peer, promover, remover), Manutenção (compactar mantendo N revisões ou até uma revisão; desfragmentar um membro por vez com o líder por último, com fragmentação e recomendação) e Métricas (`/metrics` pelo transporte da sessão, destaques e lista filtrável). O impacto no quorum aparece antes de cada mudança de membro, e o app recusa o que tiraria o quorum. Toda escrita pede confirmação digitada em qualquer ambiente (o nome do membro ao remover), é recusada em somente leitura no backend e entra no audit trail, inclusive se falhar. No cluster de 3 do compose, o painel bateu com `etcdctl endpoint status`; um learner etcd4 foi adicionado, subiu, foi promovido e removido; houve compactação até a rev 26 e desfragmentação dos 3. Decisões em `docs/adr/0014`.

#### E13 — Monitoramento e diagnóstico
- Dashboard de saúde; disponibilidade por endpoint; latência medida pelo app; endpoints lentos destacados.
- Taxas de leitura/escrita e utilização via **métricas Prometheus** do etcd (`/metrics`, pelo túnel se houver); sem métricas, mostra só o que o app mede e diz isso.
- Séries guardadas localmente (SQLite, retenção configurável): tamanho do banco ao longo do tempo, histórico de indisponibilidade.
- Alertas visuais (quota perto do limite, alarme ativo, endpoint caído, líder trocando); atualização automática configurável. Coleta só enquanto o app está aberto.

**Concluída em 2026-12-04.** Aba "Monitoramento" por conexão. Enquanto o app está aberto, um coletor lê de cada conexão conectada, no intervalo configurado (5 s a 5 min, ou desligado), o `Status` de cada endpoint (latência medida pelo app), os alarmes, uma leitura linearizável e o `/metrics` pelo transporte da sessão. Taxas de leitura e escrita, CPU, memória e médias de fsync/commit vêm da diferença dos contadores; sem métricas, o painel mostra só disponibilidade, latência e banco e diz isso. As séries e as transições (queda, volta, troca de líder, alarme, quorum, parada) ficam em `monitor.db`, com retenção configurável. O painel mostra períodos de 15 min a 7 dias, disponibilidade no tempo monitorado, histórico de indisponibilidade, eventos, endpoints lentos e alertas; os alertas também aparecem num selo na barra lateral e num aviso quando um alerta grave surge. No cluster de 3 do compose, parar o etcd3 gerou alerta, selo, aviso, queda e evento em 10 s; religado, o alerta saiu e a queda fechou. Decisões em `docs/adr/0015`.

#### E14 — Terminal integrado
- Subconjunto do `etcdctl` interpretado pelo app (§2 D3), contexto automático da conexão, autocomplete e sugestões de parâmetros, histórico, favoritos, copiar comando, saída formatada, operações administrativas com as mesmas confirmações. Nunca shell.

**Concluída em 2026-12-04.** Aba "Terminal" por conexão (`Ctrl+``, menu da conexão, visão geral, "Abrir no terminal" na árvore). A linha é lida como argumentos de shell, sem expansão nem processo. Aceita `get`, `put`, `del`, `watch`, `lease list|timetolive`, `member *`, `endpoint status|health`, `alarm list|disarm`, `compaction`, `defrag` e `version`, com `-w simple|json|table`. Recusa com explicação `snapshot`, `txn`, auth e afins, e qualquer flag de endpoints, credenciais ou TLS, que vêm da conexão. `put` grava pelo editor, com a revisão conferida e, em PROD, a chave digitada. `del` abre o Change Preview, e a administração usa as confirmações digitadas, o impacto no quorum e o audit trail da E12. Somente leitura é recusado no backend. O autocomplete sugere comandos, flags, valores, chaves da pasta digitada, membros e leases, com o uso do comando. A saída é formatada (chaves com metadados, tabela, JSON, texto, avisos), e o watch é ao vivo com Parar. O histórico fica sem o valor do `put`; favoritos, copiar comando e copiar saída. No cluster de 3 do compose: put/get/json, member list, `endpoint status --cluster` com os membros não visíveis, health, recusa de `--endpoints` e `snapshot`, watch de 3 eventos parado, compaction cancelada, `del` aplicado pelo Change Preview, favorito, help e put em PROD com a chave digitada. Decisões em `docs/adr/0016`.

### Fase 6 — Automações e diferenciais avançados (Evolução)

#### E15 — Editor visual de JSON e validação por schema
- Modo visual (árvore editável de objetos/arrays/tipos) ↔ modo código, sobre o mesmo documento.
- JSON Schemas cadastrados e associados a prefixos/padrões; validação no editor, no import e no sync (campos obrigatórios, tipos, propriedades inválidas).

**Concluída em 2026-12-05.** O editor ganhou o modo "Visual" para JSON, ao lado de Bruto e Formatado. É uma árvore editável onde se troca valor e tipo, renomeia chave, acrescenta, move e remove campos. Cada edição troca só o trecho do nó no texto, então a formatação e os números ficam como estavam e o Ctrl+Z do editor desfaz. Na aba "Schemas" (Preferências ou Command Palette) se cadastram JSON Schemas (drafts 4 a 2020-12, `$ref` só entre schemas cadastrados, nada da rede), associados por padrões glob de chave e, opcionalmente, por ambiente e conexão, em modo avisar ou bloquear. Um painel testa o schema contra uma chave lida ou um texto. No editor, um selo mostra os problemas por schema (obrigatório, tipo, propriedade não permitida, formato, limites…), traduzidos e com a posição no código e na árvore. O modo bloquear é recusado no backend, no editor, ao duplicar e no `put` do terminal. Na importação, restauração, sincronização, mover e renomear a chave inválida vira "pulada" no Change Preview, com o problema. No compose: schema importado de arquivo, chave com 3 problemas corrigida pelo modo visual e salva, `put` inválido no terminal recusado com a mensagem traduzida e importação de 2 chaves com a inválida pulada e a válida gravada. Decisões em `docs/adr/0017`.

#### E16 — Workspaces, templates e documentação de chaves
- Workspaces por projeto: conexões, favoritos, layouts, schemas e configurações independentes.
- Templates de configuração com variáveis (ex.: `{{service}}`, `{{env}}`) para criar conjuntos de chaves, com Change Preview.
- Documentação de chaves: descrição, comentários, dono, tags — guardada localmente (exportável com o workspace), nunca no etcd.

**Concluída em 2026-12-05.** Um seletor no topo troca de workspace. Cada workspace tem as próprias conexões, favoritos, abas, preferências, pesquisas, terminal, schemas, templates e documentação. O padrão continua no diretório de configuração de sempre, sem migração; os outros ficam em `workspaces/<id>/`. Trocar grava a sessão, pergunta se há edição não salva, fecha conexões, watches e janelas destacadas e recarrega a interface. Uma conexão pode ser movida para outro workspace com favoritos e documentação, mantendo senha, histórico e monitor. Excluir pede o nome digitado e só apaga os dados globais de conexões que não estão em outro workspace. Na aba "Templates" se cadastram modelos com variáveis (rótulo, padrão, obrigatória, formato), `{{nome|json}}` para valores dentro de JSON e as embutidas `{{env}}` e `{{connection}}`; um template também nasce de uma pasta da árvore, com a variável `base`. Aplicar mostra as chaves renderizadas e abre o Change Preview, com schemas, conflito com o que já existe, PROD digitado e audit trail. A documentação (descrição, dono, tags, comentários) fica no painel do editor, num diálogo para pastas, num marcador na árvore e na aba "Documentação" da conexão, com busca por dono e tag; entra no backup de configuração e nunca vai ao etcd. No compose: workspace criado, Compose PROD movido, template aplicado criando 2 chaves em `/e16/pagamentos`, pasta `/e16/` documentada com comentário, template gerado da pasta, troca para o workspace novo (só a conexão movida, abas próprias) e volta ao padrão. Decisões em `docs/adr/0018`.

#### E17 — Automações e Dependency Viewer
- Rotinas reutilizáveis (exportar, comparar ambientes, sincronizar prefixos, backup) com parâmetros; executar sob demanda ou **agendadas enquanto o app estiver aberto** (opção de iniciar minimizado na bandeja). Rotinas que escrevem sempre geram Change Preview e exigem confirmação, exceto as marcadas explicitamente como "sem confirmação" em ambientes não-PROD.
- Dependency Viewer: grafo de relações entre chaves — inferidas (valor que contém o caminho de outra chave ou um host/serviço que é nome de prefixo) e declaradas na documentação de chaves (E16).

**Concluída em 2026-12-06.** A aba "Automações" cadastra rotinas de exportar (JSON, YAML ou pacote), comparar ambientes (com relatório opcional em JSON, CSV ou HTML), sincronizar prefixos e fazer backup das configurações, com pasta de saída, quantos arquivos manter e agendamento (sob demanda, a cada N minutos, diária ou semanal) que roda enquanto o app estiver aberto. Cada execução fica no histórico com contadores e o arquivo gerado ("Mostrar arquivo"). A sincronização termina aguardando revisão: "Revisar e aplicar" recompara e abre o Change Preview com o nome digitado; só rotinas marcadas "sem confirmação" em destino não-PROD aplicam direto, regra conferida no backend ao salvar e ao executar. Nas Preferências, o ícone na bandeja faz fechar a janela só escondê-la (rotinas seguem) e permite iniciar minimizado. A aba "Dependências" (menu da pasta e da conexão) monta o grafo da pasta: relações por caminho citado no valor, por host com o nome de uma pasta e declaradas no novo campo "Depende de" da documentação; grafo por forças com zoom, destaque e painel do nó, ou lista com a evidência. No compose: exportação de `/e17/` rodada três vezes mantendo 2 arquivos, sync `/e17/src/` → `/e17/dst/` pendente, revisada e aplicada (2 chaves), grafo de `/e17/` com 3 relações (caminho para `banco/host`, host `pagamentos.svc` para a pasta `pagamentos/`, caminho para a pasta `checkout/`), bandeja escondendo a janela ao fechar e iniciando oculta. Decisões em `docs/adr/0019`.

### Distribuição

#### E18 — Empacotamento e release → **v0.1.0**
- Linux DEB, RPM, AppImage, **Flatpak**; Windows **só portable** (sem instalador, decisão de 2026-12-06); macOS DMG universal; amd64 e arm64 onde o runner permitir.
- Releases automatizadas por tag, versionamento semântico, `CHANGELOG.md`, `SHA256SUMS`, builds reproduzíveis.
- **Verificação de atualizações opcional, desligada por padrão** (consulta só a API de releases do GitHub; respeita o requisito offline) e atualização automática opcional.
- Assinatura dos binários (§4: depende de certificados pagos).
- Documentação de instalação nos dois idiomas; capturas com dados de demonstração.

**Pronto quando:** release candidate instalado e aberto em Linux e Windows (macOS quando houver máquina) e todos os itens do backlog marcados; aí sai a tag `v0.1.0`.

**Concluída em 2026-12-07** com a tag `v0.1.0`, depois do teste do usuário nos outros ambientes. Até a rc.1: DEB instalado e aberto no Ubuntu 24.04, RPM instalado no Fedora 41, AppImage gerado, portable do Windows (amd64 e arm64) reproduzível, com `portable.txt` guardando os dados em `data\`. A verificação de atualizações vem desligada; ligada, atualizou um AppImage de ponta a ponta contra uma API do GitHub falsa (baixou 132 MB, conferiu o SHA256, trocou o arquivo e reabriu). Workflow de release por tag com `SHA256SUMS` e notas do `CHANGELOG.md`; documentação de instalação em pt-BR e inglês, com capturas de dados de demonstração. Sem assinatura (14.14 adiado). Repositório público `chmenegatti/etcd-studio` com CI verde nos três sistemas e a pré-release `v0.1.0-rc.1` publicada pelo workflow (DEB, RPM, AppImage e Flatpak em amd64/arm64, portable amd64/arm64, DMG universal); o AppImage do CI abriu aqui. Ícones refeitos a partir da marca (`build/appicon.svg`, `scripts/icons.sh`); a rc.1 saiu com o logo do Wails. Site do projeto em `site/` (GitHub Pages, com os 15 temas do app), publicado em https://www.cesarmenegatti.com/etcd-studio/. Ficam abertos no backlog o Flatpak instalado e aberto (14.4), o DMG aberto num Mac (14.7) e a assinatura (14.14). Decisões em `docs/adr/0020`.

**v0.1.1 (2026-12-07).** Correções depois da 0.1.0: perfil AppArmor para o Ubuntu 23.10+ (PR #1 de um colaborador, ADR 0020 decisão 12) e o campo da árvore passa a filtrar as chaves enquanto se digita (`SearchService.Find`).

**v0.1.2 (2026-12-11).** PR #2 de um colaborador: a versão no rodapé vira um botão que verifica, baixa, confere e instala a atualização (DEB e RPM via `pkexec` e o gerenciador de pacotes, ADR 0020 decisão 9) e a janela passa a usar o id do `.desktop` no Wayland (`Linux.ApplicationID`), sem o segundo ícone genérico na dock do GNOME.

## 8. Fora do escopo da v0.1.0

API v2 do etcd; gestão de usuários/roles do etcd; sincronização em nuvem; plugins.

## 9. Decisões tomadas

**2026-11-24**
1. Começa dentro de `ideias/etcd-studio`, sem repositório próprio por enquanto.
2. Interface com troca entre português e inglês.
3. Túnel SSH entra (E2).
4. Uma única versão, **v0.1.0**, com todas as etapas.
5. [BACKLOG.md](BACKLOG.md) é o parâmetro de funcionalidades; etapas reorganizadas nas 6 fases dele.
6. Visual baseado na referência em [design/](design/DESIGN.md).
