# 0007 — Lote, Change Preview e Audit Trail

- **Data:** 2026-11-25
- **Status:** aceita

## Contexto

A E5 traz operações sobre várias chaves de uma vez: excluir pastas inteiras, mover, renomear, arrastar e soltar. O risco do PLAN é o lote aplicado pela metade com relatório de "sucesso". O critério da etapa é que uma falha injetada no meio do lote apareça exatamente no relatório e no audit trail.

## Decisão

- **A prévia é o plano** (`internal/batch`). O backend lê as chaves e monta a lista de mudanças: criar, sobrescrever, excluir ou pular (com o motivo), guardando a `mod_revision` vista de cada chave. O plano fica no backend, com ID, por até 15 minutos e uso único. O frontend recebe a contagem e até 2.000 linhas (pulos primeiro), e `Apply(planId)` executa exatamente esse plano, sem reenviar listas. Mudar uma opção (sobrescrever, manter lease) gera outra prévia; uma resposta de prévia que chegue fora de ordem é descartada, e as opções mostradas são as do plano devolvido (é ele que será aplicado).
- **Pasta inteira** é expandida em chaves explícitas, lidas `KeysOnly` em páginas numa revisão fixa; não se usa `Delete` com prefixo. Chave criada na pasta depois da prévia não é tocada, e chave alterada depois dela falha com conflito. O teto é de 100 mil chaves por operação (`too_many_keys`). A raiz inteira não pode ser selecionada.
- **Aplicação em grupos com comparação**: 64 chaves por transação para excluir (1 comparação e 1 operação cada) e 32 para mover (2 comparações: origem na revisão vista e destino inexistente ou na revisão vista; e 2 operações: gravar o destino e excluir a origem). Os grupos ficam bem abaixo do `max-txn-ops` padrão (128).
  - Se um grupo falha, por comparação ou por limite do servidor (operações ou bytes), **ele é refeito chave a chave**, e o relatório diz exatamente qual chave falhou e por quê; as outras do grupo são aplicadas.
  - **Mover uma chave é atômico** (cópia e exclusão na mesma transação). O lote inteiro só é atômico quando cabe num grupo, e a prévia diz qual dos dois casos vale.
- **Valores excluídos pelo lote vão para o histórico local cifrado** (como na exclusão simples da E4). As exclusões usam `WithPrevKV`, e o serviço grava tudo numa transação (`history.RecordMany`), com a poda por chave rodando uma vez no fim. Sem chaveiro, nada é gravado. **Teto de 64 MB de valores por operação**: medi que excluir 60 MB alocava 450 MB e gravava 60 MB no histórico, então uma pasta de 1 GB passaria de 7 GB. Atingido o teto, o lote nem pede mais os valores ao etcd, e o relatório informa quantos valores não foram guardados. Assim dá para recuperar o conteúdo de uma pasta apagada.
- **Leitura recusada no grupo de mover** (ex.: o RBAC nega uma das origens) refaz a leitura chave a chave: só a origem recusada falha.
- **Compactação** no meio da leitura paginada da prévia (revisão fixa) vira o código `compacted` ("refaça a operação"). Antes caía no padrão do classificador e aparecia como "servidor indisponível".
- **Erros fatais** param a repetição chave a chave: indisponível, prazo esgotado, sem autenticação, cancelado, somente leitura. Depois de 3 falhas seguidas desse tipo, o resto do lote sai como **pulado com o motivo**. Permissão negada não é fatal, porque o RBAC do etcd é por prefixo e algumas chaves do grupo podem passar. Cada transação tem prazo de 10 s; sem ele, com o cluster fora do ar o cliente tentaria para sempre e o relatório nunca chegaria.
- **Classificação própria**: no lote, um erro que não é de transporte vira `internal` com a mensagem original. O fallback de `etcd.Classify` ("falha de conexão") é certo no diagnóstico de conexão, mas no lote faria uma falha de uma chave parecer queda do cluster.
- **Cancelar** (interromper no diálogo) cancela o contexto da chamada: o lote para entre grupos, e o que faltou sai como pulado (`canceled`). Como a promessa cancelada não traz o resultado, o relatório completo fica no audit trail.
- **Audit Trail** (`internal/audit`, SQLite em `data/audit.db`): uma linha por operação (conexão, nome, ambiente, tipo, resumo, duração, situação ok/parcial/falhou/interrompida, contadores) e uma por chave (ação, origem e destino, situação, código e mensagem de erro). **Nunca guarda valores**: funciona sem chaveiro (os valores ficam só no histórico local cifrado da E4). Guarda as últimas 2.000 operações, **com teto de 1 milhão de linhas de chave no total**: medi ~9 MB para uma exclusão de 100 mil chaves, então só o teto de operações permitiria ~18 GB. O registro **sobrevive à exclusão da conexão**, por isso registra nome e ambiente. As edições individuais (salvar, criar, excluir, duplicar) também entram. Gravar o registro não depende do contexto da chamada, porque a escrita já aconteceu no cluster.
- **Interface**: um diálogo único de Change Preview e relatório (`features/batch`), que importação e sincronização vão reutilizar. Em PROD, aplicar exige digitar o nome da conexão. Desde a E10, o backend também confere: `Apply(planId, confirm)` recusa com `confirmation_required`, e o texto errado não gasta a prévia (ADR 0012). A aba "Operações" no painel inferior mostra o audit trail, com busca por chave e só a conexão ativa. Pela árvore:
  - menus para pasta, chave e seleção múltipla;
  - `Del` exclui (uma chave sozinha usa a confirmação simples; pastas e várias usam o lote) e `F2` renomeia;
  - arrastar e soltar sobre uma pasta abre a prévia de mover; soltar uma pasta dentro dela mesma é recusado na interface e no backend (`invalid_move`).
- `internal/sqlitedb` concentra a abertura dos bancos locais (PRAGMAs, caminho escapado, `0600`), usada pelo histórico e pelo audit.

## Consequências

- O critério da etapa está coberto por teste com falha injetada numa chave do meio de 150, num grupo que também tem chaves válidas: a falha e um conflito aparecem exatamente no relatório e no audit trail. No app real, uma chave alterada entre a prévia e a aplicação falhou sozinha, e a operação ficou como "parcial" no painel.
- Excluir uma pasta não remove chaves criadas nela depois da prévia. Isso é intencional (só se aplica o que foi visto), e o diálogo explica.
- Mover para uma pasta que já tem as mesmas chaves pula tudo por padrão; sobrescrever é uma escolha explícita na prévia.
