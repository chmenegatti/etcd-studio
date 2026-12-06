package tmpl

import (
	"errors"
	"strings"
	"testing"
)

func reason(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Reason
	}
	return ""
}

func TestRender(t *testing.T) {
	tp := Template{Name: "svc", Variables: []Variable{
		{Name: "service", Required: true, Pattern: "[a-z][a-z0-9-]*"},
		{Name: "port", Default: "8080"},
		{Name: "desc"},
	}, Entries: []Entry{
		{Key: "/services/{{service}}/{{ env }}/config", Value: `{"name":"{{service}}","port":{{port}},"desc":"{{desc|json}}"}`},
		{Key: "/services/{{service}}/owner", Value: `literal \{{x}} {{connection}}`},
	}}
	if err := Check(tp); err != nil {
		t.Fatal(err)
	}
	if u := Used(tp); len(u) != 5 || u[0] != "service" || u[1] != "env" {
		t.Fatalf("used %v", u)
	}
	vals, err := Values(tp, map[string]string{"service": "api", "desc": `diz "oi"`}, map[string]string{"env": "dev", "connection": "Local"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := Render(tp, vals)
	if err != nil {
		t.Fatal(err)
	}
	if out[0].Key != "/services/api/dev/config" || out[0].Value != `{"name":"api","port":8080,"desc":"diz \"oi\""}` {
		t.Fatalf("render %+v", out[0])
	}
	if out[1].Value != "literal {{x}} Local" {
		t.Fatalf("escape %q", out[1].Value)
	}
	if _, err := Values(tp, map[string]string{}, nil); reason(err) != "template_var_required" {
		t.Fatalf("obrigatória %v", err)
	}
	if _, err := Values(tp, map[string]string{"service": "API!"}, nil); reason(err) != "template_var_mismatch" {
		t.Fatalf("padrão %v", err)
	}
	dup := Template{Name: "d", Variables: []Variable{{Name: "a"}, {Name: "b"}}, Entries: []Entry{{Key: "/x/{{a}}"}, {Key: "/x/{{b}}"}}}
	if _, err := Render(dup, map[string]string{"a": "1", "b": "1"}); reason(err) != "template_key_repeated" {
		t.Fatalf("repetida %v", err)
	}
	big := Template{Name: "g", Variables: []Variable{{Name: "a"}}, Entries: []Entry{{Key: "/g", Value: strings.Repeat("{{a}}", 300)}}}
	if _, err := Render(big, map[string]string{"a": strings.Repeat("x", MaxVarValue)}); reason(err) != "template_value_size" {
		t.Fatalf("valor grande depois de trocar %v", err)
	}
	js := Template{Name: "j", Variables: []Variable{{Name: "a"}}, Entries: []Entry{{Key: "/j", Value: `"{{a|json}}"`}}}
	if out, err := Render(js, map[string]string{"a": `<b>&"x"`}); err != nil || out[0].Value != `"<b>&\"x\""` {
		t.Fatalf("json %v %+v", err, out)
	}
}

func TestCheck(t *testing.T) {
	base := func(e Entry, vs ...Variable) Template { return Template{Name: "x", Variables: vs, Entries: []Entry{e}} }
	cases := map[string]Template{
		"template_name":         {Entries: []Entry{{Key: "/a"}}},
		"template_empty":        {Name: "x"},
		"template_undeclared":   base(Entry{Key: "/{{svc}}"}),
		"template_filter":       base(Entry{Key: "/{{env|upper}}"}),
		"template_ref":          base(Entry{Key: "/{{}}"}),
		"template_var_name":     base(Entry{Key: "/a"}, Variable{Name: "1x"}),
		"template_var_repeated": base(Entry{Key: "/a"}, Variable{Name: "a"}, Variable{Name: "a"}),
		"template_var_pattern":  base(Entry{Key: "/a"}, Variable{Name: "a", Pattern: "("}),
		"template_key_empty":    base(Entry{Key: "  "}),
	}
	for want, tp := range cases {
		if got := reason(Check(tp)); got != want {
			t.Errorf("%s: %s", want, got)
		}
	}
	if Escape(`{"a":"{{x}}","b":"\{{y}}","c":"{{ aberto"}`) != `{"a":"\{{x}}","b":"\{{y}}","c":"{{ aberto"}` {
		t.Fatal(Escape(`{"a":"{{x}}"}`))
	}
}
