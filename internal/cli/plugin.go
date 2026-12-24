package cli

import (
	"context"
	"io"

	"ctm/internal/client"
	"ctm/internal/protocol"
	"github.com/spf13/cobra"
)

type PluginContext struct {
	Out       io.Writer
	Client    func(ctx context.Context) (protocol.Backend, error)
	Workspace func(cmd *cobra.Command) (string, error)
	Print     func(structured bool, value any, text func()) error
	WrapErr   func(err error) error
}

type CommandPlugin interface {
	RegisterCommands(root *cobra.Command, ctx PluginContext)
}

type PluginEntry struct {
	Name    string
	Guide   protocol.GuideDoc
	Command CommandPlugin
}

type ServerRunOptions struct {
	HomeDir   string
	WebHost   string
	WebPort   int
	BasePath  string
	Autostart bool
	Pair      bool
	Temp      bool
	TTL       string
	OnReady   func(st client.ServerState, pairKey string)
}

type Config struct {
	Plugins     []PluginEntry
	StartServer client.StartServerFunc
	RunServer   func(ctx context.Context, opts ServerRunOptions) error
}
