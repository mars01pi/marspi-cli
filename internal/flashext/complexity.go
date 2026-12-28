package flashext

import (
	"github.com/mars/marspi-cli/internal/flash"
	"github.com/mars/marspi-core/agentctx"
)

func assessComplexity(ctx *agentctx.Manager) string {
	toolPattern := ctx.ToolPattern(10)
	toolContext := ctx.ToolContext(10, 800)
	if len(toolContext) > 2000 {
		return "deep"
	}
	if len(toolPattern) > 0 {
		nonRead := map[string]bool{}
		for _, toolName := range toolPattern {
			if toolName != "read" {
				nonRead[toolName] = true
			}
		}
		if len(nonRead) >= 4 {
			return "deep"
		}
		unique := map[string]bool{}
		for _, toolName := range toolPattern {
			unique[toolName] = true
		}
		if len(toolPattern) >= 5 && len(unique) == 1 {
			return "deep"
		}
	}
	framework := flash.Match(ctx.LastUserContent(), nil)
	if framework == "design" || framework == "optimize" || framework == "reevaluate" {
		return "deep"
	}
	return "fast"
}
