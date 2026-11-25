// Package service expõe ao frontend (via bindings do Wails) os casos de uso
// do app. Todo método recebe context.Context: o Wails cancela o contexto
// quando o frontend cancela a promise da chamada.
package service

import (
	"context"
	"log/slog"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/settings"
)

// SettingsStore é o que o serviço precisa do armazenamento de preferências.
type SettingsStore interface {
	Load() (settings.Settings, error)
	Save(settings.Settings) (settings.Settings, error)
}

// SettingsService lê e grava as preferências do usuário.
type SettingsService struct {
	store SettingsStore
	log   *slog.Logger
}

func NewSettingsService(store SettingsStore, log *slog.Logger) *SettingsService {
	return &SettingsService{store: store, log: log}
}

// Get devolve as preferências atuais (padrões se não houver arquivo).
func (s *SettingsService) Get(ctx context.Context) (settings.Settings, error) {
	st, err := s.store.Load()
	if err != nil {
		// Preferências ilegíveis não impedem o app de abrir: usa os padrões.
		s.log.Warn("preferências", "err", err)
	}
	return st, nil
}

// Save grava as preferências e devolve a versão normalizada.
func (s *SettingsService) Save(ctx context.Context, st settings.Settings) (settings.Settings, error) {
	if err := ctx.Err(); err != nil {
		return st, domain.Wrap(domain.CodeCanceled, "salvar preferências", err)
	}
	out, err := s.store.Save(st)
	if err != nil {
		return out, domain.Wrap(domain.CodeInternal, "salvar preferências", err)
	}
	s.log.Info("preferências salvas", "language", out.Language, "theme", out.Theme)
	return out, nil
}

// Defaults devolve as preferências de fábrica (usado em "restaurar padrão").
func (s *SettingsService) Defaults() settings.Settings { return settings.Defaults() }
