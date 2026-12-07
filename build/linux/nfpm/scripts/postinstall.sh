#!/bin/sh
# Atualiza o menu de aplicativos e o cache de ícones.
command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database -q /usr/share/applications || true
command -v gtk-update-icon-cache >/dev/null 2>&1 && gtk-update-icon-cache -q -t /usr/share/icons/hicolor || true

# Carrega o perfil AppArmor que libera user namespaces para o sandbox do
# WebKitGTK (Ubuntu 23.10+). Só onde o AppArmor entende a ABI 4.0; nos demais
# sistemas o arquivo fica inerte.
if [ -e /etc/apparmor.d/abi/4.0 ] && command -v apparmor_parser >/dev/null 2>&1 \
	&& [ -d /sys/kernel/security/apparmor ]; then
	apparmor_parser -r -T -W /etc/apparmor.d/etcd-studio >/dev/null 2>&1 || true
fi
exit 0
