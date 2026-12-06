# 0018 — Workspaces, templates e documentação de chaves

- **Data:** 2026-12-05
- **Status:** aceita

## Contexto

A E16 pede três coisas:

- workspaces por projeto, com conexões, favoritos, layouts, schemas e configurações independentes;
- templates de configuração com variáveis (`{{service}}`, `{{env}}`) que criam conjuntos de chaves, sempre pelo Change Preview;
- documentação de chaves (descrição, comentários, dono, tags), guardada localmente e exportável com o workspace, nunca no etcd.

Riscos:

- **Migração.** Mover os arquivos de quem já usa o app para uma pasta nova pode perder dados se algo falhar no meio.
- **Estado preso no backend.** Sessões abertas, watches do terminal, janelas destacadas e o coletor do monitor pertencem às conexões do workspace atual. Trocar sem fechar tudo vaza conexões ou grava a sessão de um workspace no outro.
- **Dados por conexão.** Senhas no chaveiro, histórico local, audit trail e séries do monitor são chaveados pelo ID da conexão. Restaurar o mesmo backup em dois workspaces produz o mesmo ID nos dois, e apagar a conexão num deles não pode apagar os dados do outro.
- **Templates como porta lateral.** Um template que grava direto escapa do Change Preview, dos schemas em modo bloquear, da digitação do nome em PROD e do audit trail.

## Decisão

### Workspaces

- `internal/workspace.Manager` guarda a lista em `workspaces.json` no diretório de configuração.
- **O workspace padrão usa o próprio diretório de configuração.** Não há migração: quem já usava o app continua com os mesmos arquivos. Os outros ficam em `workspaces/<id hex>/`.
- Arquivos por workspace: `settings.json`, `connections.json`, `keyprefs.json`, `session.json`, `diff-ignores.json`, `searches.json`, `terminal.json`, `schemas.json`, `templates.json`, `keydocs.json`.
- Ficam globais, por máquina: `known_hosts`, chaves importadas, o chaveiro e os bancos (`history.db`, `audit.db`, `monitor.db`), todos chaveados pelo ID da conexão.
- Cada store recebe o caminho como `func() string` e o resolve a cada operação. Trocar o workspace muda só o diretório ativo do `Manager`, sem recriar serviços.
- O caminho é fixado no começo de cada operação, sob o mutex do store, e vale até o fim. Uma troca entre a leitura e a gravação não grava o conteúdo de um workspace no arquivo do outro.
- Criar pede nome único (sem diferenciar maiúsculas, até 60 caracteres; descrição até 500). Pode começar com as preferências do atual (tema, idioma, editor), mas sempre sem conexões. Teto de 50 workspaces.
- Um `workspaces.json` corrompido vai para `.bak` e o app volta ao padrão.

### Trocar de workspace

1. O frontend grava a sessão (`flushSession`) e suspende a gravação automática até a recarga. Os avisos de desconexão da troca gravariam as abas do workspace antigo no novo. Se a troca falha ou o usuário desiste na pergunta, a gravação volta.
2. `WorkspaceService.Switch(id, force)` confere se há editores com alterações não salvas (o mapa de sujos do `WindowService`, que cobre a janela principal e as destacadas). Se houver e `force` for falso, devolve `confirmation_required` com o motivo `unsaved`, e o frontend pergunta.
3. Saída: fecha as janelas destacadas, para os watches do terminal e fecha todas as sessões etcd.
4. O diretório ativo muda e é gravado.
5. Entrada: o monitor é reconfigurado com as preferências do novo workspace.
6. O evento `workspace:changed` faz o frontend recarregar a página, que lê tudo de novo (conexões, preferências, sessão, schemas, templates, documentação).

Recarregar é mais simples e mais seguro do que limpar cada store do frontend à mão: nada do workspace anterior sobra em memória.

### Mover conexão entre workspaces

- `MoveConnection` grava primeiro no destino e só depois remove da origem, mantendo o ID. Favoritos, chaves fixadas e documentação vão junto. A sessão aberta é fechada.
- Como o ID é o mesmo, senha, histórico, audit trail e monitor continuam valendo sem cópia.
- Mover e excluir tiram a conexão da interface do mesmo jeito: a confirmação avisa quantas abas têm edição não salva e quantas janelas destacadas da conexão serão fechadas; depois as janelas fecham, as abas saem, a árvore e a conexão ativa são limpas.

### Excluir

- Pede o nome digitado. O padrão e o ativo não podem ser excluídos.
- Apaga a pasta do workspace e os dados globais das conexões dele (senhas, histórico, séries do monitor) **só quando o ID não aparece em nenhum outro workspace**. A mesma regra vale ao excluir uma conexão: com o ID em outro workspace, o chaveiro, o histórico e o monitor ficam.

### Templates

- `internal/tmpl`: um template tem nome, descrição, variáveis (nome, rótulo, padrão, obrigatória, formato regex) e entradas (chave e valor), em `templates.json` do workspace.
- Sintaxe:
  - `{{nome}}` troca pelo valor;
  - `{{nome|json}}` troca pelo valor escapado como string JSON (sem aspas), para valores dentro de JSON;
  - `\{{` é um `{{` literal.
- Variáveis embutidas: `{{env}}` (ambiente da conexão) e `{{connection}}` (nome). Uma variável declarada com o mesmo nome vence.
- Variável usada sem declaração (e que não é embutida) é recusada ao salvar. Obrigatória vazia, valor fora do formato (ou com mais de 4096 caracteres), chave vazia depois de renderizar e duas linhas que geram a mesma chave são recusadas ao aplicar, com a linha no erro.
- Limites: 200 templates, 500 entradas, 50 variáveis, 1 MiB por valor e 8 MiB no total. Valem no texto do template e de novo depois de trocar as variáveis, porque cada `{{x}}` pode virar até 4096 caracteres.
- `{{x|json}}` escapa só o que o JSON exige (`<`, `>` e `&` ficam como estão).
- **Aplicar passa pelo mesmo caminho dos lotes.** `TemplateService.Plan` renderiza e monta um `batch.PlanPut` do tipo `template`. O plano recebe a anotação de schema e vai para o Change Preview: chave já existente com o mesmo valor sai pulada, com outro valor sai como conflito (ou sobrescrita, com a opção ligada), schema em modo bloquear pula a chave, PROD pede o nome digitado, e o audit trail registra a operação.
- Antes da prévia, o diálogo mostra as chaves e os valores renderizados (`Render`, sem tocar no etcd).
- "Criar template desta pasta" lê as chaves da pasta (até 500) e monta um rascunho com a variável `base` no lugar do prefixo. Os valores entram escapados (`\{{`), para que um `{{` existente não vire variável. Chaves binárias ou grandes demais ficam de fora e são listadas.

### Documentação de chaves

- `keydocs.json` do workspace: conexão → ID da chave (ou da pasta) → descrição, dono, tags, comentários (texto e data) e data de alteração.
- Nunca vai para o etcd. Entra no backup de configuração e se move com a conexão. Excluir a conexão apaga a documentação dela.
- Mover e renomear pelo app levam a documentação: a de cada chave concluída e a da pasta de origem quando ela fica vazia (nenhuma chave dentro pulada ou com falha, lote não interrompido). Se o destino já tem documentação, as duas ficam. Excluir a chave mantém a documentação, para o caso de ela ser recriada.
- Limites: descrição de 10 mil caracteres, dono de 200, 20 tags de 40, 200 comentários de 5 mil. Um documento vazio sai do arquivo.
- Na interface: painel "Documentação" no editor da chave, diálogo para pastas (menu da árvore), marcador na árvore com a descrição no tooltip e a aba "Documentação" da conexão, com busca por texto, dono e tag.

## Consequências

- Quem já usava o app não percebe a mudança até criar o segundo workspace. O seletor no topo só mostra o nome quando há mais de um.
- Trocar de workspace fecha as conexões abertas e recarrega a interface. É o custo de não deixar estado de um projeto vazar para o outro.
- Os bancos locais continuam únicos por máquina. O audit trail de um workspace aparece no outro se a conexão for a mesma, o que é desejável: é o mesmo cluster.
- Templates não criam um caminho novo de escrita: tudo o que vale para importação e sincronização vale para eles.
