// Command seed grava chaves de DEMONSTRAÇÃO num etcd de desenvolvimento.
// Nunca aponte para um cluster real: tudo vai sob o prefixo -prefix
// (padrão /demo/) e -clean apaga esse prefixo inteiro antes.
//
//	go run ./cmd/seed -services 50          # etcd do dev/docker-compose.yml (localhost:12379)
//
// Recusa gravar num cluster que já tenha chaves fora de -prefix (proteção
// contra apontar para um etcd real por engano), a menos que -force seja usado.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"strings"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
)

var envs = []string{"dev", "hml", "qa", "prod"}

func main() {
	endpoints := flag.String("endpoints", "localhost:12379", "endpoints separados por vírgula")
	prefix := flag.String("prefix", "/demo/", "prefixo raiz das chaves de demonstração")
	services := flag.Int("services", 20, "quantidade de serviços (cada um gera ~12 chaves por ambiente)")
	flat := flag.Int("flat", 0, "chaves extras numa única pasta (testa pastas com muitos filhos)")
	clean := flag.Bool("clean", false, "apaga o prefixo antes de gravar")
	force := flag.Bool("force", false, "grava mesmo se o cluster tiver outras chaves")
	flag.Parse()
	if !strings.HasPrefix(*prefix, "/demo") {
		log.Fatal("por segurança, -prefix precisa começar com /demo")
	}

	c, err := clientv3.New(clientv3.Config{Endpoints: strings.Split(*endpoints, ","), DialTimeout: 5 * time.Second})
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	if !*force {
		if other, err := hasKeysOutside(ctx, c, *prefix); err != nil {
			log.Fatal(err)
		} else if other != "" {
			log.Fatalf("o cluster em %s já tem chaves fora de %s (ex.: %q); não parece um etcd de desenvolvimento. Use -force se tiver certeza.", *endpoints, *prefix, other)
		}
	}
	if *clean {
		if _, err := c.Delete(ctx, *prefix, clientv3.WithPrefix()); err != nil {
			log.Fatal(err)
		}
	}
	n := 0
	put := func(k, v string) {
		if _, err := c.Put(ctx, *prefix+k, v); err != nil {
			log.Fatalf("put %s: %v", k, err)
		}
		n++
	}
	r := rand.New(rand.NewPCG(42, 7)) // determinístico
	for i := 0; i < *services; i++ {
		svc := fmt.Sprintf("service-%03d", i)
		for _, env := range envs {
			base := fmt.Sprintf("%s/%s/", env, svc)
			put(base+"config/database", fmt.Sprintf(`{"host":"%s-db-%d.internal","port":5432,"pool":{"min":2,"max":%d},"ssl":%t}`, env, i, 10+r.IntN(40), env == "prod"))
			put(base+"config/redis", fmt.Sprintf("host: %s-redis.internal\nport: %d\ndb: %d\n", env, 6379+r.IntN(2), r.IntN(16)))
			put(base+"config/app.toml", fmt.Sprintf("[server]\nport = %d\nworkers = %d\n\n[log]\nlevel = \"%s\"\n", 8000+i, 2+r.IntN(14), map[bool]string{true: "warn", false: "debug"}[env == "prod"]))
			put(base+"config/logging.xml", fmt.Sprintf(`<logging><level>%s</level><appender>console</appender></logging>`, strings.ToUpper(env)))
			put(base+"features/new-ui", fmt.Sprint(env != "prod" || r.IntN(2) == 0))
			put(base+"features/rate-limit", fmt.Sprint(100*(1+r.IntN(10))))
			put(base+"endpoints/public", fmt.Sprintf("https://%s.%s.example.com", svc, env))
			put(base+"version", fmt.Sprintf("1.%d.%d", r.IntN(20), r.IntN(50)))
			put(base+"owner", "time-"+[]string{"plataforma", "pagamentos", "catalogo", "identidade"}[r.IntN(4)])
			put(base+"binary/blob", string([]byte{0x00, 0x01, 0xfe, 0xff, byte(i)}))
			put(base+"locks/leader", "") // valor vazio
			put(base+"secrets/api-key", fmt.Sprintf("demo-%08x", r.Uint32()))
		}
	}
	for i := 0; i < *flat; i++ {
		put(fmt.Sprintf("flat/item-%06d", i), fmt.Sprintf(`{"i":%d}`, i))
	}
	fmt.Printf("%d chaves de demonstração gravadas em %s\n", n, *prefix)
}

// hasKeysOutside devolve uma chave qualquer fora de prefix, ou "".
func hasKeysOutside(ctx context.Context, c *clientv3.Client, prefix string) (string, error) {
	before, err := c.Get(ctx, "\x00", clientv3.WithRange(prefix), clientv3.WithKeysOnly(), clientv3.WithLimit(1))
	if err != nil {
		return "", err
	}
	if len(before.Kvs) > 0 {
		return string(before.Kvs[0].Key), nil
	}
	after, err := c.Get(ctx, clientv3.GetPrefixRangeEnd(prefix), clientv3.WithFromKey(), clientv3.WithKeysOnly(), clientv3.WithLimit(1))
	if err != nil {
		return "", err
	}
	if len(after.Kvs) > 0 {
		return string(after.Kvs[0].Key), nil
	}
	return "", nil
}
