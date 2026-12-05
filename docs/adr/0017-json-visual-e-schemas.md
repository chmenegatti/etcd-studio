# 0017 — Editor visual de JSON e validação por schema

- **Data:** 2026-12-05
- **Status:** aceita

## Contexto

A E15 pede duas coisas:

- um modo visual no editor, com uma árvore editável de objetos, arrays e tipos, que alterna com o modo código sobre o mesmo documento;
- JSON Schemas cadastrados e associados a prefixos ou padrões de chave, validados no editor, na importação e na sincronização (campos obrigatórios, tipos, propriedades inválidas).

Riscos do modo visual:

- **Reformatar o documento.** Um editor visual que reescreve o JSON inteiro a cada mudança troca indentação, ordem e números (`1.50` vira `1.5`, inteiros grandes perdem precisão). O diff da gravação fica ilegível.
- **Undo separado.** Se o modo visual tivesse um desfazer próprio, ele divergiria do editor de código.

Riscos da validação:

- **Validar só na interface.** A interface pode ser contornada pelo terminal (E14), pela importação ou pela sincronização.
- **Schemas que buscam `$ref` na rede.** Isso vaza nomes e trava a validação.

## Decisões

### Modo visual sobre o texto

- `jsonast.ts` lê JSON estrito (RFC 8259) guardando a posição de cada nó. Números ficam como foram escritos (`raw`).
- Cada edição visual é uma troca mínima no texto:
  - trocar um valor ou o nome de uma chave;
  - remover uma entrada, acertando a vírgula;
  - acrescentar uma entrada imitando o espaçamento das vizinhas;
  - trocar duas entradas de lugar.
- A troca é aplicada no CodeMirror (`handle.apply`). O documento é um só, o Ctrl+Z desfaz a edição visual como qualquer outra e o diff da gravação mostra só o trecho mudado. Documentos com CRLF têm as posições convertidas.
- A árvore é virtualizada (linhas de 30 px). Os três primeiros níveis abrem expandidos.
- O modo visual só aparece para JSON e até 2 MB. Acima disso, ou com JSON inválido, o editor fica no modo código e diz por quê.
- Chaves repetidas são avisadas na árvore, porque a última vence na leitura. Renomear para um nome que já existe no objeto é recusado.

### Schemas

- Validador: `santhosh-tekuri/jsonschema/v6`, com os drafts 4 a 2020-12 e `format` verificado (`AssertFormat`).
- **Nada vem da rede.** O loader recusa qualquer URL. Cada schema cadastrado é um recurso em `https://etcd-studio.local/schemas/<id>.json`, então um `$ref` alcança outro schema cadastrado pelo `$id` dele ou por `"<id>.json"`.
- Os schemas ficam em `schemas.json` no diretório de configuração (0600, gravação atômica). O arquivo:
  - entra no backup de configuração;
  - é relido quando o tamanho ou o mtime mudam, porque a restauração da configuração troca o arquivo.
- Limites:
  - 500 schemas, 1 MiB por schema e 50 regras por schema;
  - valores de até 8 MiB são validados;
  - 200 problemas por validação (com aviso de corte).
- O registro compila todos os schemas num compilador só: cada documento é lido uma vez e os `$ref` entre eles saem do cache. A lista mostra os erros dessa compilação.
- Ao salvar, o schema é compilado. O nome é obrigatório e único (sem diferenciar maiúsculas). Erros voltam como `invalid_argument` com `details.reason` (`schema_compile`, `schema_pattern`, `schema_name_taken`…), e o frontend traduz.

### Regras de associação

- Cada regra tem um padrão glob sobre a chave:
  - `*` casa dentro de um segmento;
  - `**` casa qualquer coisa, inclusive nenhum segmento em `/**/`;
  - `?` casa um caractere.
- A regra pode se restringir a ambientes (DEV/HML/PROD…) e a conexões. Sem restrição, vale para todas.
- O casamento é feito por programação dinâmica sobre (posição no padrão, posição na chave), então vários `*` ou `**` não explodem em combinações.
- Uma chave pode casar com vários schemas. Todos são validados e os problemas trazem o nome do schema.

### Modos avisar e bloquear

- **Avisar:** marca os problemas no editor e no Change Preview, e a gravação segue.
- **Bloquear:** o backend recusa. No `EditService`, `Save` e `Create` devolvem `schema_invalid` com a chave, o schema, o JSON Pointer e o problema traduzível (`code` e `param.*`). Isso vale para o editor e para o `put` do terminal, que grava pelo mesmo serviço. `Duplicate` valida o valor lido da origem contra os schemas do destino, antes da transação que compara a revisão lida, então o valor validado é o que é gravado.
- Um valor que não é JSON nem YAML válido, numa chave com schema em modo bloquear, também é recusado.

### Lotes: importação, restauração, sincronização, mover e renomear

- O plano do lote (`batch.Annotate`) valida cada linha de criar ou alterar cujo destino tem schema.
- Importação, restauração e sincronização já trazem o valor na linha. Mover e renomear não trazem: a prévia lê o valor da origem só das linhas cujo destino tem schema. A aplicação compara a revisão da origem com a da prévia, então o valor validado é o que será gravado. Se a origem mudou entre as duas leituras, a linha dá conflito ao aplicar.
- Uma linha que fere um schema em modo bloquear vira **pular** com o motivo `schema_invalid`, e as contagens são refeitas. Uma linha com aviso fica marcada.
- O Change Preview mostra o resumo ("N chave(s) pulada(s)…"), o primeiro problema de cada linha, e ordena puladas, depois avisos, depois o resto.
- A aplicação segue as regras do lote (E5): a linha pulada não entra na transação.

### Problemas com posição

- O modo bloquear vale mesmo além do teto de 200 problemas: o corte limita a lista, não a decisão.
- Só os erros-folha do validador viram problemas. Cada um tem um código: `required`, `type`, `additional_properties`, `enum`, `format`, `minimum`, `pattern`… Códigos desconhecidos caem em `other` com a mensagem do validador.
- A posição (linha e coluna em UTF-16, como no CodeMirror) vem de um scanner que mapeia JSON Pointer para posição no texto JSON, ou do `yaml.Node` no YAML. As posições só são calculadas quando há problema, numa passada linear (o cursor de linha e coluna só avança). `additional_properties` aponta para a chave; os demais, para o valor.
- YAML é validado como o JSON equivalente.

### Interface

- **Aba "Schemas"** (Preferências → Gerenciar schemas, ou a Command Palette):
  - lista, formulário e regras com chips de ambiente e conexão;
  - documento em editor JSON e importação de arquivo;
  - painel de teste, que lê uma chave de uma conexão, diz quais schemas ela usa hoje e valida um texto.
- A aba não é destacável e volta com a sessão.
- **No editor**, um selo mostra "válido" ou "N problema(s)" por schema. A lista leva à linha do problema; os schemas que casam e os quebrados abrem na aba. Os problemas aparecem como diagnósticos no código e como marcas nas linhas da árvore visual. O diff da gravação avisa quando há problemas em modo avisar.

## Consequências

- O modo visual nunca reformata: o que não foi tocado fica byte a byte igual, e números grandes ou com zeros à direita sobrevivem.
- Nenhum caminho de escrita do app (editor, terminal, duplicar, mover, renomear, importação, restauração, sincronização) grava um valor que fere um schema em modo bloquear. Escritas por fora do app (`etcdctl`, serviços) não são afetadas: o schema é uma proteção do app, não do cluster.
- `$ref` para URLs externas não funciona. O schema referenciado precisa ser cadastrado.
- A validação acontece no cliente a cada mudança no editor. Valores acima de 8 MiB não são validados, e a interface diz isso.
