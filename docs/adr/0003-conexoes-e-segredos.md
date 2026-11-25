# 0003 — Conexões, segredos e somente leitura

- **Data:** 2026-11-24
- **Status:** aceita

## Contexto

A E1 precisava guardar credenciais com segurança nos três sistemas, dar diagnóstico legível de falhas de conexão e garantir que conexões de produção não sofram escrita acidental.

## Decisão

- **Senhas** no chaveiro do SO (`zalando/go-keyring`: Secret Service, Keychain, Credential Manager). **Chave privada** importada é cifrada (AES-256-GCM) em arquivo próprio; a chave de dados (32 bytes) fica no chaveiro — o Credential Manager do Windows não aceita itens grandes. Alternativa padrão: guardar só o **caminho** da chave do usuário.
- **Sem chaveiro** (ex.: Linux sem Secret Service): senhas só na memória da sessão; importação de chave recusada; nada sensível em disco. A interface avisa.
- `connections.json` e a exportação de perfis **nunca** contêm segredos (testado).
- **Diagnóstico**: antes do gRPC, cada endpoint passa por uma sondagem TCP (+ handshake TLS) em paralelo. O gRPC esconde a causa real atrás de "deadline exceeded"; a sondagem classifica DNS, recusa, TLS e timeout, e evita esperar o timeout inteiro por um endpoint morto.
- **Somente leitura** é aplicado no backend (`etcd.ReadOnly` envolve o KV da sessão), não só na interface. PROD liga somente leitura por padrão no editor.
- TLS: versão mínima 1.2 e validação de certificado sempre ligada; não há opção de ignorar a validação.

- **Endpoints** são validados por lista permitida (IP ou nome DNS); URL com usuário/senha, parâmetros ou fragmento é recusada — a senha iria em texto puro para `connections.json`. O parser tem teste de fuzz.
- O chaveiro é sondado por **leitura** de um item inexistente (sem gravar nada no chaveiro do usuário a cada abertura).

## Consequências

- Descoberta de contêineres usa o socket Unix do Docker/Podman; no Windows (pipe nomeado) fica para depois — informar o endpoint à mão.
- O túnel SSH (E2) entra pelo `DialFunc` do `Manager`, sem mudar o resto.
