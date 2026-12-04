package etcdctl

import (
	"sort"
	"strings"
)

// O que está sendo completado.
const (
	CtxCommand   = "command"    // nome do comando ou subcomando
	CtxFlag      = "flag"       // nome de flag
	CtxFlagValue = "flag_value" // valor de flag
	CtxArg       = "arg"        // argumento posicional
	CtxNone      = "none"       // nada a sugerir (ex.: além dos argumentos)
)

// Context é a posição do cursor na linha, para o autocomplete.
type Context struct {
	Kind string
	// Cmd: comando reconhecido (nil enquanto ainda se digita o nome).
	Cmd *Command
	// Group: primeira palavra de comando de duas palavras já digitada.
	Group string
	Flag  *Flag // CtxFlagValue
	Arg   *Arg  // CtxArg
	// ArgIndex: posição do argumento sob o cursor (-1 fora dos argumentos).
	ArgIndex int
	// Partial: o que já foi digitado da palavra (sem aspas).
	Partial string
	// From/To: trecho da linha (bytes) que a sugestão substitui.
	From, To int
	// Used: flags já usadas (não repetir).
	Used map[string]bool
}

// Analyze lê a linha até o cursor (offset em bytes).
func Analyze(line string, cursor int) Context {
	if cursor < 0 || cursor > len(line) {
		cursor = len(line)
	}
	head := line[:cursor]
	toks, open := Tokenize(head)
	ctx := Context{ArgIndex: -1, Used: map[string]bool{}, From: cursor, To: cursor}
	// palavra sob o cursor: a última, se o cursor não está depois de espaço
	// (ou se está dentro de aspas abertas)
	if len(toks) > 0 && (open || !isSpace(head[len(head)-1])) {
		cur := toks[len(toks)-1]
		toks = toks[:len(toks)-1]
		ctx.Partial, ctx.From, ctx.To = cur.Text, cur.Start, cursor
		all, _ := Tokenize(line)
		for _, t := range all {
			if t.Start == cur.Start {
				ctx.To = t.End
			}
		}
	}
	words := texts(toks)
	if len(words) > 0 && words[0] == "etcdctl" {
		words = words[1:]
	}
	// nome do comando
	if len(words) == 0 {
		ctx.Kind = CtxCommand
		return ctx
	}
	first := words[0]
	if a, ok := aliases[first]; ok {
		first = a
	}
	rest := words[1:]
	if Groups[first] {
		if len(words) == 1 {
			ctx.Kind, ctx.Group = CtxCommand, first
			return ctx
		}
		ctx.Cmd = Lookup(first + " " + words[1])
		rest = words[2:]
	} else {
		ctx.Cmd = Lookup(first)
	}
	if ctx.Cmd == nil {
		ctx.Kind = CtxNone
		return ctx
	}
	// flags e argumentos antes do cursor
	pos, endFlags := 0, false
	var pending *Flag // flag que espera valor na próxima palavra
	for _, w := range rest {
		if pending != nil {
			pending = nil
			continue
		}
		if !endFlags && w == "--" {
			endFlags = true
			continue
		}
		if !endFlags && isFlag(w) {
			name, _, has := splitFlag(w)
			if f := ctx.Cmd.Flag(name); f != nil {
				ctx.Used[f.Name] = true
				if f.Kind != FlagBool && !has {
					pending = f
				}
			}
			continue
		}
		pos++
	}
	partial := ctx.Partial
	switch {
	case pending != nil:
		ctx.Kind, ctx.Flag = CtxFlagValue, pending
	case !endFlags && strings.HasPrefix(partial, "-"):
		if name, val, has := splitFlag(partial); has {
			if f := ctx.Cmd.Flag(name); f != nil {
				ctx.Kind, ctx.Flag = CtxFlagValue, f
				ctx.From += strings.IndexByte(line[ctx.From:], '=') + 1
				ctx.Partial = val
				return ctx
			}
			ctx.Kind = CtxNone
			return ctx
		}
		ctx.Kind = CtxFlag
	case pos < len(ctx.Cmd.Args):
		ctx.Kind, ctx.ArgIndex, ctx.Arg = CtxArg, pos, &ctx.Cmd.Args[pos]
	default:
		ctx.Kind = CtxFlag // sem mais argumentos: só flags fazem sentido
		if partial != "" {
			ctx.Kind = CtxNone
		}
	}
	return ctx
}

// Suggestion é uma sugestão do autocomplete.
type Suggestion struct {
	Label  string `json:"label"`  // o que aparece
	Insert string `json:"insert"` // o que entra na linha
	Kind   string `json:"kind"`   // command | group | flag | value | key | dir | member | lease
	// Desc: chave i18n da descrição (term.cmd.*, term.flag.*) ou texto
	// literal em Detail (nome do membro, por exemplo).
	Desc   string `json:"desc,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// StaticSuggestions sugere o que não depende do etcd: comandos, flags e
// valores de enum. Chaves, membros e leases ficam com o serviço.
func StaticSuggestions(ctx Context) []Suggestion {
	var out []Suggestion
	p := ctx.Partial
	switch ctx.Kind {
	case CtxCommand:
		seen := map[string]bool{}
		for _, c := range Commands {
			words := strings.SplitN(c.Name, " ", 2)
			if ctx.Group != "" {
				if words[0] != ctx.Group || len(words) < 2 || !strings.HasPrefix(words[1], p) {
					continue
				}
				out = append(out, Suggestion{Label: words[1], Insert: words[1] + " ", Kind: "command", Desc: "term.cmd." + c.Name})
				continue
			}
			if !strings.HasPrefix(words[0], p) || seen[words[0]] {
				continue
			}
			seen[words[0]] = true
			if len(words) == 2 {
				out = append(out, Suggestion{Label: words[0], Insert: words[0] + " ", Kind: "group", Desc: "term.group." + words[0]})
			} else {
				out = append(out, Suggestion{Label: c.Name, Insert: c.Name + " ", Kind: "command", Desc: "term.cmd." + c.Name})
			}
		}
		if ctx.Group == "" {
			for _, w := range []string{"help", "clear"} {
				if strings.HasPrefix(w, p) {
					out = append(out, Suggestion{Label: w, Insert: w + " ", Kind: "command", Desc: "term.cmd." + w})
				}
			}
		}
	case CtxFlag:
		for _, fs := range [][]Flag{ctx.Cmd.Flags, GlobalFlags} {
			for _, f := range fs {
				name := "--" + f.Name
				short := f.Short != "" && p == "-"+f.Short
				if ctx.Used[f.Name] || (!strings.HasPrefix(name, p) && !short) {
					continue
				}
				ins := name + " "
				if f.Kind != FlagBool {
					ins = name + "="
				}
				label := name
				if f.Arg != "" {
					label += "=" + f.Arg
				}
				out = append(out, Suggestion{Label: label, Insert: ins, Kind: "flag", Desc: "term.flag." + f.Name})
			}
		}
	case CtxFlagValue:
		for _, v := range ctx.Flag.Values {
			if strings.HasPrefix(v, p) {
				out = append(out, Suggestion{Label: v, Insert: v + " ", Kind: "value"})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}
