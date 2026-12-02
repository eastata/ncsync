// Command ncsync mirrors a Nextcloud account to a local directory (one-way).
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"ncsync/internal/diagnostics"
)

func main() {
	logger, handler := diagnostics.NewLogger(os.Stderr, diagnostics.LogOptions{})
	slog.SetDefault(logger)
	exitCode := runCLI(os.Args[1:], os.Stdout, os.Stderr)
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	_ = handler.Close(ctx)
	cancel()
	os.Exit(exitCode)
}
