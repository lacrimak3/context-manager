package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"ctm/internal/api"
	"ctm/internal/cli"
	"ctm/internal/core"
	"ctm/internal/plugins/defaults"
	"ctm/internal/server"
)

func buildCLIConfig() cli.Config {
	reg := defaults.Registry()
	entries := make([]cli.PluginEntry, 0, len(reg.Plugins()))
	for _, p := range reg.Plugins() {
		g := p.Guide()
		entry := cli.PluginEntry{
			Name: p.Name(),
			Guide: api.GuideDoc{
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
	helpPages := cli.HelpPages(cli.Config{Plugins: entries})

	return cli.Config{
		Plugins:    entries,
		AutoUpdate: true,
		OpenLocal: func(homeDir string) (*api.Client, error) {
			h, err := core.Discover(homeDir)
			if err != nil {
				return nil, err
			}
			h = h.WithPlugins(reg)
			if err := h.Open(); err != nil {
				return nil, err
			}
			srv := api.NewServer(api.ServerOptions{
				Home:             h,
				Help:             helpPages,
				AllowLocalUnauth: true,
			})
			return api.NewLocalClient(srv), nil
		},
		RunServer: func(ctx context.Context, opts cli.ServeOptions) error {
			return server.Run(ctx, server.Options{
				HomeDir:    opts.HomeDir,
				Host:       opts.Host,
				Port:       opts.Port,
				BasePath:   opts.BasePath,
				Pair:       opts.Pair,
				TTL:        opts.TTL,
				AutoUpdate: !opts.NoAutoUpdate,
				Registry:   reg,
				Help:       helpPages,
				OnReady: func(webURL string, ticket *api.PairingTicket) {
					if opts.OnReady != nil {
						opts.OnReady(webURL, ticket)
						return
					}
					fmt.Fprintf(os.Stdout, "%s\n", webURL)
					if ticket != nil && ticket.Code != "" {
						fmt.Fprintf(os.Stdout, "%s\n", ticket.Code)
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
