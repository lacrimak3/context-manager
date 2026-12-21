package defaults

import (
	"ctm/internal/core"
	"ctm/internal/plugins/spec"
	"ctm/internal/plugins/task"
)

func Registry() *core.Registry {
	return core.NewRegistry(spec.New(), task.New())
}
