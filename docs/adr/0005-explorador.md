# 0005 — Explorador de chaves

- **Data:** 2026-11-25
- **Status:** aceita

## Contexto

O etcd não tem diretórios nem "listar filhos". A árvore precisa funcionar com milhares de chaves sem baixar o keyspace (PLAN §3.1), aceitar nomes não-UTF-8 e acompanhar mudanças externas.

## Decisão

- **Skip-scan**: lotes `KeysOnly` ordenados do intervalo do prefixo; ao achar a pasta `p+seg/`, as chaves dentro dela no mesmo lote são puladas e, se o lote acabar dentro dela, a leitura seguinte começa em `rangeEnd(pasta)`. Teste prova: 3 pastas × 3.000 chaves → ≤ 5 leituras (seriam 90).
- **Lote adaptativo**: começa com 64 chaves; dobra (até 1000) quando o lote rende 2+ filhos e cai pela metade (mínimo 16) quando rende 1 e precisa saltar — sem isso, cada pasta grande custava um lote inteiro de chaves transferidas. Medido: 20 pastas × 2.000 chaves → 384 chaves transferidas (antes 20.000); 200 pastas × 5 → 5 leituras; 200 × 20 → 7 leituras; 10 mil folhas → ~2 ms.
- **Paginação por cursor com revisão fixa** (`WithRev`): todas as páginas mostram o mesmo instante. Compactação da revisão → erro claro para recarregar.
- **IDs opacos** (base64url dos bytes crus) entre frontend e backend; nomes exibíveis com bytes inválidos escapados (`\xff`).
- Uma pasta que também é chave (`a` e `a/b`) vira **um nó só** com as duas identidades; o frontend junta páginas pelo nome.
- **Leituras de existência** usam `KeysOnly + Limit(1)`, nunca `CountOnly` (contar um prefixo grande varre a subárvore no servidor).
- **Atualização automática**: um watch por sessão, eventos agrupados (250 ms, teto de 500 chaves → overflow). O frontend recarrega só as pastas **visíveis** (expandidas ou abertas em aba) que contêm as chaves alteradas, mantendo quantas páginas o usuário já tinha carregado; as escondidas ficam marcadas como desatualizadas e recarregam ao reaparecer. Sem permissão para observar (RBAC): avisa uma vez e para; outros erros tentam de novo com espera de 1 s a 30 s.
- **Erros de leitura** passam pelo mesmo classificador do diagnóstico de conexão: negação de RBAC vira `permission_denied` (antes aparecia como "servidor indisponível").
- **Favoritos e fixadas** ficam em arquivo local (`keyprefs.json`), apagados junto com a conexão.

## Consequências

- A listagem não traz tamanho nem formato (exigiria ler valores): aparecem ao abrir a chave. "Ordenar por tipo" = pastas primeiro.
- Watch sobre o keyspace inteiro transmite valores de todas as mudanças; em clusters muito movimentados, a atualização automática pode ser desligada (preferência e botão na árvore).
