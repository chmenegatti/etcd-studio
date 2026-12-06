# ETCD Studio

*[English](README.en.md)*

Gerenciador desktop de clusters etcd v3 para Linux, Windows e macOS. Toda escrita passa por um Change Preview, há histórico local e audit trail, e o app funciona offline.

![Explorador e editor](docs/screenshots/explorador.png)

![Dependências entre chaves](docs/screenshots/dependencias.png)

**Site:** https://www.cesarmenegatti.com/etcd-studio/

**Instalação:** [docs/INSTALACAO.md](docs/INSTALACAO.md) (DEB, RPM, AppImage, Flatpak, Windows portable, DMG). Mudanças: [CHANGELOG.md](CHANGELOG.md). Licença MIT.

## Ideia

Gerenciador desktop (Go + Wails v3 + React) para clusters etcd, com cara de explorador de arquivos: árvore de prefixos, editor de valores com formatação, busca, revisões MVCC, importação/exportação, túnel SSH, comparação/sincronização entre ambientes (DEV/HML/QA/PROD), monitoramento e área administrativa do cluster.

## Problema

Administrar etcd hoje é `etcdctl` no terminal ou ferramentas web/Electron pesadas, desatualizadas ou incompletas. Faltam: navegar milhares de chaves como pastas sem baixar o banco inteiro, editar JSON/YAML com validação e sem sobrescrever a alteração de outra pessoa, ver e restaurar revisões antigas, e operar em lote sabendo exatamente o que deu certo e o que falhou.

## Status

`em-andamento` — E0 a E17 concluídas (fundação, conexões, túnel SSH, explorador, editor e escrita, lote com Change Preview e Audit Trail, busca, importação/exportação/backup, Command Palette, temas, sessão, vários monitores, Environment Diff, sincronização, histórico MVCC, administração do cluster, monitoramento, terminal integrado, editor visual de JSON e validação por schema, workspaces, templates e documentação de chaves, automações e Dependency Viewer); E18 (empacotamento e release) em andamento, pacotes prontos para a `v0.1.0-rc.1`.

## Notas

- Especificação original: [SPEC.md](SPEC.md).
- **Parâmetro de funcionalidades: [BACKLOG.md](BACKLOG.md)** (269 itens com ID e etapa).
- Plano, decisões, riscos e etapas: [PLAN.md](PLAN.md).
- Direção visual e paleta: [design/DESIGN.md](design/DESIGN.md) (referência em `design/referencia-ui.png`).
- Stack irmã do SessionFlow (Go + Wails v3.1).
- Desenvolvimento aqui dentro de `ideias/etcd-studio`; `ARCHITECTURE.md` e o README de desenvolvimento nascem na Etapa 0.
- Interface com troca português ↔ inglês; túnel SSH embutido (bastion/ProxyJump).
- Versão única v0.1.0 com todas as 19 etapas (E0–E18, nas 6 fases do backlog); empacotamento por último.

## Desenvolvimento

Pré-requisitos: Go 1.26+, Node 22+, `wails3` v3.1 (`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`), no Linux GTK4 + WebKitGTK 6.0, Docker para o etcd de desenvolvimento.

```bash
make deps        # dependências do frontend
make etcd-up     # etcd de desenvolvimento em localhost:12379 (sem Docker: go run ./cmd/devetcd)
make seed        # chaves de demonstração em /demo/
make dev         # app com hot reload
make check       # vet + lint + testes (-race) + typecheck + vitest (= CI)
make build       # binário de produção em bin/etcd-studio
make dist VERSION=0.1.0   # pacotes Linux e Windows portable em dist/ (release: tag vX.Y.Z)
```

Arquitetura: [ARCHITECTURE.md](ARCHITECTURE.md). Decisões: [docs/adr/](docs/adr/). Ambientes etcd (cluster de 3, mTLS, bastion SSH): [dev/docker-compose.yml](dev/docker-compose.yml).
