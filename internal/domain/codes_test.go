package domain

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
)

// Todo código de erro do backend precisa existir no frontend (lib/errors.ts)
// e ter tradução nos dois idiomas; senão o usuário vê "erro inesperado".
func TestErrorCodesKnownByFrontend(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "errors.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	ast.Inspect(f, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok || vs.Type == nil {
			return true
		}
		if id, ok := vs.Type.(*ast.Ident); ok && id.Name == "Code" {
			for _, v := range vs.Values {
				if lit, ok := v.(*ast.BasicLit); ok {
					s, _ := strconv.Unquote(lit.Value)
					codes = append(codes, s)
				}
			}
		}
		return true
	})
	if len(codes) < 10 {
		t.Fatalf("poucos códigos encontrados: %v", codes)
	}
	read := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	ts := read("../../frontend/src/lib/errors.ts")
	pt := read("../../frontend/src/lib/i18n/pt-BR.ts")
	en := read("../../frontend/src/lib/i18n/en.ts")
	for _, c := range codes {
		if !strings.Contains(ts, `"`+c+`"`) {
			t.Errorf("código %q ausente em frontend/src/lib/errors.ts", c)
		}
		for name, dict := range map[string]string{"pt-BR": pt, "en": en} {
			if !strings.Contains(dict, `"error.`+c+`"`) {
				t.Errorf("código %q sem tradução em %s", c, name)
			}
		}
	}
}
