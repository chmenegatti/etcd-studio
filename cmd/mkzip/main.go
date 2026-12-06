// mkzip monta um .zip reprodutível (ordem fixa, data fixa, permissões fixas)
// para o pacote Windows portable.
//
//	go run ./cmd/mkzip -o saida.zip -root pasta -mtime 1733500000 origem=destino ...
package main

import (
	"archive/zip"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

func main() {
	out := flag.String("o", "", "arquivo .zip de saída")
	root := flag.String("root", "", "pasta raiz dentro do zip")
	mtime := flag.Int64("mtime", 0, "data dos arquivos (Unix; SOURCE_DATE_EPOCH)")
	flag.Parse()
	if *out == "" || flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "uso: mkzip -o saida.zip [-root pasta] [-mtime unix] origem=destino ...")
		os.Exit(2)
	}
	if err := build(*out, *root, time.Unix(*mtime, 0).UTC(), flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "mkzip:", err)
		os.Exit(1)
	}
}

func build(out, root string, mt time.Time, pairs []string) error {
	type entry struct{ src, dst string }
	var list []entry
	for _, p := range pairs {
		src, dst, ok := strings.Cut(p, "=")
		if !ok {
			dst = path.Base(src)
		}
		list = append(list, entry{src, path.Join(root, dst)})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].dst < list[j].dst })
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	for _, e := range list {
		h := &zip.FileHeader{Name: e.dst, Method: zip.Deflate, Modified: mt}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(e.dst, ".exe") {
			mode = 0o755
		}
		h.SetMode(mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		in, err := os.Open(e.src)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, in)
		_ = in.Close()
		if err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return f.Close()
}
