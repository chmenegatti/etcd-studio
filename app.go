package main

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"

	"etcdstudio/internal/config"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/logging"
	"etcdstudio/internal/service"
	"etcdstudio/internal/settings"
)

// appID é usado pelo GTK/Wayland e pela instância única.
const appID = "com.cesarmenegatti.etcdstudio"

// run faz o wiring explícito: caminhos → log → stores → serviços → Wails.
func run() error {
	paths, err := config.Resolve(os.Getenv)
	if err != nil {
		return err
	}
	if err := paths.Ensure(); err != nil {
		return err
	}

	log, closeLog, err := logging.New(logging.Options{Level: slog.LevelInfo, FilePath: paths.LogFile()})
	if err != nil {
		fmt.Fprintln(os.Stderr, "etcd-studio: log em arquivo indisponível:", err)
		log, closeLog, _ = logging.New(logging.Options{Level: slog.LevelInfo, Console: os.Stderr})
	}
	defer func() { _ = closeLog.Close() }()
	log.Info("iniciando", "version", version)

	settingsSvc := service.NewSettingsService(settings.NewStore(paths.SettingsFile()), log)

	var app *application.App
	appSvc := service.NewAppService(service.AppInfo{
		Name:      "ETCD Studio",
		Version:   version,
		ConfigDir: paths.ConfigDir,
		LogDir:    paths.LogDir,
	}, fileManager{func() *application.App { return app }}, log)

	app = application.New(application.Options{
		Name:        "ETCD Studio",
		Description: "Gerenciador desktop de clusters etcd",
		Logger:      log,
		Services: []application.Service{
			application.NewService(settingsSvc),
			application.NewService(appSvc),
		},
		MarshalError: domain.MarshalError,
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: appID,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if w := app.Window.Current(); w != nil {
					w.Show().Focus()
				}
			},
		},
		Linux: application.LinuxOptions{ProgramName: appID},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "ETCD Studio",
		Width:            1400,
		Height:           880,
		MinWidth:         960,
		MinHeight:        600,
		BackgroundColour: application.NewRGB(0x10, 0x1b, 0x2f), // --bg do Studio Dark
		URL:              "/",
	})
	attachDevScript(app, win, log)

	if err := app.Run(); err != nil {
		log.Error("encerrado com erro", "err", err)
		return err
	}
	return nil
}

// fileManager adia o acesso ao *application.App, criado depois dos serviços.
type fileManager struct{ app func() *application.App }

func (f fileManager) OpenFileManager(path string, selectFile bool) error {
	return f.app().Env.OpenFileManager(path, selectFile)
}
