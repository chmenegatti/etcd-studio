# 0006 — Editor e escrita

- **Data:** 2026-11-25
- **Status:** aceita

## Contexto

A E4 transforma o visualizador em editor e traz as primeiras escritas no etcd. O risco principal é perder a alteração de outra pessoa (ou gravar um recorte de valor) sem perceber. O PLAN já fixava CodeMirror 6 (D4), formatação no backend (D5) e escrita sempre por `Txn` com comparação (D7).

## Decisão

- **Toda escrita é uma `Txn` com comparação** (`internal/explorer/write.go`):
  - salvar: `If mod_revision == carregada Then Put (WithIgnoreLease) Else Get`. Com revisão 0 (recriar uma chave excluída durante a edição), a comparação é a mesma de criar, e a chave vai pelo ID, então nomes que não são UTF-8 também funcionam. Se falhar, volta o valor atual, e o frontend abre o diff de três vias (original, seu texto, servidor) com as opções sobrescrever (nova comparação contra a revisão atual), recarregar, copiar o texto ou continuar editando;
  - criar: `If create_revision == 0`;
  - excluir: `If mod_revision == carregada` (no editor) ou `If create_revision > 0` (no menu, depois de confirmar). Usa `WithPrevKV` para o histórico;
  - duplicar: `If mod_revision(origem) == lida && create_revision(destino) == 0`, com até 3 tentativas se a origem mudar. Copia os bytes crus, então binário também se duplica. O lease não vai junto.
- **Binário não é editável por acidente.** O frontend não monta editor para binário nem para protobuf do Kubernetes (mostra hex). Mesmo assim, o backend relê a chave antes de salvar e recusa com `not_editable`. Valor maior que o limite de carga do editor (2 MiB) fica somente leitura, para nunca gravar um recorte. O backend também recusa esse caso (`value_too_large`).
- **Somente leitura** continua no `KV` da sessão: as quatro escritas devolvem `read_only` sem chegar ao etcd. Os botões somem, mas a garantia é do backend.
- **Validar, formatar e minificar** ficam em `internal/format/edit.go`:
  - JSON (`json.Indent`/`Compact`, mantém a ordem);
  - YAML (reemitido pelo nó do yaml.v3, mantém comentários; indentação mínima 2). Todos os documentos de um stream `---` são validados e formatados; com `Unmarshal`, só o primeiro seria lido, e formatar apagaria os demais;
  - TOML (passa pelo parser, então perde comentários e a ordem; o diff avisa);
  - XML (reindentação própria por tokens crus: mantém prefixos de namespace, comentários e instruções de processamento; texto com conteúdo fica numa linha). O escape é próprio: `xml.EscapeText` transformaria quebras de linha em `&#xA;`. Espaços só de indentação entre elementos e CDATA não são preservados, e o diff mostra isso antes de aplicar.

  Erros saem com linha e coluna e viram diagnósticos do CodeMirror. Há uma **rede de segurança**: a saída formatada precisa ser válida e, em YAML e TOML, decodificar para os mesmos dados (`reflect.DeepEqual`); senão, `format_unsafe` e nada é aplicado. O fuzz achou `!%21` virando `!!` no reemissor de YAML.
- **Visão formatada editável** (revisão da E7): na visão "Formatado" dá para editar e salvar direto. As edições ficam no editor formatado até salvar ou voltar para "Bruto". Ao voltar, elas passam para o bruto no estilo dele: JSON que estava numa linha só continua compacto (minificado pelo backend, sem mexer no texto dos números). Ao salvar daqui, o diff compara com o valor formatado, legível mesmo quando o original é compacto. Se o original era JSON compacto, o diálogo oferece "Salvar compacto (como o original)" e "Salvar formatado". O texto escolhido vai para o editor bruto antes de gravar; com conflito, as edições continuam lá, marcadas como não salvas.
- **Formatar, minificar, salvar e restaurar do histórico sempre mostram diff antes** (MergeView do `@codemirror/merge`). A formatação entra no editor como edição comum (Ctrl+Z desfaz).
- **Histórico local** (`internal/history`, SQLite puro Go em `data/history.db`): cada escrita bem-sucedida grava ação, revisões e os valores antes e depois **cifrados** (AES-256-GCM com a chave de dados do chaveiro). Sem chaveiro, o histórico fica desligado e nada vai ao disco. Guarda 100 entradas por chave e é apagado junto com a conexão. Falha no histórico não desfaz a escrita, que já aconteceu no cluster. É o histórico do que **este app** fez; as revisões MVCC de qualquer cliente são da E11.
- **Abas de chave ficam montadas** (escondidas) ao trocar de aba: o texto e o desfazer não se perdem. O indicador de não salvo vai para a aba, e fechar com alteração pede confirmação.
- **Quebras de linha**: valor com CRLF em todas as quebras mantém CRLF no editor (`EditorState.lineSeparator`, leitura por `sliceDoc`). Sem isso, a aba abria marcada como não salva e salvar trocava as quebras em silêncio. Quebras mistas são normalizadas para LF.
- **Mudança externa enquanto edita** não substitui o texto: aparece um aviso, e salvar cai no conflito. Sem edição pendente, o valor novo entra sozinho, como na E3. Uma resposta com revisão menor ou igual à da base atual é ignorada, porque pode ser uma leitura atrasada iniciada antes de salvar.
- **Pasta nova** é um nó virtual na árvore até a primeira chave (o etcd não guarda pastas vazias). Não se cria chave marcadora.
- Limites de mensagem: o cliente passa a enviar até 8 MiB (o padrão de 2 MiB impediria salvar um valor de 2 MiB). O limite que vale é o do servidor (`--max-request-bytes`), cujo erro vira `value_too_large`.

## Consequências

- Duas edições concorrentes geram conflito, nunca perda (teste `TestSaveConcurrentEditsConflict` e verificação no app).
- O histórico local depende do chaveiro. Em máquinas sem chaveiro, a interface explica que está desligado.
- TOML formatado perde comentários. A alternativa seria um formatador próprio que preservasse comentários, o que fica para depois se fizer falta.
