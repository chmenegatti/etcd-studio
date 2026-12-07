//go:build linux

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// checkWebKitSandbox confere, antes de abrir a janela, se o sandbox do
// WebKitGTK (bubblewrap) vai conseguir criar user namespaces.
//
// No Ubuntu 23.10+ o AppArmor bloqueia user namespaces para programas sem
// perfil (kernel.apparmor_restrict_unprivileged_userns=1). Aí o bwrap do
// WebKit falha, o GTK aborta com g_error (SIGTRAP) e o app fecha sem
// mensagem — aberto pelo menu, o usuário não vê nada. O .deb/.rpm instala um
// perfil que libera o userns; AppImage e binário solto não têm como, então
// aqui o erro vira uma mensagem que diz o que fazer.
func checkWebKitSandbox() error {
	if os.Getenv("WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS") != "" {
		return nil
	}
	if _, err := os.Stat("/.flatpak-info"); err == nil {
		return nil // no Flatpak o WebKit usa o sandbox do próprio Flatpak
	}
	v, err := os.ReadFile("/proc/sys/kernel/apparmor_restrict_unprivileged_userns")
	if err != nil || strings.TrimSpace(string(v)) != "1" {
		return nil
	}
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		return nil // sem bwrap o WebKit não tenta o sandbox
	}

	// Mesmo passo que falha no WebKit: o bwrap herda o perfil AppArmor deste
	// processo, então a sondagem reflete o que vai acontecer de verdade.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, bwrap, "--ro-bind", "/", "/", "--unshare-user", "--", "/bin/true")
	cmd.Stdout, cmd.Stderr = &out, &out
	if cmd.Run() == nil || ctx.Err() != nil {
		return nil // passou, ou não deu para concluir: deixa o WebKit tentar
	}
	if !strings.Contains(out.String(), "Permission denied") {
		return nil
	}
	return errors.New(sandboxHelp(strings.TrimSpace(out.String())))
}

func sandboxHelp(detail string) string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		exe = "/caminho/do/etcd-studio"
	}
	if appimage := os.Getenv("APPIMAGE"); appimage != "" {
		exe = appimage
	}
	return `o sistema bloqueia o sandbox do WebKitGTK (user namespaces restritos pelo AppArmor).

Detalhe: ` + detail + `

Isso acontece no Ubuntu 23.10+ com AppImage ou binário fora do pacote. Opções:

  • Instalar pelo .deb, que já traz o perfil AppArmor necessário.
  • Ou criar o perfil para este executável (precisa de sudo):

sudo tee /etc/apparmor.d/etcd-studio >/dev/null <<'PERFIL'
abi <abi/4.0>,
include <tunables/global>
profile etcd-studio "` + exe + `" flags=(unconfined) {
  userns,
}
PERFIL
sudo apparmor_parser -r /etc/apparmor.d/etcd-studio

Mais detalhes em docs/INSTALACAO.md ("O app não abre no Ubuntu").`
}
