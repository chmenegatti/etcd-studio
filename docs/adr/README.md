# Decisões arquiteturais (ADR)

Uma decisão por arquivo, numerada. Decisões novas ou revistas entram aqui; o resumo das iniciais está em [PLAN.md](../../PLAN.md) §2.

| # | Decisão | Status |
|---|---------|--------|
| [0001](0001-decisoes-iniciais.md) | Decisões iniciais D1–D16 (Wails v3, clientv3, CodeMirror, Txn, chaveiro, SSH…) | aceita |
| [0002](0002-erros-e-cancelamento.md) | Modelo de erro com código e cancelamento via contexto | aceita |
| [0003](0003-conexoes-e-segredos.md) | Conexões: cofre de segredos, diagnóstico por sondagem, somente leitura no backend | aceita |
| [0005](0005-explorador.md) | Explorador: skip-scan, cursor com revisão fixa, IDs opacos, watch único agrupado | aceita |
| [0004](0004-tunel-ssh.md) | Túnel SSH embutido: sem porta local, verificação de host obrigatória, reconexão | aceita |
| [0020](0020-empacotamento-e-release.md) | Empacotamento e release: Windows só portable (marcador `portable.txt`), nomes de arquivo como contrato, release por tag com SHA256SUMS e builds reproduzíveis, sem assinatura, atualizações desligadas por padrão (AppImage e portable se trocam, DEB/RPM instalam via pkexec, DMG baixa, Flatpak avisa) | aceita |
| [0019](0019-automacoes-dependency-viewer.md) | Automações e Dependency Viewer: rotinas sobre os serviços existentes, escrita só pelo Change Preview (sem confirmação só em não-PROD), agendador por workspace só com o app aberto, bandeja, grafo inferido (caminho, host) e declarado com tetos | aceita |
| [0018](0018-workspaces-templates-documentacao.md) | Workspaces, templates e documentação: padrão no diretório de sempre, stores com caminho resolvido por operação, troca que fecha tudo e recarrega, templates pelo Change Preview, documentação local | aceita |
| [0017](0017-json-visual-e-schemas.md) | Editor visual e schemas: árvore que edita trocando só o trecho do nó no texto (undo do editor, sem reformatar), JSON Schema sem rede com regras por glob/ambiente/conexão, modo bloquear recusado no backend (editor e terminal) e como chave pulada nos lotes | aceita |
| [0016](0016-terminal.md) | Terminal: subconjunto do etcdctl interpretado (nunca shell), contexto e credenciais só da conexão, put pelo editor com revisão (PROD digitado), del pelo Change Preview, administração pelas confirmações da E12, histórico sem o valor do put | aceita |
| [0015](0015-monitoramento.md) | Monitoramento: coleta só com o app aberto, latência do Status medida pelo app, taxas por diferença de contadores Prometheus, séries e transições em SQLite local com retenção, alertas na transição | aceita |
| [0014](0014-administracao-do-cluster.md) | Administração do cluster: painel lido em paralelo com falha parcial como campo, impacto no quorum antes de mudar membros (recusa o que tira o quorum), confirmação digitada em qualquer ambiente, desfragmentação um membro por vez com o líder por último, /metrics pelo transporte da sessão | aceita |
| [0013](0013-historico-mvcc.md) | Histórico e MVCC: linha do tempo por Get WithRev, incarnações anteriores por Watch só quando pedido, compactação por busca binária, restaurar comparando com a revisão mostrada | aceita |
| [0012](0012-sincronizacao.md) | Sincronização: parte da comparação com as revisões vistas nela, prévia pula o que mudou, aplicação pelo lote com conflito por revisão, nome do destino digitado | aceita |
| [0011](0011-environment-diff.md) | Environment Diff: merge de N fluxos com hash (sem valores), campos ignorados por JSON Pointer com curingas, valores só ao abrir a linha, relatórios sem valores | aceita |
| [0010](0010-produtividade-e-personalizacao.md) | Produtividade: temas como dados com AA por script, palette montada pelos menus, atalhos e sessão validados no Go, abas em janelas próprias | aceita |
| [0009](0009-importacao-exportacao-backup.md) | Importação/exportação: formatos em fluxo, .etcdstudio com SHA-256 por chave e do arquivo, importação pelo Change Preview | aceita |
| [0008](0008-busca.md) | Busca: varredura no backend com escopo e tetos, prefixo por intervalo, várias conexões por eventos | aceita |
| [0007](0007-lote-change-preview-audit.md) | Lote: a prévia é o plano, grupos com comparação refeitos chave a chave, audit trail sem valores | aceita |
| [0006](0006-editor-e-escrita.md) | Editor e escrita: Txn com comparação, conflito em três vias, binário bloqueado, histórico local cifrado | aceita |
