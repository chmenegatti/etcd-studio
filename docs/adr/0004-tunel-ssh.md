# 0004 — Túnel SSH embutido

- **Data:** 2026-11-25
- **Status:** aceita

## Contexto

Clusters remotos quase nunca expõem a porta do etcd; o acesso passa por um bastion, às vezes por vários saltos (D15).

## Decisão

- `golang.org/x/crypto/ssh`, dentro do processo. O gRPC disca por canais `direct-tcpip` da conexão SSH: **nenhuma porta local** é aberta, e o TLS do etcd valida o nome real do servidor (o endpoint é resolvido do lado do bastion).
- **Uma conexão SSH por sessão**, compartilhada por todas as conexões gRPC; cai → é refeita sob demanda (o gRPC redisca) com backoff de 1 s a 30 s para não martelar o bastion. Keepalive `keepalive@openssh.com` no intervalo de keepalive da conexão.
- **Verificação de host obrigatória.** `~/.ssh/known_hosts` é lido e nunca alterado; confirmações do usuário vão para o `known_hosts` do app. Desconhecido → o usuário confere a impressão digital SHA256 (TOFU). Chave diferente da conhecida → bloqueio, sem botão de "aceitar mesmo assim"; `Trust` recusa sobrescrever.
- **Autenticação**: senha (também via keyboard-interactive), chave (OpenSSH/PKCS#1/#8/EC, com passphrase), ssh-agent. Saltos ProxyJump usam o mesmo método. Segredos no cofre, como na E1; passphrase pedida quando a chave é cifrada e não há uma guardada.
- **`~/.ssh/config`**: só o subconjunto útil (Host, HostName, User, Port, IdentityFile, ProxyJump; `Host *` completa). Include/Match/tokens não são suportados — serve para preencher o formulário, não para replicar o OpenSSH.

## Consequências

- Todo erro da fase SSH tem código próprio (`ssh_auth`, `ssh_host_unknown`, `ssh_host_changed`, `ssh_unreachable`, `ssh_forward`, `ssh_key`, `ssh_agent`, `ssh_passphrase_required`).
- Sem ProxyCommand nem certificados de usuário SSH; entram se surgir necessidade.
