package service

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/settings"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)) }

func TestSettingsServiceRoundTrip(t *testing.T) {
	svc := NewSettingsService(settings.NewStore(filepath.Join(t.TempDir(), "s.json")), quietLog())
	ctx := context.Background()
	st, _ := svc.Get(ctx)
	st.Language, st.Theme = "en", "neon" // tema inválido é normalizado
	out, err := svc.Save(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if out.Language != "en" || out.Theme != "system" {
		t.Fatalf("got %+v", out)
	}
	again, _ := svc.Get(ctx)
	if !reflect.DeepEqual(again, out) {
		t.Fatalf("persistido %+v, esperado %+v", again, out)
	}
}

func TestSettingsServiceCanceled(t *testing.T) {
	svc := NewSettingsService(settings.NewStore(filepath.Join(t.TempDir(), "s.json")), quietLog())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := svc.Save(ctx, settings.Defaults())
	if domain.CodeOf(err) != domain.CodeCanceled {
		t.Fatalf("err = %v", err)
	}
}

type failingStore struct{}

func (failingStore) Load() (settings.Settings, error) { return settings.Defaults(), errors.New("x") }
func (failingStore) Save(s settings.Settings) (settings.Settings, error) {
	return s, errors.New("disco cheio")
}

func TestSettingsServiceErrors(t *testing.T) {
	svc := NewSettingsService(failingStore{}, quietLog())
	if st, err := svc.Get(context.Background()); err != nil || !reflect.DeepEqual(st, settings.Defaults()) {
		t.Fatalf("Get deve cair nos padrões: %+v %v", st, err)
	}
	if _, err := svc.Save(context.Background(), settings.Defaults()); domain.CodeOf(err) != domain.CodeInternal {
		t.Fatalf("err = %v", err)
	}
}

type fakeFiles struct{ opened string }

func (f *fakeFiles) OpenFileManager(p string, _ bool) error { f.opened = p; return nil }

func TestAppService(t *testing.T) {
	var buf bytes.Buffer
	files := &fakeFiles{}
	svc := NewAppService(AppInfo{Name: "ETCD Studio", Version: "x", LogDir: "/tmp/logs"}, files, slog.New(slog.NewJSONHandler(&buf, nil)))
	if svc.Info().OS == "" {
		t.Fatal("sem OS")
	}
	if err := svc.OpenLogDir(context.Background()); err != nil || files.opened != "/tmp/logs" {
		t.Fatalf("abriu %q, %v", files.opened, err)
	}
	svc.ReportError(context.Background(), "App", strings.Repeat("a", 5000), "")
	if !strings.Contains(buf.String(), "erro no frontend") || len(buf.String()) > 4000 {
		t.Fatalf("log: %d bytes", buf.Len())
	}
}
