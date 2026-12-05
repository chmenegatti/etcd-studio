package schema

import (
	"strings"
	"testing"
)

func TestMatch(t *testing.T) {
	cases := []struct {
		p, k string
		ok   bool
	}{
		{"/config/*/app.json", "/config/svc/app.json", true},
		{"/config/*/app.json", "/config/a/b/app.json", false},
		{"/config/**", "/config/a/b/c", true},
		{"/config/**", "/configx", false},
		{"/a/**/b", "/a/b", true},
		{"/a/**/b", "/a/x/y/b", true},
		{"/svc/?/x", "/svc/ç/x", true},
		{"/svc/?/x", "/svc/ab/x", false},
		{"*.json", "a.json", true},
		{"*.json", "/a.json", false},
		{"/exato", "/exato", true},
		{"/exato", "/exato/", false},
	}
	for _, c := range cases {
		if got := Match(c.p, c.k, '/'); got != c.ok {
			t.Errorf("Match(%q, %q) = %v", c.p, c.k, got)
		}
	}
	if ValidPattern("") || ValidPattern("/a/***") || !ValidPattern("/a/**") {
		t.Fatal("ValidPattern")
	}
}

const svcSchema = `{
  "type": "object",
  "required": ["name", "port"],
  "additionalProperties": false,
  "properties": {
    "name": {"type": "string", "minLength": 2},
    "port": {"type": "integer", "minimum": 1, "maximum": 65535},
    "mode": {"enum": ["a", "b"]},
    "tags": {"type": "array", "items": {"$ref": "tag.json"}},
    "url": {"type": "string", "format": "uri"}
  }
}`

func reg(t *testing.T, extra ...Schema) *Registry {
	r := NewRegistry()
	list := append([]Schema{{ID: "svc", Name: "Serviço", Text: svcSchema, Mode: ModeBlock, Rules: []Rule{{Pattern: "/svc/**"}}}}, extra...)
	r.Set(list)
	return r
}

func TestValidateJSON(t *testing.T) {
	r := reg(t, Schema{ID: "tag", Name: "Tag", Text: `{"type":"string","pattern":"^[a-z]+$"}`, Mode: ModeWarn})
	if m := r.Match("c1", "dev", "/svc/a", '/'); len(m) != 1 || m[0].Error != "" {
		t.Fatalf("compila com $ref ao cadastrado %+v", m)
	}
	val := "{\n  \"name\": \"x\",\n  \"port\": 70000,\n  \"mode\": \"c\",\n  \"tags\": [\"ok\", \"NÃO\"],\n  \"extra\": 1,\n  \"url\": \"::\"\n}"
	res := r.Validate("c1", "dev", "/svc/a", '/', []byte(val), "")
	if len(res.Schemas) != 1 || !res.Blocked || res.ParseError != "" {
		t.Fatalf("res %+v", res)
	}
	got := map[string]Issue{}
	for _, is := range res.Issues {
		got[is.Code] = is
	}
	for code, want := range map[string]struct {
		ptr       string
		line, col int
	}{
		"min_length":            {"/name", 2, 11},
		"maximum":               {"/port", 3, 11},
		"enum":                  {"/mode", 4, 11},
		"pattern":               {"/tags/1", 5, 18},
		"additional_properties": {"", 6, 3},
		"format":                {"/url", 7, 10},
	} {
		is, ok := got[code]
		if !ok || is.Pointer != want.ptr || is.Line != want.line || is.Column != want.col {
			t.Errorf("%s: %+v (quero %+v)", code, is, want)
		}
	}
	if got["maximum"].Params["want"] != "65535" || got["additional_properties"].Params["properties"] != "extra" {
		t.Fatalf("params %+v", got)
	}
	ok := r.Validate("c1", "dev", "/svc/a", '/', []byte(`{"name":"ab","port":80}`), "")
	if len(ok.Issues) != 0 || ok.Blocked {
		t.Fatalf("válido %+v", ok)
	}
	miss := r.Validate("c1", "dev", "/svc/a", '/', []byte(`{"name":"ab"}`), "")
	if len(miss.Issues) != 1 || miss.Issues[0].Code != "required" || miss.Issues[0].Params["missing"] != "port" {
		t.Fatalf("required %+v", miss)
	}
	if none := r.Validate("c1", "dev", "/outra", '/', []byte(`x`), ""); len(none.Schemas) != 0 || len(none.Issues) != 0 {
		t.Fatalf("sem schema %+v", none)
	}
}

func TestValidateYAMLAndParse(t *testing.T) {
	r := reg(t, Schema{ID: "tag", Name: "Tag", Text: `{"type":"string"}`, Mode: ModeWarn})
	res := r.Validate("c1", "dev", "/svc/a", '/', []byte("name: ação\nport: \"80\"\n"), "yaml")
	if len(res.Issues) != 1 || res.Issues[0].Code != "type" || res.Issues[0].Pointer != "/port" || res.Issues[0].Line != 2 || res.Issues[0].Column != 7 {
		t.Fatalf("yaml %+v", res)
	}
	bad := r.Validate("c1", "dev", "/svc/a", '/', []byte("{x: [}"), "")
	if bad.ParseError == "" || !bad.Blocked {
		t.Fatalf("não parseia %+v", bad)
	}
	// número grande não perde precisão
	big := r.Validate("c1", "dev", "/svc/a", '/', []byte(`{"name":"ab","port":12345678901234567890}`), "json")
	if len(big.Issues) != 1 || big.Issues[0].Params["got"] != "12345678901234567890" {
		t.Fatalf("big %+v", big.Issues)
	}
}

func TestRulesAndCompile(t *testing.T) {
	r := NewRegistry()
	r.Set([]Schema{
		{ID: "p", Name: "Só prod", Text: `{"type":"object"}`, Mode: ModeWarn, Rules: []Rule{{Pattern: "/x/*", Environments: []string{"prod"}}}},
		{ID: "c", Name: "Só c2", Text: `{"type":"object"}`, Mode: ModeWarn, Rules: []Rule{{Pattern: "/x/*", ConnIDs: []string{"c2"}}}},
		{ID: "bad", Name: "Quebrado", Text: `{"type": 3}`, Mode: ModeBlock, Rules: []Rule{{Pattern: "/x/*"}}},
		{ID: "remote", Name: "Remoto", Text: `{"$ref": "https://example.com/s.json"}`, Mode: ModeWarn, Rules: []Rule{{Pattern: "/y"}}},
	})
	if m := r.Match("c1", "prod", "/x/a", '/'); len(m) != 2 || m[0].ID != "p" || m[1].ID != "bad" || m[1].Error == "" {
		t.Fatalf("match prod %+v", m)
	}
	if m := r.Match("c2", "dev", "/x/a", '/'); len(m) != 2 || m[0].ID != "c" {
		t.Fatalf("match c2 %+v", m)
	}
	// schema que não compila não bloqueia nem valida
	if res := r.Validate("c1", "dev", "/x/a", '/', []byte(`[]`), ""); res.Blocked || len(res.Issues) != 0 {
		t.Fatalf("quebrado %+v", res)
	}
	m := r.Match("c1", "dev", "/y", '/')
	if len(m) != 1 || !strings.Contains(m[0].Error, "referência externa") || strings.Contains(m[0].Error, baseURL) {
		t.Fatalf("remoto %+v", m)
	}
	if err := r.Check(Schema{ID: "n", Text: `{"type":"object","properties":{"a":{"$ref":"p.json"}}}`}); err != nil {
		t.Fatalf("ref a cadastrado %v", err)
	}
	if err := r.Check(Schema{ID: "n", Text: `{`}); err == nil {
		t.Fatal("json inválido")
	}
	res, err := r.Test(Schema{Name: "rascunho", Text: `{"type":"string"}`}, []byte(`1`), "")
	if err != nil || len(res.Issues) != 1 || res.Issues[0].Code != "type" {
		t.Fatalf("test %+v %v", res, err)
	}
}
