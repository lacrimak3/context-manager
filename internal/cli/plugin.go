package cli

import (
	"context"
	"io"

	"ctm/internal/api"
	"github.com/spf13/cobra"
)

type PluginContext struct {
	Out       io.Writer
	Client    func(ctx context.Context) (*api.Client, error)
	Workspace func(cmd *cobra.Command) (string, error)
	Print     func(structured bool, value any, text func()) error
	WrapErr   func(err error) error
}

type CommandPlugin interface {
	RegisterCommands(root *cobra.Command, ctx PluginContext)
}

type PluginEntry struct {
	Name    string
	Guide   api.GuideDoc
	Command CommandPlugin
}

type ServeOptions struct {
	HomeDir      string
	Host         string
	Port         int
	BasePath     string
	Pair         bool
	TTL          string
	NoAutoUpdate bool
	OnReady      func(webURL string, ticket *api.PairingTicket)
}

type Config struct {
	Plugins    []PluginEntry
	OpenLocal  func(homeDir string) (*api.Client, error)
	RunServer  func(ctx context.Context, opts ServeOptions) error
	AutoUpdate bool
}
