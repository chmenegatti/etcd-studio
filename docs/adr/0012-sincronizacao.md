# 0012 — Sincronização entre ambientes

- **Data:** 2026-12-04
- **Status:** aceita

## Contexto

A E10 pede sincronizar uma chave, várias ou uma pasta inteira, sempre num só sentido (origem → destino), com estas garantias:

- prévia pelo Change Preview;
- confirmação explícita digitando o nome do destino;
- destino somente leitura bloqueado;
- conflito por revisão: se o destino mudou desde a comparação, a chave não é sobrescrita;
- relatório de concluídas e falhas, com registro no audit trail.

Critério: uma alteração no destino entre o diff e a sincronização é detectada como conflito, em teste de integração.

## Decisão

- **A sincronização parte da comparação** (ADR 0011). As linhas da comparação já têm a `mod_revision` de cada lado, e são essas revisões que entram no plano, não as de uma leitura nova. Assim, qualquer mudança feita depois do diff é percebida.
- **Prévia** (`EnvDiffService.PlanSync` → `batch.PlanSync`). Cada linha vira uma das ações abaixo, conforme o destino escolhido (com N lados, um destino por vez):
  - **criar**: a chave falta no destino;
  - **alterar**: os bytes diferem (pelo hash);
  - **excluir**: a chave só existe no destino e a opção "excluir do destino as chaves que não existem na origem" está ligada. Ela vem desligada; sem ela, essas chaves nem aparecem na prévia, a não ser que tenham sido marcadas (aí saem como "mantida").
  - Na montagem da prévia:
    - o valor da origem é lido de novo e precisa estar na revisão da comparação, senão a linha sai pulada (`source_changed`);
    - a revisão atual do destino é lida (só as chaves, sem valores) e precisa ser a da comparação, senão a linha sai pulada (`target_changed`).
  - **Origem pode ser um backup** (backup → cluster). Nesse caso o valor vem do arquivo, relido uma vez se não estiver na memória.
  - **Escolha das linhas**: as marcadas na lista, uma linha (botão no detalhe) ou todas as diferenças do filtro atual (situação e texto). Linhas idênticas só por campos ignorados só entram se forem marcadas, e então são gravadas, porque os bytes diferem.
  - Tetos: 100 mil chaves e 256 MiB de valores por sincronização, porque o plano guarda os valores até ser aplicado ou expirar. O teto de bytes é conferido duas vezes:
    - antes de ler, pelo tamanho visto na comparação;
    - durante a leitura, que para assim que passa do teto. Assim, valores que cresceram desde a comparação não acumulam GBs para só depois serem recusados.
  - Linha marcada duas vezes vira uma escrita só.
  - O valor gravado é o da origem lido na prévia, que é o mesmo da comparação, porque a revisão foi conferida. Uma mudança na origem depois da prévia não entra; para levá-la, é preciso comparar de novo.
  - O lease da origem não é copiado (leases são de cada cluster), então a chave no destino fica sem TTL.
- **Aplicação**: é a do lote (ADR 0007), sem código novo de escrita.
  - Criar compara `create_revision = 0`; alterar e excluir comparam `mod_revision` com a revisão vista na comparação.
  - Chave alterada depois da prévia falha como `conflict` e não é sobrescrita. As outras do grupo seguem, porque o grupo é refeito chave a chave.
  - Valores sobrescritos e excluídos no destino vão para o histórico local cifrado (`keepsValues` inclui `sync`).
  - O audit trail registra a operação na conexão de destino, com o tipo `sync`, o resumo "origem → destino" e cada chave com o resultado e a chave de origem (no campo `From`).
- **Proteções**:
  - destino somente leitura recusa já na prévia (`read_only`), e o menu mostra o destino desabilitado com o motivo;
  - destino arquivo não existe (backup não recebe escrita);
  - na mesma conexão, origem e destino na mesma pasta, ou uma pasta dentro da outra, são recusados (a escrita cairia dentro da origem);
  - aplicar exige **digitar o nome da conexão de destino**, em qualquer ambiente, não só em PROD (`BatchRequest.confirmName`). O texto digitado vai para `BatchService.Apply(planId, confirm)`, e o **backend confere**: sincronização, ou qualquer lote numa conexão PROD, com nome errado é recusada com `confirmation_required`. O texto errado não gasta a prévia;
  - a origem pode ser somente leitura, porque transações só de leitura passam.
- **Interface**:
  - caixa de marcação por linha, mais "marcar todas as carregadas";
  - menu "Sincronizar" com "Marcadas (N) → destino" e "Diferenças do filtro (N) → destino";
  - botão "Sincronizar → destino" no detalhe da linha;
  - comandos na palette.
  - A contagem do menu "Diferenças do filtro (N)" vem do backend, por destino, junto com a página de linhas (`RowPage.targets`: escritas e chaves só no destino). Com 3 ou mais ambientes, uma linha "diferente" pode já estar igual num dos destinos, e não entra na conta dele.
  - As linhas marcadas vão junto quando a aba é destacada ou volta (`TabSpec.state`), se couberem no estado levado (6 mil caracteres, dentro dos 8 KiB que o Go aceita). Se não couberem, a outra janela avisa quantas ficaram de fora.
  - A prévia mostra origem → destino em cada linha, a opção de excluir as chaves que sobram e uma nota sobre o conflito por revisão.
  - Depois de aplicar com alguma chave concluída, a comparação roda de novo, para a lista refletir o destino. Isso só acontece se o formulário ainda descreve a comparação mostrada; se ele foi editado depois, só aparece um aviso para comparar de novo, para não comparar outra coisa sem pedir.
  - O texto de conflito diz que a chave mudou desde que foi lida "no editor, na comparação ou na prévia" e que não foi sobrescrita.

## Consequências

- Teste de integração (`TestEnvDiffSyncDetectsConflicts`):
  - mudança no destino e na origem depois do diff: linhas puladas na prévia;
  - mudança no destino depois da prévia: `conflict` no relatório e no audit trail, sem sobrescrever, e a vizinha concluída;
  - a opção de excluir as chaves que sobram funciona;
  - destino somente leitura é recusado;
  - backup → cluster grava o valor do arquivo.
- No app real (DEV → HML, 2 linhas marcadas):
  - "Aplicar" ficou desabilitado até digitar "Local HML";
  - uma chave alterada por fora depois da prévia falhou como conflito;
  - a outra foi gravada;
  - a nova comparação passou de 995 para 994 diferentes, com 1 idêntica.
- Comparação de chaves avulsas (modo chaves) não sincroniza: ela não guarda revisões nem ID. Uma chave se sincroniza pelo modo pastas.
- Mudanças feitas entre o diff e a prévia nunca são gravadas. Para levá-las, é preciso comparar de novo, e a prévia diz isso.
