# Changelog

Todas as mudanças relevantes do ETCD Studio. Formato baseado em
[Keep a Changelog](https://keepachangelog.com/pt-BR/1.1.0/); versões seguem
[SemVer](https://semver.org/lang/pt-BR/). A seção da versão é o texto da
release no GitHub (o workflow de release falha se ela faltar).

## [0.1.2] — 2026-12-11

### Adicionado
- A versão no canto inferior direito virou um botão: abre um painel que verifica a última release na hora (mesmo com a verificação automática desligada), mostra as notas e, havendo versão nova, baixa, confere o SHA256, instala e reinicia com um clique.
- DEB e RPM agora instalam a atualização sozinhos pelo gerenciador de pacotes (`apt-get`/`dpkg`, `dnf`/`zypper`/`rpm`) via `pkexec`, que pede a senha de administrador; antes só baixavam o pacote. Sem `pkexec`, continua "Mostrar o pacote". Fechar a janela de senha não é tratado como erro.

### Corrigido
- Linux: com o app aberto, a dock do GNOME mostrava um segundo ícone (`org.wails.etcd_studio`) em vez de usar o do atalho. A janela agora se identifica com o id do `.desktop` (`com.cesarmenegatti.etcdstudio`).

## [0.1.1] — 2026-12-07

### Corrigido
- Linux: no Ubuntu 23.10+ o app fechava sem abrir a janela e sem mensagem (o AppArmor bloqueia os user namespaces de que o sandbox do WebKitGTK precisa). O DEB e o RPM agora instalam e carregam o perfil AppArmor `/etc/apparmor.d/etcd-studio`; no AppImage e no binário solto o app avisa e mostra como liberar.
- Linux: erros ao abrir aparecem numa caixa de diálogo (zenity, kdialog ou notificação), e não só no stderr.
- DEB/RPM: o script de pós-remoção apontava para o de pós-instalação.
- O campo de busca da árvore só abria um caminho exato com Enter (parecia uma busca que não funcionava). Agora filtra as chaves cujo caminho contém o texto enquanto se digita, sem diferenciar maiúsculas; setas e Enter abrem o resultado, Esc volta à árvore e um caminho completo continua abrindo com Enter.

## [0.1.0] — 2026-12-07

Primeira versão. Tudo abaixo é novo.

### Conexões e acesso
- Conexões etcd v3 com TLS, usuário e senha (no chaveiro do sistema), ambientes (DEV, HML, PROD) com cores e somente leitura imposto no backend.
- Túnel SSH embutido (senha, chave, agente), com verificação de host obrigatória e reconexão.
- Vários clusters abertos ao mesmo tempo; workspaces por projeto, cada um com as próprias conexões, favoritos, abas, preferências, schemas, templates e documentação.

### Explorar e editar
- Árvore virtualizada com favoritos, abrir por caminho, arrastar e soltar; editor com JSON, YAML e texto, formatação segura e editor visual de JSON.
- Toda escrita em lote passa pelo Change Preview (o que vai ser criado, sobrescrito, excluído ou pulado) e entra no audit trail; PROD pede o nome da conexão digitado.
- Histórico local de edições (cifrado), revisões MVCC, comparação e reversão.
- Busca por chave e valor, importação, exportação e backup (JSON, YAML, pacote `.etcdstudio` com SHA-256).
- Validação por JSON Schema (sem rede), templates com variáveis e documentação local de chaves (nunca vai ao etcd).

### Ambientes e operação
- Environment Diff entre clusters e pastas, sincronização com prévia e conferência de revisão.
- Administração do cluster (membros, learners, alarmes, defrag, snapshot, compactação) com confirmações.
- Monitoramento com séries locais e alertas; terminal integrado com subconjunto do etcdctl (nunca shell).
- Automações: exportar, comparar, sincronizar e backup, sob demanda ou agendadas com o app aberto; escrita só pelo Change Preview, salvo "sem confirmação" fora de PROD. Ícone na bandeja.
- Dependency Viewer: grafo de relações entre chaves (caminhos e hosts citados nos valores, dependências declaradas).

### Interface
- Command Palette, atalhos configuráveis, 15 temas com contraste AA, português e inglês, sessão restaurada.

### Distribuição
- Linux: DEB, RPM, AppImage e Flatpak (amd64 e arm64). Windows: portable (amd64 e arm64), dados ao lado do executável. macOS: DMG universal.
- Verificação de atualizações opcional e desligada por padrão; AppImage e portable se atualizam sozinhos, conferindo o SHA256 da release.
- Builds reproduzíveis e `SHA256SUMS` em cada release. Binários sem assinatura digital (ver a documentação de instalação).

### Corrigido (desde a 0.1.0-rc.1)
- Ícone do app (Linux, Windows, macOS e bandeja) era o logo padrão do Wails; agora é a marca do ETCD Studio.

## [0.1.0-rc.1] — 2026-12-06

Primeira versão candidata, com o conteúdo da 0.1.0 menos a correção do ícone.
