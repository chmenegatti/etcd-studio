# 0020 — Empacotamento, release e atualizações

**Status:** aceita (2026-12-06)

## Contexto

A E18 fecha a v0.1.0: pacotes para Linux, Windows e macOS, release automatizada por tag e verificação de atualizações opcional, sem contrariar o requisito "funciona offline". Não há certificados de assinatura (Apple Developer ID, code signing no Windows).

## Decisões

1. **Formatos.** Linux: DEB, RPM (nfpm embutido no `wails3 tool package`), AppImage (`wails3 generate appimage`) e Flatpak; amd64 e arm64 em runners nativos (CGO). Windows: **só portable** (`.zip`), amd64 e arm64 por cross-compile sem CGO. **Sem instalador** (14.5 fora do escopo, decisão do usuário): nada para desinstalar, nada no registro, a pasta é o app. macOS: DMG universal (`lipo` amd64+arm64), montado no runner `macos-latest` (Apple Silicon).
2. **Nomes dos arquivos** fixos, porque a atualização acha o pacote pelo nome: `etcd-studio_<v>_<arch>.deb`, `etcd-studio-<v>-1.<x86_64|aarch64>.rpm`, `etcd-studio_<v>_linux_<x86_64|aarch64>.AppImage`, `etcd-studio_<v>_linux_<arch>.flatpak`, `etcd-studio_<v>_windows_<amd64|arm64>_portable.zip`, `etcd-studio_<v>_macos_universal.dmg` e `SHA256SUMS`.
3. **Modo portable por marcador.** `portable.txt` ao lado do executável faz `config.Resolve` usar `<pasta do exe>/data` para configuração, dados e logs. Ordem: `ETCD_STUDIO_HOME` > marcador > diretórios do sistema. Senhas continuam no chaveiro do sistema (Credential Manager): levar a pasta para outra máquina pede digitá-las de novo, e isso é dito na documentação. Pasta sem permissão de gravação (ex.: `Arquivos de Programas`) não abre o app: erro de inicialização no Windows aparece numa caixa de diálogo (`fatal_windows.go`), porque o executável GUI não tem console.
4. **App ID único** `com.cesarmenegatti.etcdstudio` no `.desktop`, no metainfo AppStream, no Flatpak e na instância única.
5. **Release por tag** (`v*`): `.github/workflows/release.yml` gera tudo, junta os artefatos, calcula `SHA256SUMS` e cria a release com o texto da seção da versão no `CHANGELOG.md`. Sem a seção, o workflow falha. Tag com `-` (ex.: `v0.1.0-rc.1`) sai como pré-release.
6. **Builds reproduzíveis.** `-trimpath -buildvcs=false -ldflags "-s -w -buildid="`, datas de `SOURCE_DATE_EPOCH` (último commit), `TZ=UTC` e `cmd/mkzip` (zip com ordem e datas fixas). Mesmo commit → mesmo binário Linux e mesmo `.zip`, conferido localmente. DEB/RPM/AppImage/DMG dependem das ferramentas externas e não têm essa garantia.
7. **Sem assinatura** (14.14 adiado). `SHA256SUMS` em toda release; a documentação ensina conferir e passar pelo SmartScreen/Gatekeeper. No macOS, assinatura ad-hoc (`codesign -s -`), sem a qual o binário arm64 não abre. O pipeline recebe os certificados como secrets quando existirem.
8. **Atualizações desligadas por padrão** (`settings.updates.check`). Com a opção ligada: primeira consulta 30 s depois de abrir e depois a cada 6 h, pulando se a última foi há menos de 20 h (hora gravada em `data/updates/last-check`, vale entre aberturas), com um aviso por versão. "Verificar agora" funciona mesmo desligada. Consulta só `GET /repos/chmenegatti/etcd-studio/releases/latest` (pré-releases ficam de fora pela própria API), com User-Agent `etcd-studio/<versão>` e nenhum dado do usuário.
9. **O que acontece com versão nova depende da instalação** (`update.Detect`): AppImage (`$APPIMAGE`) e Windows portable baixam, conferem o SHA256 contra o `SHA256SUMS` da release, trocam o executável (atual → `.old`, novo no lugar, desfaz se falhar; no Windows o `.old` é apagado na próxima abertura) e reiniciam. O processo novo recebe `ETCD_STUDIO_WAIT_PID` e espera o antigo sair (até 60 s), por causa da instância única. Uma instalação por vez; depois da troca o estado não oferece instalar de novo e, se o reinício falhar, a mensagem pede para reabrir o app. DEB e RPM (só com o executável em `/usr/bin/etcd-studio`) e DMG baixam e conferem; o usuário instala pelo sistema ("Mostrar arquivo"). Flatpak só avisa. Build `-dev` não procura atualização. Antes de reiniciar, edições não salvas pedem confirmação e a sessão é gravada.
10. **Downloads com teto** (512 MiB por pacote, 4 MiB de metadados), em arquivo temporário na pasta de dados, renomeado só depois do SHA256 conferir. Pacotes antigos não acumulam: ao abrir saem as pastas de versões até a atual; ao baixar, as de outras versões.
11. **Flatpak a partir do binário pronto.** O manifesto empacota o binário compilado no mesmo job (runtime GNOME 48, que tem GTK4 e WebKitGTK 6.0), sem compilar Go e Node dentro do sandbox. Permissões: rede, pasta pessoal (certificados, chaves, exportações), agente SSH, Secret Service e bandeja. Fica fora do Flathub por enquanto (bundle `.flatpak` na release).
12. **Ícones da marca.** Todos saem de `build/appicon.svg` por `scripts/icons.sh` (Chrome headless renderiza o SVG, ImageMagick redimensiona, `wails3 generate icons` monta `.ico` e `.icns`). O `Assets.car` do Icon Composer só é gerado no macOS 26 com Xcode; sem ele (e sem `CFBundleIconName`) o macOS usa o `icons.icns`, então não há ícone que só se refaz num Mac.
13. **Licença MIT**, igual aos outros projetos públicos do autor.

## Consequências

- O primeiro teste completo de Flatpak, DMG e arm64 acontece no CI do repositório público; até lá esses itens ficam abertos no backlog.
- Sem instalador no Windows, não há atalho no menu Iniciar nem associação de arquivos. O usuário cria o atalho se quiser.
- Trocar o nome de um arquivo da release quebra a atualização das versões já instaladas. Os nomes da decisão 2 são contrato.
