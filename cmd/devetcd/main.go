// Command devetcd sobe um etcd embutido para desenvolvimento, sem Docker.
// Útil quando o Docker não está disponível ou não publica portas.
//
//	go run ./cmd/devetcd                         # http://127.0.0.1:12379
//	go run ./cmd/devetcd -port 12380 -auth s3nh4 # com usuário root/s3nh4
//
// Dados num diretório temporário, apagado ao sair (Ctrl+C).
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/server/v3/embed"
)

func main() {
	port := flag.Int("port", 12379, "porta cliente (a de peers é port+10000)")
	auth := flag.String("auth", "", "liga autenticação com usuário root e esta senha")
	flag.Parse()

	dir, err := os.MkdirTemp("", "devetcd-*")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	cfg := embed.NewConfig()
	cfg.Name = fmt.Sprintf("dev-%d", *port)
	cfg.Dir = dir
	cfg.LogLevel = "warn"
	cu, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", *port))
	pu, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", *port+10000))
	cfg.ListenClientUrls, cfg.AdvertiseClientUrls = []url.URL{*cu}, []url.URL{*cu}
	cfg.ListenPeerUrls, cfg.AdvertisePeerUrls = []url.URL{*pu}, []url.URL{*pu}
	cfg.InitialCluster = cfg.Name + "=" + pu.String()

	e, err := embed.StartEtcd(cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer e.Close()
	select {
	case <-e.Server.ReadyNotify():
	case <-time.After(30 * time.Second):
		log.Fatal("etcd não ficou pronto")
	}
	if *auth != "" {
		if err := enableAuth(cu.String(), *auth); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Printf("etcd de desenvolvimento em %s (auth: %v). Ctrl+C para sair.\n", cu, *auth != "")
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	<-sig
}

func enableAuth(endpoint, password string) error {
	c, err := clientv3.New(clientv3.Config{Endpoints: []string{endpoint}, DialTimeout: 5 * time.Second})
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.UserAdd(ctx, "root", password); err != nil {
		return err
	}
	if _, err := c.UserGrantRole(ctx, "root", "root"); err != nil {
		return err
	}
	_, err = c.AuthEnable(ctx)
	return err
}
