# 0014 — Administração do cluster

- **Data:** 2026-12-04
- **Status:** aceita

## Contexto

A E12 pede duas coisas:

- **Consultar:** saúde, membros, líder, endpoints, versão, tamanho e status do banco, revisão, alarmes, métricas disponíveis e quorum.
- **Escrever:** adicionar, remover e atualizar membros, compactar, desfragmentar. Tudo numa área separada, com confirmação digitada, bloqueio em somente leitura e aviso de perda de quorum antes de remover membro.

O critério de pronto é o painel bater com `etcdctl endpoint status` e testar adicionar/remover membro no cluster de 3 do compose.

A visão geral da conexão (E1) já mostra um resumo vindo da sondagem periódica. A administração precisa de mais: o status de **cada** membro (não só dos endpoints da conexão), as URLs de peer, os alarmes e as operações de escrita.

## Decisão

- **Camadas:**
  - `Session` (pacote `etcd`) ganha métodos de administração. As leituras são livres. Toda escrita passa por `writable()`, que recusa em conexão somente leitura; a interface também esconde os botões, mas a garantia está no backend.
  - `internal/admin` tem a lógica pura, testada sem etcd: quorum, impacto de mudanças de membros, leitura do `/health`, fragmentação, parser do formato texto do Prometheus e destaques das métricas.
  - `AdminService` monta o painel e as operações.
- **Painel (`Overview`):** endpoints, saúde, membros e alarmes são lidos em paralelo. Falha parcial vira campo, não erro: alarmes sem permissão (exigem root com auth) aparecem como "?" com o motivo; sem `MemberList`, a fragmentação usa os endpoints da conexão. Só dá erro se nenhum endpoint responder.
  - A tabela de endpoints é o `etcdctl endpoint status`: ID, versão e versão de armazenamento, banco e em uso, líder/learner, termo, índice raft e aplicado, erros, latência.
  - Saúde (`endpoint health`): o app lê o `/health` do próprio etcd, que já considera alarmes e líder, pela porta cliente. Se a porta não servir HTTP, a saúde é deduzida do `Status` (respondeu, tem líder, sem erros), e a interface diz qual fonte usou.
  - **Membros fora da conexão:** quem não está entre os endpoints da conexão é consultado pela primeira URL de cliente, pelo mesmo transporte. O `Status` do clientv3 disca qualquer endpoint com o discador da sessão, inclusive pelo túnel SSH. Membro sem URL de cliente ainda não subiu.
  - A revisão compactada usa o `CompactRevision` da E11, com o palpite por sessão (normalmente uma leitura).
- **Quorum:**
  - votantes = membros que não são learners; quorum = n/2 + 1; tolerância = (n − 1)/2;
  - "pode perder agora" = votantes saudáveis − quorum (negativo = sem quorum);
  - estado: **sem quorum**; **degradado** (membro sem resposta, alarme, erro ou `/health` falso); **saudável**.
- **Impacto antes de mudar membros (`MemberImpact`):** o efeito é calculado no momento da mudança.
  - Remover: votantes antes → depois, quorum, quantos poderão cair. Avisa se é o líder (haverá eleição) e se o membro já não responde (remover um membro morto não piora nada).
  - Remoção que tiraria o quorum, ou do último votante: **recusada pelo app**, antes mesmo do etcd (o `--strict-reconfig-check` do etcd também recusaria). A interface nem abre a confirmação: mostra o motivo.
  - Adicionar votante: o novo membro ainda não está rodando, então o quorum sobe sem um votante saudável a mais. Se isso tiraria o quorum (ex.: nó único), o app recusa e sugere learner. O padrão do formulário é **learner**.
- **Confirmação digitada em qualquer ambiente**, não só em PROD: administração mexe no cluster inteiro.
  - Remover membro: digita o **nome do membro** (ou o ID, se ainda não subiu), para não errar o alvo.
  - Demais operações: digita o nome da conexão.
  - O backend confere o texto (`confirmation_required`).
- **Adicionar membro** devolve as variáveis para subir o processo (`ETCD_NAME`, `ETCD_INITIAL_CLUSTER`, `ETCD_INITIAL_ADVERTISE_PEER_URLS`, `ETCD_INITIAL_CLUSTER_STATE="existing"`), como o `etcdctl member add`. O nome é opcional e só entra nessa configuração (o etcd não guarda nome no `MemberAdd`).
- **URLs de peer:** esquema http/https, host e porta, sem caminho. Recusadas antes de chegar ao etcd.
- **Compactação:** "manter as últimas N revisões" ou uma revisão exata, entre compactada + 1 e a atual; "esperar a remoção física" vem ligado. Depois, o palpite de compactação da sessão é atualizado. O texto avisa que compactar não diminui o arquivo; só desfragmentar devolve espaço ao disco.
- **Desfragmentação:**
  - Consulta: por membro, banco, em uso, livre (bytes e %) e uso da quota (`DbSizeQuota`, do etcd 3.6+).
  - "Recomendado" quando há ≥ 50% livre e ≥ 64 MiB a ganhar, ou quando o banco está a ≥ 80% da quota com ≥ 10% livre. Abaixo disso, o bloqueio do membro não compensa.
  - Execução: um membro por vez (cada um fica bloqueado enquanto reescreve), com **o líder por último**, teto de 5 min por membro. Para no primeiro erro, e os seguintes ficam "não rodou". O resultado mostra o tamanho antes → depois e a duração.
- **Alarmes:**
  - Lista com explicação: NOSPACE → compactar, desfragmentar, desarmar; CORRUPT → investigar.
  - "Desarmar" é escrita confirmada. Não constava do backlog, mas é o passo final obrigatório do NOSPACE.
- **Métricas disponíveis:**
  - `/metrics` lido pela porta cliente, pelo mesmo transporte (túnel e TLS com certificado de cliente).
  - Só de endpoints da conexão ou de URLs de cliente dos membros: o app não vira cliente HTTP genérico pelo túnel.
  - Teto de 16 MiB.
  - Parser próprio do formato texto, sem dependência nova, tolerante a linhas estranhas e a `}` e aspas dentro de rótulos. Cada família mostra até 40 amostras, mas as somas dos destaques usam todas.
  - Destaques: líder, trocas de líder, propostas (aplicadas/pendentes/falhas), banco, quota, chaves, watchers, médias de fsync do WAL e de commit (`_sum/_count`), memória e arquivos abertos.
  - Sem `/metrics` na porta (métricas em `--listen-metrics-urls`), aparece um aviso com o motivo. A coleta contínua e as séries ficam para a E13.
- **Erros do etcd com código próprio:**
  - `quorum_risk`: "unhealthy cluster", ou recusa do próprio app;
  - `learner_not_ready`: promover antes de sincronizar;
  - `too_many_learners`;
  - membro ou URL repetidos viram `already_exists`; membro inexistente vira `not_found`; revisão futura vira `invalid_argument`; revisão já compactada vira `compacted`.
- **Audit trail:**
  - Ações registradas: `member-add`, `member-remove`, `member-update`, `member-promote`, `compact`, `defrag` (um item por endpoint, inclusive os que não rodaram), `alarm-disarm`.
  - Fica registrado também o que **falhou**: em administração, a tentativa importa.
- **Interface:**
  - Aba "Administração", uma por conexão (tipo `cluster`), com as seções Status, Membros, Manutenção e Métricas.
  - Abre pelo botão na visão geral, pelo menu da conexão e pela palette (via menu). Pode ser destacada e entra na sessão.
  - Membros e Manutenção trazem um aviso do risco no topo. Em somente leitura, as ações somem e uma nota explica.
  - Atualização manual (botão "Atualizar") e depois de cada operação. A coleta automática é da E13.

## Consequências

- Testes:
  - `internal/admin`: quorum de 1 a 5 membros, com learners e com membros caídos; impacto de remover saudável, caído, último votante e learner; impacto de adicionar votante ou learner; `/health`; fragmentação e recomendação; parser com histograma, rótulos com `}` e aspas, timestamp e linha inválida.
  - `service` com etcd embutido: painel (status, `/health` por HTTP, membro líder, quorum, compactada, fragmentação); métricas e endpoint de fora recusado; votante em nó único recusado; learner adicionado com a configuração; URL inválida e repetida; atualizar URLs; promover learner parado (`learner_not_ready`) e votante (recusado); remover o último votante (recusado) e o learner (digitando o ID); compactação (futura, válida, já compactada); desfragmentação; somente leitura; alarme inválido e desarme; audit trail das 7 ações.
  - Frontend: status com alarme e desarme confirmado; remover com impacto e nome do membro; remoção que perde quorum bloqueada antes; promover; adicionar com votante bloqueado e learner mostrando a configuração; compactar mantendo N; desfragmentar recomendados; métricas com filtro; somente leitura sem ações; aba destacável.
- App real, no cluster de 3 do compose (etcd 3.7.4):
  - o painel bateu com `etcdctl endpoint status` (IDs, versão 3.7.4/3.7.0, líder etcd2, termo 9, índices) e com `endpoint health`;
  - adicionado o learner etcd4 (o impacto como votante avisou "poderão cair 0");
  - subido o contêiner com a configuração mostrada; promovido a votante (4 de 4); removido digitando "etcd4" (impacto 4 → 3, poderão cair 1). O processo removido saiu sozinho e o `member list` voltou a 3;
  - compactado até a rev 26 (mantendo 5); o `etcdctl get --rev=20` passou a dar "compacted";
  - desfragmentados os 3, o líder por último; o resultado bateu com o `endpoint status`;
  - 14 destaques e 136 famílias de métricas;
  - o audit trail registrou as 5 operações.
- Ambiente de desenvolvimento: com o Cloudflare WARP ligado, a faixa 172.16/12 (onde o Docker cria a rede do compose) vai para o túnel e as portas publicadas resetam a conexão. O teste usou uma rede Docker extra, em 192.168.213.0/24 (fora do túnel), com os membros conectados a ela (`docker network create --subnet 192.168.213.0/24 es-admin` e `docker network connect`). Nada no compose mudou.
- **Revisão técnica:**
  - **Membro "não visível" não é membro caído.** Cada membro tem um de quatro estados:
    - respondeu;
    - não iniciado;
    - sem resposta: consultado e não respondeu;
    - não visível daqui: a URL anunciada não está entre os hosts da conexão.

    O app só disca URLs em hosts que o usuário pôs na conexão: a URL anunciada costuma ser um nome interno, e discar levaria token e certificado a um host não configurado. Quem não é visível não conta como caído, e as contas de quorum e de impacto ficam marcadas como incertas. Nesse caso o app não recusa mudanças: diz que quem confere é o etcd (`--strict-reconfig-check`). Recusa só quando sabe o estado de todos os votantes. "Tem quorum" passa a vir de uma leitura linearizável (funciona ⇒ há quorum), não da contagem.
  - O líder vem do campo `Leader` do `Status` de qualquer endpoint, então vale também para membros que o app não alcança.
  - **O painel não trava com endpoint morto.**
    - A leitura é em duas fases: primeiro status, membros e a leitura de quorum; depois saúde, revisão compactada e quota, junto com os alarmes.
    - Endpoint que não respondeu ao `Status` não é tentado de novo por HTTP.
    - Membros fora da conexão são consultados com o tempo limite de discagem, não com o da requisição.
    - O cálculo de impacto lê só membros e status.
  - **Compactação longa:** o tempo limite cresce com o maior banco (2 min + 100 ms por MiB). Se a espera da remoção física estourar e a revisão compactada já tiver chegado ao alvo, o resultado é sucesso com "remoção física em andamento", também no audit trail.
  - **Revisão compactada desconhecida** (sem permissão de leitura) aparece como "?", não como "nunca compactado". Nesse caso a compactação deixa a validação para o etcd.
  - **Desfragmentação:**
    - não repete o mesmo membro (removidos os repetidos pelo ID);
    - a confirmação fecha logo e a tabela mostra o andamento por membro (evento `admin:defrag`).
  - **Quota em etcd anterior ao 3.6** (sem `DbSizeQuota`): lida de `etcd_server_quota_backend_bytes` no `/metrics`, só quando falta.
  - A aba restaurada com a conexão fechada oferece "Conectar" e recarrega quando a conexão abre.
  - **Testes:**
    - membro não visível, sem resposta e não iniciado, dentro do tempo de discagem;
    - endpoint morto na conexão (painel em menos de 3,5 s com tempo limite de 2 s);
    - `/health` e `/metrics` por HTTPS com certificado de cliente obrigatório;
    - resultado da compactação com tempo esgotado e quota vinda das métricas;
    - desfragmentação com o mesmo membro duas vezes, e eventos de progresso;
    - no frontend: quorum incerto, compactada desconhecida, andamento da desfragmentação, botão "Conectar".
  - **App real:** uma conexão com só 1 endpoint do compose mostrou o cluster "saudável", com etcd2 (líder) e etcd3 "não visível daqui". Remover etcd3 mostrou o aviso de impacto incerto, em vez de recusar.
- Fora do escopo: transferir liderança (`MoveLeader`), downgrade, snapshot e `HashKV`. Monitoramento contínuo, séries e alertas ficam na E13.
