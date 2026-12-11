# Instalação do ETCD Studio

*[English](INSTALL.en.md)*

Baixe o pacote da sua plataforma na [página de releases](https://github.com/chmenegatti/etcd-studio/releases/latest). Cada release traz um `SHA256SUMS` para conferir o download.

| Sistema | Pacote | Arquiteturas |
|---|---|---|
| Ubuntu 24.04+, Debian 13+ | `etcd-studio_<versão>_<arq>.deb` | amd64, arm64 |
| Fedora 40+ e distribuições RPM com `webkitgtk6.0` | `etcd-studio-<versão>-1.<arq>.rpm` | x86_64, aarch64 |
| Qualquer Linux com GTK4 + WebKitGTK 6.0 | `etcd-studio_<versão>_linux_<arq>.AppImage` | x86_64, aarch64 |
| Qualquer Linux com Flatpak | `etcd-studio_<versão>_linux_<arq>.flatpak` | x86_64, aarch64 |
| Windows 10/11 | `etcd-studio_<versão>_windows_<arq>_portable.zip` | amd64, arm64 |
| macOS 12+ | `etcd-studio_<versão>_macos_universal.dmg` | Intel e Apple Silicon |

## Conferir o download

```bash
sha256sum --ignore-missing -c SHA256SUMS
```

No Windows (PowerShell): `Get-FileHash .\arquivo.zip -Algorithm SHA256` e compare com a linha do `SHA256SUMS`.

## Linux

### DEB (Ubuntu, Debian)

```bash
sudo apt install ./etcd-studio_0.1.0_amd64.deb
```

O `apt` instala as dependências (`libgtk-4-1`, `libwebkitgtk-6.0-4`). Atualizar: clique na versão no canto inferior direito do app e em "Atualizar para …" (pede a senha de administrador), ou instale o `.deb` novo do mesmo jeito. Remover: `sudo apt remove etcd-studio`.

O pacote também instala o perfil AppArmor `/etc/apparmor.d/etcd-studio` (veja [O app não abre no Ubuntu](#o-app-não-abre-no-ubuntu)).

### RPM (Fedora, RHEL e derivados)

```bash
sudo dnf install ./etcd-studio-0.1.0-1.x86_64.rpm
```

Remover: `sudo dnf remove etcd-studio`. Distribuições sem o pacote `webkitgtk6.0` podem usar o AppImage ou o Flatpak.

### AppImage

```bash
chmod +x etcd-studio_0.1.0_linux_x86_64.AppImage
./etcd-studio_0.1.0_linux_x86_64.AppImage
```

Precisa de FUSE (no Ubuntu: `sudo apt install libfuse2t64`). Sem FUSE: `./etcd-studio…AppImage --appimage-extract-and-run`. Com a verificação de atualizações ligada, o próprio app troca o arquivo pela versão nova e reinicia.

### Flatpak

```bash
flatpak install --user ./etcd-studio_0.1.0_linux_x86_64.flatpak
flatpak run com.cesarmenegatti.etcdstudio
```

O runtime GNOME vem do Flathub (o comando oferece instalar). O pacote tem acesso à rede, à pasta pessoal (certificados, chaves SSH, exportações), ao agente SSH, ao chaveiro e à bandeja. Atualizar: instale o `.flatpak` novo.

### O app não abre no Ubuntu

No Ubuntu 23.10+ o AppArmor bloqueia *user namespaces* para programas sem perfil (`kernel.apparmor_restrict_unprivileged_userns=1`). O WebKitGTK precisa deles para isolar a página (bubblewrap); sem eles, rodando pelo terminal aparece `bwrap: setting up uid map: Permission denied` e o app fecha.

- **DEB**: o pacote traz o perfil e o carrega na instalação. Se instalou uma versão anterior (até a 0.1.0), atualize para a atual.
- **AppImage ou binário solto**: o app avisa ao abrir e mostra o comando com o caminho certo. Em resumo, crie o perfil apontando para o executável e carregue-o:

```bash
sudo tee /etc/apparmor.d/etcd-studio >/dev/null <<'PERFIL'
abi <abi/4.0>,
include <tunables/global>
profile etcd-studio "/caminho/do/etcd-studio.AppImage" flags=(unconfined) {
  userns,
}
PERFIL
sudo apparmor_parser -r /etc/apparmor.d/etcd-studio
```

- **Flatpak**: não é afetado.

Não use `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` como solução: desliga o isolamento da página.

## Windows (portable)

1. Extraia o `.zip` numa pasta sua (por exemplo, `Documentos\ETCD Studio`). Não use `Arquivos de Programas`: o app grava os dados ao lado do executável e, sem permissão, avisa e não abre.
2. Abra `etcd-studio.exe`.

O arquivo `portable.txt` ao lado do executável liga o modo portable: configuração, dados e logs ficam na pasta `data` ali mesmo. Para levar o app para outra máquina, copie a pasta inteira. As senhas das conexões ficam no Gerenciador de Credenciais do Windows de cada máquina e precisam ser digitadas de novo. Apague o `portable.txt` para usar a pasta do usuário (`%AppData%`).

Requer o WebView2 (já vem no Windows 11 e nos Windows 10 atualizados).

**SmartScreen:** o executável não tem assinatura digital, então o Windows pode avisar na primeira abertura. Clique em **Mais informações** → **Executar assim mesmo**. Confira o SHA256 antes.

Com a verificação de atualizações ligada, o app baixa o `.zip` novo, confere o SHA256, troca o executável e reinicia; a pasta `data` não muda.

## macOS

1. Abra o `.dmg` e arraste **ETCD Studio** para **Aplicativos**.
2. O app não é assinado pela Apple. Na primeira vez, clique com o botão direito no app → **Abrir** → **Abrir**. No macOS 15+, se não aparecer a opção: **Ajustes do Sistema** → **Privacidade e Segurança** → **Abrir Mesmo Assim**.

Ou, no Terminal: `xattr -dr com.apple.quarantine "/Applications/ETCD Studio.app"`.

## Atualizações

A verificação vem **desligada**: o ETCD Studio não acessa a internet por conta própria. Em **Preferências → Atualizações** dá para ligar a verificação ou clicar em **Verificar agora**. Ela consulta só a API pública de releases do GitHub, sem enviar dados seus.

| Instalação | O que acontece com versão nova |
|---|---|
| AppImage, Windows portable | Baixa, confere o SHA256, troca o executável e reinicia |
| DEB, RPM, DMG | Baixa e confere o pacote; você instala pelo sistema |
| Flatpak | Avisa; instale o `.flatpak` novo |

Antes de reiniciar, o app pergunta se há edições não salvas.

## Onde ficam os dados

| | Linux | Windows | macOS |
|---|---|---|---|
| Configuração | `~/.config/etcd-studio` | `%AppData%\etcd-studio` | `~/Library/Application Support/etcd-studio` |
| Dados (histórico, audit trail, monitoramento) | `…/etcd-studio/data` | idem | idem |
| Logs | `~/.cache/etcd-studio/logs` | `%LocalAppData%\etcd-studio\logs` | `~/Library/Caches/etcd-studio/logs` |

No Windows portable, tudo fica em `data\` ao lado do executável. A variável `ETCD_STUDIO_HOME` concentra tudo numa pasta escolhida. Senhas e chaves privadas ficam no chaveiro do sistema, nunca nesses arquivos.

## Requisitos

- etcd com a API v3 (testado com 3.7).
- Linux: GTK4 e WebKitGTK 6.0 (Ubuntu 24.04+, Debian 13+, Fedora 40+).
- Windows 10 1809+ com WebView2.
- macOS 12+.
