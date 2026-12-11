package main

import (
	"ais/core"
	"embed"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// Version is injected at build time.
var Version = "0.1.0-rc10"

var qaHook func(*application.App, *application.WebviewWindow, *AISDesktopService)

//go:embed all:frontend/dist
var assets embed.FS

func init() {
	application.RegisterEvent[map[string]any](EventStateChanged)
	application.RegisterEvent[UsageUpdateEvent](EventUsageUpdate)
	application.RegisterEvent[UsageDoneEvent](EventUsageDone)
	application.RegisterEvent[LoginStatusEvent](EventLoginStatus)
	application.RegisterEvent[string](EventWindowMode)
	application.RegisterEvent[core.DesktopSettings](EventSettingsChanged)
}

func main() {
	core.Version = Version
	debug.SetGCPercent(50)
	debug.SetMemoryLimit(24 << 20)

	svc, err := core.NewDefaultService()
	if err != nil {
		log.Fatal(err)
	}
	svc.Env = augmentDesktopPath(svc.Env, svc.Home)
	settings, err := svc.Store.ReadDesktopSettings()
	if err != nil {
		settings = core.DefaultDesktopSettings()
	}

	desktopSvc := NewAISDesktopService(svc, settings)
	notifier := notifications.New()
	desktopSvc.attachNotifier(notifier)

	initW, initH := settings.CompactWidth, settings.CompactHeight
	minW, minH := 340, 360
	if settings.DefaultMode == "mini" {
		initW, initH = settings.MiniWidth, settings.MiniHeight
		minW, minH = 260, 150
	}

	bg := application.NewRGB(25, 27, 32)
	if settings.Theme == "light" {
		bg = application.NewRGB(247, 248, 250)
	}

	app := application.New(application.Options{
		Name:        "AIS",
		Description: "Ultra lightweight AI account manager",
		Services: []application.Service{
			application.NewService(desktopSvc),
			application.NewService(notifier),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
		},
		Linux: application.LinuxOptions{
			DisableQuitOnLastWindowClosed: true,
		},
	})

	winOpts := application.WebviewWindowOptions{
		Name:             "main",
		Title:            "AIS",
		Width:            initW,
		Height:           initH,
		MinWidth:         minW,
		MinHeight:        minH,
		AlwaysOnTop:      settings.AlwaysOnTop,
		BackgroundColour: bg,
		URL:              "/",
		Mac: application.MacWindow{
			TitleBar:                application.MacTitleBarHiddenInset,
			InvisibleTitleBarHeight: 34,
			Backdrop:                application.MacBackdropNormal,
		},
	}
	if runtime.GOOS != "darwin" {
		// On Linux/Windows, use frameless window with custom minimal titlebar controls
		// matching Compact/Mini modes without wasted chrome.
		winOpts.Frameless = true
	}

	if settings.RememberPosition && settings.HasPosition {
		winOpts.InitialPosition = application.WindowXY
		winOpts.X = settings.WindowX
		winOpts.Y = settings.WindowY
	} else {
		winOpts.InitialPosition = application.WindowCentered
	}

	win := app.Window.NewWithOptions(winOpts)

	var ensureVisibleOnce sync.Once
	win.OnWindowEvent(events.Common.WindowShow, func(_ *application.WindowEvent) {
		desktopSvc.setWindowVisible(true)
		ensureVisibleOnce.Do(func() {
			screens := app.Screen.GetAll()
			if len(screens) > 0 {
				x, y := win.Position()
				w, h := win.Size()
				if !isWindowVisibleOnAnyScreen(x, y, w, h, screens) {
					win.Center()
				}
			}
			if qaHook != nil {
				qaHook(app, win, desktopSvc)
			}
		})
		desktopSvc.refreshTrayMenu()
	})
	win.OnWindowEvent(events.Common.WindowHide, func(_ *application.WindowEvent) {
		desktopSvc.setWindowVisible(false)
		desktopSvc.refreshTrayMenu()
	})

	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(_ *application.ApplicationEvent) {
		desktopSvc.ShowWindow()
	})
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(_ *application.ApplicationEvent) {
		desktopSvc.onAppStarted()
		if settings.QuotaAlerts {
			go func() {
				_, _ = notifier.RequestNotificationAuthorization()
			}()
		}
	})

	stopWatcher := startStateWatcher(svc.Store.Root, desktopSvc)
	desktopSvc.attachApp(app, win, stopWatcher)
	desktopSvc.initTrayBeforeRun()
	if settings.GlobalHotkey != "" {
		_ = desktopSvc.syncGlobalHotkey(app, "", settings.GlobalHotkey)
	}
	if settings.LaunchAtLogin {
		_ = syncAutostart(svc.Home, true)
	}

	// Debounce window move/resize persistence so dragging does not hammer disk.
	var boundsMu sync.Mutex
	var boundsTimer *time.Timer
	stopBoundsTimer := func() {
		boundsMu.Lock()
		if boundsTimer != nil {
			boundsTimer.Stop()
			boundsTimer = nil
		}
		boundsMu.Unlock()
	}
	scheduleBoundsSave := func() {
		boundsMu.Lock()
		defer boundsMu.Unlock()
		if boundsTimer != nil {
			boundsTimer.Stop()
		}
		boundsTimer = time.AfterFunc(300*time.Millisecond, func() {
			desktopSvc.captureWindowBounds()
		})
	}

	win.OnWindowEvent(events.Common.WindowDidMove, func(_ *application.WindowEvent) {
		scheduleBoundsSave()
	})
	win.OnWindowEvent(events.Common.WindowDidResize, func(_ *application.WindowEvent) {
		scheduleBoundsSave()
	})
	win.OnWindowEvent(events.Common.WindowFocus, func(_ *application.WindowEvent) {
		desktopSvc.checkExternalStateChange()
	})
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !desktopSvc.isQuitting() && desktopSvc.shouldHideOnClose() {
			stopBoundsTimer()
			desktopSvc.HideWindow()
			e.Cancel()
		}
	})
	win.OnWindowEvent(events.Common.WindowClosing, func(_ *application.WindowEvent) {
		stopBoundsTimer()
		desktopSvc.captureWindowBounds()
		desktopSvc.shutdown()
		if !desktopSvc.isQuitting() {
			desktopSvc.markQuitting()
			app.Quit()
		}
	})
	app.OnShutdown(func() {
		desktopSvc.markQuitting()
		stopBoundsTimer()
		if app.GlobalShortcut != nil {
			_ = app.GlobalShortcut.UnregisterAll()
		}
		desktopSvc.shutdown()
	})

	if err := app.Run(); err != nil {
		desktopSvc.shutdown()
		log.Fatal(err)
		os.Exit(1)
	}
	desktopSvc.shutdown()
}

func startStateWatcher(aisRoot string, svc *AISDesktopService) func() {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return func() {}
	}
	if err := watcher.Add(aisRoot); err != nil {
		_ = watcher.Close()
		return func() {}
	}
	done := make(chan struct{})
	var once sync.Once
	go func() {
		var debounce *time.Timer
		for {
			select {
			case <-done:
				if debounce != nil {
					debounce.Stop()
				}
				return
			case ev, ok := <-watcher.Events:
				if !ok {
					return
				}
				if filepath.Base(ev.Name) == "state.json" && (ev.Has(fsnotify.Write) || ev.Has(fsnotify.Create) || ev.Has(fsnotify.Rename)) {
					if debounce != nil {
						debounce.Stop()
					}
					debounce = time.AfterFunc(80*time.Millisecond, func() {
						svc.checkExternalStateChange()
					})
				}
			case _, ok := <-watcher.Errors:
				if !ok {
					return
				}
			}
		}
	}()
	return func() {
		once.Do(func() {
			close(done)
			_ = watcher.Close()
		})
	}
}
