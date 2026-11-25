package format

import (
	"errors"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	cases := []struct {
		f          Format
		in         string
		line, col  int
		wantIssues bool
	}{
		{JSON, `{"a": 1}`, 0, 0, false},
		{JSON, "{\n  \"a\": 1,\n}", 3, 1, true},
		{JSON, `{"a":1}{"b":2}`, 1, 8, true},
		{JSON, "", 0, 0, true},
		{JSON, `{"a":`, 1, 6, true},
		{YAML, "a: 1\nb: [2, 3]\n", 0, 0, false},
		{YAML, "a: 1\n b: 2\n", 2, 0, true},
		{TOML, "[s]\nport = 80\n", 0, 0, false},
		{TOML, "port = \n", 1, 8, true},
		{YAML, "a: 1\n---\nb: [\n", 3, 0, true}, // erro no 2º documento
		{XML, `<a><b x="1"/></a>`, 0, 0, false},
		{XML, "<a>\n<b></a>", 2, 0, true},
		{XML, "<a/>\n<b/>", 2, 0, true},
		{XML, "texto", 1, 0, true},
		{Text, "qualquer {coisa", 0, 0, false},
	}
	for _, c := range cases {
		is := Validate(c.f, c.in)
		if (is != nil) != c.wantIssues {
			t.Errorf("%s %q: issues=%v, quer issues=%v", c.f, c.in, is, c.wantIssues)
			continue
		}
		if !c.wantIssues {
			continue
		}
		if is[0].Message == "" {
			t.Errorf("%s %q: sem mensagem", c.f, c.in)
		}
		if c.line != 0 && is[0].Line != c.line {
			t.Errorf("%s %q: linha %d, quer %d (%s)", c.f, c.in, is[0].Line, c.line, is[0].Message)
		}
		if c.col != 0 && is[0].Column != c.col {
			t.Errorf("%s %q: coluna %d, quer %d (%s)", c.f, c.in, is[0].Column, c.col, is[0].Message)
		}
	}
}

func TestPretty(t *testing.T) {
	cases := []struct {
		f      Format
		in     string
		indent Indent
		want   string
	}{
		{JSON, `{"b":1,"a":[1,2]}`, 2, "{\n  \"b\": 1,\n  \"a\": [\n    1,\n    2\n  ]\n}\n"},
		{JSON, `{"a":1}`, 0, "{\n\t\"a\": 1\n}\n"},
		{YAML, "b: 1 # comentário\na:   {x: 1}\n", 2, "b: 1 # comentário\na: {x: 1}\n"},
		{YAML, "a:\n    - 1\n", 2, "a:\n  - 1\n"},
		{XML, `<?xml version="1.0"?><cfg xmlns:x="urn:x"><!-- c --><x:a k="v">t</x:a><b/></cfg>`, 2,
			"<?xml version=\"1.0\"?>\n<cfg xmlns:x=\"urn:x\">\n  <!-- c -->\n  <x:a k=\"v\">t</x:a>\n  <b/>\n</cfg>\n"},
		{TOML, "z = 1\n[s]\nport=80\n", 2, "z = 1\n\n[s]\n  port = 80\n"},
		{YAML, "a:   1\n---\nb:    [1, 2]\n", 2, "a: 1\n---\nb: [1, 2]\n"}, // todos os documentos
		{XML, "<a><t k=\"x\ny\">l1\nl2\tz &amp; <![CDATA[<c>]]></t></a>", 2, "<a>\n  <t k=\"x&#xA;y\">l1\nl2\tz &amp; &lt;c&gt;</t>\n</a>\n"},
	}
	for _, c := range cases {
		got, err := Pretty(c.f, c.in, c.indent)
		if err != nil {
			t.Errorf("%s %q: %v", c.f, c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s %q:\n got %q\nwant %q", c.f, c.in, got, c.want)
		}
		// Formatar de novo não muda nada (idempotente) e continua válido.
		again, err := Pretty(c.f, got, c.indent)
		if err != nil || again != got {
			t.Errorf("%s: não idempotente: %q → %q (%v)", c.f, got, again, err)
		}
	}
}

func TestPrettyRejeitaInvalido(t *testing.T) {
	_, err := Pretty(JSON, `{"a":}`, 2)
	var ie *InvalidError
	if !errors.As(err, &ie) || ie.Issue.Line != 1 {
		t.Fatalf("quer InvalidError na linha 1, veio %v", err)
	}
	if _, err := Pretty(Text, "x", 2); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("texto: quer ErrUnsupported, veio %v", err)
	}
	if _, err := Pretty(JSON, strings.Repeat(" ", MaxEdit+1), 2); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("grande: quer ErrTooLarge, veio %v", err)
	}
}

func TestMinify(t *testing.T) {
	got, err := Minify(JSON, "{\n  \"a\": [1, 2],\n  \"s\": \"x y\"\n}\n")
	if err != nil || got != `{"a":[1,2],"s":"x y"}` {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := Minify(YAML, "a: 1"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("yaml: quer ErrUnsupported, veio %v", err)
	}
}

func FuzzEditTools(f *testing.F) {
	for _, s := range []string{`{"a":[1,{"b":null}]}`, "a: 1\nb:\n  - x\n", "[t]\nk = 'v'\n", `<a x="1"><b>t</b></a>`, "<a/><b/>", "{"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, fm := range []Format{JSON, YAML, TOML, XML} {
			is := Validate(fm, s)
			out, err := Pretty(fm, s, 2)
			if is == nil && err != nil && !errors.Is(err, ErrUnsafe) {
				// válido precisa formatar (TOML/YAML podem falhar ao reemitir tipos exóticos)
				t.Fatalf("%s válido mas Pretty falhou: %q: %v", fm, s, err)
			}
			if err == nil && Validate(fm, out) != nil {
				t.Fatalf("%s: saída de Pretty inválida: %q → %q", fm, s, out)
			}
		}
		if Validate(JSON, s) == nil {
			if _, err := Minify(JSON, s); err != nil {
				t.Fatalf("minify falhou em JSON válido %q: %v", s, err)
			}
		}
	})
}
