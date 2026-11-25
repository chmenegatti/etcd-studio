package format

import (
	"strings"
	"testing"
)

func TestDetect(t *testing.T) {
	cases := []struct {
		in   string
		want Format
	}{
		{"", Empty},
		{`{"host":"db","port":5432}`, JSON},
		{"  [1, 2, 3]\n", JSON},
		{`{"quebrado": }`, JSON}, // JSON inválido: a validação (E4) aponta o erro
		{"host: db\nport: 5432\n", YAML},
		{"- a\n- b\n", YAML},
		{"[server]\nport = 8080\n", TOML},
		{"workers = 4\n", TOML},
		{"<logging><level>INFO</level></logging>", XML},
		{`<?xml version="1.0"?><a x="1"/>`, XML},
		{"<a></a><b></b>", Text},
		{"<não é xml", Text},
		{"true", Text},
		{"6379", Text},
		{"https://svc.example.com", Text},
		{"apenas um texto qualquer", Text},
		{"chave: valor sem quebra", YAML},
		{"\x00\x01\xfe\xff", Binary},
		{"k8s\x00\n\x0fv1\x12\x03Pod", Kubernetes},
		{string([]byte{0xff, 0xfe, 'a'}), Binary},
		{"linha1\nlinha2\twith tab\r\n", Text},
		{"tem\x07sino", Binary},
	}
	for _, c := range cases {
		if got := Detect([]byte(c.in)); got != c.want {
			t.Errorf("Detect(%q) = %s, quero %s", c.in, got, c.want)
		}
	}
}

func TestDetectLargeTextSkipsParsers(t *testing.T) {
	big := "{" + strings.Repeat(`"k":1,`, maxDetect/6) + `"z":0}`
	if got := Detect([]byte(big)); got != Text {
		t.Fatalf("valor enorme deveria ser só texto (sem parser): %s", got)
	}
}

func FuzzDetect(f *testing.F) {
	for _, s := range []string{"{}", "a: b", "x = 1", "<a/>", "\x00", "k8s\x00", "[t]\n"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, v []byte) {
		got := Detect(v)
		if got == Binary && IsText(v) {
			t.Fatalf("texto classificado como binário: %q", v)
		}
		if (got == JSON || got == YAML || got == TOML || got == XML || got == Text) && !IsText(v) {
			t.Fatalf("binário classificado como %s: %q", got, v)
		}
	})
}
