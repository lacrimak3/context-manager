package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"ctm/internal/cli"
	"ctm/internal/client"
	"ctm/internal/plugins/defaults"
	"ctm/internal/protocol"
	"ctm/internal/server"
)

func buildCLIConfig() cli.Config {
	reg := defaults.Registry()
	entries := make([]cli.PluginEntry, 0, len(reg.Plugins()))
	for _, p := range reg.Plugins() {
		g := p.Guide()
		entry := cli.PluginEntry{
			Name: p.Name(),
			Guide: protocol.GuideDoc{
				Name:        g.Name,
				Title:       g.Title,
				Description: g.Description,
				Content:     g.Content,
			},
		}
		if cp, ok := p.(cli.CommandPlugin); ok {
			entry.Command = cp
		}
		entries = append(entries, entry)
	}

	return cli.Config{
		Plugins:     entries,
		StartServer: client.SpawnDetachedServer,
		RunServer: func(ctx context.Context, opts cli.ServerRunOptions) error {
			return server.Run(ctx, server.Options{
				HomeDir:   opts.HomeDir,
				WebHost:   opts.WebHost,
				WebPort:   opts.WebPort,
				BasePath:  opts.BasePath,
				Autostart: opts.Autostart,
				Pair:      opts.Pair,
				Temp:      opts.Temp,
				TTL:       opts.TTL,
				Registry:  reg,
				Help:      cli.HelpPages(cli.Config{Plugins: entries}),
				OnReady: func(st client.ServerState, pairKey string) {
					if opts.OnReady != nil {
						opts.OnReady(st, pairKey)
						return
					}
					if !opts.Autostart {
						fmt.Fprintf(os.Stdout, "%s\n", st.WebURL)
						if pairKey != "" {
							fmt.Fprintf(os.Stdout, "%s\n", pairKey)
						}
					}
				},
			})
		},
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr, buildCLIConfig()))
}
