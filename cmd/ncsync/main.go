// Command ncsync mirrors a Nextcloud account to a local directory (one-way).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"ncsync/internal/config"
	"ncsync/internal/dav"
	"ncsync/internal/push"
	"ncsync/internal/state"
	"ncsync/internal/syncer"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "configuration error:\n"+err.Error())
		os.Exit(2)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)
	if cfg.MemLimitMB > 0 {
		debug.SetMemoryLimit(cfg.MemLimitMB << 20)
	}
	logger.Info("starting ncsync", "config", cfg.String())
	os.Exit(run(cfg, logger))
}

func run(cfg *config.Config, logger *slog.Logger) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client, err := dav.New(dav.Options{
		BaseURL:     cfg.URL,
		User:        cfg.User,
		Password:    cfg.Password,
		RemotePath:  cfg.RemotePath,
		Conns:       cfg.Downloads + cfg.Listers,
		IdleTimeout: cfg.IdleTimeout,
		InsecureTLS: cfg.InsecureTLS,
	})
	if err != nil {
		logger.Error("client setup failed", "err", err)
		return 1
	}
	st, err := state.Open(cfg.StatePath)
	if err != nil {
		logger.Error("cannot open state", "err", err)
		return 1
	}
	defer st.Close()

	s := syncer.New(cfg, client, st, logger)

	var listener *push.Listener
	if !cfg.Once && cfg.PushMode != config.PushModeOff {
		listenerCtx, cancel := context.WithCancel(ctx)
		listener = push.Start(listenerCtx, push.ListenerOptions{
			Discovery: push.DiscoveryOptions{
				BaseURL: cfg.URL, Username: cfg.User, Password: cfg.Password, InsecureTLS: cfg.InsecureTLS,
			},
			Logger: logger,
		})
		defer func() {
			cancel()
			<-listener.Done()
		}()
	}

	err = runScheduler(ctx, schedulerOptions{
		Run:       s.Run,
		Listener:  listener,
		PushMode:  cfg.PushMode,
		Poll:      cfg.Poll,
		Reconcile: cfg.Reconcile,
		Once:      cfg.Once,
		Logger:    logger,
	})
	if err != nil {
		if errors.Is(err, dav.ErrAuth) {
			logger.Error("login rejected", "err", err)
		} else {
			logger.Error("scheduler stopped", "err", err)
		}
		return 1
	}
	if ctx.Err() != nil {
		logger.Info("shutting down")
	}
	return 0
}
