package etcdctl

import "strings"

// Class diz o que um comando faz — decide confirmação e somente leitura.
type Class string

const (
	ClassRead   Class = "read"   // só lê
	ClassWrite  Class = "write"  // grava chaves (put, del)
	ClassAdmin  Class = "admin"  // operação de cluster (mesmas confirmações da Administração)
	ClassStream Class = "stream" // watch: saída contínua até parar
)

// ArgKind orienta o autocomplete do argumento.
type ArgKind string

const (
	ArgKey    ArgKind = "key"    // caminho de chave (completa pelo etcd)
	ArgValue  ArgKind = "value"  // valor livre
	ArgRev    ArgKind = "rev"    // revisão
	ArgMember ArgKind = "member" // ID de membro (hex)
	ArgLease  ArgKind = "lease"  // ID de lease (hex)
	ArgName   ArgKind = "name"   // nome livre
)

// FlagKind é o tipo do valor de uma flag.
type FlagKind string

const (
	FlagBool   FlagKind = "bool"
	FlagString FlagKind = "string"
	FlagInt    FlagKind = "int"
	FlagEnum   FlagKind = "enum"
)

// Arg é um argumento posicional.
type Arg struct {
	Name     string  `json:"name"` // como aparece no uso (KEY, VALUE…)
	Kind     ArgKind `json:"kind"`
	Optional bool    `json:"optional"`
}

// Flag é uma opção de linha de comando.
type Flag struct {
	Name   string   `json:"name"`            // sem os traços
	Short  string   `json:"short,omitempty"` // letra (-w)
	Kind   FlagKind `json:"kind"`
	Values []string `json:"values,omitempty"` // enum
	Arg    string   `json:"arg,omitempty"`    // nome do valor no uso
}

// Command é um comando aceito pelo terminal.
type Command struct {
	Name  string `json:"name"` // "get", "member add"…
	Class Class  `json:"class"`
	Args  []Arg  `json:"args"`
	Flags []Flag `json:"flags"`
}

// Usage monta a linha de uso ("get KEY [RANGE_END] [flags]").
func (c *Command) Usage() string {
	parts := []string{c.Name}
	for _, a := range c.Args {
		if a.Optional {
			parts = append(parts, "["+a.Name+"]")
		} else {
			parts = append(parts, a.Name)
		}
	}
	if len(c.Flags) > 0 {
		parts = append(parts, "[flags]")
	}
	return strings.Join(parts, " ")
}

// Flag procura uma flag do comando (ou global) pelo nome longo ou curto.
func (c *Command) Flag(name string) *Flag {
	for _, fs := range [][]Flag{c.Flags, GlobalFlags} {
		for i := range fs {
			if fs[i].Name == name || (fs[i].Short != "" && fs[i].Short == name) {
				return &fs[i]
			}
		}
	}
	return nil
}

// Formatos de saída (-w).
const (
	OutSimple = "simple"
	OutJSON   = "json"
	OutTable  = "table"
)

// GlobalFlags valem para todos os comandos.
var GlobalFlags = []Flag{
	{Name: "write-out", Short: "w", Kind: FlagEnum, Values: []string{OutSimple, OutJSON, OutTable}, Arg: "FORMAT"},
}

// ContextFlags são flags globais do etcdctl que o app não aceita: a conexão
// (endpoints, credenciais, TLS, tempos) vem da conexão selecionada.
var ContextFlags = map[string]bool{
	"endpoints": true, "user": true, "password": true, "cacert": true, "cert": true, "key": true,
	"insecure-transport": true, "insecure-skip-tls-verify": true, "insecure-discovery": true,
	"dial-timeout": true, "command-timeout": true, "keepalive-time": true, "keepalive-timeout": true,
	"discovery-srv": true, "discovery-srv-name": true, "debug": true, "auth-jwt-token": true,
	"max-request-bytes": true, "max-recv-bytes": true,
}

// Unsupported são comandos do etcdctl que o terminal reconhece mas não
// executa (fora do subconjunto — ver ADR 0016).
var Unsupported = map[string]bool{
	"txn": true, "snapshot": true, "auth": true, "user": true, "role": true, "lock": true, "elect": true,
	"make-mirror": true, "move-leader": true, "check": true, "downgrade": true, "completion": true,
	"lease grant": true, "lease revoke": true, "lease keep-alive": true, "endpoint hashkv": true,
}

var (
	fPrefix   = Flag{Name: "prefix", Kind: FlagBool}
	fRev      = Flag{Name: "rev", Kind: FlagInt, Arg: "REV"}
	fCluster  = Flag{Name: "cluster", Kind: FlagBool}
	fPeerURLs = Flag{Name: "peer-urls", Kind: FlagString, Arg: "URLS"}
)

// Commands é o subconjunto aceito.
var Commands = []Command{
	{Name: "get", Class: ClassRead,
		Args: []Arg{{Name: "KEY", Kind: ArgKey}, {Name: "RANGE_END", Kind: ArgKey, Optional: true}},
		Flags: []Flag{fPrefix, {Name: "from-key", Kind: FlagBool}, {Name: "keys-only", Kind: FlagBool},
			{Name: "print-value-only", Kind: FlagBool}, {Name: "count-only", Kind: FlagBool},
			{Name: "limit", Kind: FlagInt, Arg: "N"}, fRev,
			{Name: "sort-order", Kind: FlagEnum, Values: []string{"ascend", "descend", "none"}, Arg: "ORDER"},
			{Name: "sort-by", Kind: FlagEnum, Values: []string{"key", "create", "modify", "version", "value"}, Arg: "TARGET"}}},
	{Name: "put", Class: ClassWrite,
		Args:  []Arg{{Name: "KEY", Kind: ArgKey}, {Name: "VALUE", Kind: ArgValue}},
		Flags: []Flag{{Name: "prev-kv", Kind: FlagBool}}},
	{Name: "del", Class: ClassWrite,
		Args:  []Arg{{Name: "KEY", Kind: ArgKey}},
		Flags: []Flag{fPrefix}},
	{Name: "watch", Class: ClassStream,
		Args:  []Arg{{Name: "KEY", Kind: ArgKey}, {Name: "RANGE_END", Kind: ArgKey, Optional: true}},
		Flags: []Flag{fPrefix, fRev, {Name: "prev-kv", Kind: FlagBool}}},
	{Name: "lease list", Class: ClassRead},
	{Name: "lease timetolive", Class: ClassRead,
		Args:  []Arg{{Name: "LEASE_ID", Kind: ArgLease}},
		Flags: []Flag{{Name: "keys", Kind: FlagBool}}},
	{Name: "member list", Class: ClassRead},
	{Name: "member add", Class: ClassAdmin,
		Args:  []Arg{{Name: "NAME", Kind: ArgName}},
		Flags: []Flag{fPeerURLs, {Name: "learner", Kind: FlagBool}}},
	{Name: "member remove", Class: ClassAdmin, Args: []Arg{{Name: "MEMBER_ID", Kind: ArgMember}}},
	{Name: "member update", Class: ClassAdmin, Args: []Arg{{Name: "MEMBER_ID", Kind: ArgMember}}, Flags: []Flag{fPeerURLs}},
	{Name: "member promote", Class: ClassAdmin, Args: []Arg{{Name: "MEMBER_ID", Kind: ArgMember}}},
	{Name: "endpoint status", Class: ClassRead, Flags: []Flag{fCluster}},
	{Name: "endpoint health", Class: ClassRead, Flags: []Flag{fCluster}},
	{Name: "alarm list", Class: ClassRead},
	{Name: "alarm disarm", Class: ClassAdmin},
	{Name: "compaction", Class: ClassAdmin,
		Args:  []Arg{{Name: "REV", Kind: ArgRev}},
		Flags: []Flag{{Name: "physical", Kind: FlagBool}}},
	{Name: "defrag", Class: ClassAdmin, Flags: []Flag{fCluster}},
	{Name: "version", Class: ClassRead},
}

// Groups são as primeiras palavras de comandos de duas palavras.
var Groups = map[string]bool{"lease": true, "member": true, "endpoint": true, "alarm": true}

// Lookup acha um comando pelo nome completo.
func Lookup(name string) *Command {
	for i := range Commands {
		if Commands[i].Name == name {
			return &Commands[i]
		}
	}
	return nil
}

// Aliases do etcdctl aceitos como o nome principal.
var aliases = map[string]string{"delete": "del", "rm": "del"}
