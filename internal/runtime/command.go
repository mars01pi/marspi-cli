package runtime

import (
	"context"
	"errors"
	"fmt"

	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/session"
	"github.com/mars/marspi-cli/internal/slash"
)

func IsQuit(input string) bool {
	name, _ := slash.Parse(input)
	return name == slash.Quit
}

func IsStop(input string) bool {
	name, _ := slash.Parse(input)
	return name == slash.Stop
}

func (a *Session) command(ctx context.Context, input string) (bool, error) {
	name, args := slash.Parse(input)
	switch name {
	case slash.DevFlow:
		req, ok := parseDevflowArgs(args)
		if !ok {
			return true, errors.New("usage: /df <goal> | /df --workflow path.yaml <goal> | /df resume <threadID> | /df list | /df --no-push <goal>")
		}
		return true, a.runDevFlowEngine(ctx, req)
	case slash.Supervise:
		req, ok := parseSuperviseArgs(args)
		if !ok {
			return true, errors.New("usage: /sv <goal> | /sv resume <threadID> | /sv list")
		}
		return true, a.runSupervisorEngine(ctx, req, 8)
	case slash.GraphLoop:
		if args == "" {
			return true, errors.New("usage: /loopg <goal>")
		}
		return true, a.runGraphLoopEngine(ctx, args, 5)
	case slash.Loop:
		if args == "" {
			return true, errors.New("usage: /loop <goal>")
		}
		return true, a.runLoopEngine(ctx, args, 5)
	case slash.Goal:
		a.console.Warning("/goal is deprecated. Use /loop <goal> instead.")
	case slash.Stop:
		a.console.Warning("No task running.")
	case slash.Compact:
		if err := a.history.FullCompactContext(ctx, a.runner.RequestOptions); err != nil {
			return true, err
		}
		if err := a.saveHistory(); err != nil {
			return true, fmt.Errorf("save session: %w", err)
		}
		a.console.Success("Full compact success.")
	case slash.New:
		if a.path != "" {
			if _, err := (session.File{Path: a.path}).Backup(); err != nil {
				return true, fmt.Errorf("back up session: %w", err)
			}
		}
		a.history.Clear()
		a.history.ClearRuntimeInjections()
		a.history.AppendSystem(a.systemPrompt)
		if err := a.saveHistory(); err != nil {
			return true, fmt.Errorf("save session: %w", err)
		}
		a.console.Success("New session created.")
	case slash.Help:
		a.helper()
	default:
		return false, nil
	}
	return true, nil
}

func (a *Session) saveHistory() error {
	if a.path == "" {
		return nil
	}
	return (session.File{Path: a.path}).Save(a.history.Messages)
}

func (a *Session) helper() {
	a.console.Text(i18n.T("cli.welcome"))
	a.console.Text(i18n.T("cli.help_intro"))
	for _, c := range slash.Commands() {
		a.console.Text(fmt.Sprintf("  %-16s -- %s", c.Alias+" or "+c.Name, c.Description()))
	}
}
