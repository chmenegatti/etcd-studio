#!/usr/bin/env bash
# Gera CA, certificado de servidor e de cliente para o perfil "tls" do
# docker-compose. Só para desenvolvimento: chaves sem senha, validade 1 ano.
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p certs && cd certs

openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj "/CN=etcd-studio-dev-ca" \
  -keyout ca-key.pem -out ca.pem 2>/dev/null

gen() { # nome CN extensões
  openssl req -newkey rsa:2048 -nodes -subj "/CN=$2" -keyout "$1-key.pem" -out "$1.csr" 2>/dev/null
  openssl x509 -req -in "$1.csr" -CA ca.pem -CAkey ca-key.pem -CAcreateserial -days 365 \
    -extfile <(printf '%s' "$3") -out "$1.pem" 2>/dev/null
  rm -f "$1.csr"
}
gen server etcd-tls "subjectAltName=DNS:localhost,DNS:etcd-tls,IP:127.0.0.1
extendedKeyUsage=serverAuth"
gen client studio "extendedKeyUsage=clientAuth"
chmod 644 ./*.pem
echo "certificados em $(pwd): ca.pem, server*.pem, client*.pem"
