package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/store"
)

// KeyDocsService guarda a documentação de chaves e pastas: descrição, dono,
// tags e comentários. Fica no workspace (keydocs.json, entra no backup de
// configurações) e nunca é gravada no etcd (E16).
type KeyDocsService struct {
	store *store.KeyDocsStore
	log   *slog.Logger
	now   func() time.Time
}

func NewKeyDocsService(st *store.KeyDocsStore, log *slog.Logger) *KeyDocsService {
	return &KeyDocsService{store: st, log: log, now: time.Now}
}

// Limites da documentação.
const (
	maxDocDescription = 10000
	maxDocOwner       = 200
	maxDocTags        = 20
	maxDocTag         = 40
	maxDocComments    = 200
	maxDocComment     = 5000
	maxDocLinks       = 50
	maxDocLink        = 1024
)

func docInvalid(reason string, kv ...string) error {
	e := domain.NewError(domain.CodeInvalidArgument, "documentação inválida: "+reason).WithDetail("reason", reason)
	for i := 0; i+1 < len(kv); i += 2 {
		e = e.WithDetail(kv[i], kv[i+1])
	}
	return e
}

func docKey(keyID string) error {
	if _, err := explorer.FromID(keyID); err != nil || keyID == "" {
		return domain.NewError(domain.CodeInvalidArgument, "chave inválida")
	}
	return nil
}

func normDoc(d store.KeyDoc) store.KeyDoc {
	if d.Tags == nil {
		d.Tags = []string{}
	}
	if d.Comments == nil {
		d.Comments = []store.KeyComment{}
	}
	if d.Links == nil {
		d.Links = []string{}
	}
	return d
}

func docWrap(err error) error {
	if _, ok := err.(*domain.Error); ok {
		return err
	}
	return domain.Wrap(domain.CodeInternal, "gravar documentação", err)
}

// Get devolve a documentação de uma chave (vazia se não há).
func (s *KeyDocsService) Get(ctx context.Context, connID, keyID string) (store.KeyDoc, error) {
	if err := docKey(keyID); err != nil {
		return store.KeyDoc{}, err
	}
	all, err := s.store.Connection(connID)
	if err != nil {
		return store.KeyDoc{}, domain.Wrap(domain.CodeInternal, "ler documentação", err)
	}
	return normDoc(all[keyID]), nil
}

// normTags: sem espaços nas pontas, sem repetidas (maiúsculas não contam).
func normTags(tags []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" || seen[strings.ToLower(t)] {
			continue
		}
		if len([]rune(t)) > maxDocTag {
			return nil, docInvalid("doc_tag_long", "max", strconv.Itoa(maxDocTag))
		}
		seen[strings.ToLower(t)] = true
		out = append(out, t)
	}
	if len(out) > maxDocTags {
		return nil, docInvalid("doc_tags_many", "max", strconv.Itoa(maxDocTags))
	}
	return out, nil
}

// normLinks: dependências declaradas, sem espaços nas pontas e sem repetidas.
func normLinks(links []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, l := range links {
		l = strings.TrimSpace(l)
		if l == "" || seen[l] {
			continue
		}
		if len(l) > maxDocLink {
			return nil, docInvalid("doc_link_long", "max", strconv.Itoa(maxDocLink))
		}
		seen[l] = true
		out = append(out, l)
	}
	if len(out) > maxDocLinks {
		return nil, docInvalid("doc_links_many", "max", strconv.Itoa(maxDocLinks))
	}
	return out, nil
}

// Save grava descrição, dono, tags e dependências declaradas (os
// comentários ficam como estão). Tudo vazio e sem comentários: a
// documentação sai do arquivo.
func (s *KeyDocsService) Save(ctx context.Context, connID, keyID, description, owner string, tags, links []string) (store.KeyDoc, error) {
	if err := docKey(keyID); err != nil {
		return store.KeyDoc{}, err
	}
	description, owner = strings.TrimSpace(description), strings.TrimSpace(owner)
	switch {
	case len([]rune(description)) > maxDocDescription:
		return store.KeyDoc{}, docInvalid("doc_description_long", "max", strconv.Itoa(maxDocDescription))
	case len([]rune(owner)) > maxDocOwner:
		return store.KeyDoc{}, docInvalid("doc_owner_long", "max", strconv.Itoa(maxDocOwner))
	}
	tags, err := normTags(tags)
	if err != nil {
		return store.KeyDoc{}, err
	}
	if links, err = normLinks(links); err != nil {
		return store.KeyDoc{}, err
	}
	d, err := s.store.Update(connID, keyID, func(d *store.KeyDoc) error {
		d.Description, d.Owner, d.Tags, d.Links, d.UpdatedAt = description, owner, tags, links, s.now().UnixMilli()
		return nil
	})
	if err != nil {
		return store.KeyDoc{}, docWrap(err)
	}
	return normDoc(d), nil
}

// AddComment acrescenta um comentário com a data de agora.
func (s *KeyDocsService) AddComment(ctx context.Context, connID, keyID, text string) (store.KeyDoc, error) {
	if err := docKey(keyID); err != nil {
		return store.KeyDoc{}, err
	}
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return store.KeyDoc{}, docInvalid("doc_comment_empty")
	case len([]rune(text)) > maxDocComment:
		return store.KeyDoc{}, docInvalid("doc_comment_long", "max", strconv.Itoa(maxDocComment))
	}
	d, err := s.store.Update(connID, keyID, func(d *store.KeyDoc) error {
		if len(d.Comments) >= maxDocComments {
			return docInvalid("doc_comments_many", "max", strconv.Itoa(maxDocComments))
		}
		var b [6]byte
		_, _ = rand.Read(b[:])
		now := s.now().UnixMilli()
		d.Comments = append(d.Comments, store.KeyComment{ID: hex.EncodeToString(b[:]), Text: text, At: now})
		d.UpdatedAt = now
		return nil
	})
	if err != nil {
		return store.KeyDoc{}, docWrap(err)
	}
	return normDoc(d), nil
}

// DeleteComment remove um comentário.
func (s *KeyDocsService) DeleteComment(ctx context.Context, connID, keyID, commentID string) (store.KeyDoc, error) {
	if err := docKey(keyID); err != nil {
		return store.KeyDoc{}, err
	}
	d, err := s.store.Update(connID, keyID, func(d *store.KeyDoc) error {
		out := d.Comments[:0]
		for _, c := range d.Comments {
			if c.ID != commentID {
				out = append(out, c)
			}
		}
		d.Comments = out
		d.UpdatedAt = s.now().UnixMilli()
		return nil
	})
	if err != nil {
		return store.KeyDoc{}, docWrap(err)
	}
	return normDoc(d), nil
}

// KeyDocSummary resume uma chave documentada (árvore e lista).
type KeyDocSummary struct {
	KeyID string `json:"keyId"`
	Key   string `json:"key"` // texto exibível (pasta termina com o separador)
	// Summary: primeira linha da descrição (até 160 caracteres).
	Summary   string   `json:"summary"`
	Owner     string   `json:"owner"`
	Tags      []string `json:"tags"`
	Comments  int      `json:"comments"`
	UpdatedAt int64    `json:"updatedAt"`
}

// List devolve as chaves documentadas da conexão, em ordem de chave.
func (s *KeyDocsService) List(ctx context.Context, connID string) ([]KeyDocSummary, error) {
	all, err := s.store.Connection(connID)
	if err != nil {
		return nil, domain.Wrap(domain.CodeInternal, "ler documentação", err)
	}
	out := make([]KeyDocSummary, 0, len(all))
	for id, d := range all {
		raw, err := explorer.FromID(id)
		if err != nil {
			continue
		}
		disp, _ := explorer.Display(raw)
		first, _, _ := strings.Cut(d.Description, "\n")
		if r := []rune(first); len(r) > 160 {
			first = string(r[:159]) + "…"
		}
		d = normDoc(d)
		out = append(out, KeyDocSummary{KeyID: id, Key: disp, Summary: first, Owner: d.Owner, Tags: d.Tags, Comments: len(d.Comments), UpdatedAt: d.UpdatedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}
