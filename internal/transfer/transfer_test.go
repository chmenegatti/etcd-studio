package transfer

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"etcdstudio/internal/domain"
)

var tricky = []Entry{
	{Key: "/app/bin", Value: []byte{0x00, 0x01, 0xfe, 0xff}},
	{Key: "/app/crlf", Value: []byte("a: 1\r\nb: 2\r\n")},
	{Key: "/app/ctrl", Value: []byte("tab\tbell\x07esc\x1b")},
	{Key: "/app/empty", Value: []byte{}},
	{Key: "/app/json", Value: []byte(`{"a":[1,2],"s":"x"}`)},
	{Key: "/app/marker", Value: []byte(`{"$base64":"não é binário"}`)},
	{Key: "/app/multi", Value: []byte("linha 1\nlinha 2\n")},
	{Key: "/app/spaces", Value: []byte("  pontas  ")},
	{Key: "/app/unicode", Value: []byte("ação 日本 😀")},
	{Key: "/app/yamlish", Value: []byte("true")},
	{Key: "/bin\xffkey", Value: []byte("chave não-UTF-8")},
	{Key: "$base64:literal", Value: []byte("chave que parece marcador")},
}

func write(t *testing.T, kind string, entries []Entry) []byte {
	t.Helper()
	var b bytes.Buffer
	w, err := NewWriter(&b, kind, StudioMeta{Connection: "Pagamentos", Environment: "prod", Revision: 42, Prefixes: []string{"/app/"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := w.Write(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func asMap(es []Entry) map[string]string {
	m := map[string]string{}
	for _, e := range es {
		m[e.Key] = string(e.Value)
	}
	return m
}

// Critério da E7: exportar → reimportar dá o mesmo conteúdo, inclusive binário.
func TestRoundTripAllFormats(t *testing.T) {
	want := asMap(tricky)
	for _, kind := range []string{KindJSON, KindYAML} {
		data := write(t, kind, tricky)
		got, err := Parse(kind, data, ParseOptions{Mapping: MapAuto})
		if err != nil {
			t.Fatalf("%s: %v\n%s", kind, err, data)
		}
		if !reflect.DeepEqual(asMap(got), want) {
			for k, v := range want {
				if asMap(got)[k] != v {
					t.Errorf("%s: %q: got %q want %q", kind, k, asMap(got)[k], v)
				}
			}
			t.Fatalf("%s: ida e volta diferente\n%s", kind, data)
		}
	}
	sf, err := ReadStudio(write(t, KindStudio, tricky))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(asMap(sf.Entries), want) || sf.Meta.Connection != "Pagamentos" || sf.Meta.Revision != 42 {
		t.Fatalf("etcdstudio: %+v", sf.Meta)
	}
	// vazio também é válido
	if sf, err := ReadStudio(write(t, KindStudio, nil)); err != nil || len(sf.Entries) != 0 {
		t.Fatalf("vazio: %v", err)
	}
	if got, err := Parse(KindJSON, write(t, KindJSON, nil), ParseOptions{}); err != nil || len(got) != 0 {
		t.Fatalf("json vazio: %v %v", got, err)
	}
}

// Critério da E7: arquivo adulterado é recusado na validação.
func TestStudioTamperingIsRejected(t *testing.T) {
	orig := write(t, KindStudio, tricky)
	var doc map[string]any
	_ = json.Unmarshal(orig, &doc)
	mutate := func(f func(entries []any, doc map[string]any)) []byte {
		var d map[string]any
		_ = json.Unmarshal(orig, &d)
		f(d["entries"].([]any), d)
		b, _ := json.Marshal(d)
		return b
	}
	cases := map[string][]byte{
		// valor trocado (base64 de outro conteúdo), sha da entrada antigo
		"valor alterado": mutate(func(e []any, _ map[string]any) { e[4].(map[string]any)["value"] = "eyJhIjoyfQ==" }),
		// valor e sha da entrada trocados juntos: o sha do arquivo pega
		"valor e sha da entrada": mutate(func(e []any, _ map[string]any) {
			e[4].(map[string]any)["value"] = "eyJhIjoyfQ=="
			e[4].(map[string]any)["sha256"] = "1b2c2a8cff0d2c3aeadbc6a2ba6bb5a5e1c7fd4d3a09ef57b56c86b3a1d8b97a"
		}),
		"chave renomeada":  mutate(func(e []any, _ map[string]any) { e[1].(map[string]any)["key"] = "/app/outra" }),
		"entrada removida": mutate(func(e []any, d map[string]any) { d["entries"] = e[1:]; d["count"] = float64(len(e) - 1) }),
		"contagem errada":  mutate(func(_ []any, d map[string]any) { d["count"] = float64(3) }),
		"reordenado":       mutate(func(e []any, _ map[string]any) { e[0], e[1] = e[1], e[0] }),
		"sem checksum":     mutate(func(_ []any, d map[string]any) { delete(d, "sha256") }),
		"truncado":         orig[:len(orig)/2],
	}
	for name, data := range cases {
		if _, err := ReadStudio(data); domain.CodeOf(err) != domain.CodeIntegrity {
			t.Errorf("%s: quer integrity, veio %v", name, err)
		}
	}
	if _, err := ReadStudio([]byte(`{"meta":{"format":"outro"}}`)); domain.CodeOf(err) != domain.CodeInvalidArgument {
		t.Errorf("formato estranho: %v", err)
	}
}

func TestParseConfigFiles(t *testing.T) {
	o := ParseOptions{Prefix: "/cfg/", Separator: "/"}
	env := "# comentário\nexport DB_HOST=db.internal\nDB_PASS=\"s3cr3t # não é comentário\"\nQUOTE='literal \\n'\nPORT=5432 # comentário\nDB_HOST=repetida-vale-a-ultima\n"
	got, err := Parse(KindEnv, []byte(env), o)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"/cfg/DB_HOST": "repetida-vale-a-ultima", "/cfg/DB_PASS": "s3cr3t # não é comentário", "/cfg/QUOTE": `literal \n`, "/cfg/PORT": "5432"}
	if !reflect.DeepEqual(asMap(got), want) {
		t.Fatalf(".env: %v", asMap(got))
	}
	if _, err := Parse(KindEnv, []byte("sem igual\n"), o); domain.CodeOf(err) != domain.CodeInvalidFormat {
		t.Fatalf(".env inválido: %v", err)
	}

	props := "! comentário\nserver.port=8080\nserver.name : Meu \\\n    Servidor\nmsg=linha1\\nlinha2 \\u00e7\nchave\\ com\\ espaco=v\n"
	got, _ = Parse(KindProperties, []byte(props), ParseOptions{Prefix: "/p/", Separator: "/", DotsAsSeparator: true})
	want = map[string]string{"/p/server/port": "8080", "/p/server/name": "Meu Servidor", "/p/msg": "linha1\nlinha2 ç", "/p/chave com espaco": "v"}
	if !reflect.DeepEqual(asMap(got), want) {
		t.Fatalf(".properties: %v", asMap(got))
	}

	toml := "title = \"x\"\n[db]\nhost = \"h\"\nport = 5432\n[db.pool]\nmax = 10\ntags = [\"a\", \"b\"]\n"
	got, _ = Parse(KindTOML, []byte(toml), o)
	want = map[string]string{"/cfg/title": "x", "/cfg/db/host": "h", "/cfg/db/port": "5432", "/cfg/db/pool/max": "10", "/cfg/db/pool/tags": `["a","b"]`}
	if !reflect.DeepEqual(asMap(got), want) {
		t.Fatalf(".toml: %v", asMap(got))
	}

	tree := `{"db":{"host":"h","port":5432,"ratio":1.50,"big":12345678901234567890,"on":true,"none":null,"list":[1,{"a":2}]},"empty":{}}`
	got, _ = Parse(KindJSON, []byte(tree), o)
	want = map[string]string{"/cfg/db/host": "h", "/cfg/db/port": "5432", "/cfg/db/ratio": "1.50", "/cfg/db/big": "12345678901234567890", "/cfg/db/on": "true", "/cfg/db/none": "", "/cfg/db/list": `[1,{"a":2}]`}
	if !reflect.DeepEqual(asMap(got), want) {
		t.Fatalf("json árvore: %v", asMap(got))
	}
	got, _ = Parse(KindYAML, []byte("app:\n  name: x\n  replicas: 3\n"), o)
	if !reflect.DeepEqual(asMap(got), map[string]string{"/cfg/app/name": "x", "/cfg/app/replicas": "3"}) {
		t.Fatalf("yaml árvore: %v", asMap(got))
	}
	if _, err := Parse(KindJSON, []byte(`[1,2]`), o); domain.CodeOf(err) != domain.CodeInvalidFormat {
		t.Fatalf("lista no topo: %v", err)
	}
}

func TestDetectKind(t *testing.T) {
	cases := map[string]string{
		"backup.etcdstudio": KindStudio, "x.json": KindJSON, "x.YML": KindYAML, ".env": KindEnv, ".env.production": KindEnv,
		"app.env": KindEnv, "a.properties": KindProperties, "c.toml": KindTOML,
	}
	for name, want := range cases {
		if got := DetectKind(name, []byte("{}")); got != want {
			t.Errorf("%s: %s, quer %s", name, got, want)
		}
	}
	if DetectKind("semextensao", []byte(`{"meta":{"format":"etcd-studio"}}`)) != KindStudio {
		t.Error("conteúdo .etcdstudio sem extensão")
	}
}

func FuzzRoundTrip(f *testing.F) {
	f.Add("/a", []byte("v"))
	f.Add("/b\xff", []byte{0, 1, 2})
	f.Add("$base64:x", []byte("  \r\n\t "))
	f.Fuzz(func(t *testing.T, key string, value []byte) {
		if key == "" || strings.ContainsRune(key, '\x00') {
			return
		}
		es := []Entry{{Key: key, Value: value}}
		for _, kind := range []string{KindJSON, KindYAML} {
			var b bytes.Buffer
			w, _ := NewWriter(&b, kind, StudioMeta{})
			_ = w.Write(es[0])
			_ = w.Close()
			got, err := Parse(kind, b.Bytes(), ParseOptions{Mapping: MapKeys})
			if err != nil || len(got) != 1 || got[0].Key != key || !bytes.Equal(got[0].Value, value) {
				t.Fatalf("%s: %q=%q → %+v %v\n%s", kind, key, value, got, err, b.Bytes())
			}
		}
		var b bytes.Buffer
		w, _ := NewWriter(&b, KindStudio, StudioMeta{})
		_ = w.Write(es[0])
		_ = w.Close()
		sf, err := ReadStudio(b.Bytes())
		if err != nil || sf.Entries[0].Key != key || !bytes.Equal(sf.Entries[0].Value, value) {
			t.Fatalf("studio: %v", err)
		}
	})
}

func FuzzParsers(f *testing.F) {
	for _, s := range []string{"A=1\n", "a.b=c\\\n d", "[x]\ny=1", `{"a":{"b":1}}`, "a:\n  - 1\n", `{"meta":{"format":"etcd-studio","version":1},"entries":[],"count":0,"sha256":"x"}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, k := range []string{KindEnv, KindProperties, KindTOML, KindJSON, KindYAML} {
			_, _ = Parse(k, []byte(s), ParseOptions{Prefix: "/p/", DotsAsSeparator: true})
		}
		_, _ = ReadStudio([]byte(s))
	})
}

// Revisão da E7: o YAML de configuração mantém o texto original dos
// escalares (1.10 não vira 1.1), aplica âncoras e merge, e chaves que não são
// texto viram pasta pelo texto.
func TestParseYAMLKeepsScalarText(t *testing.T) {
	src := `
base: &b
  timeout: 30s
  retries: 3
svc:
  <<: *b
  retries: 5
  version: 1.10
  hex: 0x1F
  exp: 1e3
  off: false
  nada: ~
  quoted: "007"
  ports:
    80: http
  tags: [a, b]
  bin: !!binary AAH+/w==
`
	es, mapping, err := ParseMapping(KindYAML, []byte(src), ParseOptions{Prefix: "/cfg/"})
	if err != nil || mapping != MapTree {
		t.Fatalf("%v %s", err, mapping)
	}
	got := asMap(es)
	want := map[string]string{
		"/cfg/base/timeout": "30s", "/cfg/base/retries": "3",
		"/cfg/svc/timeout": "30s", "/cfg/svc/retries": "5", "/cfg/svc/version": "1.10",
		"/cfg/svc/hex": "0x1F", "/cfg/svc/exp": "1e3", "/cfg/svc/off": "false", "/cfg/svc/nada": "",
		"/cfg/svc/quoted": "007", "/cfg/svc/ports/80": "http", "/cfg/svc/tags": `["a","b"]`,
		"/cfg/svc/bin": "\x00\x01\xfe\xff",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestParseMappingResolvedAndTreeDedupe(t *testing.T) {
	exported := write(t, KindJSON, tricky)
	if _, m, err := ParseMapping(KindJSON, exported, ParseOptions{Mapping: MapAuto}); err != nil || m != MapKeys {
		t.Fatalf("exportação em auto deveria resolver para chaves: %s %v", m, err)
	}
	es, m, err := ParseMapping(KindJSON, []byte(`{"a/b":"1","a":{"b":"2"}}`), ParseOptions{Mapping: MapTree})
	if err != nil || m != MapTree || len(es) != 1 {
		t.Fatalf("árvore com chave repetida: %v %s %v", es, m, err)
	}
	if got := CommonPrefix(tricky[:10], "/"); got != "/app/" {
		t.Fatalf("prefixo comum: %q", got)
	}
	if got := CommonPrefix([]Entry{{Key: "/a/x"}, {Key: "/ab/y"}}, "/"); got != "/" {
		t.Fatalf("prefixo comum corta no separador: %q", got)
	}
}

func TestPropertiesSurrogatePair(t *testing.T) {
	es, err := Parse(KindProperties, []byte(`emoji=😀 e ç`), ParseOptions{})
	if err != nil || len(es) != 1 || string(es[0].Value) != "😀 e ç" {
		t.Fatalf("%v %v", es, err)
	}
}

// Pendência da revisão da E7: TOML também mantém o texto dos números e datas.
func TestParseTOMLKeepsScalarText(t *testing.T) {
	src := `
version = 1.10
hex = 0x1F
big = 1_000
when = 1979-05-27T07:32:00Z
day = 2024-01-02
name = "x"
on = true
srv.port = 8080
[db]
ratio = 0.50
inline = { a = 2.0, b = "s" }
[[items]]
v = 1.10
`
	es, err := Parse(KindTOML, []byte(src), ParseOptions{Prefix: "/t/"})
	if err != nil {
		t.Fatal(err)
	}
	got := asMap(es)
	want := map[string]string{
		"/t/version": "1.10", "/t/hex": "0x1F", "/t/big": "1_000", "/t/when": "1979-05-27T07:32:00Z",
		"/t/day": "2024-01-02", "/t/name": "x", "/t/on": "true", "/t/srv/port": "8080",
		"/t/db/ratio": "0.50", "/t/db/inline/a": "2.0", "/t/db/inline/b": "s", "/t/items": `[{"v":1.1}]`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
