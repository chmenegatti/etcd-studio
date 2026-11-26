# 0008 — Busca e filtros

- **Data:** 2026-11-25
- **Status:** aceita

## Contexto

O etcd só busca nativamente por chave exata, prefixo ou intervalo. A E6 pede busca por nome, caminho e conteúdo; parcial, exata, por regex, com e sem diferenciar maiúsculas; filtros por pasta, ambiente e conexão; várias conexões ao mesmo tempo; histórico, favoritos, navegação e exportação. Os critérios: cancelar em menos de 200 ms, 3 clusters com resultado agrupado e testes com 100 mil chaves.

## Decisão

- **Varredura no backend** (`internal/search`), sempre num escopo (pasta), numa revisão fixa e com dois tetos por conexão: chaves varridas (padrão 500 mil) e resultados (padrão 2 mil). O frontend só recebe resultados: caminho, trecho do conteúdo com a posição do que casou, tamanho e revisão.
- **Leitura mínima**: nome e caminho leem só chaves (`KeysOnly`, páginas de 1.000). Conteúdo lê os valores em páginas de 200, para cancelar rápido. "Começa com" no caminho, diferenciando maiúsculas, vira **leitura por intervalo**: a busca por prefixo é nativa e o teste prova que faz uma leitura só.
- **Comparação**: contém, exata, começa com, ou regex RE2 (`regexp`: tempo linear, sem retrocesso catastrófico; o padrão tem no máximo 1.000 caracteres). Sem diferenciar maiúsculas, compara em minúsculas. Quando a conversão muda o tamanho em bytes (ex.: "İ"), o resultado vem sem destaque, em vez de destacar o trecho errado; o fuzz cobre esse caso.
- **Conteúdo** só de valores de texto. Binário, protobuf do Kubernetes e valores vazios ficam de fora, e de valores maiores que 1 MiB só se lê o começo. Para decidir se é texto, a busca usa `IsText`, não `format.Detect`, que rodaria os parsers de JSON, YAML e TOML em cada valor: com 100 mil chaves, isso levava 22,8 s e caiu para 2,5 s.
- **Cancelamento**: o contexto vai para cada leitura (o gRPC aborta a que estiver em andamento) e é conferido a cada 64 chaves dentro da página. Medido com cancelamento vindo de fora e leitura em andamento: para em 0,1 a 0,3 ms.
- **Várias conexões** (`SearchService`): uma goroutine por conexão, com os mesmos tetos, num contexto que sobrevive à chamada (o Wails cancela o contexto da chamada quando ela retorna). Os resultados chegam pelo evento `search:update`, por conexão: só os novos, agrupados a cada página ou a cada 200 ms. O fim vem como `done`, `canceled` ou `error`, e uma conexão fechada ou com erro não derruba as outras. O frontend guarda os eventos que chegam antes de `Start` responder.
- **Tetos máximos** no backend: 20 milhões de chaves varridas e 50 mil resultados por conexão. Pedir mais do que isso é cortado, porque os resultados ficam em memória para exportar e vão todos ao frontend.
- **Compactação** no meio da varredura vira `compacted` ("refaça a operação"), não "servidor indisponível". Há teste que compacta de verdade durante a varredura.
- **Filtros**: a pasta vira o escopo da busca. Ambiente e conexão são escolhidos na tela: marcar um ambiente marca todas as conexões abertas dele. O ambiente escolhido vai para o histórico, para a pesquisa poder ser refeita igual.
- **Histórico e favoritos** em `searches.json`: 30 recentes, sem repetir a mesma pesquisa (uma repetida sobe para o topo), e até 200 favoritas com nome. Ficou um JSON, e não o SQLite que o PLAN D9 previa para pesquisas: guarda só o texto e as opções das pesquisas, e um arquivo pequeno basta.
- **Exportação**: JSON ou CSV de uma busca que ainda está em memória (o backend guarda as 8 últimas). As células de CSV que começam com `= + - @` ganham um apóstrofo na frente, porque chaves e valores vêm do cluster e `=cmd|...` viraria fórmula ao abrir na planilha.
- **Interface**: aba "Busca" (`Ctrl+Shift+F`, botão na barra superior, ou "Buscar nesta pasta" no menu da árvore). Resultados agrupados por conexão numa lista virtualizada, com o trecho destacado. `↑ ↓` navegam, `Enter` abre, e `F3` / `Shift+F3` abrem o próximo ou o anterior **de qualquer aba**. O atalho é global: na primeira versão ele dependia da aba de busca, que deixa de estar montada quando a chave abre, então só funcionava uma vez. Dentro do editor, o F3 continua sendo o "buscar próximo" do CodeMirror. A exportação sai na ordem das conexões pedidas.

## Consequências

- O custo é proporcional ao escopo: buscar no keyspace inteiro de um cluster grande para no teto, e a interface avisa ("limite atingido") e sugere refinar a busca. Não há índice: a busca por conteúdo é uma varredura, como o PLAN §3.2 previa.
- Medido com 100 mil chaves no etcd embutido: nome em ~0,45 s; conteúdo em ~2,5 s.
