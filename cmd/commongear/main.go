package main

import (
	"context"
	"github.com/Yash1907/commongear/internal/app"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if e := app.Serve(ctx); e != nil {
		slog.Error("startup failed", "error", e)
		os.Exit(1)
	}
}
