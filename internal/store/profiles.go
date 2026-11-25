package store

import (
	"encoding/json"
	"fmt"

	"etcdstudio/internal/domain"
)

// ProfileFormat identifica arquivos de perfis exportados pelo ETCD Studio.
const ProfileFormat = "etcd-studio/profiles"

// Profiles é o arquivo de exportação: conexões sem segredos e sem dados de uso.
type Profiles struct {
	Format      string              `json:"format"`
	Version     int                 `json:"version"`
	Connections []domain.Connection `json:"connections"`
}

// ExportProfiles serializa as conexões removendo tudo que é local ou secreto.
func ExportProfiles(conns []domain.Connection) ([]byte, error) {
	out := Profiles{Format: ProfileFormat, Version: 1}
	for _, c := range conns {
		c.HasPassword = false
		c.TLS.KeyStored = false // a chave importada não sai do cofre
		c.SSH.KeyStored, c.SSH.HasPassword, c.SSH.HasPassphrase = false, false, false
		c.LastUsedAt, c.CreatedAt, c.Order = 0, 0, 0
		out.Connections = append(out.Connections, c)
	}
	return json.MarshalIndent(out, "", "  ")
}

// ParseProfiles lê e valida um arquivo de perfis.
func ParseProfiles(b []byte) ([]domain.Connection, error) {
	var p Profiles
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, domain.Wrap(domain.CodeInvalidArgument, "arquivo de perfis inválido", err)
	}
	if p.Format != ProfileFormat {
		return nil, domain.NewError(domain.CodeInvalidArgument, "não é um arquivo de perfis do ETCD Studio")
	}
	if p.Version != 1 {
		return nil, domain.NewError(domain.CodeInvalidArgument, fmt.Sprintf("versão de perfis não suportada: %d", p.Version))
	}
	out := make([]domain.Connection, 0, len(p.Connections))
	for i, c := range p.Connections {
		c = c.Normalize()
		c.HasPassword, c.TLS.KeyStored = false, false
		c.SSH.KeyStored, c.SSH.HasPassword, c.SSH.HasPassphrase = false, false, false
		if err := c.Validate(); err != nil {
			return nil, domain.Wrap(domain.CodeInvalidArgument, fmt.Sprintf("perfil %d (%q) inválido", i+1, c.Name), err)
		}
		out = append(out, c)
	}
	return out, nil
}
