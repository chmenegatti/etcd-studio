# 0011 — Environment Diff

- **Data:** 2026-12-04
- **Status:** aceita

## Contexto

A E9 pede comparar pastas inteiras e chaves avulsas entre quaisquer conexões abertas (DEV×HML, HML×PROD, N ambientes), e também um backup com o cluster atual. Cada chave entra numa de quatro situações: só na origem, só no destino, diferente ou idêntica. As visões são a matriz chave × ambiente, lado a lado, inline e diff estrutural de JSON. Campos podem ser ignorados (JSON Pointer com curingas), e o relatório sai em HTML, JSON, CSV e Markdown.

Critério: um diff de pastas com 10 mil chaves em 2 clusters termina sem carregar valores iguais no frontend, e campos ignorados não geram diferença.

## Decisão

- **Motor no backend** (`internal/envdiff`), sem dependência do serviço nem do Wails.
  - Cada lado é uma `Source` ordenada pela chave relativa à pasta do lado. Assim `/app/dev/x` encontra `/app/hml/x`.
    - `NewEtcdSource` lê páginas de 256 chaves (com valor) numa **revisão fixa**, a da primeira página, numa goroutine com folga de 2 páginas.
    - `NewEntriesSource` serve um arquivo já lido. Chave repetida: vale a última.
  - `Run` faz um **merge de N fluxos** ordenados. A memória durante a leitura é constante: de cada valor ficam só o **SHA-256** e os metadados (revisão, versão, tamanho), e o valor é descartado em seguida.
  - Cada linha é guardada compacta: situação em código e 32 bytes por lado (revisão, versão, tamanho, 8 bytes do hash). A forma com textos só é montada ao paginar ou exportar. Com 2 lados, a linha ocupa cerca de 140 bytes mais a chave, em vez de passar de 250.
  - O resultado guarda só linhas, sem valores: até 500 mil linhas com diferença e 200 mil idênticas. Acima disso, a linha é contada mas não guardada, e `Truncated` avisa.
  - Andamento a cada 500 linhas. Cancelável por contexto entre páginas.
  - Com N lados, o primeiro é a **origem**. As células dos destinos são `same`, `differs`, `missing` ou `only`. A linha fica:
    - `onlySource` se falta em algum destino;
    - `onlyTarget` se falta na origem;
    - `different` se algum destino difere;
    - `identical` nos demais casos.
- **Campos ignorados**
  - Regra `{prefix, pattern}`:
    - `prefix` vazio vale para tudo;
    - senão, vale para as chaves relativas que começam por ele, o que permite salvar regras por pasta;
    - `pattern` é um JSON Pointer em que `*` casa um segmento e `**` casa zero ou mais. Só o segmento que é exatamente `*` ou `**` é curinga. Um campo chamado `*` se escreve `~2` (extensão nossa, no estilo de `~1` para `/`), e o caminho que o diff estrutural gera já sai assim.
  - No máximo 4 `**` por padrão: cada um multiplica as tentativas de casamento.
  - Quando há regra para a chave, o valor (JSON, ou YAML normalizado por ida e volta em JSON, até 4 MiB) é podado, serializado de forma canônica e ganha um segundo hash.
  - Números entram pelo **valor exato**, numa forma canônica de texto (dígitos sem zeros nas pontas e expoente): `1`, `1.0` e `1e0` são iguais. Não há `float64` no caminho, então IDs grandes que diferem na última casa continuam diferentes. O diff estrutural usa a mesma regra, para que hash e tela concordem.
  - A linha é idêntica se os hashes crus ou os hashes podados são iguais. No segundo caso, ela é marcada `ignored` e a tela mostra "iguais ignorando campos (*)".
  - As regras ficam em `diff-ignores.json`: no máximo 200, pattern começando com `/`, sem repetidas.
- **Valores só sob demanda**
  - O frontend recebe só páginas de linhas: `Rows`, com até 1.000 por página, filtro por situação e por texto.
  - Ao abrir uma linha, `Values` relê a chave em cada lado:
    - etcd: leitura nova, e `changed` se a revisão não é mais a da comparação;
    - arquivo: do mapa em memória.
  - `Values` devolve também o diff estrutural de cada destino com a origem. O diff estrutural tem mudanças adicionado/removido/alterado (números comparados por valor), com até 2.000 mudanças, e cada mudança diz se foi ignorada. O botão "Ignorar este campo" grava a regra.
  - "Ignorar este campo" pergunta onde a regra vale: em todas as chaves, só nas chaves da pasta da linha, ou só naquela chave (prefixo = a chave). No modo chaves avulsas, a regra vale em todas.
  - Quando os textos diferem e não há mudança de conteúdo fora dos campos ignorados, a tela diz que a diferença é só de formatação (ordem dos campos, espaços, números escritos de outro jeito).
  - O serviço guarda as 4 últimas comparações. O evento `envdiff:update` sai no máximo a cada 200 ms.
  - Ao fim de toda comparação, o contexto é cancelado. Sem isso, um erro num lado deixaria a leitura dos outros lados presa até a comparação sair da lista.
  - O filtro de texto espera 200 ms sem digitação. Resposta de um pedido de linhas anterior é descartada.
- **Chaves avulsas** (`CompareKeys`): uma chave por conexão, com nomes livres (ex.: `/app/dev/db` × `/outro/nome`). Usa só as regras globais.
- **Backup × cluster**: o lado pode ser um arquivo.
  - `.etcdstudio` passa pela validação de integridade da E7 (`ReadStudio`).
  - JSON/YAML/TOML/.env/.properties passam pelo mapeamento da importação.
  - A chave do arquivo é cortada pela pasta escolhida, como num cluster.
- **Relatórios** (`Export`) **sem valores**: chave, situação e, por lado, estado, revisão, tamanho e prefixo do hash. Opção "só as diferenças".
  - HTML standalone (CSS embutido, tema escuro, `html.EscapeString`);
  - Markdown com `|` escapado;
  - CSV com proteção contra fórmula;
  - JSON.
  - Gravação atômica e **em fluxo**: as linhas vão uma a uma para o arquivo, sem montar o relatório na memória. Pode ser cancelada pelo contexto.
- **Frontend**: aba própria (`diff`), que pode ser destacada e entra na sessão. É aberta por Ctrl+Shift+D, pela palette ou pelos menus da conexão, da pasta e da chave, já preenchida.
  - A matriz é virtual (`@tanstack/react-virtual`): só as linhas visíveis existem no DOM.
  - A aba destacada (ou que volta para a principal) leva junto o formulário, o filtro, a visão e o ID da comparação, em `TabSpec.state`. Esse campo não entra na identidade da aba nem na sessão. A aba de busca (E6) usa o mesmo campo: leva o formulário e, se já havia busca, busca de novo na outra janela, porque os resultados só existem na janela que buscou. A outra janela retoma com `Status(diffId)`, sem comparar de novo. Se a comparação já saiu da memória, fica só o formulário.
  - Lado a lado usa `MergeView` e inline usa `unifiedMergeView` (CodeMirror), ambos só leitura.

## Consequências

- 10 mil chaves × 2 clusters embutidos em ~70 ms no teste, que confere que nenhum valor aparece nas linhas nem no andamento. No app real, 1.000 × 998 chaves em ~100 ms: 995 diferentes, 5 só na origem e 3 só no destino. Ao ignorar `/deployedAt` pelo diff estrutural, sobraram 10 diferentes e 985 idênticas (*). A lista tinha 26 linhas no DOM.
- Comparação lê os valores uma vez, e só para hashear. O custo é rede e CPU de SHA-256, não memória.
- Linhas acima dos tetos não aparecem na lista, mas entram nas contagens. É preciso estreitar a pasta.
- Regras são globais ao app, não por conexão. A pasta da regra é relativa, então vale igual para `/app/dev/` e `/app/hml/`.
- Os valores de um lado arquivo ficam na memória (para abrir linhas sem reler) só até 64 MiB. Acima disso, abrir uma linha relê o arquivo, o que é lento em backups grandes, mas não prende memória.
- A sincronização (E10) vai partir das linhas desta comparação.
