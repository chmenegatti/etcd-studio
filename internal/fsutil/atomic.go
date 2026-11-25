// Package fsutil reúne utilitários de arquivo usados por vários stores.
package fsutil

import (
	"os"
	"path/filepath"
)

// WriteFileAtomic grava em arquivo temporário no mesmo diretório e renomeia:
// quem lê nunca vê o arquivo pela metade. Cria o diretório (0700) se faltar.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), perm); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
