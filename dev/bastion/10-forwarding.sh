#!/usr/bin/with-contenv bash
# Liga o encaminhamento TCP do sshd (o túnel do ETCD Studio precisa dele).
# Roda a cada início do contêiner (custom-cont-init.d do linuxserver), sem
# depender de baixar mods da internet.
sed -i 's/^#\?AllowTcpForwarding.*/AllowTcpForwarding yes/' /config/sshd/sshd_config
grep -q '^AllowTcpForwarding yes' /config/sshd/sshd_config || echo 'AllowTcpForwarding yes' >> /config/sshd/sshd_config
