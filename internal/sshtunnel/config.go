package sshtunnel

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// HostEntry é um host do ~/.ssh/config, para preencher o formulário.
type HostEntry struct {
	Alias        string   `json:"alias"`
	HostName     string   `json:"hostName"`
	User         string   `json:"user"`
	Port         int      `json:"port"`
	IdentityFile string   `json:"identityFile"`
	ProxyJump    []string `json:"proxyJump"`
}

// DefaultConfigPath devolve ~/.ssh/config.
func DefaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".ssh", "config")
}

// ReadConfig lê o arquivo (ausente = lista vazia).
func ReadConfig(path string) ([]HostEntry, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	home, _ := os.UserHomeDir()
	return ParseConfig(io.LimitReader(f, 1<<20), home), nil
}

type block struct {
	patterns []string
	opts     map[string]string
}

// ParseConfig entende o subconjunto útil para o túnel: Host, HostName,
// User, Port, IdentityFile e ProxyJump. Lista só aliases concretos (sem
// curingas); valores de blocos com curinga que casam (ex.: "Host *")
// completam o que faltar, como no OpenSSH (primeiro valor vence). Include,
// Match e tokens %h etc. não são suportados.
func ParseConfig(r io.Reader, home string) []HostEntry {
	var blocks []*block
	cur := &block{patterns: []string{"*"}, opts: map[string]string{}} // opções antes do primeiro Host valem para todos
	blocks = append(blocks, cur)
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val := splitDirective(line)
		if key == "" {
			continue
		}
		switch key {
		case "host":
			cur = &block{patterns: strings.Fields(val), opts: map[string]string{}}
			blocks = append(blocks, cur)
		case "match":
			cur = &block{opts: map[string]string{}} // não suportado: ignora o bloco
			blocks = append(blocks, cur)
		case "hostname", "user", "port", "identityfile", "proxyjump":
			if _, ok := cur.opts[key]; !ok {
				cur.opts[key] = strings.Trim(val, `"`)
			}
		}
	}
	var out []HostEntry
	seen := map[string]bool{}
	for _, b := range blocks {
		for _, alias := range b.patterns {
			if alias == "" || strings.ContainsAny(alias, "*?!") || seen[alias] {
				continue
			}
			seen[alias] = true
			out = append(out, resolve(alias, blocks, home))
		}
	}
	return out
}

func resolve(alias string, blocks []*block, home string) HostEntry {
	opts := map[string]string{}
	for _, b := range blocks {
		if !matches(alias, b.patterns) {
			continue
		}
		for k, v := range b.opts {
			if _, ok := opts[k]; !ok {
				opts[k] = v
			}
		}
	}
	e := HostEntry{Alias: alias, HostName: alias, Port: 22}
	if v := opts["hostname"]; v != "" {
		e.HostName = v
	}
	e.User = opts["user"]
	if p, err := strconv.Atoi(opts["port"]); err == nil && p > 0 && p < 65536 {
		e.Port = p
	}
	if v := opts["identityfile"]; v != "" {
		if strings.HasPrefix(v, "~/") && home != "" {
			v = filepath.Join(home, v[2:])
		}
		e.IdentityFile = v
	}
	if v := opts["proxyjump"]; v != "" && !strings.EqualFold(v, "none") {
		for _, j := range strings.Split(v, ",") {
			if j = strings.TrimSpace(j); j != "" {
				e.ProxyJump = append(e.ProxyJump, j)
			}
		}
	}
	return e
}

func matches(host string, patterns []string) bool {
	ok := false
	for _, p := range patterns {
		neg := strings.HasPrefix(p, "!")
		if m, _ := filepath.Match(strings.TrimPrefix(p, "!"), host); m {
			if neg {
				return false
			}
			ok = true
		}
	}
	return ok
}

func splitDirective(line string) (string, string) {
	i := strings.IndexAny(line, " \t=")
	if i < 0 {
		return strings.ToLower(line), ""
	}
	key := strings.ToLower(line[:i])
	val := strings.TrimLeft(line[i:], " \t=")
	return key, strings.TrimSpace(val)
}
