# 0016 — Terminal integrado

- **Data:** 2026-12-04
- **Status:** aceita

## Contexto

A E14 pede um terminal de operações `etcdctl` com contexto automático da conexão, autocomplete e sugestões de parâmetros, histórico, favoritos, copiar comando, saída formatada e operações administrativas com as mesmas confirmações do resto do app. O PLAN §2 D3 já fixou que o terminal **nunca é um shell**: o app interpreta um subconjunto do `etcdctl`.

O risco do terminal é virar uma porta lateral, onde um `put` em PROD, um `del --prefix` ou um `member remove` escapam do Change Preview, da confirmação digitada, do somente leitura ou do audit trail. Outro risco é o histórico guardar segredos digitados.

## Decisões

### Linha interpretada, nunca executada

- `internal/etcdctl` lê a linha como um shell leria os argumentos: aspas simples literais, aspas duplas com `\"` e `\\`, `\` fora de aspas escapa o próximo caractere, `--` encerra as flags. Não há expansão de variáveis, glob, pipe, redirecionamento nem `;`. Um `etcdctl` no início é aceito e ignorado, para colar comandos da documentação.
- Nenhum processo é criado. Cada comando chama o mesmo caminho que a interface usa.
- Erros de leitura voltam como `invalid_argument` com `details.reason` (`unknown_command`, `context_flag`, `flag_conflict`, `missing_arg`…) e parâmetros. O frontend traduz.

### Subconjunto

- **Aceitos:** `get`, `put`, `del` (com os aliases `delete` e `rm`), `watch`, `lease list`, `lease timetolive`, `member list|add|remove|update|promote`, `endpoint status|health`, `alarm list|disarm`, `compaction`, `defrag`, `version`. A flag global é `-w/--write-out` com `simple`, `json` ou `table`.
- **Recusados, com mensagem própria:**
  - `txn`, `lock` e `elect`: interativos ou de longa duração com efeito.
  - `snapshot`: para isso há a exportação/backup do app.
  - `auth`, `user` e `role`: fora do escopo do app.
  - `make-mirror`, `move-leader`, `check`, `downgrade`, `completion`, `lease grant|revoke|keep-alive` e `endpoint hashkv`.
  - A lista está em `etcdctl.Unsupported`.
- **Flags de contexto recusadas:** `--endpoints`, `--user`, `--password`, os certificados e os timeouts dão `context_flag`. Endpoints, credenciais, TLS e túnel vêm sempre da conexão da aba. Isso é o "contexto automático" e impede apontar o terminal para outro cluster sem perfil.

### Escritas pelo caminho do app

- **`put`** lê a chave e grava pelo `EditService`: `Save` com a revisão lida, ou `Create` se a chave não existe. A gravação é uma Txn com comparação, e se outra escrita chegou antes, o resultado é `conflict`. Em **PROD**, a primeira chamada devolve `confirm` com a chave a digitar e a revisão vista. A confirmação repete a chamada com o texto digitado e essa revisão. Se a chave mudou entre a confirmação e a gravação, também dá conflito. O histórico local cifrado registra a edição como no editor.
- **`del`** não apaga: devolve as fontes (`{id, isDir}`) e o frontend abre o **Change Preview** (`PlanDelete`), com a contagem, as chaves, o nome digitado em PROD e o audit trail. O prefixo vazio (a raiz) é recusado.
- **Administração** (`compaction`, `defrag`, `alarm disarm`, `member *`):
  - A primeira chamada devolve `confirm` com o nome da conexão a digitar. Em `member remove`, o texto é o rótulo do membro.
  - A confirmação traz o impacto no quorum (`admin.MemberImpact`).
  - A segunda chamada vai aos métodos do `AdminService`. Eles validam o texto digitado e as recusas (tirar o quorum, membro inexistente) e gravam o audit trail, inclusive das falhas.
  - A confirmação é digitada em qualquer ambiente, como na E12.
  - Em `defrag` e `alarm disarm`, a segunda chamada recebe os alvos mostrados no diálogo e recalcula os atuais. Se diferirem (um alarme novo, um membro trocado), recusa com `conflict` (`targets_changed`) sem fazer nada: nada é atingido sem ter sido visto.
- **Somente leitura:** `write` e `admin` são recusados no serviço com `read_only` antes de qualquer chamada. Os serviços chamados recusam de novo.

### Leitura e saída

- **`get`** usa por padrão `--limit 1000` e avisa quando há mais (`default_limit`). Cada valor tem teto de 64 KiB (com aviso) e a saída inteira, 4 MiB. Valor binário vira hex dump. `RANGE_END`, `--prefix` e `--from-key` são mutuamente exclusivos.
- **`-w json`** segue o formato do `etcdctl`: `header`, `kvs` com revisões, `count`, `more`. A diferença: chaves e valores saem como texto, em vez de base64, quando são UTF-8 válido, com `key_base64`/`value_base64` quando não são. Assim a saída fica legível e continua sem perda.
- **`endpoint status|health --cluster`** usa a regra de visibilidade da E12. Um membro fora dos hosts da conexão aparece com um aviso, sem ser discado.
- A saída tem tipo: `kvs`, `table`, `json` ou `text`. O frontend formata cada um e também recebe o texto puro para copiar.

### Watch

- Começa com `WithRequireLeader` e um contexto próprio, e emite `terminal:watch` em lotes a cada 150 ms. Cada valor no evento tem teto de 4 KB.
- Para com o botão Parar, com `clear`, ao fechar a aba do Terminal da conexão (que também limpa a tela), quando a sessão cai, por erro ou no teto de 10 000 eventos (cada caso tem um motivo), e quando o app fecha (`StopTerminal`).
- No máximo 20 watches abertos ao mesmo tempo (`too_many_watches`).
- A tela guarda os 2 000 eventos mais recentes por watch. O total continua contado. Quando a linha do watch sai da tela (`clear` ou o limite de 300 linhas), os eventos saem junto e o watch para.

### Histórico e favoritos

- O histórico guardado (`terminal.json`, 1 000 linhas) grava o `put` **sem o valor** (`Redact`) e marca a linha como omitida. Valores de configuração costumam ter segredos.
- As setas ↑/↓ usam as linhas desta sessão, completas, só em memória.
- Favoritos (200) guardam a linha como foi digitada, porque favoritar é um ato explícito. A linha é validada pelo `Parse` antes de gravar.

### Autocomplete

- `Analyze(line, cursor)` diz o que está sob o cursor: comando, flag, valor de flag ou argumento. O cursor chega em UTF-16, como no `<input>`, e é convertido para bytes.
- Comandos, flags e valores vêm da especificação.
- Chaves vêm de `ListChildren` da pasta digitada (1 000 por página). Membros vêm para `member *` e leases para `lease timetolive`.
- O frontend espera 120 ms antes de pedir. Tab aceita a sugestão, e Enter só aceita depois de navegar nas sugestões. Uma linha trazida do histórico com ↑/↓ não abre a lista sozinha, senão ↑/↓ passariam a navegar nas sugestões em vez do histórico.

### Aba

- O tipo `terminal` é uma aba por conexão. Não é destacável, porque o estado das linhas e dos watches fica na janela principal.
- O atalho é ``Ctrl+` ``. Há entradas no menu da conexão e na visão geral, e "Abrir no terminal" na árvore preenche `get KEY` ou `get PREFIX --prefix --keys-only`.

## Consequências

- O terminal não abre caminho novo de escrita: qualquer efeito passa pelas mesmas validações, confirmações e auditoria da interface.
- Quem cola um comando com `--endpoints` ou `snapshot save` recebe uma recusa explicada em vez de um efeito inesperado.
- O JSON não é byte a byte o do `etcdctl`, porque chaves e valores saem em texto. Scripts que dependem do base64 não são o caso de uso: o terminal é interativo.
- Operações fora do subconjunto (`txn`, auth, snapshot) exigem o `etcdctl` de verdade, fora do app.
