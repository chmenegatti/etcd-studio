package service

import (
	"context"
	"log/slog"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/store"
)

// SessionService guarda a sessão (abas, conexões abertas) para reabrir o app
// como foi fechado.
type SessionService struct {
	store *store.SessionStore
	log   *slog.Logger
}

func NewSessionService(s *store.SessionStore, log *slog.Logger) *SessionService {
	return &SessionService{store: s, log: log}
}

// Get devolve a última sessão (vazia se não houver ou estiver ilegível).
func (s *SessionService) Get(ctx context.Context) store.Session {
	ss, err := s.store.Load()
	if err != nil {
		s.log.Warn("sessão", "err", err)
	}
	return ss
}

// Save grava a sessão atual.
func (s *SessionService) Save(ctx context.Context, ss store.Session) error {
	if _, err := s.store.Save(ss); err != nil {
		return domain.Wrap(domain.CodeInternal, "gravar sessão", err)
	}
	return nil
}
