# 0013 — Histórico e MVCC

- **Data:** 2026-12-04
- **Status:** aceita

## Contexto

A E11 pede:

- a linha do tempo da chave;
- os valores por revisão;
- comparar revisões;
- restaurar uma versão, com comparação antes;
- exportar as versões;
- um aviso de compactação (PLAN §3.3).

O histórico local do app (ADR 0006) só tem o que o próprio app gravou. A linha do tempo da E11 lê o que o **etcd** guarda: inclui mudanças feitas por outros clientes e some com a compactação.

O etcd não tem "listar versões de uma chave". O que existe:

- `Get(key, WithRev(r))`, que devolve a chave como estava na revisão `r`;
- `Watch(key, WithRev(r))`, que reenvia os eventos desde `r`.

## Decisão

- **Pacote `internal/mvcc`**, só leitura, sobre uma interface `Store`: `Get` pelo KV da sessão, `Watch` e `RequestProgress` pelo cliente. Não fala com o Wails.
- **Linha do tempo por `Get` com `WithRev`** (§3.3). A anterior de uma versão está em `mod_revision - 1`. A caminhada desce de versão em versão até `create_revision`. As versões vão sem valor: revisão, criação, `version`, lease, tamanho, formato e SHA-256 curto. O valor só é lido quando a versão é aberta. Páginas de 50.
- **Incarnações anteriores** (chave excluída e recriada):
  - antes de `create_revision` a chave não existia, então `Get` não acha a anterior;
  - achar a exclusão exige varrer eventos com `Watch` desde a revisão compactada até a criação. Pode ser caro em clusters com muita revisão retida;
  - por isso a varredura só acontece quando o usuário pede ("Procurar versões anteriores"). A página volta com `needsScan` e a revisão onde parou;
  - exceção: se a chave está excluída agora, a primeira página já varre (sem isso não haveria nada para mostrar);
  - o fim da varredura é detectado por `RequestProgress` (o servidor só responde quando o watcher alcançou a revisão atual), pedido a cada 200 ms. Teto de 20 s, com o erro `timeout`;
  - a exclusão aparece como uma linha própria ("Excluída nesta revisão") e a incarnação anterior vem abaixo, separada.
- **Compactação nunca vira erro genérico**:
  - o etcd não informa num `Get` até onde compactou. `CompactRevision` faz uma busca binária com `WithRev` + `CountOnly` (cerca de 30 leituras baratas) e acha a menor revisão legível;
  - na linha do tempo, chegar numa revisão compactada encerra a caminhada com `compacted = X`, e a UI mostra "Histórico anterior à revisão X foi compactado";
  - a versão vigente na revisão compactada continua legível, e aparece;
  - num valor pedido diretamente (`ValueAt`, comparação, restauração), o erro `compacted` traz a mesma frase e a revisão no detalhe.
- **Comparar revisões** (`CompareRevisions(a, b)`, 0 = atual): devolve os valores e o diff estrutural de JSON/YAML, o mesmo do Environment Diff (ADR 0011), sem campos ignorados. A UI mostra o texto lado a lado (`@codemirror/merge`) ou a tabela estrutural, com as revisões nos cabeçalhos.
  - Clicar numa versão a compara com a atual.
  - Marcar duas versões as compara entre si, com a mais antiga à esquerda.
- **Restaurar com comparação** (`Revert`): só a partir da comparação "versão × atual".
  - Grava os **bytes exatos** da versão, inclusive binário, por `Txn`. A comparação é com a `mod_revision` atual que a própria comparação leu: se a chave mudou depois, vira conflito e nada é gravado. A UI avisa e refaz a comparação com o valor atual.
  - Chave excluída: compara `create_revision = 0` (só recria se continuar excluída).
  - O lease atual é preservado (`WithIgnoreLease`). O lease da versão antiga não volta, porque pode já ter expirado.
  - Restaurar um valor igual ao atual é recusado.
  - Somente leitura é recusado no backend.
  - Em PROD é preciso **digitar o nome da conexão**, e o backend confere (`confirmation_required`).
  - Fica no histórico local cifrado e no audit trail com a ação `revert`.
- **Exportar versões** (`ExportVersions`): JSON em fluxo com gravação atômica.
  - Campos: chave (texto e base64), conexão, ambiente e data.
  - Por versão: metadados, SHA-256 completo e valor, como texto se for UTF-8 e senão em `valueBase64`. Exclusões entram como marcas.
  - No fim: `revision`, `compacted` e `truncated`.
  - Inclui incarnações anteriores (até 20 varreduras).
  - Teto de 1000 versões ou 64 MiB de valores.
- **Alterações de uma pasta** (`Changes`, item 6.2): `Watch(prefixo, WithRev(from))` até a revisão atual.
  - Sem `from`, olha as últimas 1000 revisões. `from` compactado é ajustado para depois da compactação, com aviso.
  - Até 500 eventos por página, sem cortar uma revisão no meio (uma `Txn` fica inteira). "Carregar mais" continua de onde parou.
  - Cada linha mostra criada / alterada (vN) / excluída. Clicar abre a chave já com a linha do tempo.
- **Interface**:
  - painel "Linha do tempo (etcd)" na aba da chave, ao lado do histórico local. Um painel por vez, e o estado vive em `stores/timeline` por aba, para os menus poderem abrir a chave já com o painel;
  - botão na barra da aba, item no menu "…", comandos na palette;
  - "Linha do tempo (etcd)" no menu de chave da árvore e da vista de diretório;
  - "Alterações recentes (etcd)" no menu de pasta.

## Consequências

- Testes de integração com etcd embutido:
  - `internal/mvcc`: caminhada por duas incarnações (com exclusão), paginação, chave excluída agora, `CompactRevision`, aviso de compactação, alterações de pasta com teto na fronteira de revisão e com `from` compactado;
  - `service`: linha do tempo, valor por revisão, comparação estrutural, restauração (confirmação em PROD, somente leitura, conflito, igual ao atual, binário byte a byte, recriar chave excluída), histórico local `revert`, exportação com base64 e incarnações, alterações e compactação.
- Testes do frontend: página e varredura, chave excluída, seleção de duas versões, restauração em PROD com nome digitado e conflito refazendo a comparação, alterações da pasta abrindo a chave com a linha do tempo.
- No app real, no etcd dev, uma chave com 3 versões, uma exclusão e mais 2 versões:
  - a primeira página mostrou rev 11 (atual) e rev 10 (criada);
  - "Procurar versões anteriores" trouxe a exclusão na rev 8 e as revs 7, 6 e 5;
  - o diff estrutural rev 6 × atual mostrou `/db/host` e `/replicas`;
  - restaurar gravou a rev 12 com o mesmo hash da rev 6;
  - a chave com compactação na rev 3 mostrou "Histórico anterior à revisão 3 foi compactado";
  - as alterações da pasta listaram os 7 eventos.
- A varredura de incarnações e de pastas custa no servidor (ele lê as revisões retidas do intervalo). Por isso tem teto de tempo e só roda quando pedida.
- Revisões compactadas não voltam. O app só diz até onde há histórico.
