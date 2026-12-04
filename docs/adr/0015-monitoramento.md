# 0015 — Monitoramento e diagnóstico

- **Data:** 2026-12-04
- **Status:** aceita

## Contexto

A E13 pede:

- dashboard de saúde, disponibilidade por endpoint, latência medida pelo app e endpoints lentos destacados;
- taxas de leitura e escrita e utilização pelas métricas Prometheus do etcd (pelo túnel, se houver); sem métricas, mostrar só o que o app mede e dizer isso;
- séries guardadas localmente (SQLite, retenção configurável): tamanho do banco ao longo do tempo e histórico de indisponibilidade;
- alertas visuais (quota perto do limite, alarme ativo, endpoint caído, líder trocando) e atualização automática configurável, com coleta só enquanto o app está aberto.

A E12 já tem o painel instantâneo (Administração › Status) e o navegador de métricas. A E13 acrescenta o **tempo**: coletar em intervalos, guardar e mostrar a evolução.

## Decisão

- **Camadas:**
  - `internal/monitor` tem a lógica pura e o banco:
    - contadores Prometheus → taxas;
    - regras de endpoint lento e de alertas;
    - pareamento de quedas;
    - `Store` em `monitor.db`, separado do histórico e do audit trail. Guarda só métricas, nunca valores de chaves.
  - `MonitorService` (pacote `service`) tem o coletor, a montagem do painel e a API para o frontend: `Dashboard`, `Alerts`, `CollectNow` e `ClearHistory`.
  - O laço de coleta e os ganchos ficam em funções, não em métodos, para não virarem bindings: `StartMonitor`, `ConfigureMonitor`, `NotifyMonitor` e `ForgetMonitor`.
- **Coleta:**
  - Roda enquanto o app está aberto, para cada conexão **conectada** (sessão aberta).
  - Intervalo de 5 s a 5 min; padrão 15 s, ligado. A preferência fica em `settings.json` (`monitor`).
  - Ao conectar, o laço acorda e coleta na hora. Para não duplicar a coleta das outras conexões, só coleta quem não coletou na última metade do intervalo.
  - Cada conexão tem no máximo uma coleta em andamento.
  - Cada coleta faz, em paralelo:
    - o `Status` de cada endpoint. A latência é o tempo dessa chamada medido pelo app; o clientv3 abre uma conexão por chamada, então a latência inclui discagem e TLS, e a interface diz isso;
    - a lista de alarmes;
    - uma leitura linearizável (quorum, como na E12).
  - Depois lê o `/metrics` de quem respondeu, pelo transporte da sessão (túnel SSH e mTLS incluídos). Cada leitura leva a hora em que o `/metrics` respondeu, não a do início da coleta. Um endpoint morto segura o `Status` até o tempo limite, e com a hora do início a taxa saía pela metade ou em dobro quando ele caía ou voltava.
  - "Coletar agora" funciona mesmo com a coleta automática desligada. Nesse caso os alertas aparecem só no painel, com "coleta manual há X". Não vão para o selo nem viram aviso, porque ficariam velhos sem novas coletas.
  - Limpar o histórico e excluir a conexão esperam a gravação de uma coleta em andamento, para que ela não regrave o que acabou de ser apagado.
- **Taxas e utilização:**
  - **Leituras e escritas** vêm de `grpc_server_handled_total` do serviço KV:
    - `Range` conta como leitura;
    - `Put`, `DeleteRange` e `Txn` contam como escrita. `Txn` pode ser só leitura, mas o etcd não separa.
    - São as requisições que **aquele** membro recebeu, então a soma dos membros é a taxa do cluster.
  - Sem gRPC, os números vêm dos contadores do MVCC (`etcd_mvcc_*_total` ou `etcd_debugging_mvcc_*`). Nesse caso as escritas aplicadas aparecem iguais em todos os membros.
  - **CPU:** taxa de `process_cpu_seconds_total`, em % de um núcleo.
  - **Memória:** RSS.
  - **Propostas pendentes.**
  - **fsync do WAL e commit do backend:** média **no intervalo**, pela diferença de `_sum` / `_count`. Sem operação no intervalo, a média fica indefinida (lacuna, não zero).
  - Contador que diminuiu (o processo reiniciou) não vira taxa. A primeira coleta de cada endpoint também não tem taxa.
  - A quota vem do `Status` (etcd 3.6+). Em versões anteriores vem de `etcd_server_quota_backend_bytes`.
  - Sem `/metrics` em nenhum endpoint: o painel mostra disponibilidade, latência e tamanho do banco e avisa que não há métricas, com o código do erro.
- **Guardar:**
  - Uma linha por endpoint por coleta: up, latência, erro, banco/em uso/quota, revisão, termo, líder, taxas.
  - Valores desconhecidos são `NULL`, e as médias do SQLite os ignoram.
  - **Eventos** são as transições:
    - endpoint caiu ou voltou;
    - troca de líder (antigo→novo);
    - alarme apareceu ou sumiu;
    - quorum perdido ou de volta;
    - **parada da coleta**: desconectou, coleta desligada ou app fechando, gravada no `OnShutdown` antes de fechar as sessões.
  - **Quedas** são pares queda→volta.
    - Se a coleta parou com o endpoint fora, ou se aparece nova queda sem volta (app fechado à força), a queda fecha como **"fim não visto"**.
    - Queda aberta sem coleta rodando também aparece como "fim não visto", nunca como "em andamento".
  - Retenção de 1 a 90 dias (padrão 7), aplicada ao iniciar e a cada hora.
  - Excluir a conexão apaga as séries dela. "Limpar histórico" pede confirmação e só mexe no banco local.
- **Painel:**
  - Períodos de 15 min, 1 h, 6 h, 24 h e 7 dias.
  - A série é agrupada no SQLite: média para latência, taxas e CPU; máximo para banco, memória e pendentes.
  - Até 240 pontos, com intervalo de no mínimo 2 coletas. Com um intervalo igual ao da coleta, algumas células ficavam vazias, porque o ciclo real é um pouco mais longo.
  - Pontos afastados mais de 2,5 intervalos quebram a linha, para que o tempo com o app fechado não vire reta.
  - O estado atual vem da memória quando a coleta está rodando; senão, da última coleta guardada. Com a conexão fechada, o painel mostra só o histórico.
    - A última coleta é achada pelo índice, porque toda coleta grava uma linha por endpoint. Varrer o histórico custava 245 ms com 7 dias a cada 5 s; pelo índice, 0,3 ms.
    - A tabela mostra só os endpoints que a conexão tem hoje. Um endpoint removido continua nos gráficos do período.
  - Séries e disponibilidade ficam guardadas em memória por 1/4 do intervalo do gráfico, menos que uma célula de atraso. Com 7 dias de coleta a cada 5 s (360 mil linhas), refazer as duas consultas custava cerca de 690 ms a cada coleta. Limpar o histórico descarta esse cache.
  - A preferência de coleta (ligada, intervalo) vale no painel na hora, sem esperar a próxima coleta.
  - No gráfico de latência, o tooltip mostra também o máximo do intervalo, porque a média esconde picos nos períodos longos.
  - Disponibilidade = fração das coletas em que o endpoint respondeu, **no tempo monitorado** (não no relógio).
  - O painel relê a cada coleta da conexão (evento `monitor:update`) e ao trocar o período.
- **Endpoint lento:** usa a mediana das últimas 5 latências. É lento se:
  - a mediana for ≥ 3× a mediana dos outros endpoints e ≥ 50 ms; ou
  - a mediana for ≥ 1000 ms, mesmo sem comparação.

  Endpoint fora não é marcado lento: o alerta dele é de queda.
- **Alertas:** recalculados a cada coleta.
  - **Graves:**
    - nenhum endpoint responde (um alerta só, sem repetir cada queda);
    - sem quorum;
    - sem líder;
    - endpoint fora;
    - alarme ativo;
    - quota ≥ 95%.
  - **Avisos:**
    - quota ≥ 80%;
    - troca de líder nos últimos 10 min;
    - endpoint lento.
  - Onde aparecem:
    - no painel;
    - no **selo da barra lateral**, com o número e o texto no título; clicar abre o monitoramento;
    - como **aviso (toast) e entrada no painel de atividade** quando um alerta **grave aparece**: só na transição, não a cada coleta, e só na janela principal (as destacadas não repetem).
- **Gráficos sem biblioteca nova:**
  - SVG próprio: eixo y a partir de zero, grade discreta, linha de 2 px por endpoint, régua vertical com tooltip de todas as séries no ponto.
  - A faixa de disponibilidade usa as cores de estado com rótulo em cada célula.
  - Cores por endpoint em ordem fixa (paleta categórica de 8 cores), uma versão para tema escuro e outra para claro.
    - Validadas pelo script de paleta contra a superfície dos cartões: separação para daltonismo ≥ 10, visão normal ≥ 20.
    - No tema claro, quatro cores ficam abaixo de 3:1. O alívio é a legenda acima dos gráficos e a tabela de endpoints com os mesmos números.
- **Métricas Prometheus:** o navegador da E12 virou `MetricsBrowser` e aparece também no monitoramento (seção recolhível).

## Consequências

- Monitoramento só enquanto o app está aberto: lacunas são esperadas e aparecem como lacunas.
- Troca de líder que aconteceu com o app fechado não é vista. O contador `leader_changes_seen` continua no navegador de métricas.
- Toda coleta abre conexões novas para o `Status` de cada endpoint (é assim no clientv3). Com 3 endpoints a cada 15 s o custo é baixo; quem quiser menos pode subir o intervalo ou desligar a coleta.
- Uma queda já aberta perde o início se a retenção apagar o evento de queda.

## Verificação

- Testes de unidade (`internal/monitor`):
  - contadores e taxas (gRPC por método, fallback MVCC, reinício, média no intervalo);
  - endpoint lento;
  - alertas;
  - pareamento de quedas;
  - banco: séries agrupadas, disponibilidade, última coleta, retenção, exclusão por conexão.
- Teste do serviço com etcd embutido e um endpoint morto:
  - queda e alerta na primeira coleta;
  - taxas na segunda;
  - troca de líder simulada → evento e alerta;
  - desconectar → parada e "fim não visto";
  - laço automático;
  - desligar a coleta;
  - limpar;
  - coleta manual com a automática desligada: alertas no painel, fora do selo;
  - conexão fechada mostra só os endpoints atuais.
- Teste de frontend:
  - painel;
  - sem métricas;
  - relê por evento;
  - coletar agora;
  - intervalo nas preferências;
  - limpar com confirmação;
  - toast só na transição;
  - coleta manual: aviso no painel, sem selo nem toast; religar a coleta vale na hora.
- **App real**, cluster de 3 do compose, coleta a cada 5 s:
  - com escritas: 12 escritas/s no endpoint que recebia, 0 nos outros;
  - CPU, memória e banco por endpoint.
  - `es-etcd3` parado:
    - em 10 s apareceram o alerta "Endpoint fora", o selo na barra lateral, o toast, a queda "fora há 10 s (Tempo esgotado sem resposta)" e o evento;
    - a disponibilidade caiu para 87,5%.
  - Religado, o alerta saiu e a queda fechou.
  - Revisão, no mesmo cluster:
    - com a coleta automática desligada, `es-etcd3` parado e "Coletar agora": alerta no painel com "coleta manual há 10 segundos", sem selo e sem toast;
    - religado e coletado de novo, o alerta saiu;
    - religar a coleta mudou o painel na hora;
    - o tooltip de latência mostrou o máximo ("máx. 2 ms").
