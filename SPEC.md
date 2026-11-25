# Projeto: ETCD Studio — especificação original

> Texto recebido em 2026-11-24 (originalmente "Etcd Manager"). Mantido como referência; decisões e desvios estão justificados no [PLAN.md](PLAN.md).

## 1. Objetivo

Desenvolver uma aplicação desktop moderna, leve e multiplataforma para gerenciamento de clusters etcd, permitindo administrar chaves, valores, diretórios lógicos, conexões e operações sobre os dados armazenados.

A aplicação deve oferecer uma experiência semelhante à de um gerenciador de arquivos, mas adaptada ao modelo hierárquico de armazenamento do etcd.

O objetivo é criar uma ferramenta profissional, intuitiva e visualmente sofisticada, que possa ser utilizada tanto para administração local quanto para gerenciamento de ambientes remotos e containers.

O projeto deve priorizar:
- Performance e baixo consumo de memória.
- Interface moderna e intuitiva.
- Segurança nas conexões.
- Facilidade de instalação e distribuição.
- Código organizado, modular e de fácil manutenção.
- Experiência de uso consistente entre sistemas operacionais.

## 2. Stack tecnológica

### Backend
- Go (versão estável mais recente).
- Wails v2 ou v3, avaliando qual oferece melhor estabilidade e maturidade para o projeto.
- Cliente oficial do etcd para Go.
- Arquitetura modular, com separação clara entre domínio, serviços e infraestrutura.
- Context para gerenciamento de operações e cancelamento.
- Logs estruturados.

### Frontend
- React.
- TypeScript.
- Vite.
- Tailwind CSS.
- shadcn/ui.
- Lucide Icons.
- Zustand ou outra solução leve para gerenciamento de estado.
- TanStack Table quando necessário.
- Monaco Editor ou CodeMirror para edição de valores, avaliando impacto no tamanho e consumo de memória.

Evite dependências desnecessárias. Priorize soluções leves e eficientes.

## 3. Gerenciamento de conexões

A aplicação deverá permitir cadastrar e administrar múltiplas conexões etcd.

Tipos de conexão:

- Local: conexão com uma instância etcd executada na própria máquina.
- Remota: conexão através de endereço IP ou hostname.
- Container: conexão com instâncias executadas em Docker ou outros ambientes de containers, utilizando endpoints acessíveis.

Configurações de conexão:
- Nome amigável.
- Endereço do servidor.
- Porta.
- Protocolo HTTP/HTTPS.
- TLS habilitado/desabilitado.
- Certificado CA.
- Certificado do cliente.
- Chave privada do cliente.
- Autenticação por usuário e senha.
- Timeout de conexão.
- Configuração de keepalive, quando aplicável.

Recursos:
- Testar conexão.
- Salvar e editar conexões.
- Excluir conexões.
- Duplicar configurações.
- Organizar conexões em grupos.
- Identificar visualmente o status da conexão.
- Reconectar automaticamente quando apropriado.
- Exibir informações da versão do servidor.
- Exibir endpoint e informações básicas do cluster.

Credenciais e chaves privadas devem ser armazenadas de maneira segura, preferencialmente utilizando o mecanismo de armazenamento seguro do sistema operacional.

Nunca armazenar senhas ou chaves privadas em texto puro.

## 4. Explorador de chaves

A interface principal deverá funcionar como um gerenciador de arquivos.

### Sidebar esquerda

Criar uma árvore hierárquica representando os prefixos das chaves etcd.

Exemplo:

```
/
├── application/
│   ├── config/
│   │   ├── database
│   │   └── redis
│   ├── features/
│   │   ├── authentication
│   │   └── notifications
│   └── settings
├── infrastructure/
│   ├── kubernetes/
│   └── services/
└── system/
```

A árvore deve permitir:
- Expandir e recolher diretórios.
- Navegação por níveis.
- Seleção de diretórios e chaves.
- Context menu com botão direito.
- Criar novas chaves.
- Criar prefixos.
- Renomear chaves.
- Excluir chaves.
- Copiar caminhos.
- Copiar valores.
- Atualizar a árvore.
- Arrastar e soltar para movimentação de chaves, quando aplicável.

Importante: o etcd não possui diretórios reais. A estrutura deverá ser representada através dos prefixos das chaves.

A movimentação de uma chave deverá ser implementada como uma operação de cópia para o novo caminho seguida da exclusão da chave original, com tratamento adequado de erros e conflitos. Não apresentar essa operação como um rename atômico.

A árvore deve ser eficiente mesmo com milhares de chaves. Evitar carregar todo o conteúdo antecipadamente.

Implementar carregamento sob demanda, paginação e cache quando necessário.

## 5. Editor de valores

Ao selecionar uma chave, exibir seu conteúdo em uma área de edição.

O editor deverá oferecer:

- Visualização do valor original.
- Edição do conteúdo.
- Salvar alterações.
- Descartar alterações.
- Copiar conteúdo.
- Histórico local de alterações, quando possível.
- Indicação de conteúdo modificado não salvo.
- Exibição do tamanho do valor.
- Exibição do caminho completo da chave.

### Formatação e linguagens

Detectar automaticamente o formato do conteúdo sempre que possível.

Suportar:
- JSON.
- YAML.
- XML.
- TOML.
- Texto puro.
- Outros formatos textuais.

Recursos:
- Syntax highlighting.
- Formatação automática.
- Minificação de JSON.
- Validação de sintaxe.
- Indentação configurável.
- Numeração de linhas.
- Busca dentro do conteúdo.
- Seleção de linguagem manual.
- Alternância entre visualização formatada e valor bruto.

Não modificar automaticamente os dados originais durante a visualização.

A formatação deverá ser aplicada somente quando o usuário solicitar ou confirmar.

Para valores binários ou não textuais, apresentar uma visualização apropriada e impedir alterações acidentais.

## 6. Busca e filtros

Implementar um sistema completo de pesquisa.

Recursos:
- Busca por nome de chave.
- Busca por prefixo.
- Busca por conteúdo.
- Busca parcial.
- Filtros por diretório.
- Filtros por padrão.
- Busca case-sensitive opcional.
- Histórico de pesquisas recentes.
- Navegação entre resultados.

A busca deve utilizar as capacidades nativas do etcd sempre que possível, especialmente prefix e range queries.

Não implementar buscas que exijam transferir todo o banco para o frontend.

## 7. Interface e experiência visual

A aplicação deverá possuir uma identidade visual moderna, elegante e profissional.

Referências de experiência visual: Visual Studio Code, JetBrains IDEs, Linear, DBeaver, Insomnia.

Não copiar interfaces existentes. Utilizar essas referências apenas como inspiração.

### Layout principal

1. Sidebar de conexões e árvore de chaves.
2. Área central de visualização e edição.
3. Painel inferior ou lateral para informações adicionais, logs e operações.
4. Barra superior com ações principais.
5. Barra de status com informações da conexão atual.

A sidebar deverá ser redimensionável e recolhível.

Permitir: redimensionar painéis; reorganizar painéis quando fizer sentido; abrir múltiplas abas de edição; alternar entre conexões; personalizar o layout; restaurar o layout padrão.

### Personalização visual

Pelo menos 10 temas escuros e 5 temas claros, visualmente distintos (inspiração: Dracula, Nord, Tokyo Night, Catppuccin, One Dark, Gruvbox, GitHub Dark, Monokai, Solarized, Midnight).

Personalizar também: família da fonte, tamanho da fonte, fonte monoespaçada, espaçamento entre linhas, tamanho dos ícones, densidade da interface, transparência de painéis (quando suportada), animações, velocidade das transições. Configurações persistidas entre execuções.

### Animações e efeitos

Transições entre painéis, animações de expansão da árvore, feedback visual para operações, hover, transparências e profundidade, skeleton loading. Sem efeitos que prejudiquem a performance. Respeitar redução de movimento do sistema.

## 8. Operações sobre chaves

Criar chave; editar valor; excluir chave; excluir múltiplas chaves; criar prefixos; copiar chave; copiar valor; duplicar chave; mover chave; exportar chave; importar chaves.

Operações destrutivas exigem confirmação. Operações em lote apresentam resumo antes da execução. Considerar limites de tamanho e particularidades do etcd.

## 9. Recursos avançados

- **Informações do cluster:** status, membros, líder atual, versão, saúde dos endpoints, informações e tamanho do banco, revisão atual.
- **Histórico e revisões:** revision das chaves; versões anteriores via MVCC; diff entre revisões; restaurar valores anteriores quando possível.
- **Operações administrativas:** compactação, alarmes, status do banco, membros, saúde — separadas das operações comuns de edição.
- **Importação e exportação:** JSON e YAML, estruturas para arquivos, importação de múltiplas chaves com prévia.
- **Terminal etcd:** área opcional com comandos equivalentes ao etcdctl. Não executar comandos arbitrários no shell do sistema sem implementação explícita, segura e controlada.

## 10. Segurança e integridade

Tratar o etcd como armazenamento distribuído crítico: nunca expor credenciais em logs; validar certificados TLS; não desabilitar validação TLS por padrão; confirmar operações destrutivas; tratar erros de conexão; timeout; cancelamento; evitar sobrescritas silenciosas; detectar conflitos de revisão; usar transações quando apropriado; não apresentar falhas parciais como sucesso. Em operações com múltiplas chaves, informar quais concluíram e quais falharam.

## 11. Distribuição e compilação

- Linux: DEB, RPM, AppImage (avaliar Flatpak).
- Windows: instalador e executável portable.
- macOS: DMG, arquiteturas suportadas.
- GitHub Actions: build dos três sistemas, instaladores, versionamento, releases. Builds reproduzíveis.

## 12. Arquitetura e qualidade do código

SOLID, KISS, DRY, Clean Architecture sem excesso de abstrações, separação domínio/infraestrutura, baixo acoplamento, alta coesão. Backend concentra as operações com etcd; frontend nunca acessa endpoints do etcd. Interfaces para testes. Testes unitários, de integração, de conexão, de operações de chaves, de validação e formatação. Tratamento consistente de erros.

## 13. Performance

Inicialização rápida; pouco RAM e CPU; árvore eficiente; virtualização; carregamento sob demanda; cache; sem consultas redundantes; sem re-renders desnecessários; não carregar valores grandes sem necessidade. Limites configuráveis para lotes e consultas extensas.

## 14. Experiência inicial

Tela de boas-vindas: criar primeira conexão, conectar a cluster existente, explorar funcionalidades, documentação. Sem conta, sem serviço externo, 100% offline exceto conexões com clusters.

## 15. Diretrizes de desenvolvimento

Nada em um único arquivo/módulo. Antes de implementar: analisar requisitos, definir arquitetura, identificar riscos, definir estrutura de diretórios, documentar decisões, definir roadmap. Criar `PLAN.md`, `ARCHITECTURE.md` e `README.md`. Implementação incremental: cada etapa funcional, testável, documentada, sem funcionalidades fictícias, sem botões sem comportamento, sem dados mockados (exceto demonstrações identificadas). Fundamentos estáveis antes do complexo.

## 16. Resultado esperado

Aplicação desktop de qualidade profissional, com aparência de produto comercial. Prioridade: excelente gerenciador de chaves etcd, não só uma interface bonita. Começar pela análise técnica e arquitetura; apresentar decisões, riscos e plano antes de desenvolver. Autonomia para propor melhorias, justificando mudanças significativas de escopo ou arquitetura.
