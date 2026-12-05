package etcdctl

import (
	"sort"
	"strconv"
	"strings"
)

// Motivos de erro de leitura (chave i18n term.err.<reason>).
const (
	ErrEmpty           = "empty"
	ErrUnterminated    = "unterminated_quote"
	ErrUnknownCommand  = "unknown_command"
	ErrUnsupportedCmd  = "unsupported_command"
	ErrIncomplete      = "incomplete_command" // grupo sem subcomando ("member")
	ErrUnknownFlag     = "unknown_flag"
	ErrContextFlag     = "context_flag" // --endpoints etc.: vem da conexão
	ErrFlagValue       = "flag_value"   // flag sem valor ou valor inválido
	ErrMissingArg      = "missing_arg"
	ErrExtraArg        = "extra_arg"
	ErrBadArg          = "bad_arg"
	ErrFlagConflict    = "flag_conflict"
	ErrUnsupportedFlag = "unsupported_flag"
)

// Error é um erro de leitura da linha, com parâmetros para a mensagem.
type Error struct {
	Reason string
	Params map[string]string
}

func (e *Error) Error() string {
	keys := make([]string, 0, len(e.Params))
	for k := range e.Params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := []string{e.Reason}
	for _, k := range keys {
		parts = append(parts, k+"="+e.Params[k])
	}
	return strings.Join(parts, " ")
}

func perr(reason string, kv ...string) *Error {
	e := &Error{Reason: reason, Params: map[string]string{}}
	for i := 0; i+1 < len(kv); i += 2 {
		e.Params[kv[i]] = kv[i+1]
	}
	return e
}

// Parsed é uma linha lida.
type Parsed struct {
	Cmd   *Command
	Args  []string
	Flags map[string]string // nome longo → valor ("true" para bool)
	// Output: formato pedido com -w ("" = padrão do comando).
	Output string
}

// Bool diz se a flag booleana foi ligada.
func (p Parsed) Bool(name string) bool { return p.Flags[name] == "true" }

// Int devolve a flag inteira (0 se ausente; o parser já validou).
func (p Parsed) Int(name string) int64 {
	n, _ := strconv.ParseInt(p.Flags[name], 10, 64)
	return n
}

// Has diz se a flag apareceu.
func (p Parsed) Has(name string) bool { _, ok := p.Flags[name]; return ok }

// Parse lê uma linha. "etcdctl" no começo é aceito e ignorado.
func Parse(line string) (Parsed, error) {
	toks, open := Tokenize(line)
	if open {
		return Parsed{}, perr(ErrUnterminated)
	}
	words := texts(toks)
	if len(words) > 0 && words[0] == "etcdctl" {
		words = words[1:]
	}
	if len(words) == 0 {
		return Parsed{}, perr(ErrEmpty)
	}
	cmd, rest, err := resolve(words)
	if err != nil {
		return Parsed{}, err
	}
	p := Parsed{Cmd: cmd, Flags: map[string]string{}}
	endFlags := false
	for i := 0; i < len(rest); i++ {
		w := rest[i]
		if endFlags || !isFlag(w) {
			p.Args = append(p.Args, w)
			continue
		}
		if w == "--" {
			endFlags = true
			continue
		}
		name, val, hasVal := splitFlag(w)
		if ContextFlags[name] {
			return Parsed{}, perr(ErrContextFlag, "flag", "--"+name)
		}
		f := cmd.Flag(name)
		if f == nil {
			return Parsed{}, perr(ErrUnknownFlag, "flag", w, "command", cmd.Name)
		}
		if f.Kind == FlagBool {
			if !hasVal {
				val = "true"
			}
			if val != "true" && val != "false" {
				return Parsed{}, perr(ErrFlagValue, "flag", "--"+f.Name, "value", val)
			}
		} else if !hasVal {
			if i+1 >= len(rest) {
				return Parsed{}, perr(ErrFlagValue, "flag", "--"+f.Name, "value", "")
			}
			i++
			val = rest[i]
		}
		if err := checkValue(f, val); err != nil {
			return Parsed{}, err
		}
		if f.Name == "write-out" {
			p.Output = val
			continue
		}
		p.Flags[f.Name] = val
	}
	required := 0
	for _, a := range cmd.Args {
		if !a.Optional {
			required++
		}
	}
	if len(p.Args) < required {
		return Parsed{}, perr(ErrMissingArg, "arg", cmd.Args[len(p.Args)].Name, "usage", cmd.Usage())
	}
	if len(p.Args) > len(cmd.Args) {
		return Parsed{}, perr(ErrExtraArg, "arg", p.Args[len(cmd.Args)], "usage", cmd.Usage())
	}
	for i, a := range p.Args {
		if err := checkArg(cmd.Args[i], a); err != nil {
			return Parsed{}, err
		}
	}
	return p, nil
}

// resolve acha o comando pelas primeiras palavras.
func resolve(words []string) (*Command, []string, error) {
	first := words[0]
	if a, ok := aliases[first]; ok {
		first = a
	}
	if Groups[first] {
		if len(words) < 2 || isFlag(words[1]) {
			return nil, nil, perr(ErrIncomplete, "command", first)
		}
		name := first + " " + words[1]
		if Unsupported[name] {
			return nil, nil, perr(ErrUnsupportedCmd, "command", name)
		}
		if c := Lookup(name); c != nil {
			return c, words[2:], nil
		}
		return nil, nil, perr(ErrUnknownCommand, "command", name)
	}
	if Unsupported[first] {
		return nil, nil, perr(ErrUnsupportedCmd, "command", first)
	}
	if c := Lookup(first); c != nil {
		return c, words[1:], nil
	}
	return nil, nil, perr(ErrUnknownCommand, "command", first)
}

func texts(toks []Token) []string {
	out := make([]string, len(toks))
	for i, t := range toks {
		out[i] = t.Text
	}
	return out
}

// isFlag: começa com "-" e não é um número negativo nem "-" sozinho.
func isFlag(w string) bool {
	if len(w) < 2 || w[0] != '-' {
		return false
	}
	_, err := strconv.ParseFloat(w, 64)
	return err != nil
}

// splitFlag separa "--nome=valor" / "-w=json" / "-w".
func splitFlag(w string) (name, val string, hasVal bool) {
	w = strings.TrimLeft(w, "-")
	if i := strings.IndexByte(w, '='); i >= 0 {
		return w[:i], w[i+1:], true
	}
	return w, "", false
}

func checkValue(f *Flag, v string) error {
	switch f.Kind {
	case FlagInt:
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return perr(ErrFlagValue, "flag", "--"+f.Name, "value", v)
		}
	case FlagEnum:
		for _, x := range f.Values {
			if x == v {
				return nil
			}
		}
		return perr(ErrFlagValue, "flag", "--"+f.Name, "value", v, "values", strings.Join(f.Values, ", "))
	case FlagString:
		if v == "" {
			return perr(ErrFlagValue, "flag", "--"+f.Name, "value", v)
		}
	}
	return nil
}

func checkArg(a Arg, v string) error {
	switch a.Kind {
	case ArgRev:
		if n, err := strconv.ParseInt(v, 10, 64); err != nil || n <= 0 {
			return perr(ErrBadArg, "arg", a.Name, "value", v)
		}
	case ArgLease: // lease é int64 positivo
		if n, err := strconv.ParseInt(v, 16, 64); err != nil || n <= 0 {
			return perr(ErrBadArg, "arg", a.Name, "value", v)
		}
	case ArgMember:
		if n, err := strconv.ParseUint(v, 16, 64); err != nil || n == 0 {
			return perr(ErrBadArg, "arg", a.Name, "value", v)
		}
	}
	return nil
}

// Redact devolve a linha para guardar no histórico: o valor de um put não
// vai para o disco (o histórico fica em texto; valores podem ser segredos).
// O resto da linha fica (chave e flags); redacted diz se algo foi omitido.
func Redact(line string) (out string, redacted bool) {
	p, err := Parse(line)
	if err != nil || p.Cmd.Name != "put" {
		return line, false
	}
	toks, _ := Tokenize(line)
	i := 1 // depois de "put"
	if toks[0].Text == "etcdctl" {
		i = 2
	}
	pos, endFlags := 0, false
	for ; i < len(toks); i++ {
		w := toks[i].Text
		if !endFlags && w == "--" {
			endFlags = true
			continue
		}
		if !endFlags && isFlag(w) {
			name, _, has := splitFlag(w)
			if f := p.Cmd.Flag(name); f != nil && f.Kind != FlagBool && !has {
				i++
			}
			continue
		}
		if pos++; pos == 2 {
			return strings.TrimRight(line[:toks[i].Start]+strings.TrimLeft(line[toks[i].End:], " \t"), " \t") + " ", true
		}
	}
	return line, false
}
