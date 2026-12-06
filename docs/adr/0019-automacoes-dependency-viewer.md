# 0019 — Automações e Dependency Viewer

- **Data:** 2026-12-06
- **Status:** aceita

## Contexto

A E17 pede duas coisas:

- rotinas reutilizáveis (exportar, comparar ambientes, sincronizar prefixos, backup) com parâmetros, executadas sob demanda ou agendadas **enquanto o app estiver aberto**, com opção de iniciar minimizado na bandeja;
- um Dependency Viewer: grafo de relações entre chaves, inferidas do valor (caminho de outra chave, host que é nome de pasta) e declaradas na documentação de chaves (E16).

Riscos:

- uma rotina agendada escrevendo no etcd sem ninguém olhar;
- o agendador rodando com o workspace trocado ou depois de o app começar a sair;
- comparações em segundo plano ocupando as vagas de diffs guardados da interface;
- grafo ilegível ou lento em pastas grandes.

## Decisão

### Rotinas

- `internal/automation`: tipo da rotina (`export`, `compare`, `sync`, `backup`), conexões e pastas (IDs opacos do explorador), formato, pasta de saída, quantos arquivos manter, "apagar extras" e "sem confirmação" (só sync), agendamento (`manual`, `interval` de 5 min a 7 dias, `daily` HH:MM, `weekly` dias + HH:MM, hora local). `Check` devolve motivos com parâmetros (`auto_*`), traduzidos no frontend.
- Ficam em `automations.json` do workspace (entra no backup de configuração). As últimas 50 execuções por rotina ficam em `automation-runs.json`, com contadores e o arquivo gerado.
- Arquivos: `<slug>-AAAAMMDD-HHMMSS.<ext>` na pasta escolhida; "manter N" apaga só os arquivos desta rotina (mesmo slug e extensão) além dos N mais novos.
- Não há caminho de escrita novo: exportar, comparar, sincronizar e backup usam os serviços que a interface já usa (`TransferService`, `EnvDiffService`, `BatchService`).

### Escrita só com Change Preview

- Sincronizar compara (diff em segundo plano, fora das 4 vagas da interface, descartado no fim) e monta o plano de sync.
- Por padrão a execução termina **aguardando revisão** (`pending`). "Revisar e aplicar" recompara (`PlanSync`), abre o Change Preview com o título da rotina e exige o nome da conexão de destino digitado, como no sync manual. O resultado volta por `Applied`; "Descartar" marca cancelada.
- "Sem confirmação" aplica direto com o nome da conexão. Só é aceito em destino não-PROD e gravável: o backend recusa ao salvar (`auto_noconfirm_prod`, `auto_target_readonly`) e confere de novo ao executar; destino que virou PROD ou somente leitura cai em `pending`.
- Aplicação parcial (falha ou interrupção) termina em `failed` com `auto_sync_partial`. Tudo passa pelo audit trail como qualquer sync.

### Agendador

- Ao ligar, o agendador calcula a próxima execução de cada rotina a partir de agora (`Next`, hora local); um tick a cada 15 s (ou um aviso ao salvar) dispara as vencidas e recalcula. Execuções perdidas com o app fechado não são recuperadas. Se a anterior ainda roda na hora da próxima, essa vez é pulada.
- Uma execução por rotina por vez (`auto_running`); cancelar cancela o contexto.
- Trocar de workspace para o agendador (espera até 10 s pelas execuções) antes de fechar as sessões e o liga de novo no workspace novo. Sair do app também para.
- A conexão é aberta se preciso (`Ensure`) e fica aberta, como se o usuário tivesse conectado.
- Resultados agendados aparecem como notificação; pendentes de revisão com aviso para abrir Automações.

### Bandeja

- Preferência `tray` (`enabled`, `startHidden`), aplicada na hora. Com a bandeja ligada, fechar a janela só a esconde e as rotinas continuam; o menu da bandeja tem "Abrir ETCD Studio", o número de rotinas agendadas e "Sair" (que passa pela pergunta de edições não salvas).
- Desligar a bandeja com a janela escondida mostra a janela, para o app nunca ficar inacessível. "Iniciar minimizado" só vale com a bandeja ligada.

### Dependency Viewer

- `internal/deps.Build` recebe as chaves lidas da pasta (até 20 mil) e a documentação declarada:
  - **caminho**: um trecho do valor que é uma chave conhecida, uma pasta conhecida, ou um caminho mais fundo cuja pasta conhecida mais funda tem pelo menos dois níveis (`/svc/pagamentos/url` → `/svc/pagamentos/`);
  - **host**: o host de uma URL ou de `host:porta` cujo primeiro rótulo é o nome de uma pasta (até 3 pastas com o mesmo nome); IPs, `localhost`, `example` e `www` não contam;
  - **declarada**: caminhos listados em "Depende de" na documentação da chave (até 50 por chave), podendo apontar para fora da pasta lida.
- A própria chave e as pastas acima dela nunca contam (todo valor "citaria" a própria pasta). Valores binários ou acima de 256 KiB não são lidos e entram na contagem de pulados.
- Tetos: 50 referências por valor, 2000 arestas, 400 nós. No corte ficam os nós mais ligados e as contagens são refeitas; a interface avisa.
- Interface: aba por conexão (menu da pasta na árvore e da conexão) com grafo SVG por forças (sem dependência nova; distância ideal com teto e gravidade para componentes soltos não se espalharem), arraste, zoom na roda, destaque dos vizinhos, filtro por tipo de relação e busca; lista De/Relação/Para/Evidência; painel do nó com "usa" e "usada por" e "Abrir" no editor.

## Consequências

- Nenhuma rotina escreve no etcd sem o Change Preview, salvo a escolha explícita em destino não-PROD, e mesmo essa não vale para PROD em nenhuma hipótese.
- Agendamento depende do app aberto; quem quer rodar à noite deixa o app na bandeja. Não há serviço do sistema nem cron.
- Inferência é heurística: pode ligar uma chave a uma pasta só por nome parecido. A evidência (o trecho do valor) aparece em cada relação para o usuário julgar; as declaradas resolvem o que a inferência não acha.
- A duração de uma sync revisada é a da execução; a espera pela revisão não conta.

## Revisão (2026-12-06)

- Cada parada do agendador sobe uma geração. Execução de geração antiga que termina depois da troca de workspace (passou dos 10 s de espera) não grava nem avisa: o arquivo de execuções já seria o do outro workspace.
- Ao ligar o agendador, execuções gravadas como "rodando" que não estão ativas (app encerrado no meio, ou que passaram do tempo na troca) viram falha `auto_interrupted`.
- Salvar recusa (`auto_file_clash`) duas rotinas com o mesmo padrão de arquivo (slug do nome, pasta e extensão): "manter N" de uma apagaria os arquivos da outra.
- Uma nova execução aguardando revisão cancela a anterior da mesma rotina. Revisar uma rotina que deixou de ser sync é recusado (`auto_not_pending`). Aplicada pela revisão com falhas termina em `auto_sync_partial`, como no "sem confirmação".
- Dependência declarada é resolvida como chave exata ou como pasta com o separador no fim (`/svc/banco` liga a `/svc/banco/`).
- O histórico marca execuções cujo arquivo não existe mais (apagado pelo "manter N" ou à mão) e esconde "Mostrar arquivo".
- O WaitGroup é da geração: religar depois de uma parada que passou do tempo não reaproveita o WaitGroup cujo `Wait` ainda roda.
