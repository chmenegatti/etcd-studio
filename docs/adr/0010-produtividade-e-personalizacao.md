# 0010 — Produtividade e personalização

- **Data:** 2026-11-26
- **Status:** aceita

## Contexto

A E8 pede:

- Command Palette (Ctrl+Shift+P) com busca de comandos e atalhos personalizáveis;
- abas persistentes e reabertura da sessão anterior;
- 10 temas escuros e 5 claros, personalização de cores, fontes, tamanhos, altura de linha, densidade, ícones e transparência, layout personalizável;
- vários monitores: destacar uma aba em janela própria.

Critérios: toda ação dos menus está na palette; contraste AA dos 15 temas verificado por script; a sessão reabre como foi fechada.

## Decisão

### Temas e aparência

- **Os temas são dados** (`frontend/src/lib/themes.ts`): cada tema é uma paleta com os mesmos 24 campos.
  - Os tokens derivados (vidro, brilhos, sombra) saem da paleta em `themeVars`.
  - Os valores são aplicados como variáveis CSS no `<html>`.
  - O `index.css` guarda só o Studio Dark, para o primeiro quadro antes das preferências carregarem.
  - A lista de IDs é repetida no Go (`settings.Themes`, para a validação). Um teste compara as duas.
- **Contraste AA verificado por script**: `npm run contrast` (também em `make check`) e o teste `theme.test.ts`. Cada tema passa por 42 pares com mínimo de 4,5:1:
  - texto, texto secundário e texto discreto sobre os quatro fundos;
  - cores usadas como texto (destaque, sintaxe do editor, estados, ambientes) sobre fundo, fundo elevado e superfície;
  - texto dos botões sobre as cores de destaque e sobre as pontas do gradiente da pílula selecionada.
  - Bordas não entram, porque os campos também se distinguem pelo fundo.
  - Studio Dark e Studio Light não passavam em 13 e 15 pares. As cores foram ajustadas o mínimo para passar: o texto discreto clareou e ficou próximo do secundário.
  - A barra de status punha texto branco sobre a cor do ambiente (2,3:1 no verde do DEV escuro). Agora escolhe preto ou branco pelo contraste.
- **Cores personalizadas** (destaque principal e secundário) substituem as do tema.
  - O texto sobre elas é recalculado (`readableOn`).
  - Se a cor ficar abaixo de AA como texto naquele tema, a tela avisa, mas não bloqueia.
- **Aparência** (`Settings.Appearance`, validada no Go):
  - **Fontes**: nome de família livre, só letras, números, espaço, `._-`, porque vai para o CSS entre aspas. Vazio usa Inter e JetBrains Mono.
  - **Tamanho da fonte (11 a 18)**: todos os tamanhos do Tailwind passam a ser `calc(px × --fs-scale)`. Os tamanhos fixos `text-[11px]` e `text-[13px]` viraram `text-2xs` e `text-ui`. O `cn` ensina o tailwind-merge a não tomá-los por cor.
  - **Fonte do editor (10 a 24) e altura de linha (1,2 a 2,2)**: variáveis lidas pelo tema do CodeMirror.
  - **Densidade**: troca `--spacing`, de onde sai todo o espaçamento do Tailwind (compacta 0,215rem, normal 0,25rem, confortável 0,285rem).
  - **Ícones**: `zoom` nos `svg.lucide`, que mexe no layout sem sobrepor vizinhos.
  - **Transparência (0 a 60 %)**: opacidade dos cartões em vidro, da barra superior e da barra de status.
  - "Restaurar aparência padrão" mantém o tema e usa os padrões do Go (`SettingsService.Defaults`), sem cópia no frontend.
- **Layout**: a barra lateral pode ficar à esquerda ou à direita, e o painel de atividade embaixo ou à direita. "Restaurar layout" volta tudo ao padrão.

### Command Palette e atalhos

- **Registro de comandos** (`features/commands/commands.ts`): cada comando global tem ID, título, categoria, atalho padrão e condição de habilitado. A palette junta, na hora em que abre:
  1. comandos de contexto oferecidos por componentes montados (`useContributeCommands`): o editor da aba ativa (salvar, descartar, visões, formatar, desfazer, histórico…) e a busca (exportar);
  2. **o menu de contexto do item atual**, gerado pelas mesmas funções do menu (`nodeMenu`, `selectionMenu`). O item é a seleção da árvore, se o foco estava nela, ou a chave/pasta da aba ativa;
  3. o menu da conexão ativa (`connectionMenu`);
  4. os comandos globais, uma entrada por conexão ("Abrir conexão"), por grupo (renomear, remover se vazio) e por tema.

  Reusar os construtores dos menus é o que garante "toda ação dos menus está na palette". Um teste confere item a item (chave, pasta, conexão, menu "…" da barra lateral, grupos, menu da aba).
- O filtro exige todas as palavras, ignora acentos e caixa, e põe primeiro o título que começa com a busca. Itens indisponíveis aparecem esmaecidos, depois dos disponíveis.
- **Atalhos personalizáveis**: `Settings.Keybindings` guarda só o que mudou (comando → combinação; `""` = sem atalho).
  - Formato `Ctrl+Shift+P`, montado pela tecla física (`KeyboardEvent.code`); Shift e o layout do teclado não mudam a letra.
  - O Go valida ID e combinação e limita a 200 entradas.
  - A tela grava a próxima combinação e exige Ctrl ou Alt (ou uma tecla F). Recusa atalhos do sistema e do editor (Ctrl+C/V/X/A/Z/Y/S/F/Q).
  - Conflito: oferece "usar aqui e tirar de lá".
  - Os atalhos internos do editor (Ctrl+S, Ctrl+F, Ctrl+Z) são fixos e aparecem na palette só como informação.
  - Atalho global não dispara se o editor já tratou a tecla (`defaultPrevented`); F3 não dispara dentro do editor.
- Novos atalhos padrão:
  - Ctrl+Shift+T reabre a aba fechada (pilha de 20, com o histórico da pasta);
  - Ctrl+PageDown e Ctrl+PageUp trocam de aba.
  - A aba ganhou menu de contexto (fechar, fechar as outras, fechar todas, reabrir, destacar).

### Sessão

- `session.json` (`store.SessionStore`, `SessionService`) guarda:
  - as abas, com o histórico de navegação da pasta, e a aba ativa;
  - a conexão ativa e as conexões abertas pelo usuário;
  - as pastas expandidas por conexão.
- Nada de valores de chaves. Edições não salvas não são guardadas.
- O arquivo é normalizado no Go: tipos de aba conhecidos, até 100 abas, 50 conexões (IDs de até 128 bytes, também nas pastas expandidas), 300 pastas por conexão, referências de até 8 KiB. Corrompido vira sessão vazia.
- Gravado até 500 ms depois da primeira mudança, com o estado do momento, só quando algo mudou. A espera não recomeça a cada mudança: com o etcd movimentado, a árvore muda a todo instante e um debounce nunca gravaria.
- A sessão começa uma vez por janela (o StrictMode do desenvolvimento roda o efeito duas vezes e reconectaria tudo em dobro).
- **Conexões abertas** = conectadas pelo usuário (`connections.opened`), e não o estado das sessões. Assim, a queda de conexão no fechamento do app não apaga a lista.
- **Reabrir** (preferência "Reabrir a sessão anterior", ligada por padrão):
  1. restaura as abas das conexões que ainda existem;
  2. reconecta uma conexão por vez, sem abrir a aba de visão geral; senha pedida aparece uma de cada vez;
  3. expande as pastas, pais antes dos filhos, em lotes de 8;
  4. reativa a conexão e a aba ativas.
- Editor e pasta abertos antes de conectar carregam sozinhos quando a conexão fica pronta. Isso vale também para reconexões.

### Vários monitores

- `WindowService.Detach(aba, título)` abre uma janela nativa (Wails v3) com `/?detached=<aba em JSON>&win=<nome>`. Cada janela pode ir para qualquer monitor.
- A janela destacada (`DetachedApp`) mostra **uma** aba, sem barra de abas, com o mesmo backend. Sessões, eventos de mudança e de estado são compartilhados.
  - Abrir outra coisa a partir dela (uma chave dentro da pasta, Preferências…) abre na janela principal, pelo evento `window:open-tab`.
  - Fechar a aba fecha a janela.
  - "Voltar para a janela principal" devolve a aba **como está agora**: a pasta pode ter navegado.
- Fechar a janela destacada pelo sistema avisa a principal (`window:detached-closed`): a aba vai para "reabrir aba fechada".
- Fechar a janela principal fecha as destacadas.
- **Edições não salvas ao fechar uma janela** (revisão da E8):
  - cada janela informa ao Go se tem edições não salvas (`WindowService.SetDirty`);
  - um hook do Wails no fechamento (botão do sistema, Alt+F4, `Close`) cancela e emite `window:confirm-close` para a janela;
  - a janela pergunta. A principal também conta as destacadas com edições, porque fecham junto. "Fechar e descartar" chama `ConfirmClose`, que libera aquele fechamento uma vez;
  - fechar a aba (Ctrl+W, botão) já pergunta. Na janela destacada ela fecha a janela por `ConfirmClose`, sem perguntar de novo;
  - "voltar para a principal" e o fechamento das destacadas junto com a principal não perguntam (a principal já perguntou).
  - O hook e o fechamento das destacadas ficam em funções do pacote (`ShouldCloseWindow`, `CloseDetachedWindows`), não em métodos: métodos do serviço viram bindings do frontend.
- A aba da janela destacada que navega é informada ao Go (`UpdateTab`, evento `window:tab-changed`). A sessão e "reabrir aba fechada" usam a aba atual, não a de quando foi destacada.
- Aba com edição não salva não é destacada nem volta. É preciso salvar ou descartar antes.
- As abas destacadas entram na sessão e voltam como abas da janela principal.
- **Preferências entre janelas**: cada gravação emite `settings:changed`. As outras janelas aplicam sem gravar de novo. Quem tem gravação local pendente ou em andamento junta: os campos alterados ali prevalecem, os outros vêm da outra janela, e a junção é gravada. Mudanças simultâneas em campos diferentes não se perdem (no mesmo campo vale a última). Se a disposição (lado da barra lateral ou do painel) mudou, os painéis remontam, como na troca local.
- **Comandos só da janela principal** (`mainOnly`): abas (reabrir, próxima/anterior, fechar as outras/todas, destacar) e layout não aparecem na palette nem disparam por atalho na janela destacada. "Destacar" ali deixava a janela vazia, com a aba numa terceira janela que a principal não conhecia.

## Consequências

- Um tema novo é só uma entrada em `themes.ts` e na lista do Go. O script recusa se faltar contraste.
- A lista de comandos é a fonte da tela inicial (atalhos), dos atalhos globais, da palette e da tela de atalhos.
- A transparência é dos painéis sobre o fundo do app. A janela continua opaca (transparência nativa depende do compositor de cada sistema).
- Destacar o painel inferior (atividade/operações) não foi feito; só abas.
- Um app encerrado sem fechar a janela (sinal do sistema, `app.Quit`) não pergunta sobre edições não salvas.
- Verificação no app real feita pelo DOM e pelo log, porque a tela do sistema estava bloqueada para capturas:
  - a palette lista 79 itens (editor, item, conexão, explorador, busca, exibir, geral, abas, tema) e o filtro funciona;
  - o tema pela palette troca as variáveis;
  - a barra lateral e o painel vão para a direita e voltam;
  - a densidade compacta reduz a barra superior de 44 para 38 px;
  - o atalho trocado para Alt+W fecha a aba e o Ctrl+W deixa de fechar; o conflito é detectado;
  - a sessão reabre abas, conexão, editor e árvore expandida;
  - a aba destacada abre noutra janela, Ctrl+, nela abre Preferências na principal, e "voltar" devolve a aba; fechar a janela permite reabrir com Ctrl+Shift+T.
  - com edição não salva, fechar a principal pergunta; "Cancelar" mantém a janela e a edição, "Fechar e descartar" encerra o app (`ETCD_STUDIO_CLOSE_AT` pede o fechamento como o botão do sistema).
