package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"ctm/internal/cli"
	"ctm/internal/plugins/defaults"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr, defaults.Registry()))
}
