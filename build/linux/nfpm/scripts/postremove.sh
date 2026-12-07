#!/bin/sh
# Remoção de vez (deb: remove/purge; rpm: 0). Na atualização não mexe.
case "$1" in
remove | purge | 0)
	if command -v apparmor_parser >/dev/null 2>&1 && [ -d /sys/kernel/security/apparmor ]; then
		apparmor_parser -R /etc/apparmor.d/etcd-studio >/dev/null 2>&1 || true
	fi
	;;
esac
command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database -q /usr/share/applications || true
exit 0
