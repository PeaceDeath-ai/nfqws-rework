package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/peacedeath/nfqws-rework/internal/api"
	"github.com/peacedeath/nfqws-rework/internal/applog"
	"github.com/peacedeath/nfqws-rework/internal/autopick"
	"github.com/peacedeath/nfqws-rework/internal/service"
	"github.com/peacedeath/nfqws-rework/internal/storage"
	"github.com/peacedeath/nfqws-rework/internal/updater"
)

// version подставляется при сборке: -ldflags "-X main.version=..."
var version = "dev"

func main() {
	defaultData := "./data"
	if runtime.GOOS == "linux" {
		defaultData = "/opt/etc/nfqws-rework"
	}
	addr := flag.String("listen", "127.0.0.1:9070", "адрес HTTP-сервера (для LAN: 0.0.0.0:9070; Basic Auth по желанию)")
	dataDir := flag.String("data-dir", defaultData, "каталог данных и конфигов")
	simulate := flag.Bool("simulate", false, "не вызывать init-скрипт/не управлять сервисом (dev-режим)")
	applyOnce := flag.Bool("apply-once", false, "собрать конфиг, применить и выйти (без HTTP-сервера)")
	switchTarget := flag.String("switch", "", "переключить на rework|original и выйти")
	showVersion := flag.Bool("version", false, "показать версию и выйти")
	flag.Parse()
	if *showVersion {
		fmt.Printf("nfqws-rework %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return
	}

	st := storage.New(*dataDir)
	if err := st.EnsureLayout(); err != nil {
		log.Fatalf("layout: %v", err)
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if _, err := st.LoadCatalog(); err != nil {
		log.Fatalf("catalog: %v", err)
	}
	if _, err := st.LoadStrategies(); err != nil {
		log.Fatalf("strategies: %v", err)
	}
	if _, err := st.LoadSets(); err != nil {
		log.Fatalf("sets: %v", err)
	}

	appLog := applog.New(cfg.Logging.AppLog, cfg.Logging.MaxSizeKB, cfg.Logging.MaxFiles)
	mgr := service.NewManager(st, appLog, *simulate)

	// Неинтерактивный CLI-режим: удобно для скриптов деплоя и аварийного переключения.
	if *applyOnce || *switchTarget != "" {
		runCLI(mgr, *applyOnce, *switchTarget)
		return
	}

	picker := autopick.New(st, appLog, mgr)
	upd := updater.New(st, appLog)

	srv := api.New(st, mgr)
	srv.SetExtras(api.Extras{
		AutoPickJSON: func() (any, error) {
			h, err := picker.History()
			if err != nil {
				return nil, err
			}
			if h.Runs == nil {
				h.Runs = []autopick.Run{}
			}
			return map[string]any{"history": h.Runs}, nil
		},
		AutoPickRun: func(r *http.Request) (any, error) {
			var req struct {
				SetID string `json:"set_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				return nil, fmt.Errorf("некорректный JSON: %w", err)
			}
			if req.SetID == "" {
				return nil, errors.New("set_id обязателен")
			}
			return picker.Run(r.Context(), req.SetID)
		},
		WatchdogRun: func() (any, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			return mgr.WatchdogCheck(ctx), nil
		},
		UpdatesCheck: func(r *http.Request) (any, error) { return upd.Check(r.Context()) },
		UpdatesApply: func(r *http.Request) (any, error) {
			var req struct {
				Asset string `json:"asset"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			return upd.Apply(r.Context(), req.Asset)
		},
	})

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go mgr.RunWatchdogLoop(ctx)
	// Стартовый self-heal: при загрузке роутера S99-watchdog оригинала стартует после
	// S60 и может успеть поднять S51 (оригинал) поверх rework. Через 15 с проверяем
	// состояние и при необходимости возвращаем rework (как «Применить и перезапустить»).
	if cfg.Service.Enabled && cfg.Watchdog.Enabled {
		go func() {
			t := time.NewTimer(15 * time.Second)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
			defer cancel()
			mgr.WatchdogCheck(cctx)
		}()
	}
	if cfg.Updates.AutoCheck {
		go updatesLoop(ctx, st, upd)
	}

	go func() {
		fmt.Fprintf(os.Stderr, "nfqws-rework listening on %s (data: %s, simulate: %v)\n", *addr, *dataDir, *simulate)
		appLog.Printf("daemon start: listen=%s data=%s simulate=%v", *addr, *dataDir, *simulate)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	appLog.Printf("daemon stop")
}

func runCLI(mgr *service.Manager, applyOnce bool, switchTarget string) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	switch switchTarget {
	case "rework":
		res, err := mgr.SwitchToRework(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "switch rework: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("переключено на rework: %s\n", res.Message)
		return
	case "original":
		if err := mgr.SwitchToOriginal(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "switch original: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("переключено на original")
		return
	case "":
	default:
		fmt.Fprintf(os.Stderr, "неизвестная цель переключения %q (rework|original)\n", switchTarget)
		os.Exit(2)
	}
	if applyOnce {
		res, err := mgr.Apply(ctx, false)
		if err != nil {
			fmt.Fprintf(os.Stderr, "apply: %v\n", err)
			os.Exit(1)
		}
		for _, w := range res.Build.Warnings {
			fmt.Fprintf(os.Stderr, "warning: %s\n", w)
		}
		fmt.Printf("применено: профилей %d, %s\n", len(res.Build.Profiles), res.Message)
	}
}

// updatesLoop периодически проверяет релизы, если включено updates.auto_check.
func updatesLoop(ctx context.Context, st *storage.Store, upd *updater.Updater) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	last := time.Time{}
	for {
		cfg, err := st.LoadConfig()
		if err == nil && cfg.Updates.AutoCheck {
			interval := time.Duration(cfg.Updates.IntervalHours) * time.Hour
			if interval < time.Hour {
				interval = time.Hour
			}
			if last.IsZero() || time.Since(last) >= interval {
				last = time.Now()
				cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
				_, _ = upd.Check(cctx)
				cancel()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
