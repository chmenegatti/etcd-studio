# ETCD Studio — Backlog de funcionalidades

> **Parâmetro de funcionalidades do projeto** (recebido em 2026-11-24). Cada item tem um ID (`seção.item`) e a etapa do [PLAN.md](PLAN.md) que o entrega (`E0`–`E18`). Marcar `[x]` só quando o item estiver funcionando e testado no app.

Interface de referência: [design/DESIGN.md](design/DESIGN.md).

## 0. Decididos fora da lista original

- [x] **0.1** Túnel SSH embutido (chave, senha, ssh-agent, ProxyJump, known_hosts). `E2`
- [x] **0.2** Interface bilíngue com troca entre português e inglês. `E0`

## 1. Gerenciamento de conexões

- [x] **1.1** Cadastro de múltiplas conexões etcd. `E1`
- [x] **1.2** Conexões locais. `E1`
- [x] **1.3** Conexões remotas por IP ou hostname. `E1`
- [x] **1.4** Conexões com instâncias em containers. `E1`
- [x] **1.5** Suporte a Docker e ambientes compatíveis. `E1` — Docker e Podman via socket (Linux/macOS); Windows: endpoint manual.
- [x] **1.6** Conexões via HTTP e HTTPS. `E1`
- [x] **1.7** Autenticação por usuário e senha. `E1`
- [x] **1.8** Autenticação mTLS. `E1`
- [x] **1.9** Configuração de certificados CA. `E1`
- [x] **1.10** Configuração de certificados de cliente. `E1`
- [x] **1.11** Configuração de chaves privadas. `E1`
- [x] **1.12** Configuração de timeout. `E1`
- [x] **1.13** Configuração de KeepAlive. `E1`
- [x] **1.14** Teste de conectividade. `E1`
- [x] **1.15** Reconexão automática. `E1`
- [x] **1.16** Identificação visual do estado da conexão. `E1`
- [x] **1.17** Cadastro de grupos de conexões. `E1`
- [x] **1.18** Duplicação de conexões. `E1`
- [x] **1.19** Importação e exportação de perfis. `E1`
- [x] **1.20** Identificação de ambientes: DEV, HML, QA e PROD. `E1`
- [x] **1.21** Indicadores visuais diferenciando ambientes. `E1`
- [x] **1.22** Armazenamento seguro de credenciais usando o Keychain, Credential Manager ou Secret Service. `E1`

## 2. Explorador de chaves — Key Explorer

- [x] **2.1** Visualização hierárquica de chaves. `E3`
- [x] **2.2** Representação de prefixos como pastas. `E3`
- [x] **2.3** Expansão e recolhimento de diretórios. `E3`
- [x] **2.4** Carregamento sob demanda. `E3`
- [x] **2.5** Virtualização para grandes volumes de chaves. `E3`
- [x] **2.6** Navegação por diretórios. `E3`
- [x] **2.7** Breadcrumb com caminho completo. `E3`
- [x] **2.8** Criar novas chaves. `E4`
- [x] **2.9** Criar novos prefixos. `E4`
- [x] **2.10** Editar chaves existentes. `E4`
- [x] **2.11** Excluir chaves. `E4`
- [x] **2.12** Exclusão em lote. `E5`
- [x] **2.13** Duplicar chaves. `E4`
- [x] **2.14** Copiar caminho. `E3`
- [x] **2.15** Copiar valor. `E3`
- [x] **2.16** Mover chaves entre prefixos. `E5`
- [x] **2.17** Drag and drop. `E5`
- [x] **2.18** Renomear chaves através de operação controlada de cópia e exclusão. `E5`
- [x] **2.19** Menu contextual com botão direito. `E3`
- [x] **2.20** Seleção múltipla. `E3`
- [x] **2.21** Seleção de diretórios completos. `E5`
- [x] **2.22** Atualização manual da árvore. `E3`
- [x] **2.23** Atualização automática configurável. `E3`
- [x] **2.24** Ordenação por nome. `E3`
- [x] **2.25** Ordenação por tipo. `E3` — pastas primeiro (o formato só é conhecido ao abrir a chave; a listagem não traz valores).
- [x] **2.26** Favoritos. `E3`
- [x] **2.27** Chaves fixadas. `E3` — aparecem antes das demais dentro da própria pasta (favoritos são a lista de acesso rápido).
- [x] **2.28** Histórico de navegação. `E3`
- [x] **2.29** Abas para diferentes diretórios. `E3`

## 3. Editor de valores

- [x] **3.1** Editor de JSON. `E4`
- [x] **3.2** Editor de YAML. `E4`
- [x] **3.3** Editor de XML. `E4`
- [x] **3.4** Editor de TOML. `E4`
- [x] **3.5** Editor de texto puro. `E4`
- [x] **3.6** Detecção automática de formato. `E4`
- [x] **3.7** Seleção manual de formato. `E4`
- [x] **3.8** Syntax highlighting. `E4`
- [x] **3.9** Formatação automática. `E4`
- [x] **3.10** Minificação de JSON. `E4`
- [x] **3.11** Validação de sintaxe. `E4`
- [x] **3.12** Numeração de linhas. `E4`
- [x] **3.13** Indentação configurável. `E4`
- [x] **3.14** Busca dentro do conteúdo. `E4`
- [x] **3.15** Substituição de conteúdo. `E4`
- [x] **3.16** Copiar e colar. `E4`
- [x] **3.17** Exibição do valor bruto. `E4`
- [x] **3.18** Exibição formatada. `E4`
- [x] **3.19** Indicador de alterações não salvas. `E4`
- [x] **3.20** Desfazer e refazer. `E4`
- [x] **3.21** Histórico local de alterações. `E4`
- [x] **3.22** Comparação entre valor original e editado. `E4`
- [x] **3.23** Detecção de conflitos por revisão. `E4`
- [x] **3.24** Visualização de valores binários. `E3`
- [x] **3.25** Exibição do tamanho do valor. `E3`
- [x] **3.26** Salvamento com confirmação. `E4`
- [x] **3.27** Atalhos de teclado. `E4`

## 4. Busca e filtros avançados

- [x] **4.1** Busca por nome de chave. `E6`
- [x] **4.2** Busca por prefixo. `E6`
- [x] **4.3** Busca por conteúdo. `E6`
- [x] **4.4** Busca parcial. `E6`
- [x] **4.5** Busca case-sensitive. `E6`
- [x] **4.6** Busca case-insensitive. `E6`
- [x] **4.7** Filtros por diretório. `E6`
- [x] **4.8** Filtros por ambiente. `E6`
- [x] **4.9** Filtros por conexão. `E6`
- [x] **4.10** Expressões regulares. `E6`
- [x] **4.11** Histórico de pesquisas. `E6`
- [x] **4.12** Favoritar pesquisas. `E6`
- [x] **4.13** Navegação entre resultados. `E6`
- [x] **4.14** Busca global entre prefixos. `E6`
- [x] **4.15** Busca simultânea em múltiplos clusters. `E6`
- [x] **4.16** Exportação dos resultados. `E6`

## 5. Comparação entre ambientes — Environment Diff

> Grande diferencial.
- [x] **5.1** Conectar múltiplos clusters simultaneamente. `E1`
- [x] **5.2** Comparar DEV com HML. `E9`
- [x] **5.3** Comparar HML com PROD. `E9`
- [x] **5.4** Comparar qualquer combinação de ambientes. `E9`
- [x] **5.5** Comparar prefixos inteiros. `E9`
- [x] **5.6** Comparar chaves individualmente. `E9`
- [x] **5.7** Identificar chaves existentes apenas no ambiente de origem. `E9`
- [x] **5.8** Identificar chaves existentes apenas no destino. `E9`
- [x] **5.9** Identificar valores diferentes. `E9`
- [x] **5.10** Identificar valores idênticos. `E9`
- [x] **5.11** Exibir diferenças visualmente. `E9`
- [x] **5.12** Comparação lado a lado. `E9`
- [x] **5.13** Comparação inline. `E9`
- [x] **5.14** Comparação de JSON estruturado. `E9`
- [x] **5.15** Ignorar campos específicos durante a comparação. `E9`
- [x] **5.16** Exportar relatório de diferenças. `E9`
- [x] **5.17** Sincronizar uma chave. `E10`
- [x] **5.18** Sincronizar múltiplas chaves. `E10`
- [x] **5.19** Sincronizar prefixos inteiros. `E10`
- [x] **5.20** Sincronização unidirecional. `E10`
- [x] **5.21** Prévia das alterações antes da execução. `E10`
- [x] **5.22** Confirmação explícita antes de modificar o destino. `E10`
- [x] **5.23** Detecção de conflitos. `E10`
- [x] **5.24** Relatório de operações concluídas e falhas. `E10`
- [x] **5.25** Modo somente leitura para ambientes de produção. `E1`
>
> Exemplo:
>
> | Chave | DEV | HML | PROD |
> |-------|-----|-----|------|
> | database/host | dev-db | hml-db | prod-db |
> | redis/port | 6379 | 6379 | 6380 |
> | feature/new-ui | true | true | false |

## 6. Histórico e MVCC

- [x] **6.1** Consultar revision atual. `E1`
- [x] **6.2** Consultar histórico de alterações. `E11`
- [x] **6.3** Visualizar versões anteriores de uma chave. `E11`
- [x] **6.4** Consultar valores por revisão. `E11`
- [x] **6.5** Comparar revisões. `E11`
- [x] **6.6** Visualizar alterações entre versões. `E11`
- [x] **6.7** Restaurar valores anteriores. `E11`
- [x] **6.8** Identificar revision de criação. `E3`
- [x] **6.9** Identificar revision de modificação. `E3`
- [x] **6.10** Exibir informações de versionamento. `E3`
- [x] **6.11** Navegar pelo histórico de uma chave. `E11`
- [x] **6.12** Exportar versões anteriores. `E11`
> Observação: o histórico disponível depende da retenção MVCC e das operações de compactação do cluster.

## 7. Importação, exportação e backup

- [x] **7.1** Exportar chave individual. `E7`
- [x] **7.2** Exportar prefixo. `E7`
- [x] **7.3** Exportar múltiplas chaves. `E7`
- [x] **7.4** Exportar em JSON. `E7`
- [x] **7.5** Exportar em YAML. `E7`
- [x] **7.6** Exportar em formato estruturado próprio. `E7`
- [x] **7.7** Importar JSON. `E7`
- [x] **7.8** Importar YAML. `E7`
- [x] **7.9** Importar arquivos de configuração. `E7`
- [x] **7.10** Pré-visualizar importações. `E7`
- [x] **7.11** Detectar conflitos durante importação. `E7`
- [x] **7.12** Escolher estratégia de sobrescrita. `E7`
- [x] **7.13** Criar backup de prefixos. `E7`
- [x] **7.14** Criar backup de configurações. `E7`
- [x] **7.15** Restaurar backups. `E7`
- [x] **7.16** Validar integridade dos arquivos. `E7`
- [ ] **7.17** Agendar backups. `E17`
- [x] **7.18** Comparar backup com cluster atual. `E9`

## 8. Administração do cluster

- [x] **8.1** Consultar saúde do cluster. `E12`
- [x] **8.2** Consultar membros. `E12`
- [x] **8.3** Identificar líder. `E12`
- [x] **8.4** Consultar endpoints. `E12`
- [x] **8.5** Consultar versão do etcd. `E12`
- [x] **8.6** Consultar tamanho do banco. `E12`
- [x] **8.7** Consultar revision atual. `E12`
- [x] **8.8** Consultar alarmes. `E12`
- [x] **8.9** Consultar status do banco. `E12`
- [x] **8.10** Consultar métricas disponíveis. `E12`
- [x] **8.11** Exibir informações de quorum. `E12`
- [x] **8.12** Adicionar membros. `E12`
- [x] **8.13** Remover membros. `E12`
- [x] **8.14** Atualizar membros. `E12`
- [x] **8.15** Executar compactação. `E12`
- [x] **8.16** Consultar defragmentação. `E12`
- [x] **8.17** Executar defragmentação. `E12`
- [x] **8.18** Exibir alertas de saúde. `E13`
> Operações administrativas devem ter permissões e confirmações específicas.

## 9. Monitoramento e diagnóstico

- [x] **9.1** Dashboard de saúde do cluster. `E13`
- [x] **9.2** Monitoramento de disponibilidade dos endpoints. `E13`
- [x] **9.3** Latência das operações. `E13`
- [x] **9.4** Taxa de operações de leitura. `E13`
- [x] **9.5** Taxa de operações de escrita. `E13`
- [x] **9.6** Tamanho do banco ao longo do tempo. `E13`
- [x] **9.7** Indicadores de utilização. `E13`
- [x] **9.8** Histórico de indisponibilidade. `E13`
- [x] **9.9** Identificação de endpoints lentos. `E13`
- [x] **9.10** Visualização de métricas Prometheus, quando disponíveis. `E13`
- [x] **9.11** Alertas visuais. `E13`
- [x] **9.12** Atualização automática configurável. `E13`

## 10. Terminal integrado

- [x] **10.1** Terminal de operações etcdctl. `E14`
- [x] **10.2** Histórico de comandos. `E14`
- [x] **10.3** Autocomplete de comandos. `E14`
- [x] **10.4** Sugestões de parâmetros. `E14`
- [x] **10.5** Exibição formatada dos resultados. `E14`
- [x] **10.6** Copiar comandos. `E14`
- [x] **10.7** Comandos favoritos. `E14`
- [x] **10.8** Execução de operações administrativas. `E14`
- [x] **10.9** Contexto automático da conexão selecionada. `E14`
> O terminal deve utilizar uma implementação controlada, sem oferecer execução arbitrária de comandos do sistema.

## 11. Interface e personalização

- [x] **11.1** 10 temas escuros. `E8`
- [x] **11.2** 5 temas claros. `E8`
- [x] **11.3** Tema automático conforme sistema operacional. `E0`
- [x] **11.4** Personalização de cores. `E8`
- [x] **11.5** Personalização da fonte. `E8`
- [x] **11.6** Fonte monoespaçada. `E8`
- [x] **11.7** Tamanho de fonte configurável. `E8`
- [x] **11.8** Espaçamento entre linhas. `E8`
- [x] **11.9** Densidade da interface. `E8`
- [x] **11.10** Tamanho dos ícones. `E8`
- [x] **11.11** Sidebar redimensionável. `E0`
- [x] **11.12** Sidebar recolhível. `E0`
- [x] **11.13** Painéis redimensionáveis. `E0`
- [x] **11.14** Layout personalizável. `E8`
- [x] **11.15** Múltiplas abas. `E0`
- [x] **11.16** Transparência de painéis. `E8`
- [x] **11.17** Efeitos de profundidade. `E0`
- [x] **11.18** Animações suaves. `E0`
- [x] **11.19** Skeleton loading. `E0`
- [x] **11.20** Feedback visual de operações. `E0`
- [x] **11.21** Command Palette. `E8`
- [x] **11.22** Atalhos personalizáveis. `E8`
- [x] **11.23** Suporte a múltiplos monitores. `E8`
- [x] **11.24** Persistência das preferências. `E0`

## 12. Produtividade

- [x] **12.1** Command Palette (Ctrl+Shift+P). `E8`
- [x] **12.2** Atalhos de teclado. `E8`
- [x] **12.3** Busca rápida de comandos. `E8`
- [x] **12.4** Favoritos de chaves. `E3`
- [x] **12.5** Favoritos de conexões. `E1`
- [x] **12.6** Histórico de operações. `E5`
- [x] **12.7** Histórico de navegação. `E3`
- [x] **12.8** Abas persistentes. `E8`
- [x] **12.9** Reabertura de sessões anteriores. `E8`
- [x] **12.10** Ações rápidas no menu contextual. `E3`
- [x] **12.11** Copiar caminho com um clique. `E3`
- [x] **12.12** Abrir chave por caminho. `E3`
- [x] **12.13** Alternar rapidamente entre conexões. `E1`
- [x] **12.14** Alternar entre ambientes. `E1`
- [x] **12.15** Tela inicial com conexões recentes. `E1`

## 13. Segurança e integridade

- [x] **13.1** Armazenamento seguro de credenciais. `E1`
- [x] **13.2** Validação de certificados. `E1`
- [x] **13.3** TLS seguro por padrão. `E1`
- [x] **13.4** Ocultação de informações sensíveis. `E1`
- [x] **13.5** Não registrar senhas nos logs. `E0`
- [x] **13.6** Proteção contra sobrescritas acidentais. `E4`
- [x] **13.7** Detecção de conflitos de revision. `E4`
- [x] **13.8** Operações transacionais quando aplicável. `E4`
- [x] **13.9** Confirmação para exclusões. `E4`
- [x] **13.10** Confirmação para operações em lote. `E5`
- [x] **13.11** Modo somente leitura. `E1`
- [x] **13.12** Identificação destacada de produção. `E1`
- [x] **13.13** Histórico de operações. `E5`
- [x] **13.14** Registro de erros. `E0`
- [x] **13.15** Cancelamento de operações. `E1`
- [x] **13.16** Timeout configurável. `E1`

## 14. Distribuição e instalação

- [x] **14.1** Linux DEB. `E18` — instalado e aberto no Ubuntu 24.04.
- [x] **14.2** Linux RPM. `E18` — instalado no Fedora 41.
- [x] **14.3** Linux AppImage. `E18`
- [ ] **14.4** Linux Flatpak. `E18` — bundles amd64/arm64 gerados no CI; marcar quando for instalado e aberto.
- [ ] ~~**14.5** Windows Installer.~~ `E18` — fora do escopo: Windows só portable (ADR 0020).
- [x] **14.6** Windows Portable. `E18` — `.zip` com `portable.txt`: dados em `data\` ao lado do executável.
- [ ] **14.7** macOS DMG. `E18` — DMG universal gerado no CI; marcar quando houver máquina para abrir.
- [x] **14.8** Builds para diferentes arquiteturas. `E18` — Linux e Windows amd64/arm64, macOS universal (release `v0.1.0-rc.1`).
- [x] **14.9** GitHub Actions. `E0` — `ci.yml` verde em Linux, Windows e macOS no repositório `chmenegatti/etcd-studio`.
- [x] **14.10** Releases automatizadas. `E18` — `release.yml` por tag; `v0.1.0-rc.1` publicada com 12 arquivos e `SHA256SUMS`.
- [x] **14.11** Versionamento semântico. `E18` — tags `vX.Y.Z[-rc.N]`, `CHANGELOG.md`, versão no binário.
- [x] **14.12** Verificação de atualizações. `E18` — desligada por padrão; só a API de releases.
- [x] **14.13** Atualização automática opcional. `E18` — AppImage e portable trocam o executável conferindo o SHA256; DEB/RPM/DMG baixam; Flatpak avisa.
- [ ] **14.14** Assinatura dos binários. `E18` — adiada: sem certificado; `SHA256SUMS` e instruções do SmartScreen/Gatekeeper (ADR 0020).
- [x] **14.15** Documentação de instalação. `E18` — `docs/INSTALACAO.md` e `docs/INSTALL.en.md`.

## 15. Diferenciais adicionais

> Recursos que não estavam no escopo original, mas elevam bastante o produto.
- [x] **15.1** **JSON Visual Editor** — editor visual para navegar e modificar estruturas JSON sem editar o texto; alternar entre modo visual e modo código. `E15`
- [x] **15.2** **Validação por Schema** — cadastrar JSON Schemas para validar configurações armazenadas no etcd; identificar campos obrigatórios, tipos incorretos e propriedades inválidas. `E15`
- [x] **15.3** **Dependency Viewer** — visualização gráfica de dependências entre configurações; relacionamentos entre serviços, aplicações e componentes. `E17`
- [x] **15.4** **Audit Trail** — registro local de operações do usuário: criação, alteração, exclusão, importação, exportação e sincronização. `E5`
- [x] **15.5** **Automação de operações** — rotinas reutilizáveis para operações recorrentes, como exportação, comparação de ambientes e sincronização de prefixos. `E17`
- [x] **15.6** **Change Preview** — antes de qualquer operação em lote, apresentar exatamente o que será criado, alterado ou excluído. `E5`
- [x] **15.7** **Workspace por projeto** — agrupar conexões, favoritos, layouts e configurações em workspaces independentes. `E16`
- [x] **15.8** **Templates de configuração** — modelos reutilizáveis de configurações para novos serviços e ambientes. `E16`
- [x] **15.9** **Documentação de chaves** — descrições, comentários e metadados auxiliares às chaves, armazenados localmente, sem alterar os valores no etcd. `E16`

## 16. Roadmap sugerido

| Fase | Entrega | Prioridade | Etapas no PLAN |
|------|---------|------------|----------------|
| 1 | Fundação, arquitetura e conexões | Essencial | E0–E2 |
| 2 | Explorador, CRUD e editor | Essencial | E3–E5 |
| 3 | Busca, importação, exportação e UX | Alta | E6–E8 |
| 4 | Diff entre ambientes e sincronização | Alta | E9–E10 |
| 5 | MVCC, administração e monitoramento | Média | E11–E14 |
| 6 | Automações e diferenciais avançados | Evolução | E15–E17 |
| — | Distribuição e release v0.1.0 | — | E18 |

## 17. Decisões técnicas obrigatórias

1. **Paginação real:** consultas por intervalos e revisões, sem carregar milhares de chaves indiscriminadamente.
2. **Movimentação segura:** o etcd não tem rename nativo; cópia e exclusão com controle de revisão e detecção de conflitos.
3. **Sincronização consistente:** comparar revisões e oferecer prévia antes de aplicar alterações em outro cluster.
4. **Histórico MVCC:** não prometer recuperação de dados já compactados.
5. **Performance:** editores pesados e múltiplos painéis não podem prejudicar o consumo de memória.
6. **Segurança:** credenciais sempre protegidas e produção claramente identificada.
7. **Sem dependência de serviços externos:** totalmente funcional offline, exceto pelas conexões com os clusters.
