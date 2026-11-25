# ETCD Studio — Direção visual

Referência: [referencia-ui.png](referencia-ui.png) (kit de UI recebido em 2026-11-24). Serve de **inspiração** para o tema padrão; não é para copiar componentes pixel a pixel.

## Leitura da referência

- **Fundo azul-marinho profundo** com leve gradiente vertical (mais claro em cima).
- **Superfícies de vidro escuro**: painéis um pouco mais claros que o fundo, semitransparentes, borda fina de 1 px clara e cantos arredondados (8–12 px).
- **Dois acentos que convivem**: **ciano/verde-água** (com gradiente azul → turquesa → verde-água) e **violeta**. Cada controle aparece nas duas variantes.
- **Estados bem distintos**: *Normal* (contorno discreto), *Inactive* (texto apagado, contorno mais fraco), *Selected* (preenchido com o acento), *Highlight* (contorno claro em destaque, fundo escuro).
- **Controles em pílula**: abas segmentadas, toggles ON/OFF, botões de busca colados no campo.
- **Gráficos de área** com preenchimento em gradiente ciano e violeta sobrepostos; barras verticais empilhadas em violeta/ciano.
- Tipografia sans-serif geométrica, peso médio nos rótulos, texto secundário azul-acinzentado.
- Ícones de traço fino dentro de círculos (✓ ciano, ✕ violeta).

## Paleta extraída (amostras da imagem)

| Token | Cor | Origem |
|-------|-----|--------|
| `--bg` | `#101b2f` | fundo inferior |
| `--bg-elevated` | `#1a2238` | fundo superior (gradiente até `#222a41`) |
| `--surface` | `#202b49` | interior dos painéis |
| `--surface-hover` | `#293754` | painel em destaque |
| `--border` | `#5b6686` | borda dos painéis e campos |
| `--text` | `#e8edf7` | texto principal (ajustado para contraste AA) |
| `--text-muted` | `#6d779b` | texto inativo/secundário |
| `--track` | `#6879a3` | trilho de sliders e barras de progresso |
| `--accent` | `#00b7be` | ciano/verde-água (botões, ON, sucesso) |
| `--accent-gradient` | `#0090ca → #00b7be → #03d9b0` | dropdown, progresso, áreas de gráfico |
| `--accent-2` | `#8661fb` | violeta (seleção, foco, secundário) |
| `--accent-2-light` | `#9b77fe` | violeta claro (barras, hover) |

## Como vira interface no ETCD Studio

| Elemento da referência | Uso no app |
|------------------------|-----------|
| Abas segmentadas em pílula (Menu 01 / Selected) | alternar Árvore ↔ Busca ↔ Favoritos; modo Visual ↔ Código do editor; lado a lado ↔ inline no Diff |
| Botões Normal/Inactive/Selected/Highlight | ações da barra superior; *Highlight* = ação primária do contexto (Salvar com alterações pendentes) |
| Campo de busca com botão colado | busca global e "abrir chave por caminho" |
| Card com ícone circular | tela de boas-vindas e estados vazios ("nenhuma conexão", "prefixo vazio") |
| Barra de progresso em gradiente | varredura de busca, importação, sincronização, operações em lote |
| Dropdown com cabeçalho em gradiente | seletor de conexão/ambiente na barra superior |
| Toggles ON/OFF | Configurações, modo somente leitura, atualização automática |
| Gráfico de área ciano/violeta | Monitoramento: latência, leituras × escritas, tamanho do banco |
| Barras verticais empilhadas | uso do banco por membro (em uso × alocado) |
| Medidor circular (knob) | quota do banco / saúde do cluster no dashboard |
| ✓ ciano / ✕ violeta | relatório por chave: concluída / falhou (falha também ganha texto e ícone, não só cor) |
| Formulário Username/Password com linha inferior | formulário de conexão (TLS, auth, SSH) |

## Cores semânticas (além da referência)

O kit não tem cores de alerta. Para o app:

- **Ambientes**: DEV verde (`#22c55e`), HML âmbar (`#f59e0b`), QA azul (`#3b82f6`), **PROD vermelho (`#ef4444`)**. Escolhidas para não se confundirem com os acentos ciano/violeta. PROD pinta a borda da janela/barra de status e o seletor de conexão.
- **Estados**: sucesso usa `--accent`; aviso âmbar; erro vermelho; informação violeta.
- Cor nunca é a única pista: ambiente e estado sempre têm rótulo de texto.

## Regras de implementação

- Este visual é o **tema padrão "Studio Dark"** (e uma versão clara "Studio Light"), entre os 15 temas da Etapa 8. Todos os temas usam os mesmos tokens.
- Gradientes só em elementos de destaque (ação primária, progresso, gráficos, seletor de conexão). Árvore, editor e tabelas ficam sóbrios para leitura longa.
- Transparência/blur (`backdrop-filter`) só onde o WebView suportar bem; no WebKitGTK cair para superfície opaca equivalente. Configurável (Etapa 8).
- Brilho/sombra discretos no foco e no hover; nada de glow permanente em listas.
- `prefers-reduced-motion` desliga animações de gradiente e transições.
- Contraste mínimo AA verificado por script para texto sobre `--surface` e sobre os acentos.
- Editor (CodeMirror) recebe tema gerado dos mesmos tokens: chaves JSON em ciano, strings em violeta claro, números/booleanos em verde-água.
