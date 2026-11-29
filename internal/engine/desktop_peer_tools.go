package engine

import (
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/tool"
)

// SetDesktopPeerTools installs the application-owned desktop collaboration
// tools before startup recovery or a new turn can mount them.
func (e *Engine) SetDesktopPeerTools(factory func(*store.Turn, bool) []tool.BaseTool) {
	e.desktopPeerTools = factory
}
