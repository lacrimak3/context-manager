package cli

import (
	"io"

	"ctm/internal/core"
	"github.com/spf13/cobra"
)

type PluginContext struct {
	Out       io.Writer
	Open      func() (core.Home, error)
	Workspace func(cmd *cobra.Command) (string, error)
	Print     func(structured bool, value any, text func()) error
	WrapErr   func(err error) error
}

type CommandPlugin interface {
	RegisterCommands(root *cobra.Command, ctx PluginContext)
}
