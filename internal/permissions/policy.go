// Package permissions decides whether a CLI tool may run.
package permissions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mars/marspi-cli/internal/tools"
	"github.com/mars/marspi-core/console"
	coretool "github.com/mars/marspi-core/tool"
)

type Mode string

const (
	Legacy         Mode = "legacy"
	ReadOnly       Mode = "read-only"
	WorkspaceWrite Mode = "workspace-write"
	FullAccess     Mode = "full-access"
)

var ErrInvalidMode = errors.New("invalid permission mode")

type Decision string

const (
	Allow Decision = "allow"
	Ask   Decision = "ask"
	Deny  Decision = "deny"
)

type Policy struct {
	Mode    Mode
	Root    string
	Approve func(string) bool
}

func ParseMode(value string) (Mode, error) {
	value = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(value, "_", "-")))
	switch Mode(value) {
	case "", Legacy:
		return Legacy, nil
	case ReadOnly, WorkspaceWrite, FullAccess:
		return Mode(value), nil
	default:
		return "", fmt.Errorf("%w %q, want legacy, read-only, workspace-write or full-access", ErrInvalidMode, value)
	}
}

func (policy Policy) Decide(toolName string, args map[string]any) (Decision, string) {
	if policy.Mode == "" || policy.Mode == Legacy {
		return Allow, "legacy tool confirmation"
	}

	action, reason := policy.action(toolName, args)
	switch policy.Mode {
	case ReadOnly:
		if action == actionRead || action == actionNetwork || action == actionControl {
			return Allow, reason
		}
		return Deny, reason
	case WorkspaceWrite:
		switch action {
		case actionRead, actionNetwork, actionControl:
			return Allow, reason
		case actionWrite:
			if reason == "outside project root" {
				return Deny, reason
			}
			return Ask, reason
		case actionShell, actionMCP:
			return Ask, reason
		default:
			return Deny, reason
		}
	case FullAccess:
		switch action {
		case actionRead, actionNetwork, actionControl:
			return Allow, reason
		case actionWrite:
			if reason == "outside project root" {
				return Ask, reason
			}
			return Allow, reason
		case actionShell:
			if reason == "dangerous command" {
				return Ask, reason
			}
			return Allow, reason
		case actionMCP:
			return Ask, reason
		default:
			return Deny, reason
		}
	default:
		return Deny, "unknown permission mode"
	}
}

func (policy Policy) action(name string, args map[string]any) (string, string) {
	if isPathTool(name) && policy.outsideProject(args) {
		return actionWrite, "outside project root"
	}
	switch name {
	case "read", "search", "grep", "view_image", "use_skill", "search_memory":
		return actionRead, "project read"
	case "write", "edit", "append_memory":
		return actionWrite, "project write"
	case "bash":
		if command, ok := args["cmd"].(string); ok {
			if _, dangerous := tools.DangerousCommandReason(command); dangerous {
				return actionShell, "dangerous command"
			}
		}
		return actionShell, "shell command"
	case "web_search", "search_knowledge":
		return actionNetwork, "network access"
	case "attempt_completion":
		return actionControl, "finish task"
	default:
		return actionMCP, "unrecognized or MCP tool"
	}
}

const (
	actionRead    = "read"
	actionWrite   = "write"
	actionShell   = "shell"
	actionNetwork = "network"
	actionControl = "control"
	actionMCP     = "mcp"
)

func isPathTool(name string) bool {
	switch name {
	case "read", "search", "grep", "view_image", "write", "edit":
		return true
	default:
		return false
	}
}

func (policy Policy) outsideProject(args map[string]any) bool {
	path, ok := args["path"].(string)
	if !ok || strings.TrimSpace(path) == "" {
		return false
	}
	root := policy.Root
	if root == "" {
		root, _ = os.Getwd()
	}
	root, _ = filepath.Abs(root)
	abs := path
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	abs, _ = filepath.Abs(abs)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	} else if realParent, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		abs = filepath.Join(realParent, filepath.Base(abs))
	}
	root, _ = filepath.EvalSymlinks(root)
	rel, err := filepath.Rel(root, abs)
	return err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func (policy Policy) confirm(toolName, reason string) bool {
	if policy.Approve == nil {
		return false
	}
	return policy.Approve(fmt.Sprintf("Allow %s (%s)?", toolName, reason))
}

type changeConfirmer interface {
	ConfirmChange(map[string]any, func(string) bool) bool
}

type guardedTool struct {
	inner  coretool.Tool
	policy Policy
}

func (tool *guardedTool) Name() string                            { return tool.inner.Name() }
func (tool *guardedTool) Description() string                     { return tool.inner.Description() }
func (tool *guardedTool) Params() []coretool.Param                { return tool.inner.Params() }
func (tool *guardedTool) Before(args map[string]any)              { tool.inner.Before(args) }
func (tool *guardedTool) Preview(args map[string]any) string      { return tool.inner.Preview(args) }
func (tool *guardedTool) UseSpinner() bool                        { return tool.inner.UseSpinner() }
func (tool *guardedTool) PreviewLines() int                       { return tool.inner.PreviewLines() }
func (tool *guardedTool) PreviewWidth() int                       { return tool.inner.PreviewWidth() }
func (tool *guardedTool) Run(args map[string]any) coretool.Result { return tool.inner.Run(args) }
func (tool *guardedTool) Confirm(args map[string]any) bool {
	if tool.policy.Mode == "" || tool.policy.Mode == Legacy {
		return tool.inner.Confirm(args)
	}
	decision, reason := tool.policy.Decide(tool.Name(), args)
	switch decision {
	case Allow:
		return true
	case Ask:
		if change, ok := tool.inner.(changeConfirmer); ok && tool.policy.Mode == WorkspaceWrite {
			return change.ConfirmChange(args, tool.policy.Approve)
		}
		return tool.policy.confirm(tool.Name(), reason)
	default:
		return false
	}
}

func (tool *guardedTool) RunCtx(ctx context.Context, meta coretool.ExecutionMeta, args map[string]any) coretool.Result {
	if contextual, ok := tool.inner.(coretool.ContextualTool); ok {
		return contextual.RunCtx(ctx, meta, args)
	}
	return tool.inner.Run(args)
}

type guardedSchemaTool struct {
	guardedTool
	schema coretool.InputSchemaTool
}

func (tool *guardedSchemaTool) InputSchema() map[string]any { return tool.schema.InputSchema() }

func WrapRegistry(registry *coretool.Registry, host console.Host, policy Policy) *coretool.Registry {
	wrapped := coretool.NewEmptyRegistry(host)
	for _, name := range registry.Names() {
		inner, ok := registry.Get(name)
		if !ok {
			continue
		}
		guarded := guardedTool{inner: inner, policy: policy}
		if schema, ok := inner.(coretool.InputSchemaTool); ok {
			wrapped.Register(&guardedSchemaTool{guardedTool: guarded, schema: schema})
		} else {
			wrapped.Register(&guarded)
		}
	}
	return wrapped
}
