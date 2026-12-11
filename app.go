package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"etcdstudio/internal/audit"
	"etcdstudio/internal/automation"
	"etcdstudio/internal/config"
	"etcdstudio/internal/discovery"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/history"
	"etcdstudio/internal/logging"
	"etcdstudio/internal/monitor"
	"etcdstudio/internal/secrets"
	"etcdstudio/internal/service"
	"etcdstudio/internal/settings"
	"etcdstudio/internal/sshtunnel"
	"etcdstudio/internal/store"
	"etcdstudio/internal/update"
	"etcdstudio/internal/workspace"
)

func init() {
	application.RegisterEvent[etcd.StatusEvent](service.EventConnectionStatus)
	application.RegisterEvent[service.UpdateInfo](service.EventUpdateAvailable)
	application.RegisterEvent[service.UpdateProgress](service.EventUpdateProgress)
	application.RegisterEvent[service.KeysChanged](service.EventKeysChanged)
	application.RegisterEvent[service.BatchProgress](service.EventBatchProgress)
	application.RegisterEvent[service.DefragProgress](service.EventAdminDefrag)
	application.RegisterEvent[service.MonitorUpdate](service.EventMonitorUpdate)
	application.RegisterEvent[service.TerminalWatchEvent](service.EventTerminalWatch)
	application.RegisterEvent[service.SearchUpdate](service.EventSearchUpdate)
	application.RegisterEvent[service.DiffUpdate](service.EventEnvDiffUpdate)
	application.RegisterEvent[service.TransferProgress](service.EventTransferProgress)
	application.RegisterEvent[service.DetachedWindow](service.EventWindowReattach)
	application.RegisterEvent[service.DetachedWindow](service.EventWindowClosed)
	application.RegisterEvent[service.DetachedWindow](service.EventWindowTabChanged)
	application.RegisterEvent[service.CloseRequest](service.EventWindowConfirmClose)
	application.RegisterEvent[settings.Settings](service.EventSettingsChanged)
	application.RegisterEvent[string](service.EventWorkspaceChanged)
	application.RegisterEvent[automation.Run](service.EventAutomationRun)
	// emitido pelo frontend da janela destacada: abrir aba na principal (descrição em JSON)
	application.RegisterEvent[string](service.EventWindowOpenTab)
}

// healthInterval: frequência da checagem de saúde das sessões abertas.
const healthInterval = 5 * time.Second

// appID é usado pelo GTK/Wayland e pela instância única.
const appID = "com.cesarmenegatti.etcdstudio"

// run faz o wiring explícito: caminhos → log → stores → serviços → Wails.
func run() error {
	paths, err := config.Resolve(os.Getenv)
	if err != nil {
		return err
	}
	if err := paths.Ensure(); err != nil {
		if paths.Portable {
			return fmt.Errorf("%w\n\nModo portable: a pasta do executável precisa permitir gravação (extraia o .zip numa pasta sua, fora de Arquivos de Programas)", err)
		}
		return err
	}

	log, closeLog, err := logging.New(logging.Options{Level: slog.LevelInfo, FilePath: paths.LogFile()})
	if err != nil {
		fmt.Fprintln(os.Stderr, "etcd-studio: log em arquivo indisponível:", err)
		log, closeLog, _ = logging.New(logging.Options{Level: slog.LevelInfo, Console: os.Stderr})
	}
	defer func() { _ = closeLog.Close() }()
	log.Info("iniciando", "version", version)

	// Workspaces (E16): os arquivos de configuração abaixo são do workspace
	// ativo e o caminho é lido a cada operação (trocar de workspace troca a
	// pasta). known_hosts, bancos locais e cofre são por máquina.
	wsMgr, err := workspace.Open(paths.ConfigDir)
	if err != nil {
		return err
	}
	wf := wsMgr.File
	var wsSvc *service.WorkspaceService
	log.Info("workspace", "id", wsMgr.Active().ID)

	settingsSvc := service.NewSettingsService(settings.NewStoreAt(wf(service.FileSettings)), log)

	var app *application.App
	var monitorSvc *service.MonitorService
	var kr secrets.Keyring = secrets.OSKeyring{}
	if os.Getenv("ETCD_STUDIO_KEYRING") == "memory" { // verificação/testes: nada vai ao chaveiro real
		kr = secrets.NewMemoryKeyring()
	}
	vault := secrets.New(kr, paths.KeysDir())
	if !vault.Available() {
		log.Warn("chaveiro do sistema indisponível: senhas ficam só na sessão")
	}
	sessions := etcd.NewManager(log, func(ev etcd.StatusEvent) {
		if app != nil {
			app.Event.Emit(service.EventConnectionStatus, ev)
		}
		if monitorSvc != nil {
			service.NotifyMonitor(monitorSvc, ev)
		}
	}, healthInterval)
	hostKeys := sshtunnel.NewHostKeys(paths.KnownHostsFile(), sshtunnel.DefaultUserKnownHosts()...)
	sessions.SetHostKeys(hostKeys)
	conns := store.NewConnectionsAt(wf(service.FileConnections))
	connSvc := service.NewConnectionService(conns, vault, sessions,
		discovery.Sockets(os.Getenv), log)
	service.ConfigureSSH(connSvc, hostKeys, sshtunnel.DefaultConfigPath())
	keyPrefs := store.NewKeyPrefsAt(wf(service.FileKeyPrefs))
	keyDocs := store.NewKeyDocsAt(wf(service.FileKeyDocs))
	keysSvc := service.NewKeysService(sessions, keyPrefs, func(ev service.KeysChanged) {
		if app != nil {
			app.Event.Emit(service.EventKeysChanged, ev)
		}
	}, log)
	hist, err := history.Open(context.Background(), paths.HistoryFile(), vault)
	if err != nil {
		return err
	}
	defer func() { _ = hist.Close() }()
	if !hist.Enabled() {
		log.Warn("histórico local de edições desligado: sem chaveiro para cifrar os valores")
	}
	auditLog, err := audit.Open(context.Background(), paths.AuditFile())
	if err != nil {
		return err
	}
	defer func() { _ = auditLog.Close() }()
	editSvc := service.NewEditService(sessions, hist, auditLog, log)
	mvccSvc := service.NewMVCCService(sessions, editSvc, log)
	adminSvc := service.NewAdminService(sessions, mvccSvc, auditLog, func(p service.DefragProgress) {
		if app != nil {
			app.Event.Emit(service.EventAdminDefrag, p)
		}
	}, log)
	monitorStore, err := monitor.Open(context.Background(), paths.MonitorFile())
	if err != nil {
		return err
	}
	defer func() { _ = monitorStore.Close() }()
	initial, _ := settingsSvc.Get(context.Background())
	monitorSvc = service.NewMonitorService(sessions, monitorStore, initial.Monitor, func(u service.MonitorUpdate) {
		if app != nil {
			app.Event.Emit(service.EventMonitorUpdate, u)
		}
	}, log)
	service.SetMonitorEndpoints(monitorSvc, func(id string) []string {
		c, err := conns.Get(id)
		if err != nil {
			return nil
		}
		eps, _ := etcd.Endpoints(c)
		return eps
	})
	stopMonitor := service.StartMonitor(monitorSvc)
	terminalSvc := service.NewTerminalService(sessions, adminSvc, editSvc, store.NewTerminalAt(wf(service.FileTerminal)), func(e service.TerminalWatchEvent) {
		if app != nil {
			app.Event.Emit(service.EventTerminalWatch, e)
		}
	}, log)
	batchSvc := service.NewBatchService(sessions, auditLog, hist, func(p service.BatchProgress) {
		if app != nil {
			app.Event.Emit(service.EventBatchProgress, p)
		}
	}, log)
	schemaSvc := service.NewSchemaService(store.NewSchemasAt(wf(service.FileSchemas)), wf(service.FileSchemas), sessions, log)
	templateSvc := service.NewTemplateService(store.NewTemplatesAt(wf(service.FileTemplates)), sessions, batchSvc, log)
	keyDocsSvc := service.NewKeyDocsService(keyDocs, log)
	service.SetEditSchemaCheck(editSvc, service.SchemaWriteCheck(schemaSvc))
	service.SetBatchSchemaCheck(batchSvc, service.SchemaPlanCheck(schemaSvc))
	// mover/renomear pelo app leva a documentação local junto
	service.SetBatchMoved(batchSvc, func(connID string, moves map[string]string) {
		if _, err := keyDocs.Remap(connID, moves); err != nil {
			log.Warn("documentação: acompanhar mover/renomear", "conn", connID, "err", err)
		}
	})
	auditSvc := service.NewAuditService(auditLog)
	// backup de configurações = o workspace ativo (e o known_hosts do app)
	transferSvc := service.NewTransferService(sessions, batchSvc, auditLog, version, map[string]func() string{
		service.FileSettings:    wf(service.FileSettings),
		service.FileConnections: wf(service.FileConnections),
		service.FileKeyPrefs:    wf(service.FileKeyPrefs),
		service.FileSearches:    wf(service.FileSearches),
		service.FileSchemas:     wf(service.FileSchemas),
		service.FileTemplates:   wf(service.FileTemplates),
		service.FileKeyDocs:     wf(service.FileKeyDocs),
		service.FileAutomations: wf(service.FileAutomations),
		"known_hosts":           paths.KnownHostsFile,
	}, func(p service.TransferProgress) {
		if app != nil {
			app.Event.Emit(service.EventTransferProgress, p)
		}
	}, log)
	searchSvc := service.NewSearchService(sessions, store.NewSearchesAt(wf(service.FileSearches)), func(u service.SearchUpdate) {
		if app != nil {
			app.Event.Emit(service.EventSearchUpdate, u)
		}
	}, log)
	diffSvc := service.NewEnvDiffService(sessions, store.NewDiffIgnoresAt(wf(service.FileDiffIgnores)), batchSvc, func(u service.DiffUpdate) {
		if app != nil {
			app.Event.Emit(service.EventEnvDiffUpdate, u)
		}
	}, log)
	autoSvc := service.NewAutomationService(store.NewRoutinesAt(wf(service.FileAutomations)), store.NewRunsAt(wf(service.FileAutomationRun)), service.AutomationDeps{
		Conn: conns.Get,
		Ensure: func(ctx context.Context, id string) error {
			if _, err := sessions.Session(id); err == nil {
				return nil
			}
			_, err := connSvc.Connect(ctx, id, service.ConnectRequest{})
			return err
		},
		Export: transferSvc.Export,
		Backup: transferSvc.BackupConfig,
		Diff:   diffSvc,
		Batch:  batchSvc,
	}, func(name string, d any) {
		if app != nil {
			app.Event.Emit(name, d)
		}
	}, log)
	depSvc := service.NewDependencyService(sessions, keyDocs)
	updTarget := update.Detect(update.Local(version, paths.Portable))
	update.CleanupOld(updTarget.Exe)
	updDir := filepath.Join(paths.DataDir, "updates")
	update.PruneDownloads(updDir, version, "")
	updAPI := os.Getenv("ETCD_STUDIO_UPDATE_API") // verificação com servidor falso
	updSvc := service.NewUpdateService(service.UpdateDeps{
		Version: version,
		Target:  updTarget,
		Dir:     updDir,
		Client:  update.Client{API: updAPI},
		Enabled: func() bool {
			st, err := settingsSvc.Get(context.Background())
			return err == nil && st.Updates.Check
		},
		Emit: func(name string, data any) {
			if app != nil {
				app.Event.Emit(name, data)
			}
		},
		Restart: func(exe string) error {
			if err := service.RelaunchCommand(exe).Start(); err != nil {
				return domain.Wrap(domain.CodeInternal, "abrir a versão nova", err)
			}
			go func() { time.Sleep(300 * time.Millisecond); app.Quit() }()
			return nil
		},
		Log: log,
	})
	// dados por máquina (por ID de conexão): só saem se nenhum outro
	// workspace usa a conexão (o mesmo backup restaurado em dois repete IDs)
	purge := func(id string) {
		if err := vault.DeleteAll(id); err != nil {
			log.Warn("apagar segredos", "conn", id, "err", err)
		}
		if err := hist.DeleteConnection(context.Background(), id); err != nil {
			log.Warn("apagar histórico local", "conn", id, "err", err)
		}
		if err := service.ForgetMonitor(monitorSvc, id); err != nil {
			log.Warn("apagar monitoramento", "conn", id, "err", err)
		}
	}
	shared := func(id string) bool { return wsSvc != nil && service.ConnectionElsewhere(wsSvc, id) }
	service.ConfigureSharedConnections(connSvc, shared)
	service.ConfigureOnDelete(connSvc, func(id string) {
		if err := keyPrefs.DeleteConnection(id); err != nil {
			log.Warn("apagar marcações", "conn", id, "err", err)
		}
		if err := keyDocs.DeleteConnection(id); err != nil {
			log.Warn("apagar documentação de chaves", "conn", id, "err", err)
		}
		if shared(id) {
			return
		}
		if err := hist.DeleteConnection(context.Background(), id); err != nil {
			log.Warn("apagar histórico local", "conn", id, "err", err)
		}
		if err := service.ForgetMonitor(monitorSvc, id); err != nil {
			log.Warn("apagar monitoramento", "conn", id, "err", err)
		}
	})
	var win *application.WebviewWindow
	var quitting atomic.Bool
	tray := &trayControl{
		app: func() *application.App { return app },
		win: func() application.Window {
			if win == nil {
				return nil
			}
			return win
		},
		scheduled: func() int { return service.ScheduledCount(autoSvc) },
		quit: func() {
			// sair pela bandeja passa pela pergunta de edições não salvas
			quitting.Store(true)
			if win != nil {
				win.Show()
				win.Close()
			}
		},
	}
	service.ConfigureSettingsChanged(settingsSvc, func(st settings.Settings) {
		service.ConfigureMonitor(monitorSvc, st.Monitor)
		tray.Set(st.Tray.Enabled)
		if app != nil {
			app.Event.Emit(service.EventSettingsChanged, st)
		}
	})
	sessionSvc := service.NewSessionService(store.NewSessionAt(wf(service.FileSession)), log)
	windowSvc := service.NewWindowService(windowHost{func() *application.App { return app }}, func(name string, d any) {
		if app != nil {
			app.Event.Emit(name, d)
		}
	})
	service.SetUpdateUnsaved(updSvc, func() int { return service.UnsavedWindows(windowSvc) })

	wsSvc = service.NewWorkspaceService(wsMgr, service.WorkspaceHooks{
		Leave: func() {
			service.StopAutomations(autoSvc)
			service.CloseDetachedWindows(windowSvc)
			service.StopTerminal(terminalSvc)
			sessions.CloseAll()
		},
		Entered: func() {
			if st, err := settingsSvc.Get(context.Background()); err == nil {
				service.ConfigureMonitor(monitorSvc, st.Monitor)
				tray.Set(st.Tray.Enabled)
			}
			service.StartAutomations(autoSvc)
		},
		Unsaved:    func() int { return service.UnsavedWindows(windowSvc) },
		Purge:      purge,
		Disconnect: sessions.Disconnect,
	}, func(name string, d any) {
		if app != nil {
			app.Event.Emit(name, d)
		}
	}, log)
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
			application.NewServiceWithOptions(settingsSvc, serviceOpts),
			application.NewServiceWithOptions(appSvc, serviceOpts),
			application.NewServiceWithOptions(connSvc, serviceOpts),
			application.NewServiceWithOptions(keysSvc, serviceOpts),
			application.NewServiceWithOptions(editSvc, serviceOpts),
			application.NewServiceWithOptions(batchSvc, serviceOpts),
			application.NewServiceWithOptions(mvccSvc, serviceOpts),
			application.NewServiceWithOptions(adminSvc, serviceOpts),
			application.NewServiceWithOptions(monitorSvc, serviceOpts),
			application.NewServiceWithOptions(terminalSvc, serviceOpts),
			application.NewServiceWithOptions(schemaSvc, serviceOpts),
			application.NewServiceWithOptions(templateSvc, serviceOpts),
			application.NewServiceWithOptions(keyDocsSvc, serviceOpts),
			application.NewServiceWithOptions(wsSvc, serviceOpts),
			application.NewServiceWithOptions(auditSvc, serviceOpts),
			application.NewServiceWithOptions(searchSvc, serviceOpts),
			application.NewServiceWithOptions(diffSvc, serviceOpts),
			application.NewServiceWithOptions(transferSvc, serviceOpts),
			application.NewServiceWithOptions(sessionSvc, serviceOpts),
			application.NewServiceWithOptions(windowSvc, serviceOpts),
			application.NewServiceWithOptions(autoSvc, serviceOpts),
			application.NewServiceWithOptions(depSvc, serviceOpts),
			application.NewServiceWithOptions(updSvc, serviceOpts),
		},
		OnShutdown: func() {
			service.StopUpdateChecks(updSvc)
			service.StopAutomations(autoSvc)
			stopMonitor() // grava a parada antes de fechar as sessões
			service.StopTerminal(terminalSvc)
			sessions.CloseAll()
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
		// GTK4 usa o id da GtkApplication como app_id da janela no Wayland:
		// sem ApplicationID ele seria org.wails.etcd_studio, que não bate com
		// o .desktop, e o GNOME mostra um segundo ícone na dock. ProgramName
		// (WM_CLASS no X11) herda o mesmo id.
		Linux: application.LinuxOptions{ApplicationID: appID},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	hidden := initial.Tray.Enabled && initial.Tray.StartHidden
	win = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             service.MainWindow,
		Title:            "ETCD Studio",
		Width:            1400,
		Height:           880,
		MinWidth:         960,
		MinHeight:        600,
		BackgroundColour: application.NewRGB(0x10, 0x1b, 0x2f), // --bg do Studio Dark
		URL:              "/",
		Hidden:           hidden,
	})
	// Com a bandeja ligada, fechar só esconde (as rotinas agendadas seguem).
	// Edições não salvas (aqui ou nas destacadas): pergunta antes de fechar.
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if tray.Enabled() && !quitting.Load() {
			e.Cancel()
			win.Hide()
			return
		}
		if !service.ShouldCloseWindow(windowSvc, service.MainWindow) {
			quitting.Store(false)
			e.Cancel()
		}
	})
	// Fechar a janela principal fecha as destacadas (e o app sai com a última).
	win.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) { go service.CloseDetachedWindows(windowSvc) })
	attachDevScript(app, win, log)
	tray.Set(initial.Tray.Enabled)
	service.StartAutomations(autoSvc)
	service.StartUpdateChecks(updSvc)

	if err := app.Run(); err != nil {
		log.Error("encerrado com erro", "err", err)
		return err
	}
	return nil
}

// serviceOpts dá a todo serviço o formato de erro do app ({code, message,
// details}). No Wails v3 o MarshalError global não vale para serviços:
// precisa estar nas opções de cada um (e a chamada precisa ser direta, com
// o tipo concreto, para o gerador de bindings enxergar o serviço).
var serviceOpts = application.ServiceOptions{MarshalError: domain.MarshalError}

// fileManager adia o acesso ao *application.App, criado depois dos serviços.
type fileManager struct{ app func() *application.App }

func (f fileManager) OpenFileManager(path string, selectFile bool) error {
	return f.app().Env.OpenFileManager(path, selectFile)
}

// windowHost abre e fecha as janelas destacadas (vários monitores).
type windowHost struct{ app func() *application.App }

func (h windowHost) Open(name, title, url string, shouldClose func() bool, onClosed func()) {
	w := h.app().Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             name,
		Title:            title,
		Width:            1100,
		Height:           760,
		MinWidth:         640,
		MinHeight:        420,
		BackgroundColour: application.NewRGB(0x10, 0x1b, 0x2f),
		URL:              url,
	})
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !shouldClose() {
			e.Cancel()
		}
	})
	w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) { onClosed() })
}

func (h windowHost) Close(name string) {
	if w, ok := h.app().Window.GetByName(name); ok {
		w.Close()
	}
}
