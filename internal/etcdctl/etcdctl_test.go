package etcdctl

import (
	"errors"
	"strings"
	"testing"
)

func TestTokenize(t *testing.T) {
	toks, open := Tokenize(`put /a\ b 'x y' "q\"z\\" -w=json`)
	if open {
		t.Fatal("aberto")
	}
	want := []string{"put", "/a b", "x y", `q"z\`, "-w=json"}
	if len(toks) != len(want) {
		t.Fatalf("tokens %+v", toks)
	}
	for i, w := range want {
		if toks[i].Text != w {
			t.Fatalf("token %d = %q, quer %q", i, toks[i].Text, w)
		}
	}
	if toks[2].Start != 10 || toks[2].End != 15 || !toks[2].Quoted {
		t.Fatalf("posição %+v", toks[2])
	}
	if _, open := Tokenize(`put /a "sem fim`); !open {
		t.Fatal("aspas abertas não detectadas")
	}
	for _, s := range []string{"simples", "com espaço", "it's", `a"b\c`, ""} {
		toks, _ := Tokenize("x " + Quote(s))
		got := ""
		if len(toks) > 1 {
			got = toks[1].Text
		}
		if got != s {
			t.Fatalf("Quote(%q) → %q", s, got)
		}
	}
}

func TestParse(t *testing.T) {
	p, err := Parse(`etcdctl get /app --prefix --limit=10 -w json --sort-order descend`)
	if err != nil {
		t.Fatal(err)
	}
	if p.Cmd.Name != "get" || p.Args[0] != "/app" || !p.Bool("prefix") || p.Int("limit") != 10 || p.Output != "json" || p.Flags["sort-order"] != "descend" {
		t.Fatalf("%+v", p)
	}
	p, err = Parse(`member add infra4 --peer-urls=http://10.0.0.4:2380 --learner`)
	if err != nil || p.Cmd.Name != "member add" || p.Args[0] != "infra4" || p.Flags["peer-urls"] != "http://10.0.0.4:2380" || !p.Bool("learner") {
		t.Fatalf("%+v %v", p, err)
	}
	if p, err = Parse(`put /k -- --valor-com-traço`); err != nil || p.Args[1] != "--valor-com-traço" {
		t.Fatalf("-- %+v %v", p, err)
	}
	if p, err = Parse(`delete /k`); err != nil || p.Cmd.Name != "del" {
		t.Fatalf("alias %+v %v", p, err)
	}
	if p, err = Parse(`compaction 42 --physical=false`); err != nil || p.Bool("physical") {
		t.Fatalf("bool=false %+v %v", p, err)
	}

	cases := map[string]string{
		"":                           ErrEmpty,
		`get "aberto`:                ErrUnterminated,
		"rm-rf /":                    ErrUnknownCommand,
		"snapshot save x.db":         ErrUnsupportedCmd,
		"lease grant 60":             ErrUnsupportedCmd,
		"member":                     ErrIncomplete,
		"member foo":                 ErrUnknownCommand,
		"get /a --bogus":             ErrUnknownFlag,
		"get /a --endpoints=x:2379":  ErrContextFlag,
		"get /a --limit=abc":         ErrFlagValue,
		"get /a -w xml":              ErrFlagValue,
		"get /a --limit":             ErrFlagValue,
		"put /a":                     ErrMissingArg,
		"del /a /b":                  ErrExtraArg,
		"compaction zero":            ErrBadArg,
		"member remove xyz":          ErrBadArg,
		"get /a --prefix=talvez":     ErrFlagValue,
	}
	for line, reason := range cases {
		_, err := Parse(line)
		var pe *Error
		if !errors.As(err, &pe) || pe.Reason != reason {
			t.Errorf("%q: %v, quer %s", line, err, reason)
		}
	}
	_, err = Parse("put /a")
	var pe *Error
	errors.As(err, &pe)
	if pe.Params["arg"] != "VALUE" || pe.Params["usage"] != "put KEY VALUE [flags]" {
		t.Fatalf("parâmetros %+v", pe.Params)
	}
}

func TestRedact(t *testing.T) {
	cases := map[string]string{
		`put /db/senha s3cr3t`:          "put /db/senha ",
		`etcdctl put /a 'x y' --prev-kv`: "etcdctl put /a --prev-kv ",
		`put --prev-kv /a v`:            "put --prev-kv /a ",
		`put /a -- -v`:                  "put /a -- ",
	}
	for in, want := range cases {
		got, red := Redact(in)
		if !red || got != want {
			t.Errorf("Redact(%q) = %q %v, quer %q", in, got, red, want)
		}
	}
	if got, red := Redact("get /a"); red || got != "get /a" {
		t.Fatalf("get não muda: %q", got)
	}
}

func TestAnalyze(t *testing.T) {
	type c struct {
		line    string
		kind    string
		partial string
		arg     int
	}
	for _, x := range []c{
		{"", CtxCommand, "", -1},
		{"ge", CtxCommand, "ge", -1},
		{"member ", CtxCommand, "", -1},
		{"member re", CtxCommand, "re", -1},
		{"get ", CtxArg, "", 0},
		{"get /ap", CtxArg, "/ap", 0},
		{"get /app ", CtxArg, "", 1},
		{"get /app /z ", CtxFlag, "", -1},
		{"get /app --pre", CtxFlag, "--pre", -1},
		{"get /app -w ", CtxFlagValue, "", -1},
		{"get /app --sort-by=mo", CtxFlagValue, "mo", -1},
		{"get --limit 5 /a", CtxArg, "/a", 0},
		{`get "/com esp`, CtxArg, "/com esp", 0},
		{"member remove ", CtxArg, "", 0},
		{"bogus ", CtxNone, "", -1},
	} {
		ctx := Analyze(x.line, len(x.line))
		if ctx.Kind != x.kind || ctx.Partial != x.partial || ctx.ArgIndex != x.arg {
			t.Errorf("%q: %s %q %d", x.line, ctx.Kind, ctx.Partial, ctx.ArgIndex)
		}
	}
	// substitui a palavra inteira sob o cursor, não só até o cursor
	line := "get /apx --prefix"
	ctx := Analyze(line, 6)
	if ctx.From != 4 || ctx.To != 8 || ctx.Partial != "/a" {
		t.Fatalf("trecho %+v", ctx)
	}
	ctx = Analyze("get /a --sort-by=mo", 19)
	if ctx.From != 17 || ctx.Flag.Name != "sort-by" {
		t.Fatalf("valor após = %+v", ctx)
	}
}

func TestStaticSuggestions(t *testing.T) {
	labels := func(line string) []string {
		var out []string
		for _, s := range StaticSuggestions(Analyze(line, len(line))) {
			out = append(out, s.Label)
		}
		return out
	}
	if got := strings.Join(labels("me"), ","); got != "member" {
		t.Fatalf("grupo %s", got)
	}
	if got := strings.Join(labels("member p"), ","); got != "promote" {
		t.Fatalf("subcomando %s", got)
	}
	if got := strings.Join(labels("get /a --pre"), ","); got != "--prefix" {
		t.Fatalf("flag %s", got)
	}
	got := labels("get /a --prefix --")
	for _, l := range got {
		if l == "--prefix" {
			t.Fatal("flag repetida sugerida")
		}
	}
	if got := strings.Join(labels("get /a -w "), ","); got != "json,simple,table" {
		t.Fatalf("enum %s", got)
	}
	if got := strings.Join(labels("h"), ","); got != "help" {
		t.Fatalf("help %s", got)
	}
}

func TestKVOutput(t *testing.T) {
	kvs := []RawKV{
		{Key: []byte("/a"), Value: []byte(`{"x":1}`), CreateRevision: 2, ModRevision: 5, Version: 3},
		{Key: []byte("/b"), Value: []byte{0, 1, 2, 0xff}, CreateRevision: 4, ModRevision: 4, Version: 1, Lease: 0x1a},
	}
	o := KVOutput(kvs, 9, 2, false, KVOptions{})
	if o.Kind != KindKVs || o.Text != "/a\n{\"x\":1}\n/b\n"+o.KVs[1].Value || !o.KVs[1].Binary || o.KVs[0].Binary || o.KVs[1].Size != 4 {
		t.Fatalf("simple %+v", o)
	}
	if o := KVOutput(kvs, 9, 2, false, KVOptions{KeysOnly: true}); o.Text != "/a\n/b" || o.KVs[0].Value != "" {
		t.Fatalf("keys-only %q", o.Text)
	}
	if o := KVOutput(kvs, 9, 2, false, KVOptions{CountOnly: true}); o.Kind != KindText || o.Text != "2" {
		t.Fatalf("count %+v", o)
	}
	j := KVOutput(kvs, 9, 2, true, KVOptions{Mode: OutJSON})
	if j.Kind != KindJSON || !strings.Contains(j.Text, `"value": "{\"x\":1}"`) || !strings.Contains(j.Text, `"value_base64": "AAEC/w=="`) || !strings.Contains(j.Text, `"more": true`) {
		t.Fatalf("json %s", j.Text)
	}
	tb := KVOutput(kvs, 9, 2, false, KVOptions{Mode: OutTable})
	if tb.Kind != KindTable || tb.Table.Rows[1][4] != "1a" || !strings.HasPrefix(tb.Text, "+-----+") {
		t.Fatalf("table %+v\n%s", tb.Table, tb.Text)
	}
	big := KVOutput([]RawKV{{Key: []byte("/g"), Value: []byte(strings.Repeat("x", MaxValueBytes+10))}}, 1, 1, false, KVOptions{})
	if !big.KVs[0].Truncated || len(big.KVs[0].Value) != MaxValueBytes || big.KVs[0].Size != MaxValueBytes+10 {
		t.Fatal("valor grande não cortado")
	}
}

func TestTableOutput(t *testing.T) {
	tb := &Table{Columns: []string{"ID", "NOME"}, Rows: [][]string{{"8e9e", "infra1"}, {"91bc", "ção"}}}
	if o := TableOutput(tb, "", nil); o.Kind != KindTable || o.Text != "8e9e, infra1\n91bc, ção" {
		t.Fatalf("simple %q", o.Text)
	}
	o := TableOutput(tb, OutTable, nil)
	if !strings.Contains(o.Text, "| 91bc | ção    |") {
		t.Fatalf("ascii\n%s", o.Text)
	}
	if o := TableOutput(tb, OutJSON, map[string]int{"n": 2}); o.Kind != KindJSON || o.Table != nil || !strings.Contains(o.Text, `"n": 2`) {
		t.Fatalf("json %+v", o)
	}
}

func TestUTF16(t *testing.T) {
	s := "get /ção😀x"
	// "get /" 5, ç ã o = 3, 😀 = 2 unidades UTF-16
	if b := UTF16ToByte(s, 10); s[b:] != "x" {
		t.Fatalf("UTF16ToByte → %q", s[b:])
	}
	if u := ByteToUTF16(s, len(s)); u != 11 {
		t.Fatalf("ByteToUTF16 = %d", u)
	}
}
