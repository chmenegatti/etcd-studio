// ETCD Studio — gerenciador desktop de clusters etcd.
package main

import (
	"embed"
	"fmt"
	"os"
)

// Frontend compilado (frontend/dist) embutido no binário.
//
//go:embed all:frontend/dist
var assets embed.FS

// version é sobrescrita no build de release via -ldflags "-X main.version=…".
var version = "0.1.0-dev"

const usage = `Uso: etcd-studio [opção]

Sem opção, abre o ETCD Studio.

  --version   mostra a versão
  --help      mostra esta ajuda

Variáveis de ambiente:
  ETCD_STUDIO_HOME   concentra configuração, dados e logs nesta pasta
`

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--version", "-v":
			fmt.Println("ETCD Studio", version)
			return
		case "--help", "-h":
			fmt.Print(usage)
			return
		default:
			fmt.Fprintf(os.Stderr, "opção desconhecida: %s\n\n%s", os.Args[1], usage)
			os.Exit(2)
		}
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "etcd-studio:", err)
		os.Exit(1)
	}
}
