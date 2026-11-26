// Package transfer lê e grava os arquivos de exportação, importação e
// backup (backlog 7.x): JSON e YAML (mapa chave → valor), arquivos de
// configuração (.env, .properties, .toml, JSON/YAML aninhado → chaves) e o
// formato próprio .etcdstudio, com metadados, revisões e SHA-256 por chave e
// do arquivo. Escrever é em fluxo (sem montar tudo em memória); nada aqui
// fala com o etcd.
package transfer

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
	"gopkg.in/yaml.v3"

	"etcdstudio/internal/domain"
)

// Entry é uma chave com valor (e metadados, quando vierem do etcd ou do
// formato próprio).
type Entry struct {
	Key            string
	Value          []byte
	CreateRevision int64
	ModRevision    int64
	Version        int64
	Lease          int64
}

// Formatos de arquivo.
const (
	KindJSON       = "json"
	KindYAML       = "yaml"
	KindStudio     = "etcdstudio"
	KindEnv        = "env"
	KindProperties = "properties"
	KindTOML       = "toml"
)

// MaxFile: arquivos maiores não são lidos para importar (memória).
const MaxFile = 256 << 20

// binaryMarker representa um valor que não é UTF-8 válido nos formatos de
// texto (JSON/YAML): {"$base64": "..."}. Assim exportar → importar dá os
// mesmos bytes.
const binaryMarker = "$base64"

// ---- escrita ---------------------------------------------------------------

// Writer grava entradas em fluxo num formato. As escritas no bufio.Writer
// descartam o erro de propósito: ele fica guardado e volta no Flush do
// Close, que é conferido.
type Writer interface {
	Write(e Entry) error
	Close() error // fecha o documento (não fecha o io.Writer)
}

// NewWriter cria o gravador do formato. Para o formato próprio, meta vai no
// cabeçalho.
func NewWriter(w io.Writer, kind string, meta StudioMeta) (Writer, error) {
	bw := bufio.NewWriterSize(w, 256<<10)
	switch kind {
	case KindJSON:
		return &jsonWriter{w: bw}, nil
	case KindYAML:
		return &yamlWriter{w: bw}, nil
	case KindStudio:
		return newStudioWriter(bw, meta)
	}
	return nil, domain.NewError(domain.CodeInvalidArgument, "formato de exportação inválido").WithDetail("format", kind)
}

// textValue: valor como texto se for UTF-8 válido; senão, o marcador base64.
func textValue(v []byte) any {
	if utf8.Valid(v) {
		return string(v)
	}
	return map[string]string{binaryMarker: base64.StdEncoding.EncodeToString(v)}
}

// keyText: chaves não-UTF-8 também vão como base64 no mapa (prefixo "$base64:").
func keyText(k string) string {
	if utf8.ValidString(k) && !strings.HasPrefix(k, binaryMarker+":") {
		return k
	}
	return binaryMarker + ":" + base64.StdEncoding.EncodeToString([]byte(k))
}

func keyFromText(k string) (string, error) {
	if !strings.HasPrefix(k, binaryMarker+":") {
		return k, nil
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(k, binaryMarker+":"))
	if err != nil {
		return "", fmt.Errorf("chave em base64 inválida: %w", err)
	}
	return string(b), nil
}

type jsonWriter struct {
	w     *bufio.Writer
	count int
}

func (j *jsonWriter) Write(e Entry) error {
	if j.count == 0 {
		_, _ = j.w.WriteString("{\n")
	} else {
		_, _ = j.w.WriteString(",\n")
	}
	j.count++
	k, err := json.Marshal(keyText(e.Key))
	if err != nil {
		return err
	}
	v, err := json.Marshal(textValue(e.Value))
	if err != nil {
		return err
	}
	_, _ = j.w.WriteString("  ")
	_, _ = j.w.Write(k)
	_, _ = j.w.WriteString(": ")
	_, _ = j.w.Write(v)
	return nil
}

func (j *jsonWriter) Close() error {
	if j.count == 0 {
		_, _ = j.w.WriteString("{")
	}
	_, _ = j.w.WriteString("\n}\n")
	return j.w.Flush()
}

type yamlWriter struct {
	w     *bufio.Writer
	count int
}

// Write grava "chave: valor" à mão. Chaves e valores de uma linha vão como
// string JSON (que é string YAML entre aspas duplas, com os mesmos escapes):
// o modo aspas-duplas do yaml.v3 perde, por exemplo, uma quebra de linha no
// começo do valor (achado pelo fuzz). Texto de várias linhas "limpo" vai em
// bloco literal, para continuar legível.
func (y *yamlWriter) Write(e Entry) error {
	k, err := jsonText(keyText(e.Key))
	if err != nil {
		return err
	}
	k = yamlSafe(k)
	if len(k) > 1000 { // chave implícita do YAML tem até 1024 caracteres: forma explícita
		_, _ = y.w.WriteString("? ")
		_, _ = y.w.Write(k)
		_, _ = y.w.WriteString("\n: ")
	} else {
		_, _ = y.w.Write(k)
		_, _ = y.w.WriteString(": ")
	}
	if v, ok := textValue(e.Value).(string); ok && literalOK(v) {
		writeLiteral(y.w, v)
	} else {
		// string de uma linha, ou {"$base64": "..."} (mapa em estilo fluxo)
		b, err := jsonText(textValue(e.Value))
		if err != nil {
			return err
		}
		_, _ = y.w.Write(yamlSafe(b))
		_ = y.w.WriteByte('\n')
	}
	y.count++
	return nil
}

// literalOK: várias linhas, sem \r nem outros controles, sem espaço ou
// quebra no começo (o bloco literal detecta a indentação pela 1ª linha).
func literalOK(s string) bool {
	if !strings.Contains(s, "\n") || s[0] == ' ' || s[0] == '\n' || s[0] == '\t' {
		return false
	}
	for _, r := range s {
		if (r < 0x20 && r != '\n') || !yamlPrintable(r) || r == 0xfeff || r == 0x85 || r == 0x2028 || r == 0x2029 {
			return false
		}
	}
	return true
}

// jsonText codifica sem escape de HTML (& < > ficam como estão).
func jsonText(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// yamlPrintable: caracteres que o YAML aceita crus (YAML 1.2, c-printable).
func yamlPrintable(r rune) bool {
	switch {
	case r == '\t' || r == '\n' || r == '\r':
		return true
	case r >= 0x20 && r <= 0x7e, r == 0x85:
		return true
	case r >= 0xa0 && r <= 0xd7ff, r >= 0xe000 && r <= 0xfffd, r >= 0x10000 && r <= 0x10ffff:
		return true
	}
	return false
}

// yamlSafe: uma string JSON vira string YAML entre aspas duplas; o que o
// JSON deixa cru e o YAML proíbe (DEL, controles C1, U+FFFE/FFFF) vira \uXXXX.
func yamlSafe(jsonStr []byte) []byte {
	ok := true
	for _, r := range string(jsonStr) {
		if !yamlPrintable(r) {
			ok = false
			break
		}
	}
	if ok {
		return jsonStr
	}
	var b bytes.Buffer
	for _, r := range string(jsonStr) {
		if yamlPrintable(r) {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "\\u%04X", r)
		}
	}
	return b.Bytes()
}

// writeLiteral grava um bloco "|" com o indicador de fim certo: "|-" sem
// quebra final, "|" com uma, "|+" com várias.
func writeLiteral(w *bufio.Writer, s string) {
	body := strings.TrimRight(s, "\n")
	trailing := len(s) - len(body)
	switch trailing {
	case 0:
		_, _ = w.WriteString("|-\n")
	case 1:
		_, _ = w.WriteString("|\n")
	default:
		_, _ = w.WriteString("|+\n")
	}
	for _, line := range strings.Split(body, "\n") {
		if line != "" {
			_, _ = w.WriteString("  ")
			_, _ = w.WriteString(line)
		}
		_ = w.WriteByte('\n')
	}
	for i := 1; i < trailing; i++ { // quebras extras do "|+"
		_ = w.WriteByte('\n')
	}
}

func (y *yamlWriter) Close() error {
	if y.count == 0 {
		_, _ = y.w.WriteString("{}\n")
	}
	return y.w.Flush()
}

// ---- formato próprio -------------------------------------------------------

// StudioFormat identifica o arquivo.
const (
	StudioFormat  = "etcd-studio"
	StudioVersion = 1
)

// StudioMeta é o cabeçalho do .etcdstudio.
type StudioMeta struct {
	Format      string   `json:"format"`
	Version     int      `json:"version"`
	App         string   `json:"app"`
	CreatedAt   int64    `json:"createdAt"` // unix ms
	Connection  string   `json:"connection"`
	Environment string   `json:"environment"`
	Revision    int64    `json:"revision"` // revisão do cluster na leitura
	Prefixes    []string `json:"prefixes"` // o que foi exportado (exibível)
}

type studioEntry struct {
	Key            string `json:"key,omitempty"`       // UTF-8
	KeyBase64      string `json:"keyBase64,omitempty"` // chave não-UTF-8
	Value          string `json:"value"`               // base64 (exato, inclusive binário)
	SHA256         string `json:"sha256"`              // do valor
	CreateRevision int64  `json:"createRevision"`
	ModRevision    int64  `json:"modRevision"`
	Version        int64  `json:"version"`
	Lease          int64  `json:"lease,omitempty"`
}

type studioWriter struct {
	w     *bufio.Writer
	sum   hash.Hash
	count int
}

func newStudioWriter(w *bufio.Writer, meta StudioMeta) (*studioWriter, error) {
	meta.Format, meta.Version = StudioFormat, StudioVersion
	if meta.Prefixes == nil {
		meta.Prefixes = []string{}
	}
	m, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	_, _ = w.WriteString(`{"meta":`)
	_, _ = w.Write(m)
	_, _ = w.WriteString(",\n\"entries\":[")
	return &studioWriter{w: w, sum: sha256.New()}, nil
}

// fileHash acumula chave e valor com tamanho na frente (sem ambiguidade de
// fronteira): o SHA-256 do arquivo cobre todas as entradas, na ordem.
func fileHash(h hash.Hash, key string, value []byte) {
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], uint64(len(key)))
	h.Write(n[:])
	h.Write([]byte(key))
	binary.BigEndian.PutUint64(n[:], uint64(len(value)))
	h.Write(n[:])
	h.Write(value)
}

func (s *studioWriter) Write(e Entry) error {
	vs := sha256.Sum256(e.Value)
	se := studioEntry{
		Value: base64.StdEncoding.EncodeToString(e.Value), SHA256: hex.EncodeToString(vs[:]),
		CreateRevision: e.CreateRevision, ModRevision: e.ModRevision, Version: e.Version, Lease: e.Lease,
	}
	if utf8.ValidString(e.Key) {
		se.Key = e.Key
	} else {
		se.KeyBase64 = base64.StdEncoding.EncodeToString([]byte(e.Key))
	}
	b, err := json.Marshal(se)
	if err != nil {
		return err
	}
	if s.count > 0 {
		_, _ = s.w.WriteString(",")
	}
	_, _ = s.w.WriteString("\n")
	_, _ = s.w.Write(b)
	s.count++
	fileHash(s.sum, e.Key, e.Value)
	return nil
}

func (s *studioWriter) Close() error {
	_, _ = fmt.Fprintf(s.w, "\n],\n\"count\":%d,\n\"sha256\":%q}\n", s.count, hex.EncodeToString(s.sum.Sum(nil)))
	return s.w.Flush()
}

// StudioFile é um .etcdstudio lido e validado.
type StudioFile struct {
	Meta    StudioMeta
	Entries []Entry
	SHA256  string
}

// ErrTampered: o arquivo não confere com os próprios checksums.
func tampered(msg string, key string) error {
	e := domain.NewError(domain.CodeIntegrity, msg)
	if key != "" {
		e = e.WithDetail("key", key)
	}
	return e
}

// ReadStudio lê e valida um .etcdstudio: formato, versão, contagem, SHA-256
// de cada valor e do arquivo inteiro. Qualquer divergência recusa o arquivo
// todo (nada é importado de um arquivo adulterado ou truncado).
func ReadStudio(data []byte) (*StudioFile, error) {
	var raw struct {
		Meta    StudioMeta    `json:"meta"`
		Entries []studioEntry `json:"entries"`
		Count   *int          `json:"count"`
		SHA256  string        `json:"sha256"`
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if err := d.Decode(&raw); err != nil {
		return nil, tampered("arquivo .etcdstudio ilegível ou truncado: "+err.Error(), "")
	}
	if raw.Meta.Format != StudioFormat {
		return nil, domain.NewError(domain.CodeInvalidArgument, "não é um arquivo .etcdstudio")
	}
	if raw.Meta.Version != StudioVersion {
		return nil, domain.NewError(domain.CodeInvalidArgument, "versão do arquivo .etcdstudio não suportada").WithDetail("version", strconv.Itoa(raw.Meta.Version))
	}
	if raw.Count == nil || raw.SHA256 == "" {
		return nil, tampered("arquivo sem contagem ou checksum (truncado?)", "")
	}
	if *raw.Count != len(raw.Entries) {
		return nil, tampered(fmt.Sprintf("contagem não confere: cabeçalho diz %d, arquivo tem %d", *raw.Count, len(raw.Entries)), "")
	}
	out := &StudioFile{Meta: raw.Meta, SHA256: raw.SHA256, Entries: make([]Entry, 0, len(raw.Entries))}
	sum := sha256.New()
	for _, se := range raw.Entries {
		key := se.Key
		if se.KeyBase64 != "" {
			kb, err := base64.StdEncoding.DecodeString(se.KeyBase64)
			if err != nil {
				return nil, tampered("chave em base64 inválida", se.KeyBase64)
			}
			key = string(kb)
		}
		if key == "" {
			return nil, tampered("entrada sem chave", "")
		}
		v, err := base64.StdEncoding.DecodeString(se.Value)
		if err != nil {
			return nil, tampered("valor em base64 inválido", key)
		}
		vs := sha256.Sum256(v)
		if hex.EncodeToString(vs[:]) != se.SHA256 {
			return nil, tampered("SHA-256 do valor não confere", key)
		}
		fileHash(sum, key, v)
		out.Entries = append(out.Entries, Entry{Key: key, Value: v, CreateRevision: se.CreateRevision, ModRevision: se.ModRevision, Version: se.Version, Lease: se.Lease})
	}
	if hex.EncodeToString(sum.Sum(nil)) != raw.SHA256 {
		return nil, tampered("SHA-256 do arquivo não confere (entradas alteradas, removidas ou reordenadas)", "")
	}
	return out, nil
}

// ---- leitura de JSON/YAML/configuração ------------------------------------

// Mapeamento de JSON/YAML para chaves.
const (
	MapAuto = "auto" // mapa plano de chaves completas (exportação) ou árvore
	MapKeys = "keys" // nível de cima são chaves completas
	MapTree = "tree" // objeto aninhado: caminho vira a chave
)

// ParseOptions controla como um arquivo vira chaves.
type ParseOptions struct {
	Mapping   string `json:"mapping"`
	Prefix    string `json:"prefix"`    // destino da árvore/.env/.properties (exibível, com separador no fim, ou vazio)
	Separator string `json:"separator"` // "/" por padrão
	// DotsAsSeparator: em .properties, "a.b.c" vira "a/b/c" (árvore).
	DotsAsSeparator bool `json:"dotsAsSeparator"`
}

// DetectKind escolhe o formato pela extensão e, sem extensão conhecida,
// pelo conteúdo.
func DetectKind(name string, data []byte) string {
	n := strings.ToLower(name)
	switch {
	case strings.HasSuffix(n, ".etcdstudio"):
		return KindStudio
	case strings.HasSuffix(n, ".json"):
		if bytes.Contains(data[:min(len(data), 200)], []byte(`"format":"`+StudioFormat+`"`)) {
			return KindStudio
		}
		return KindJSON
	case strings.HasSuffix(n, ".yaml"), strings.HasSuffix(n, ".yml"):
		return KindYAML
	case strings.HasSuffix(n, ".env") || strings.HasPrefix(baseName(n), ".env"):
		return KindEnv
	case strings.HasSuffix(n, ".properties"):
		return KindProperties
	case strings.HasSuffix(n, ".toml"):
		return KindTOML
	}
	t := bytes.TrimSpace(data)
	if bytes.HasPrefix(t, []byte(`{"meta":`)) {
		return KindStudio
	}
	if len(t) > 0 && (t[0] == '{' || t[0] == '[') {
		return KindJSON
	}
	return KindYAML
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// Parse transforma um arquivo de importação em entradas (chaves já com o
// prefixo de destino). O formato próprio é lido com ReadStudio.
func Parse(kind string, data []byte, o ParseOptions) ([]Entry, error) {
	e, _, err := ParseMapping(kind, data, o)
	return e, err
}

// ParseMapping é Parse e devolve também o mapeamento usado em JSON/YAML/TOML
// (MapKeys ou MapTree, já resolvido quando o pedido era MapAuto): a tela
// precisa saber se o prefixo de destino vale (árvore) ou se as chaves são
// completas (troca de prefixo).
func ParseMapping(kind string, data []byte, o ParseOptions) ([]Entry, string, error) {
	if len(data) > MaxFile {
		return nil, "", domain.NewError(domain.CodeValueTooLarge, "arquivo grande demais para importar")
	}
	if o.Separator == "" {
		o.Separator = "/"
	}
	switch kind {
	case KindJSON, KindYAML, KindTOML:
		var v any
		var err error
		switch kind {
		case KindJSON:
			d := json.NewDecoder(bytes.NewReader(data))
			d.UseNumber() // números mantêm o texto original (sem 1e+06)
			err = d.Decode(&v)
		case KindYAML:
			v, err = decodeYAML(data)
		case KindTOML:
			v, err = decodeTOML(data)
		}
		if err != nil {
			return nil, "", domain.Wrap(domain.CodeInvalidFormat, "arquivo inválido no formato "+kind, err)
		}
		m, ok := v.(map[string]any)
		if !ok {
			return nil, "", domain.NewError(domain.CodeInvalidFormat, "o arquivo precisa ser um objeto (mapa) no nível de cima")
		}
		mapping := o.Mapping
		if kind == KindTOML {
			mapping = MapTree
		}
		if mapping == "" || mapping == MapAuto {
			mapping = guessMapping(m, o.Separator)
		}
		if mapping == MapKeys {
			e, err := flatKeys(m, o)
			return e, MapKeys, err
		}
		var out []Entry
		flatten(m, o.Prefix, o.Separator, &out)
		sortEntries(out)
		// "a/b" no nível de cima e {"a": {"b": ...}} dão a mesma chave: vale a última
		return dedupe(out), MapTree, nil
	case KindEnv:
		e, err := parseEnv(data, o)
		return e, "", err
	case KindProperties:
		e, err := parseProperties(data, o)
		return e, "", err
	}
	return nil, "", domain.NewError(domain.CodeInvalidArgument, "formato de importação inválido").WithDetail("format", kind)
}

// decodeYAML lê o YAML pela árvore de nós para manter o texto original dos
// escalares: decodificar direto para any transformaria "1.10" em 1.1,
// "0x1F" em 31 e "1e3" em 1000 (configuração importada errada). Mapas viram
// map[string]any (chaves pelo texto, merge "<<" aplicado), escalares viram
// string (null vira nil) e listas ficam decodificadas (viram JSON numa chave).
func decodeYAML(data []byte) (any, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if doc.Kind == 0 || len(doc.Content) == 0 { // arquivo vazio
		return map[string]any{}, nil
	}
	return yamlValue(doc.Content[0], 0)
}

func yamlValue(n *yaml.Node, depth int) (any, error) {
	if depth > 1000 {
		return nil, fmt.Errorf("YAML aninhado demais")
	}
	for n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	switch n.Kind {
	case yaml.MappingNode:
		out := map[string]any{}
		if err := yamlMerge(out, n, depth); err != nil {
			return nil, err
		}
		return out, nil
	case yaml.ScalarNode:
		switch n.ShortTag() {
		case "!!null":
			return nil, nil
		case "!!binary":
			b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(n.Value), ""))
			if err != nil {
				return nil, err
			}
			return string(b), nil
		}
		return n.Value, nil
	default: // listas
		var v any
		if err := n.Decode(&v); err != nil {
			return nil, err
		}
		return v, nil
	}
}

// yamlMerge preenche out com os pares do mapa; "<<" (merge) entra primeiro e
// os pares explícitos prevalecem.
func yamlMerge(out map[string]any, n *yaml.Node, depth int) error {
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.ShortTag() != "!!merge" {
			continue
		}
		for v.Kind == yaml.AliasNode {
			v = v.Alias
		}
		srcs := []*yaml.Node{v}
		if v.Kind == yaml.SequenceNode {
			srcs = v.Content
		}
		for _, src := range srcs {
			for src.Kind == yaml.AliasNode {
				src = src.Alias
			}
			if src.Kind != yaml.MappingNode {
				return fmt.Errorf("merge (<<) precisa de um mapa")
			}
			if err := yamlMerge(out, src, depth+1); err != nil {
				return err
			}
		}
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Kind == yaml.ScalarNode && k.ShortTag() == "!!merge" {
			continue
		}
		key := k.Value
		if k.Kind != yaml.ScalarNode { // chave complexa: o texto JSON dela
			kv, err := yamlValue(k, depth+1)
			if err != nil {
				return err
			}
			key = scalar(kv)
		}
		val, err := yamlValue(v, depth+1)
		if err != nil {
			return err
		}
		out[key] = val
	}
	return nil
}

// decodeTOML decodifica o TOML e devolve números e datas com o texto como
// está no arquivo: decodificar só para any transformaria "1.10" em 1.1,
// "0x1F" em 31 e uma data em texto JSON entre aspas. O texto original vem do
// parser de baixo nível (tabelas, chaves com ponto e tabelas inline; dentro
// de listas e de [[tabelas em lista]] os valores viram JSON como antes).
func decodeTOML(data []byte) (any, error) {
	var m map[string]any
	if err := toml.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	var p unstable.Parser
	p.Reset(data)
	var table []string
	inArray := false
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table:
			table, inArray = tomlKey(e), false
		case unstable.ArrayTable:
			inArray = true
		case unstable.KeyValue:
			if !inArray {
				tomlRaw(m, table, e)
			}
		}
	}
	if err := p.Error(); err != nil {
		return nil, err
	}
	return m, nil
}

func tomlKey(n *unstable.Node) []string {
	var parts []string
	it := n.Key()
	for it.Next() {
		parts = append(parts, string(it.Node().Data))
	}
	return parts
}

// tomlRaw troca, em m, o valor decodificado de um par pelo texto original.
func tomlRaw(m map[string]any, base []string, kv *unstable.Node) {
	path := append(append([]string{}, base...), tomlKey(kv)...)
	v := kv.Value()
	switch v.Kind {
	case unstable.Float, unstable.Integer, unstable.LocalDate, unstable.LocalTime, unstable.LocalDateTime, unstable.DateTime:
		cur := m
		for _, k := range path[:len(path)-1] {
			next, ok := cur[k].(map[string]any)
			if !ok {
				return
			}
			cur = next
		}
		last := path[len(path)-1]
		if _, ok := cur[last]; ok {
			cur[last] = string(v.Data)
		}
	case unstable.InlineTable:
		it := v.Children()
		for it.Next() {
			if c := it.Node(); c.Kind == unstable.KeyValue {
				tomlRaw(m, path, c)
			}
		}
	}
}

// CommonPrefix: maior pasta comum a todas as chaves (até o último separador),
// ou vazio. Sugere a origem da troca de prefixo ao importar chaves completas.
func CommonPrefix(entries []Entry, sep string) string {
	if len(entries) == 0 || sep == "" {
		return ""
	}
	p := entries[0].Key
	for _, e := range entries[1:] {
		n := 0
		for n < len(p) && n < len(e.Key) && p[n] == e.Key[n] {
			n++
		}
		p = p[:n]
		if p == "" {
			return ""
		}
	}
	if i := strings.LastIndex(p, sep); i >= 0 {
		return p[:i+len(sep)]
	}
	return ""
}

// guessMapping: mapa plano em que todo valor é texto (ou o marcador base64)
// e alguma chave tem o separador → chaves completas (como a exportação).
func guessMapping(m map[string]any, sep string) string {
	withSep := false
	for k, v := range m {
		switch x := v.(type) {
		case string:
		case map[string]any:
			if _, ok := x[binaryMarker]; !ok || len(x) != 1 {
				return MapTree
			}
		default:
			return MapTree
		}
		if strings.Contains(k, sep) || strings.HasPrefix(k, binaryMarker+":") {
			withSep = true
		}
	}
	if withSep {
		return MapKeys
	}
	return MapTree
}

func flatKeys(m map[string]any, o ParseOptions) ([]Entry, error) {
	out := make([]Entry, 0, len(m))
	for k, v := range m {
		key, err := keyFromText(k)
		if err != nil {
			return nil, domain.Wrap(domain.CodeInvalidFormat, "chave inválida", err).WithDetail("key", k)
		}
		val, err := valueOf(v)
		if err != nil {
			return nil, domain.Wrap(domain.CodeInvalidFormat, "valor inválido", err).WithDetail("key", k)
		}
		out = append(out, Entry{Key: key, Value: val}) // chaves completas: como estão (troca de prefixo é explícita)
	}
	sortEntries(out)
	return out, nil
}

// valueOf converte um valor de mapa plano: texto, marcador base64 ou escalar.
func valueOf(v any) ([]byte, error) {
	switch x := v.(type) {
	case string:
		return []byte(x), nil
	case map[string]any:
		if s, ok := x[binaryMarker].(string); ok && len(x) == 1 {
			return base64.StdEncoding.DecodeString(s)
		}
	}
	return []byte(scalar(v)), nil
}

// scalar: texto de uma folha da árvore (números como escritos; listas e
// objetos vazios viram JSON).
func scalar(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		return strconv.FormatBool(x)
	case int, int64, uint64, float64:
		return fmt.Sprint(x)
	}
	b, err := json.Marshal(normalizeJSON(v))
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// normalizeJSON converte map[any]any (alguns parsers de YAML) para JSON.
func normalizeJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, vv := range x {
			out[k] = normalizeJSON(vv)
		}
		return out
	case map[any]any:
		out := map[string]any{}
		for k, vv := range x {
			out[fmt.Sprint(k)] = normalizeJSON(vv)
		}
		return out
	case []any:
		for i := range x {
			x[i] = normalizeJSON(x[i])
		}
	}
	return v
}

// flatten: cada folha vira uma chave prefixo + caminho (objetos aninhados
// viram pastas; listas ficam como JSON numa chave só).
func flatten(v any, path, sep string, out *[]Entry) {
	switch x := v.(type) {
	case map[string]any:
		if len(x) == 0 {
			return
		}
		for k, vv := range x {
			flatten(vv, path+k+sep, sep, out)
		}
		return
	}
	*out = append(*out, Entry{Key: strings.TrimSuffix(path, sep), Value: []byte(scalar(v))})
}

// sortEntries ordena por chave mantendo a ordem do arquivo entre repetidas
// (dedupe fica com a última).
func sortEntries(e []Entry) { sort.SliceStable(e, func(i, j int) bool { return e[i].Key < e[j].Key }) }

// parseEnv lê KEY=VALUE (comentários #, "export ", aspas simples/duplas).
func parseEnv(data []byte, o ParseOptions) ([]Entry, error) {
	var out []Entry
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" || strings.ContainsAny(k, " \t") {
			return nil, domain.NewError(domain.CodeInvalidFormat, "linha inválida no .env").WithDetail("line", strconv.Itoa(i+1))
		}
		v = strings.TrimSpace(v)
		switch {
		case len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"':
			u, err := strconv.Unquote(v)
			if err != nil {
				u = v[1 : len(v)-1]
			}
			v = u
		case len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'':
			v = v[1 : len(v)-1]
		default:
			if j := strings.Index(v, " #"); j >= 0 { // comentário no fim da linha
				v = strings.TrimSpace(v[:j])
			}
		}
		out = append(out, Entry{Key: o.Prefix + k, Value: []byte(v)})
	}
	sortEntries(out)
	return dedupe(out), nil
}

// parseProperties lê o formato Java: "chave=valor" ou "chave: valor",
// comentários # e !, continuação com \ no fim, escapes \n \t \uXXXX.
func parseProperties(data []byte, o ParseOptions) ([]Entry, error) {
	var out []Entry
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimLeft(lines[i], " \t\f")
		if line == "" || line[0] == '#' || line[0] == '!' {
			continue
		}
		for strings.HasSuffix(line, `\`) && !strings.HasSuffix(line, `\\`) && i+1 < len(lines) {
			i++
			line = line[:len(line)-1] + strings.TrimLeft(lines[i], " \t\f")
		}
		k, v := splitProperty(line)
		k, v = unescapeProperty(k), unescapeProperty(v)
		if k == "" {
			continue
		}
		if o.DotsAsSeparator {
			k = strings.ReplaceAll(k, ".", o.Separator)
		}
		out = append(out, Entry{Key: o.Prefix + k, Value: []byte(v)})
	}
	sortEntries(out)
	return dedupe(out), nil
}

func splitProperty(line string) (string, string) {
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			i++
		case '=', ':', ' ', '\t':
			k := line[:i]
			rest := strings.TrimLeft(line[i:], " \t")
			if len(rest) > 0 && (rest[0] == '=' || rest[0] == ':') {
				rest = strings.TrimLeft(rest[1:], " \t")
			}
			return k, rest
		}
	}
	return line, ""
}

func unescapeProperty(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case 'f':
			b.WriteByte('\f')
		case 'u':
			if r, ok := hex4(s, i+1); ok {
				i += 4
				// par substituto (\uD83D\uDE00): o Java grava assim fora do BMP
				if utf16.IsSurrogate(r) && i+6 < len(s) && s[i+1] == '\\' && s[i+2] == 'u' {
					if r2, ok := hex4(s, i+3); ok {
						if d := utf16.DecodeRune(r, r2); d != utf8.RuneError {
							r = d
							i += 6
						}
					}
				}
				b.WriteRune(r)
				continue
			}
			b.WriteByte('u')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// hex4 lê 4 dígitos hexadecimais em s[i:].
func hex4(s string, i int) (rune, bool) {
	if i+4 > len(s) {
		return 0, false
	}
	v, err := strconv.ParseUint(s[i:i+4], 16, 32)
	return rune(v), err == nil
}

// dedupe: a mesma chave repetida no arquivo — vale a última (como os parsers fazem).
func dedupe(e []Entry) []Entry {
	if len(e) < 2 {
		return e
	}
	out := e[:0]
	for i := range e {
		if i+1 < len(e) && e[i+1].Key == e[i].Key {
			continue
		}
		out = append(out, e[i])
	}
	return out
}
