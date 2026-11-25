// Command devssh sobe um bastion SSH local para desenvolvimento: aceita
// senha (e, opcionalmente, uma chave pública) e só encaminha conexões
// TCP (direct-tcpip) — é o que o túnel do ETCD Studio usa. Não executa
// comandos.
//
//	go run ./cmd/devssh                                  # 127.0.0.1:13222, ops / ops-dev
//	go run ./cmd/devssh -authorized ~/.ssh/id_ed25519.pub
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"

	"golang.org/x/crypto/ssh"

	"etcdstudio/internal/sshtunnel"
	"etcdstudio/internal/testutil/sshtest"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:13222", "endereço de escuta")
	user := flag.String("user", "ops", "usuário")
	password := flag.String("password", "ops-dev", "senha (vazio desliga)")
	authorized := flag.String("authorized", "", "arquivo .pub autorizado (opcional)")
	flag.Parse()

	opts := sshtest.Options{Addr: *addr, User: *user, Password: *password}
	if *authorized != "" {
		b, err := os.ReadFile(*authorized)
		if err != nil {
			log.Fatal(err)
		}
		k, _, _, _, err := ssh.ParseAuthorizedKey(b)
		if err != nil {
			log.Fatal(err)
		}
		opts.AuthorizedKeys = []ssh.PublicKey{k}
	}
	srv, err := sshtest.Start(opts)
	if err != nil {
		log.Fatal(err)
	}
	defer srv.Stop()
	fmt.Printf("bastion de desenvolvimento em %s (usuário %s)\nimpressão digital: %s\nCtrl+C para sair.\n",
		srv.Addr, *user, sshtunnel.Fingerprint(srv.HostKey))
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	<-sig
}
