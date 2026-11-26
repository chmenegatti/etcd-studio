# 0009 — Importação, exportação e backup

- **Data:** 2026-11-25
- **Status:** aceita

## Contexto

A E7 pede:

- exportar chaves, várias chaves ou pastas inteiras em JSON, YAML e num formato próprio com metadados, revisões e checksums;
- importar JSON, YAML e arquivos de configuração, com prévia, detecção de conflitos e estratégia de sobrescrita;
- fazer backup de prefixos e das configurações do app, restaurar e validar a integridade.

Critérios: exportar e reimportar devolve o mesmo conteúdo, inclusive binário; arquivo adulterado é recusado.

## Decisão

- **Formatos** (`internal/transfer`), todos gravados em fluxo, sem montar o arquivo em memória. O arquivo é escrito num temporário e só aparece no caminho final se tudo der certo (`fsutil.WriteAtomic`).
  - **JSON e YAML**: um mapa plano de chave completa para valor. Valor que não é UTF-8 vai como `{"$base64": "..."}`; chave que não é UTF-8, como `"$base64:..."`.
  - O YAML é **escrito à mão**: chaves e valores de uma linha vão como string JSON, que também é string YAML com aspas duplas, e os caracteres que o YAML proíbe crus (DEL, controles C1, `U+FFFE`/`U+FFFF`) vão como `\uXXXX`. Chave com mais de 1.000 caracteres usa a forma explícita `? chave`. Texto de várias linhas "limpo" vai em bloco literal `|`, `|-` ou `|+`, para continuar legível. O fuzz achou três casos em que o yaml.v3 não devolvia o mesmo texto (quebra de linha no começo do valor, `0x7f`, chave longa), e por isso a escrita é própria.
  - **`.etcdstudio`** (JSON): cabeçalho com app, data, conexão, ambiente, revisão da leitura e prefixos. Cada entrada traz a chave (ou `keyBase64`), o valor em base64 (exato), o SHA-256 do valor, `create_revision`, `mod_revision`, `version` e `lease`. No fim vêm a contagem e o **SHA-256 do arquivo**, calculado sobre cada chave e valor com o tamanho na frente, na ordem.
- **Validação** (`ReadStudio`): formato, versão, contagem, SHA-256 de cada valor e do arquivo. Qualquer divergência recusa o arquivo **inteiro** com o código `integrity` e a chave que falhou: valor trocado, valor e checksum da entrada trocados juntos, chave renomeada, entrada removida, ordem trocada, contagem errada ou arquivo truncado. Nada é importado de um arquivo que não confere. A inspeção (`Inspect`) faz a mesma validação antes de qualquer prévia e mostra a origem do backup.
- **Arquivos de configuração viram chaves**:
  - `.env`: `export`, aspas e comentários;
  - `.properties`: continuação de linha, escapes e `\uXXXX`; pontos podem virar pastas;
  - `.toml`;
  - JSON e YAML **aninhados**: objetos viram pastas, números mantêm o texto original, listas viram JSON numa chave, `null` vira vazio.

  JSON e YAML detectam sozinhos se o arquivo é um mapa de chaves completas (como a exportação) ou uma árvore, e o usuário pode escolher. Chave repetida no arquivo: vale a última.
- **Importar = Change Preview do lote** (`batch.PlanPut`): chave nova é criada (`create_revision == 0`); existente com valor igual é pulada; existente com valor diferente é **sobrescrita com comparação** da revisão vista na prévia, ou pulada na estratégia "só novas". "Pular" e "só novas" do PLAN são o mesmo comportamento. Mudou depois da prévia, é conflito. Os valores sobrescritos vão para o histórico local (antes e depois), dentro do teto de 64 MB por operação da E5. Leases do arquivo não são recriados (o lease original não existe no destino).
- **Restaurar** = importar um `.etcdstudio`, com opção de trocar o prefixo (restaurar em outro lugar). Fica no audit trail como `restore`; importar fica como `import`, e exportar, como `export`, com o SHA-256 do arquivo no aviso.
- **Backup das configurações do app**: preferências, conexões sem segredos, favoritos, pesquisas e o `known_hosts` do app, num arquivo com SHA-256. Senhas e chaves privadas ficam no chaveiro e não entram. Restaurar valida antes e guarda os arquivos atuais com o sufixo `.antes-da-restauracao`.
- **Verificação no app real**: o diálogo de arquivo do GTK4 roda pelo portal do sistema e não é alcançável por automação. O roteiro de desenvolvimento (`ETCD_STUDIO_SCRIPT`) pode definir o caminho em `__ETCD_STUDIO_TEST_PATH`; fora do roteiro, o diálogo abre sempre.

## Consequências

- Exportar e reimportar devolve os mesmos bytes nos três formatos, inclusive binário, CRLF, controles e chaves que não são UTF-8. Isso está provado em teste, por fuzz (120 s) e no app real: uma pasta de 12 chaves foi exportada, apagada e restaurada, e voltou idêntica.
- Importar lê o arquivo inteiro (teto de 256 MB); exportar não tem teto de tamanho, porque grava em fluxo.
